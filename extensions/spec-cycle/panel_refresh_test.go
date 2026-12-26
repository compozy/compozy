package speccycle

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

type refreshHost struct {
	badges       []int
	reads        []string
	events       map[string][]contracts.SessionEvent
	tokens       map[string]int64
	afterUsage   func(string)
	badgeUpdates chan int
	publishBadge func(context.Context) error
}

func (h *refreshHost) Request(ctx context.Context, method sdk.HostAPIMethod, params, result any) error {
	switch method {
	case sdk.HostAPIMethod(contracts.HostAPIMethodPanelsBadge):
		if h.publishBadge != nil {
			return h.publishBadge(ctx)
		}
		count := params.(contracts.PanelsBadgeParams).Count
		h.badges = append(h.badges, count)
		if h.badgeUpdates != nil {
			h.badgeUpdates <- count
		}
	case sdk.HostAPIMethodSessionsStatus:
		h.reads = append(h.reads, params.(contracts.SessionTargetParams).SessionID)
		result.(*contracts.SessionStatus).State = "active"
	case sdk.HostAPIMethodSessionsUsage:
		id := params.(contracts.SessionTargetParams).SessionID
		if tokens, ok := h.tokens[id]; ok {
			result.(*contracts.SessionUsage).TotalTokens = new(tokens)
		}
		if h.afterUsage != nil {
			h.afterUsage(id)
		}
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
	t.Run("Should cancel active badge timers and join their callbacks before shutdown returns", func(t *testing.T) {
		p := &provider{dataRoot: t.TempDir(), profile: "default"}
		synctest.Test(t, func(t *testing.T) {
			p.startBadgeRefreshes(t.Context())
			started, release := make(chan struct{}), make(chan struct{})
			canceled := make(chan error, 1)
			blocked := &refreshHost{publishBadge: func(ctx context.Context) error {
				close(started)
				<-ctx.Done()
				canceled <- ctx.Err()
				<-release
				return ctx.Err()
			}}
			other := &refreshHost{}
			p.badgeMu.Lock()
			p.scheduleBadgeRefresh(blocked, runKey{"ws", "active"}, time.Now())
			p.scheduleBadgeRefresh(other, runKey{"ws", "pending"}, time.Now().Add(time.Minute))
			p.badgeMu.Unlock()
			<-started

			p.refreshBadge(t.Context(), other, runKey{"ws", "independent"})
			if !slices.Equal(other.badges, []int{0}) {
				t.Errorf("unrelated badge updates = %v", other.badges)
			}
			stopped := make(chan struct{})
			go func() {
				p.stopBadgeRefreshes()
				close(stopped)
			}()
			synctest.Wait()
			select {
			case err := <-canceled:
				if !errors.Is(err, context.Canceled) || t.Context().Err() != nil {
					t.Errorf("badge context = %v, provider context = %v", err, t.Context().Err())
				}
			default:
				t.Error("shutdown did not cancel the active badge request")
			}
			select {
			case <-stopped:
				t.Error("shutdown returned while the badge callback still held the request")
			default:
			}
			close(release)
			<-stopped
			if len(p.badgeFlights) != 0 || p.badgeTimers != nil {
				t.Fatal("badge work survived shutdown")
			}
		})
	})

	t.Run("Should give one live waiter the next lookup after a canceled owner", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			source := samplePanelSnapshot()
			setReadyDelivery(&source)
			key := forgeKey{"project", 418}
			var expired forgeEntry
			expired.update(source.PR, time.Now().Add(-2*time.Minute), forgeRefreshOptions{})
			cache := forgeCache{entries: map[forgeKey]forgeEntry{key: expired}}
			ctx, cancel := context.WithCancel(t.Context())
			_, owner := cache.begin(ctx, key)
			selected := make(chan chan struct{}, 2)
			for range 2 {
				go func() {
					_, flight := cache.begin(t.Context(), key)
					selected <- flight
				}()
			}
			waiter := make(chan forgeEntry, 1)
			go func() { waiter <- cache.read(ctx, key, "project") }()
			synctest.Wait()
			cancel()
			if waiting := <-waiter; waiting.failures == 0 || waiting.pr.HeadRefOid != "head" {
				t.Fatalf("canceled waiter received the wrong freshness or checks: %+v", waiting)
			}
			if late := cache.read(ctx, key, "project"); late.failures == 0 || late.pr.HeadRefOid != "head" {
				t.Fatalf("expired facts looked current after cancellation: %+v", late)
			}
			source.setForge(cache.finish(ctx, key, owner, forgePR{}))
			delivery := derivePanel(&source).delivery
			if delivery.ready || delivery.state != deliveryNoForge || !source.ForgeStaleSince.Equal(expired.readAt) ||
				len(delivery.checks) != 1 || delivery.checks[0].Label != "Verify" {
				t.Fatalf("canceled owner lost cached checks or allowed a merge: %+v", delivery)
			}
			if cached := cache.last(key); cached.failures != 0 || cached.pr.State != forgeOpen ||
				!cached.until.Equal(expired.until) || !cached.readAt.Equal(expired.readAt) {
				t.Fatalf("canceled owner changed the shared cache: %+v", cached)
			}
			synctest.Wait()
			if len(selected) != 1 {
				t.Fatalf("lookup owners after cancellation = %d, want 1", len(selected))
			}
			replacement := <-selected
			if replacement == nil || replacement == owner {
				t.Fatal("waiting caller did not acquire a new lookup")
			}
			source.setForge(cache.finish(t.Context(), key, replacement, source.PR))
			if !derivePanel(&source).delivery.ready {
				t.Fatal("the live owner's successful refresh did not restore merge instructions")
			}
			if next := <-selected; next != nil {
				t.Fatal("a second caller repeated the successful lookup")
			}
		})
	})

	t.Run("Should retain last successful facts and increase delays only after failed reads", func(t *testing.T) {
		t.Parallel()
		var entry forgeEntry
		var defaults forgeRefreshOptions
		now := time.Now()
		entry.update(forgePR{State: forgeOpen, HeadRefOid: "head"}, now, defaults)
		if entry.until.Sub(now) != time.Minute {
			t.Fatalf("open refresh = %+v", entry)
		}
		start := now
		for _, minutes := range []int{1, 2, 5, 15, 15} {
			now = entry.until
			entry.update(forgePR{}, now, defaults)
			if entry.pr.HeadRefOid != "head" || !entry.readAt.Equal(start) ||
				entry.until.Sub(now) != time.Duration(minutes)*time.Minute {
				t.Fatalf("failed refresh = %+v, delay %d minutes", entry, minutes)
			}
		}
		for _, state := range []string{"MERGED", "CLOSED"} {
			entry.update(forgePR{State: state}, now, defaults)
			if entry.failures != 0 || entry.until.Sub(now) != time.Hour {
				t.Fatalf("terminal refresh = %+v", entry)
			}
			entry.update(forgePR{}, now, defaults)
			if entry.until.Sub(now) != time.Minute {
				t.Fatalf("fresh backoff = %+v", entry)
			}
		}
	})
	t.Run("Should reuse each forge result until its configured refresh deadline", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			cache := forgeCache{refresh: forgeRefreshOptions{
				openTTL: 30 * time.Second, terminalTTL: 3 * time.Hour,
				retryDelays: [4]time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second},
			}}
			key := forgeKey{"project", 418}
			refresh := func(state string, delay time.Duration) {
				t.Helper()
				_, owner := cache.begin(t.Context(), key)
				if owner == nil {
					t.Fatalf("cache did not expire at %v", time.Now())
				}
				entry := cache.finish(t.Context(), key, owner, forgePR{State: state})
				if got := time.Until(entry.until); got != delay {
					t.Fatalf("refresh after %q = %v, want %v", state, got, delay)
				}
				time.Sleep(delay - time.Nanosecond)
				if cached, next := cache.begin(t.Context(), key); next != nil || !cached.until.Equal(entry.until) {
					t.Fatalf("cache expired before the deadline for %q", state)
				}
				time.Sleep(time.Nanosecond)
			}
			refresh(forgeOpen, 30*time.Second)
			refresh("", 5*time.Second)
			refresh("", 10*time.Second)
			refresh("", 20*time.Second)
			refresh("", 40*time.Second)
			refresh("", 40*time.Second)
			refresh("MERGED", 3*time.Hour)
			refresh("", 5*time.Second)
			refresh("CLOSED", 3*time.Hour)
		})
	})
	t.Run("Should route a child notification solely to its bound run and read that child", func(t *testing.T) {
		t.Parallel()
		p := &provider{dataRoot: t.TempDir(), profile: "default", runs: make(map[runKey]*panelRun)}
		root := t.TempDir()
		a := refreshFixtureRun(t, p, root, "sess-one")
		b := refreshFixtureRun(t, p, root, "sess-two")
		child := a.binding
		child.Session = "sess-part"
		if err := p.saveAttachment(t.Context(), child); err != nil {
			t.Fatal(err)
		}

		host := &refreshHost{}
		cache := &snapshotCache{binding: a.binding, facts: a.watched}
		p.readSnapshot(t.Context(), host, a.binding, cache)
		if len(host.reads) != 0 {
			t.Fatalf("attached sessions were re-read without a notice: %v", host.reads)
		}
		p.sessionChanged(t.Context(), host, &sdk.SessionChangedNotification{
			WorkspaceID: child.Workspace, SessionID: child.Session,
			Annotation: contracts.SessionAnnotationPayload{Namespace: Name, Kind: builderRole},
		})
		if len(a.wake) != 1 || len(b.wake) != 0 || !a.dirty[child.Session] || len(b.dirty) != 0 {
			t.Fatalf("run A dirtied %v, run B dirtied %v", a.dirty, b.dirty)
		}
		cache.dirty = p.takeDirtySessions(a)
		observed := p.readSnapshot(t.Context(), host, a.binding, cache)
		if !slices.Equal(host.reads, []string{child.Session}) || !observed.Sessions[child.Session].Available {
			t.Fatalf("status reads = %v, sessions = %v", host.reads, observed.Sessions)
		}

		child.SpecDir = b.binding.SpecDir
		if err := p.saveAttachment(t.Context(), child); err != nil {
			t.Fatal(err)
		}
		observed = p.readSnapshot(t.Context(), host, a.binding, cache)
		if _, exists := observed.Sessions[child.Session]; exists {
			t.Fatal("the old run still contains the reattached child")
		}
	})

	t.Run("Should retain a child invalidation received during initial discovery", func(t *testing.T) {
		t.Parallel()
		p := &provider{dataRoot: t.TempDir(), profile: "default", runs: make(map[runKey]*panelRun)}
		root := t.TempDir()
		a := refreshFixtureRun(t, p, root, "sess-one")
		b := refreshFixtureRun(t, p, root, "sess-two")
		delete(a.watched, "sess-part")
		child := a.binding
		child.Session = "sess-part"
		if err := p.saveAttachment(t.Context(), child); err != nil {
			t.Fatal(err)
		}
		host := &refreshHost{tokens: map[string]int64{child.Session: 10}}
		host.afterUsage = func(id string) {
			if id != child.Session {
				return
			}
			host.afterUsage = nil
			host.tokens[id] = 30
			p.sessionChanged(t.Context(), host, &sdk.SessionChangedNotification{
				WorkspaceID: child.Workspace, SessionID: child.Session,
				Annotation: contracts.SessionAnnotationPayload{Namespace: Name, Kind: builderRole},
			})
		}
		cache := &snapshotCache{binding: a.binding, run: a}
		initial := p.readSnapshot(t.Context(), host, a.binding, cache)
		p.snapshotViews(a, &initial)
		cache.facts = initial.Sessions
		cache.dirty = p.takeDirtySessions(a)
		if !cache.dirty[child.Session] || len(a.wake) != 1 || len(b.wake) != 0 {
			t.Fatalf("initial discovery invalidations = %v, other run woke: %t", cache.dirty, len(b.wake) != 0)
		}
		observed := p.readSnapshot(t.Context(), host, a.binding, cache)
		if got := observed.Sessions[child.Session].Tokens; got == nil || *got != 30 {
			t.Fatalf("child facts = %+v, want refreshed usage", observed.Sessions[child.Session])
		}
	})

	t.Run("Should publish and clear checkpoint badges without a view", func(t *testing.T) {
		t.Parallel()
		p := &provider{dataRoot: t.TempDir(), profile: "default"}
		binding := attachment{Session: "sess-one", Workspace: "ws", Root: t.TempDir()}
		binding.SpecDir = binding.Root
		if err := p.saveAttachment(t.Context(), binding); err != nil {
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

	t.Run("Should read current Git facts for the badge when a hidden view retained none", func(t *testing.T) {
		t.Parallel()
		if _, err := exec.LookPath("git"); err != nil {
			t.Skip("git is unavailable")
		}
		root := t.TempDir()
		git := func(args ...string) string {
			t.Helper()
			args = append([]string{"-c", "user.name=Test Builder", "-c", "user.email=git-test@example.com",
				"-c", "commit.gpgsign=false", "-c", "core.hooksPath=" + t.TempDir()}, args...)
			cmd := exec.CommandContext(t.Context(), "git", args...)
			cmd.Dir = root
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %v (%s)", args, err, output)
			}
			return strings.TrimSpace(string(output))
		}
		git("init", "-b", "feat/export")
		git("commit", "--allow-empty", "-m", "Base")
		git("branch", "main")
		git("config", "branch.feat/export.gh-merge-base", "main")
		git("commit", "--allow-empty", "-m", "Save exports", "-m", "Spec-Slice: export/S1")
		git("commit", "--allow-empty", "-m", "Show exports", "-m", "Spec-Slice: export/S2")
		head := git("rev-parse", "HEAD")
		data := samplePanelSnapshot()
		data.Attachment = attachment{
			Session: "sess-owner", Workspace: "ws", Root: root, SpecDir: filepath.Join(root, "export"),
		}
		data.Run.Delivery, data.Run.DeliveryHead = localDeliveryReady, head
		key := runKey{data.Attachment.Workspace, data.Attachment.Session}
		p := &provider{runs: map[runKey]*panelRun{key: {key: key, binding: data.Attachment}}}
		if got := p.badgeCount(t.Context(), &data); got != 1 {
			t.Fatalf("badge with empty retained Git facts = %d, want 1", got)
		}
	})

	t.Run("Should refresh the merge badge from a ready checkpoint without a view", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("forge command fixture uses /bin/sh")
		}
		bin := t.TempDir()
		t.Setenv("PATH", bin)
		writeForgeReply(t, bin, forgeOpen)
		root := t.TempDir()
		p := &provider{dataRoot: t.TempDir(), profile: "default"}
		p.startBadgeRefreshes(t.Context())
		t.Cleanup(p.stopBadgeRefreshes)
		binding := attachment{Session: "sess-one", Workspace: "ws", Root: root, SpecDir: root}
		if err := p.saveAttachment(t.Context(), binding); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "_slices.md"), []byte(twoPartPlan), 0o600); err != nil {
			t.Fatal(err)
		}
		const run = "- Owner: sess-one\n- PR: 418\n- S1 | sess-one | integrated a\n- S2 | sess-two | integrated sha\n"
		key := forgeKey{root, 418}
		host := &refreshHost{}
		change := sdk.SessionChangedNotification{
			WorkspaceID: binding.Workspace, SessionID: binding.Session,
			Annotation: contracts.SessionAnnotationPayload{Namespace: Name, Kind: conductorRole},
		}

		writeCheckpoint(t, root, run)
		p.sessionChanged(t.Context(), host, &change)
		if !p.forge.last(key).until.IsZero() || !slices.Equal(host.badges, []int{0}) {
			t.Fatalf("checkpoint before readiness fetched forge facts or raised a badge: %v", host.badges)
		}

		writeCheckpoint(t, root, run+"- Delivery: "+forgeDeliveryReady+" | head sha")
		p.sessionChanged(t.Context(), host, &change)
		if !slices.Equal(host.badges, []int{0, 1}) || len(host.reads) != 0 {
			t.Fatalf("ready checkpoint badges = %v, session reads = %v", host.badges, host.reads)
		}
		entry := p.forge.last(key)
		writeForgeReply(t, bin, "MERGED")
		p.sessionChanged(t.Context(), host, &change)
		if !slices.Equal(host.badges, []int{0, 1}) || !p.forge.last(key).until.Equal(entry.until) {
			t.Fatalf("forge changed before cache expiry, badges = %v", host.badges)
		}

		refreshKey := runKey{binding.Workspace, binding.Session}
		updates := make(chan int, 2)
		p.badgeMu.Lock()
		pending := p.badgeTimers[refreshKey]
		if pending == nil {
			p.badgeMu.Unlock()
			t.Fatal("a ready checkpoint with no view did not arm a badge refresh")
		}
		host.badgeUpdates = updates
		entry.until = time.Time{}
		p.forge.entries[key] = entry
		pending.timer.Reset(0)
		p.badgeMu.Unlock()
		select {
		case got := <-updates:
			if got != 0 {
				t.Fatalf("badge after merge = %d, want zero", got)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("merge did not clear the badge without another conductor event")
		}

		writeForgeReply(t, bin, forgeOpen)
		p.badgeMu.Lock()
		p.forge.entries[key] = forgeEntry{}
		p.badgeMu.Unlock()
		p.sessionChanged(t.Context(), host, &change)
		if got := <-updates; got != 1 {
			t.Fatalf("badge after reopening = %d, want one", got)
		}
		if err := os.Remove(filepath.Join(bin, "gh")); err != nil {
			t.Fatal(err)
		}
		p.badgeMu.Lock()
		entry = p.forge.last(key)
		entry.until = time.Time{}
		p.forge.entries[key] = entry
		p.badgeMu.Unlock()
		p.sessionChanged(t.Context(), host, &change)
		if stale := p.forge.last(key); stale.pr.State != forgeOpen || stale.readAt.IsZero() || stale.failures != 1 {
			t.Fatalf("lost stale pull request: %+v", stale)
		}
		if !slices.Equal(host.badges, []int{0, 1, 0, 1, 0}) {
			t.Fatalf("badge after forge became unavailable = %v", host.badges)
		}
		if got := <-updates; got != 0 {
			t.Fatalf("badge update after forge became unavailable = %d, want zero", got)
		}

		writeForgeReply(t, bin, forgeOpen)
		p.badgeMu.Lock()
		pending = p.badgeTimers[refreshKey]
		if pending == nil {
			p.badgeMu.Unlock()
			t.Fatal("a failed forge read did not arm a badge retry")
		}
		entry = p.forge.last(key)
		entry.until = time.Time{}
		p.forge.entries[key] = entry
		pending.timer.Reset(0)
		p.badgeMu.Unlock()
		select {
		case got := <-updates:
			if got != 1 {
				t.Fatalf("badge after the forge recovered = %d, want one", got)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the merge badge did not recover after the forge came back")
		}
	})
}

func writeForgeReply(t *testing.T, bin, state string) {
	t.Helper()
	script := "#!/bin/sh\n[ \"$1\" = pr ] && [ \"$2\" = view ] && [ \"$3\" = 418 ] || exit 1\n" +
		fmt.Sprintf("printf '%%s\\n' '{\"state\":%q,\"headRefOid\":\"sha\"}'\n", state)
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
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
