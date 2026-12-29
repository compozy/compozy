package session

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// Exercise warm, file-backed status and full inventory reads on the same durable population.
func BenchmarkRuntimeInventory(b *testing.B) {
	const (
		total      = 640
		active     = 32
		workspaces = 8
	)
	manager := newWorkspaceSessionReadFixture(b, total, workspaces)
	for i := range active {
		id := fmt.Sprintf("sess-read-%03d", i)
		manager.sessions[id] = &Session{
			ID: id, State: StateActive, ProfileID: store.DefaultProfileID,
			WorkspaceID: fmt.Sprintf("ws-read-%02d", i%workspaces),
		}
	}
	ctx := b.Context()
	if infos, err := manager.ListAll(ctx); err != nil || len(infos) != total {
		b.Fatalf("warm inventory = %d, %v", len(infos), err)
	}
	b.Run("Status", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			got, err := manager.StatusSummary(ctx)
			if err != nil || got.Total != total || got.Active != active ||
				got.ByStatus[string(StateStopped)] != total-active {
				b.Fatalf("status = %+v, %v", got, err)
			}
		}
	})
	b.Run("ListAll", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			infos, err := manager.ListAll(ctx)
			if err != nil || len(infos) != total {
				b.Fatalf("inventory = %d, %v", len(infos), err)
			}
		}
	})
}

// Copy unchanged to the baseline to compare identical canceled-request workloads.
func BenchmarkRuntimeCanceledSessionReads(b *testing.B) {
	manager := newWorkspaceSessionReadFixture(b, 1024, 16)
	ctx, cancel := context.WithCancel(b.Context())
	cancel()
	b.Run("Detail", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := manager.Status(ctx, "sess-read-000"); !errors.Is(err, context.Canceled) {
				b.Fatalf("Status() error = %v, want context.Canceled", err)
			}
		}
	})
	b.Run("Inventory", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := manager.ListAll(ctx); !errors.Is(err, context.Canceled) {
				b.Fatalf("ListAll() error = %v, want context.Canceled", err)
			}
		}
	})
	b.Run("Page", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := manager.ListPage(
				ctx,
				ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true, Limit: 50},
			); !errors.Is(err, context.Canceled) {
				b.Fatalf("ListPage() error = %v, want context.Canceled", err)
			}
		}
	})
}

func BenchmarkRuntimeCatalogProjection(b *testing.B) {
	tools := make([]string, 256)
	for i := range tools {
		tools[i] = fmt.Sprintf("compozy__tool_%03d", i)
	}
	rows := make([]store.SessionInfo, 100)
	active := make(map[string]*Info, len(rows))
	for i := range rows {
		row := &rows[i]
		row.ID = fmt.Sprintf("session-%d", i)
		row.Name = fmt.Sprintf("Session %d", i)
		row.State = "active"
		row.Lineage = runtimeBenchToolLineage(b, tools)
		row.Attention = &store.SessionAttention{LastSettledRevision: int64(i % 2)}
		// The benchmark runs on both sides of the catalog projection rename.
		active[row.ID] = activeCatalogMatch(row, nil)
	}
	for _, sort := range []string{ListSortName, ListSortNavigator, ListSortAttention} {
		b.Run(sort, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				for i := range rows {
					if sessionCatalogPosition(&rows[i], sort).ID != rows[i].ID {
						b.Fatal("unexpected sort key")
					}
				}
			}
		})
	}
	b.Run("LiveSignals", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			working, needsYou := signalSessionCatalogMatches(rows, active)
			if working != 0 || needsYou != 0 {
				b.Fatalf("working=%d needsYou=%d", working, needsYou)
			}
		}
	})
}

// Prompt delivery repeats these session reads for each agent event.
func BenchmarkRuntimePromptEventReads(b *testing.B) {
	caps := benchmarkSessionCapabilities()
	commands := make([]store.SessionAdvertisedCommand, 96)
	for i := range commands {
		commands[i] = store.SessionAdvertisedCommand{
			Name: fmt.Sprintf("command-%02d", i), Description: "Run one project command",
			Input: &store.SessionAdvertisedCommandInput{Hint: "arguments"},
		}
	}
	tools := make([]string, 64)
	for i := range tools {
		tools[i] = fmt.Sprintf("compozy__tool_%02d", i)
	}
	target := &Session{
		ID:                 "session-prompt-reads",
		AgentName:          "coder",
		Provider:           "codex",
		State:              StateActive,
		ACPSessionID:       "acp-prompt-reads",
		AdvertisedCommands: commands,
		Lineage:            runtimeBenchToolLineage(b, tools),
		ACPCaps:            caps,
		process:            NewAgentProcess(AgentProcessOptions{Caps: caps}),
	}
	manager := &Manager{}
	b.Run("Info", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if len(target.Info().AdvertisedCommands) != len(commands) {
				b.Fatal("snapshot lost commands")
			}
		}
	})
	b.Run("HookContext", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if hookSessionContext(target).SessionID != target.ID {
				b.Fatal("hook context lost the session")
			}
		}
	})
	b.Run("PromptRuntime", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			event := promptRuntimeFallbackForEvent(target, acp.AgentEvent{Type: acp.EventTypeAgentMessage})
			if event.PromptRuntimeSnapshot().Provider != target.Provider {
				b.Fatal("event lost its runtime")
			}
		}
	})
	b.Run("StopCheck", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if manager.discardStoppedPromptEvent(b.Context(), target, "turn", acp.EventTypeAgentMessage) {
				b.Fatal("active session discarded an event")
			}
		}
	})
}

