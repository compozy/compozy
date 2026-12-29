//go:build integration

package session

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/transcript/historycache"
)

func TestManagerTranscriptHistoryReplacement(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name    string
		details transcript.DetailMode
	}{
		{"inline", transcript.DetailInline},
		{"reference", transcript.DetailReference},
	} {
		for _, source := range []string{"live", "pooled"} {
			for _, operation := range []string{"rewind", "clear", "delete"} {
				t.Run("Should discard the "+source+" "+mode.name+" read after "+operation, func(t *testing.T) {
					t.Parallel()
					ctx := t.Context()
					h := newHarness(t, WithTranscriptEpochStore(newFakeTranscriptEpochStore()), WithQueryStore(nil))
					m := h.manager
					cleanupTestManager(t, m)
					s := createSession(t, h)
					for _, prompt := range []string{"keep history", "discard history"} {
						events, err := m.Prompt(ctx, s.ID, prompt)
						if err != nil {
							t.Fatal(err)
						}
						collectEvents(t, events)
					}
					if source == "pooled" {
						if err := m.Stop(ctx, s.ID); err != nil {
							t.Fatal(err)
						}
					}
					old, err := m.TranscriptPage(ctx, s.ID, transcript.PageQuery{Details: mode.details})
					if err != nil || m.HistoryCacheBytes() == 0 {
						t.Fatalf("warm page = %+v, %v", old, err)
					}
					var target string
					for _, entry := range old.Entries {
						if transcript.UIMessageText(entry.Message) == "discard history" {
							target = entry.Message.ID
						}
					}
					if target == "" {
						t.Fatal("missing rewind target")
					}
					resume := make(chan struct{})
					paused := make(chan struct{})
					done := make(chan error, 1)
					var page transcript.Page
					var changes transcript.ChangePage
					go func() {
						first := true
						done <- m.withTranscriptHistory(ctx, s.ID, func(reader transcript.Reader, scope historycache.Read) error {
							var readErr error
							if source == "pooled" {
								page, readErr = reader.TranscriptPage(ctx, transcript.PageQuery{History: scope, Details: mode.details})
								page.Epoch = scope.Epoch
							} else {
								changes, readErr = reader.TranscriptChanges(ctx, transcript.ChangeQuery{History: scope, Details: mode.details})
								changes.Epoch = scope.Epoch
							}
							if readErr != nil || !first {
								return readErr
							}
							first = false
							// A completed query can release its lease before the manager checks the revision.
							if source == "pooled" {
								closer, ok := reader.(store.EventCloser)
								if !ok {
									return errors.New("pooled reader has no lease")
								}
								if err := closer.Close(ctx); err != nil {
									return err
								}
							}
							close(paused)
							select {
							case <-resume:
								return nil
							case <-ctx.Done():
								return ctx.Err()
							}
						})
					}()
					select {
					case <-paused:
					case err := <-done:
						t.Fatalf("read ended before replacement: %v", err)
					}
					released := false
					defer func() {
						if !released {
							close(resume)
							<-done
						}
					}()
					revision := m.historyRevision()
					switch operation {
					case "delete":
						err = m.Delete(ctx, s.ID)
					case "clear":
						_, err = m.ClearConversation(ctx, s.ID)
					case "rewind":
						_, err = m.RewindConversation(ctx, s.ID, ConversationRewindOptions{
							MessageID:           target,
							IdempotencyKey:      "history-cut",
							ExpectedEpoch:       old.Epoch,
							ExpectedGeneration:  old.Generation,
							ExpectedMaxSequence: old.MaxSequence,
						})
					}
					if err != nil {
						t.Fatal(err)
					}
					if m.historyRevision() == revision {
						t.Fatal("history revision did not advance")
					}
					if operation != "delete" {
						if err := waitForSessionStartRun(ctx, m.sessionStartRun(s.ID)); err != nil {
							t.Fatal(err)
						}
						active, ok := m.Get(s.ID)
						if !ok {
							t.Fatal("missing replacement session")
						}
						recordHistoryCard(t, active)
					}
					close(resume)
					released = true
					err = <-done
					if operation == "delete" {
						if !errors.Is(err, ErrSessionNotFound) || m.HistoryCacheBytes() != 0 {
							t.Fatalf("deleted read = %v, cache = %d", err, m.HistoryCacheBytes())
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					active, ok := m.Get(s.ID)
					if !ok {
						t.Fatal("missing current session")
					}
					direct, ok := active.recorderHandle().(transcript.Reader)
					if !ok {
						t.Fatal("current recorder has no transcript reader")
					}
					current, err := direct.TranscriptPage(ctx, transcript.PageQuery{Details: mode.details})
					if err != nil {
						t.Fatal(err)
					}
					current.Epoch = active.Info().TranscriptEpoch
					if current.Epoch <= old.Epoch {
						t.Fatalf("epoch = %d", current.Epoch)
					}
					if source == "live" {
						fresh, err := direct.TranscriptChanges(
							ctx,
							transcript.ChangeQuery{Details: mode.details},
						)
						fresh.Epoch = current.Epoch
						if err != nil || !reflect.DeepEqual(changes, fresh) {
							t.Fatalf("changes = %+v, want %+v, %v", changes, fresh, err)
						}
						page, err = m.TranscriptPage(ctx, s.ID, transcript.PageQuery{Details: mode.details})
						if err != nil {
							t.Fatal(err)
						}
					}
					if !reflect.DeepEqual(page, current) {
						t.Fatalf("page = %+v, want %+v", page, current)
					}
					inline, err := direct.TranscriptPage(ctx, transcript.PageQuery{Details: transcript.DetailInline})
					if err != nil || len(inline.Entries) != len(page.Entries) {
						t.Fatalf("direct inline entries = %d, %v", len(inline.Entries), err)
					}
					for i := range page.Entries {
						entry := &page.Entries[i]
						index := transcript.ToolPartIndex(entry.Message.Parts, "new-call")
						if index < 0 {
							continue
						}
						detail, found, err := m.TranscriptToolDetail(ctx, s.ID, entry.Message.ID, "new-call")
						if err != nil || !found ||
							(entry.Message.Parts[index].Details != nil) != (mode.details == transcript.DetailReference) ||
							!reflect.DeepEqual(detail.Part, inline.Entries[i].Message.Parts[index]) ||
							detail.Epoch != page.Epoch ||
							detail.Generation != page.Generation ||
							detail.UpdatedSequence != entry.Sequence ||
							len(detail.Part.Output) < 4096 {
							t.Fatalf("card = %+v, found = %t, %v", detail, found, err)
						}
						return
					}
					t.Fatal("missing replacement card")
				})
			}
		}

	}

	t.Run("Should recover a committed clear before the first pooled read after restart", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		epochs := newFakeTranscriptEpochStore()
		h := newHarness(t, WithTranscriptEpochStore(epochs))
		active := createSession(t, h)
		recordHistoryCard(t, active)
		if _, err := h.manager.TranscriptPage(
			ctx,
			active.ID,
			transcript.PageQuery{},
		); err != nil ||
			h.manager.HistoryCacheBytes() == 0 {
			t.Fatalf("warm history: %v", err)
		}
		if err := h.manager.Stop(ctx, active.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		owner := testSessionDBOwner(active.ID, active.WorkspaceID)
		path := active.DBPath()
		manifest := backupOwnedSessionDBForTest(t, owner, path)
		db, err := sessiondb.OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if err := commitSessionDBClear(path, manifest.Generation, 7); err != nil {
			t.Fatal(err)
		}
		restarted := newManagerWithHarness(t, h, WithTranscriptEpochStore(epochs), WithQueryStore(nil))
		cleanupTestManager(t, restarted)
		page, err := restarted.TranscriptPage(ctx, active.ID, transcript.PageQuery{})
		if err != nil || page.Epoch != 7 || len(page.Entries) != 0 || restarted.HistoryCacheBytes() != 0 ||
			restarted.historyRevision() == 0 {
			t.Fatalf("recovered page = %+v, %v", page, err)
		}
	})
}

func recordHistoryCard(t *testing.T, s *Session) {
	t.Helper()
	for _, event := range []acp.AgentEvent{
		{Type: acp.EventTypeToolCall, ToolCallID: "new-call", Title: "Bash", Raw: json.RawMessage(`{"rawInput":{"command":"echo test"}}`)},
		{Type: acp.EventTypeToolResult, ToolCallID: "new-call", Raw: json.RawMessage(`{"status":"completed","rawOutput":{"stdout":"` + strings.Repeat("output ", 1200) + `"}}`)},
		{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn},
	} {
		event.SessionID, event.TurnID = s.ID, "turn-current"
		payload, err := transcript.MarshalAgentEvent(event)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.recorderHandle().
			Record(t.Context(), store.SessionEvent{Type: event.Type, TurnID: event.TurnID, AgentName: "coder", Content: payload}); err != nil {
			t.Fatal(err)
		}
	}
}
