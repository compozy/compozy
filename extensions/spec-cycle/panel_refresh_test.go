package speccycle

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

type refreshHost struct {
	badges []int
	reads  []string
	events map[string][]contracts.SessionEvent
}

func (h *refreshHost) Request(_ context.Context, method sdk.HostAPIMethod, params, result any) error {
	switch method {
	case sdk.HostAPIMethod(contracts.HostAPIMethodPanelsBadge):
		h.badges = append(h.badges, params.(contracts.PanelsBadgeParams).Count)
	case sdk.HostAPIMethodSessionsStatus:
		h.reads = append(h.reads, params.(contracts.SessionTargetParams).SessionID)
	case sdk.HostAPIMethodSessionsUsage:
	case sdk.HostAPIMethodSessionsEvents:
		query := params.(contracts.SessionEventsParams)
		events := h.events[query.SessionID]
		start := slices.IndexFunc(events, func(event contracts.SessionEvent) bool {
			return event.Sequence > query.Offset
		})
		if start >= 0 {
			*result.(*[]contracts.SessionEvent) = slices.Clone(events[start:min(len(events), start+query.Limit)])
		}
	default:
		return fmt.Errorf("unexpected Host API call %q", method)
	}
	return nil
}

func TestSpecCyclePanelRefresh(t *testing.T) {
	t.Parallel()
	t.Run("Should route a child notification solely to its bound run and read that child", func(t *testing.T) {
		t.Parallel()
		p := &provider{dataRoot: t.TempDir(), profile: "default", runs: make(map[runKey]*panelRun)}
		root := t.TempDir()
		a := refreshFixtureRun(t, p, root, "sess-one")
		b := refreshFixtureRun(t, p, root, "sess-two")
		child := a.binding
		child.Session = "sess-part"
		if err := p.saveAttachment(child); err != nil {
			t.Fatal(err)
		}

		host := &refreshHost{}
		p.sessionChanged(t.Context(), host, &sdk.SessionChangedNotification{
			WorkspaceID: child.Workspace, SessionID: child.Session,
			Annotation: contracts.SessionAnnotationPayload{Namespace: Name, Kind: builderRole},
		})
		if len(a.wake) != 1 || len(b.wake) != 0 || !a.dirty[child.Session] || len(b.dirty) != 0 {
			t.Fatalf("run A dirtied %v, run B dirtied %v", a.dirty, b.dirty)
		}
		cache := &snapshotCache{binding: a.binding, facts: a.watched, dirty: p.takeDirtySessions(a)}
		observed := p.readSnapshot(t.Context(), host, a.binding, cache)
		if !slices.Equal(host.reads, []string{child.Session}) || !observed.Sessions[child.Session].Available {
			t.Fatalf("status reads = %v, sessions = %v", host.reads, observed.Sessions)
		}

		child.SpecDir = b.binding.SpecDir
		if err := p.saveAttachment(child); err != nil {
			t.Fatal(err)
		}
		observed = p.readSnapshot(t.Context(), host, a.binding, cache)
		if _, exists := observed.Sessions[child.Session]; exists {
			t.Fatal("the old run still contains the reattached child")
		}
	})

	t.Run("Should publish and clear checkpoint badges without a view", func(t *testing.T) {
		t.Parallel()
		p := &provider{dataRoot: t.TempDir(), profile: "default"}
		binding := attachment{Session: "sess-one", Workspace: "ws", Root: t.TempDir()}
		binding.SpecDir = binding.Root
		if err := p.saveAttachment(binding); err != nil {
			t.Fatal(err)
		}
		host := &refreshHost{}
		change := sdk.SessionChangedNotification{
			WorkspaceID: binding.Workspace, SessionID: binding.Session,
			Annotation: contracts.SessionAnnotationPayload{Namespace: Name, Kind: conductorRole},
		}
		for _, lines := range []string{
			"- Plan: proposed",
			"- Plan: accepted",
			"- S2 | sess-part | blocked Choose an export format",
			"- S2 | sess-part | running",
		} {
			writeCheckpoint(t, binding.SpecDir, "- Owner: sess-one\n"+lines)
			p.sessionChanged(t.Context(), host, &change)
		}
		if !slices.Equal(host.badges, []int{1, 0, 1, 0}) || len(host.reads) != 0 {
			t.Fatalf("badges = %v, session reads = %v", host.badges, host.reads)
		}
	})

	t.Run("Should use the last observed forge state for a closed view", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		p := &provider{dataRoot: t.TempDir(), profile: "default"}
		binding := attachment{Session: "sess-one", Workspace: "ws", Root: root, SpecDir: root}
		if err := p.saveAttachment(binding); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "_slices.md"), []byte(twoPartPlan), 0o600); err != nil {
			t.Fatal(err)
		}
		writeCheckpoint(t, root, "- Owner: sess-one\n- PR: 418\n- Delivery: ready | head sha\n"+
			"- S1 | sess-one | integrated a\n- S2 | sess-two | integrated sha")
		key := forgeKey{root, 418}
		p.forge.entries = map[forgeKey]forgeEntry{
			key: {pr: forgePR{State: forgeOpen, HeadRefOid: "sha"}, until: time.Time{}},
		}
		host := &refreshHost{}
		p.refreshBadge(t.Context(), host, runKey{binding.Workspace, binding.Session})
		p.forge.entries[key] = forgeEntry{pr: forgePR{State: "MERGED", HeadRefOid: "sha"}}
		p.refreshBadge(t.Context(), host, runKey{binding.Workspace, binding.Session})
		if !slices.Equal(host.badges, []int{1, 0}) {
			t.Fatalf("closed-view badges = %v", host.badges)
		}
	})
}

func refreshFixtureRun(t *testing.T, p *provider, root, conductor string) *panelRun {
	t.Helper()
	dir := filepath.Join(root, conductor)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_slices.md"), []byte(twoPartPlan), 0o600); err != nil {
		t.Fatal(err)
	}
	writeCheckpoint(t, dir, "- Owner: "+conductor+"\n- S2 | sess-part | running")
	workspace := "ws"
	key := runKey{workspace, conductor}
	run := &panelRun{
		key: key, wake: make(chan struct{}, 1), dirty: make(map[string]bool),
		binding: attachment{Session: conductor, Workspace: workspace, Root: root, SpecDir: dir},
		watched: map[string]sessionFacts{
			conductor:   {ID: conductor, Label: conductorLabel, Role: conductorRole, Available: true},
			"sess-part": {ID: "sess-part", Label: "Show exports", Role: builderRole, Available: true},
		},
	}
	p.runs[key] = run
	return run
}

func writeCheckpoint(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "_run.md"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