// Each publish replaces one entry in a full replay window.
func BenchmarkRuntimeCatalogPublish(b *testing.B) {
	stream := newSessionCatalogBroadcaster()
	event := CatalogEvent{Name: CatalogEventNameChanged, Kind: CatalogEventUpserted,
		SessionID: "row", WorkspaceID: "ws", ProfileID: store.DefaultProfileID}
	for range sessionCatalogReplayLimit {
		stream.publish(event)
	}
	b.ReportAllocs()
	for b.Loop() {
		stream.publish(event)
	}
}

// Compare an open session with its next read after the client consumes the ledger.
func BenchmarkRuntimeWarmContext(b *testing.B) {
	history := newContextHistory()
	if _, err := history.extend(runtimeContextRows(b)); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		result, err := history.extend(nil)
		if err != nil || len(result.Usage) != 398 || len(result.Compactions) != 1 ||
			result.Compactions[0].ContextAfter == nil || result.Compactions[0].ContextAfter.Used != 102 ||
			result.ClearedBy == nil || result.ClearedBy.Sequence != 102 {
			b.Fatalf("warm context = %+v, error = %v", result, err)
		}
	}
}

func runtimeContextRows(b *testing.B) []store.SessionEvent {
	b.Helper()
	const total = 400
	rows := make([]store.SessionEvent, 0, total)
	for index := range total {
		var event acp.AgentEvent
		switch index {
		case 100:
			event = acp.AgentEvent{
				Type: events.SessionCompactionFired, Raw: []byte(`{"compaction_id":"c1","trigger":"agent"}`),
			}
		case 101:
			event = acp.AgentEvent{Type: acp.EventTypeCompaction, Compaction: &acp.CompactionObservation{
				CompactionID: "c1", Status: "completed", Terminal: true,
			}}
		default:
			event = acp.AgentEvent{Type: acp.EventTypeUsage, Usage: &acp.TokenUsage{
				ContextUsed: new(int64(index)), ContextSize: new(int64(200000)), TotalTokens: new(int64(100)),
			}}
		}
		event.TurnID, event.Timestamp = fmt.Sprintf("turn-%d", index/10), benchmarkSessionTime
		content, err := transcript.MarshalAgentEvent(event)
		if err != nil {
			b.Fatal(err)
		}
		rows = append(rows, store.SessionEvent{
			Sequence: int64(index + 1), TurnID: event.TurnID, Type: event.Type,
			Content: content, Timestamp: event.Timestamp,
		})
	}
	return rows
}

// A compaction makes the context read use each usage row for the usage list and for the marker.
func BenchmarkRuntimeCompactedContextRows(b *testing.B) {
	const total = 400
	rows := runtimeContextRows(b)
	b.ReportAllocs()
	for b.Loop() {
		result, err := newContextHistory().extend(rows)
		if err != nil || len(result.Usage) != total-2 || len(result.Compactions) != 1 {
			b.Fatalf("context = %d usage events, %d compactions, %v", len(result.Usage), len(result.Compactions), err)
		}
	}
}

// Each prompt event batch replaces the metadata file of its session.
func BenchmarkRuntimeSessionMetaWrite(b *testing.B) {
	meta := store.SessionMeta{
		ID: "sess-bench", AgentName: "coder", WorkspaceID: "ws-bench", SessionType: "user", State: "active",
		RuntimeStatus: store.SessionRuntimeReady, CreatedAt: benchmarkSessionTime, UpdatedAt: benchmarkSessionTime,
	}
	commands := make([]store.SessionAdvertisedCommand, 256)
	for i := range commands {
		commands[i] = store.SessionAdvertisedCommand{
			Name: fmt.Sprintf("command-%03d", i), Description: strings.Repeat("Describe the command. ", 6),
		}
	}
	meta.SetAdvertisedCommands(commands)
	path := filepath.Join(b.TempDir(), store.SessionMetaName)
	b.ReportAllocs()
	for b.Loop() {
		if err := store.WriteSessionMeta(path, &meta); err != nil {
			b.Fatal(err)
		}
	}
}

// Decode the permission fixture before the benchmark starts. The stored
// shape is common to the two revisions that run this file.
func runtimeBenchToolLineage(b *testing.B, tools []string) *store.SessionLineage {
	b.Helper()
	raw, err := store.EncodeSessionPermissionPolicy(store.SessionPermissionPolicy{Tools: tools})
	if err != nil {
		b.Fatal(err)
	}
	value, err := store.DecodeCatalogSessionLineage("", "", store.SessionLineage{}, raw)
	if err != nil {
		b.Fatal(err)
	}
	return value
}
