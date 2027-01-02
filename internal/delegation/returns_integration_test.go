//go:build integration

package delegation_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/delegation"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

func peerStops(t *testing.T) {
	t.Parallel()
	for _, created := range []bool{false, true} {
		l, c := newPeerLink(t)
		call := l.seed(t, "first", nil)
		s := l.source(t, c, call)
		ctx := t.Context()
		if err := s.Dispatch(ctx, "sub"); err != nil {
			t.Fatal(err)
		}
		if created {
			l.confirmChild(t, s, c, call)
		}
		l.offline = true
		if err := s.Cancel(ctx, "sub", "stop"); err != nil {
			t.Fatal(err)
		}
		if err := s.Dispatch(ctx, "sub"); err != nil {
			t.Fatal(err)
		}
		row, err := l.db.GetSubagentByID(ctx, "sub")
		if err != nil || row.SettledAt != nil {
			t.Fatalf("premature settlement: %v", err)
		}
		l.offline = false
		for range 2 {
			if err := s.Dispatch(ctx, "sub"); err != nil {
				t.Fatal(err)
			}
		}
		row, err = l.db.GetSubagentByID(ctx, "sub")
		if err != nil || row.Status != store.SubagentStatusCanceled {
			t.Fatalf("stop: %s %v", row.Status, err)
		}
		if created && l.target.Children.(*peerChild).stops.Load() != 1 {
			t.Fatal("missing stop")
		}
	}
}

type lostOutput struct {
	*delegation.Client
	lost    bool
	bundles int
}

func (c *lostOutput) Send(
	ctx context.Context,
	target, op string,
	call *delegation.Call,
	path string,
) (delegation.Answer, error) {
	a, err := c.Client.Send(ctx, target, op, call, path)
	if call.Export == "bundle" {
		c.bundles++
	}
	if call.Export == "files" && !c.lost && err == nil {
		c.lost = true
		return delegation.Answer{}, computers.ErrRequestFailed
	}
	return a, err
}

func (l *peerLink) prepareTree(t *testing.T) func(string, ...string) string {
	t.Helper()
	runner, err := worktree.NewRealGitRunner(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		out, stderr, err := runner.Run(t.Context(), dir, args...)
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, stderr)
		}
		return strings.TrimSpace(string(out))
	}
	l.checkout = t.TempDir()
	l.projectRoot = l.checkout
	l.childPath = t.TempDir()
	git(l.checkout, "init", "--object-format=sha1")
	if err := os.WriteFile(filepath.Join(l.checkout, ".gitignore"), []byte("qa/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git(l.checkout, "add", ".gitignore")
	const name = "user.name=Test"
	const email = "user.email=test@example.org"
	git(l.checkout, "-c", name, "-c", email, "commit", "-m", "base")
	base := git(l.checkout, "rev-parse", "HEAD")
	git(l.checkout, "clone", "--no-local", l.checkout, l.childPath)
	git(l.childPath, "-c", name, "-c", email, "commit", "--allow-empty", "-m", "child")
	if err := os.Mkdir(filepath.Join(l.childPath, "qa"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"dirty", "qa/report"} {
		if err := os.WriteFile(filepath.Join(l.childPath, path), []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	l.input = &delegation.Request{
		Choice: delegation.Named,
		Task:   "Inspect",
		Head:   base,
		Pack:   worktree.FilePack{Commit: base, Requested: true, ReturnFiles: []string{"qa"}},
	}
	l.target.Trees = worktree.NewService(nil, runner, worktree.WithWorkspaceResolver(peerWorkspace{root: l.childPath}))
	t.Cleanup(l.target.Trees.Close)
	return git
}

func (l *peerLink) completeChild(t *testing.T, s *delegation.Source) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	child := l.target.Children.(*peerChild)
	child.result = delegation.Result{Status: store.SubagentStatusCompleted, Text: "answer"}
	if err := l.target.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Go(func() { l.target.Run(ctx, slog.Default()) })
	for range 3 {
		j, err := l.db.AttachedDelegation(ctx, "sub")
		if err != nil {
			t.Fatal(err)
		}
		if j.Phase == "returning" {
			break
		}
		if err := s.Follow(ctx, "target", []store.SourceDelegation{j}); err != nil {
			t.Fatal(err)
		}
	}
	if child.creates.Load() != 1 || child.prompts.Load() != 1 {
		t.Fatal("recovery repeated the child")
	}
}

type returnRoster struct {
	session.RemoteRoster
	results int
}

func (*returnRoster) PublishRemotePart(_ context.Context, _ string, publish func() error) error {
	return publish()
}

func (*returnRoster) RemoteUpdated(context.Context, *store.SessionSubagent) {}

func (r *returnRoster) RemoteChanged(_ context.Context, row *store.SessionSubagent) {
	if row.SettledAt != nil {
		r.results++
	}
}

func (*returnRoster) RemoteResultLimit(context.Context, string) (int, error) {
	return 60000, nil
}

func peerBlockedImport(t *testing.T) {
	t.Parallel()
	l, c := newPeerLink(t)
	git := l.prepareTree(t)
	call := l.seed(t, "first", nil)
	s := l.source(t, c, call)
	ctx := t.Context()
	if err := s.Dispatch(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	l.confirmChild(t, s, c, call)
	l.completeChild(t, s)
	const ref = "refs/compozy/subagents/sub"
	git(l.checkout, "update-ref", ref, l.input.Head)
	if err := s.Dispatch(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	r, err := l.db.GetSubagentByID(ctx, "sub")
	var facts delegation.RemoteFacts
	files := session.SubagentFileReturn(&r)
	if err != nil || r.Result == nil || *r.Result != "answer" || files == nil || files.State != "returned" ||
		json.Unmarshal([]byte(r.RemoteJSON), &facts) != nil || facts.Code == nil ||
		facts.Code.State != "failed" || facts.Code.ExpiresAt == nil || git(l.checkout, "rev-parse", ref) != l.input.Head {
		t.Fatalf("blocked code: %+v, files: %+v, error: %v", facts, files, err)
	}
	git(l.checkout, "update-ref", "-d", ref, l.input.Head)
	if err := s.RetryReturn(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	if err := s.Dispatch(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	if git(l.checkout, "rev-parse", ref) != git(l.childPath, "rev-parse", "HEAD") {
		t.Fatal("the retry did not import the frozen commit")
	}
}

const returnDelegationID = "del-ABCDEFGHIJKLMNOPQRSTUVWXYZ"

func peerReturns(t *testing.T) {
	t.Parallel()
	l, c := newPeerLink(t)
	git := l.prepareTree(t)
	call := l.seed(t, returnDelegationID, nil)
	s := l.source(t, c, call)
	ctx := t.Context()
	if err := s.Dispatch(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	l.confirmChild(t, s, c, call)
	client := &lostOutput{Client: c}
	restarted := &delegation.Source{Home: s.Home, DB: s.DB, Trees: s.Trees, Client: client, Now: time.Now}
	roster := &returnRoster{}
	restarted.Roster = roster
	l.completeChild(t, restarted)
	if err := restarted.Dispatch(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	r, err := l.db.GetSubagentByID(ctx, "sub")
	var facts delegation.RemoteFacts
	if err != nil || r.Result == nil || *r.Result != "answer" || r.SettledAt == nil ||
		json.Unmarshal([]byte(r.RemoteJSON), &facts) != nil ||
		facts.Code == nil ||
		facts.Code.State != "returned" ||
		facts.Code.UncommittedFiles != 1 {
		t.Fatalf("result: %+v %v", facts, err)
	}
	f := session.SubagentFileReturn(&r)
	if f == nil || f.State != "failed" || f.ExpiresAt == nil {
		t.Fatalf("file receipt: %+v", f)
	}
	if git(l.checkout, "rev-parse", facts.Code.Ref) != git(l.childPath, "rev-parse", "HEAD") ||
		git(l.checkout, "rev-parse", "HEAD") != l.input.Head ||
		git(l.checkout, "status", "--porcelain") != "" {
		t.Fatal("unexpected checkout or returned ref")
	}
	if err := os.WriteFile(filepath.Join(l.childPath, "qa/report"), []byte("later"), 0600); err != nil {
		t.Fatal(err)
	}
	restarted.Now = func() time.Time { return f.ExpiresAt.Add(-time.Hour) }
	if err := restarted.RetryReturn(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	pending, err := l.db.GetSubagentByID(ctx, "sub")
	if f := session.SubagentFileReturn(&pending); err != nil || f == nil || f.State != "pending" {
		t.Fatalf("retry state: %+v %v", f, err)
	}
	if err := restarted.Dispatch(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	after, err := l.db.GetSubagentByID(ctx, "sub")
	ret := session.SubagentFileReturn(&after)
	if err != nil || ret == nil || ret.State != "returned" || client.bundles != 1 || roster.results != 1 ||
		!after.SettledAt.Equal(*r.SettledAt) {
		t.Fatalf("retry: %+v %v", ret, err)
	}
	recoverReturnStages(t, s, call.ID)
	data, err := os.ReadFile(filepath.Join(ret.Path, "qa/report"))
	if err != nil || string(data) != "original" {
		t.Fatalf("frozen files: %q %v", data, err)
	}
	if err := restarted.RetryReturn(ctx, "sub"); !errors.Is(err, session.ErrReturnNotNeeded) {
		t.Fatalf("second retry: %v", err)
	}
}

func recoverReturnStages(t *testing.T, s *delegation.Source, id string) {
	t.Helper()
	ctx := t.Context()
	row, err := s.DB.SourceDelegation(ctx, id)
	if err != nil || row.Phase != "closed" {
		t.Fatalf("closed delegation: %s %v", row.Phase, err)
	}
	root := filepath.Join(s.Home, "delegation-returns")
	backup := filepath.Join(root, "backup")
	orphan := filepath.Join(root, "del-ZYXWVUTSRQPONMLKJIHGFEDCBA")
	for _, dir := range []string{backup, orphan} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "keep"), []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, phase := range []string{"returning", "closed"} {
		next := row
		next.Phase = phase
		if err := s.DB.SaveSourceDelegation(ctx, &row, &next, nil); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(root, id)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "files"), []byte("private"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := s.Recover(ctx, slog.Default()); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("return stage after %s: %v", phase, err)
		}
		if data, err := os.ReadFile(filepath.Join(backup, "keep")); err != nil || string(data) != "original" {
			t.Fatalf("backup: %q %v", data, err)
		}
		if _, err := os.Stat(orphan); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("orphan: %v", err)
		}
		current, err := s.DB.SourceDelegation(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		row = current
	}
}

type interruptedExport struct {
	*delegation.Client
	part string
	err  error
}

func (c *interruptedExport) Send(
	ctx context.Context,
	id, op string,
	call *delegation.Call,
	path string,
) (delegation.Answer, error) {
	if call.Export == c.part {
		return delegation.Answer{}, c.err
	}
	return c.Client.Send(ctx, id, op, call, path)
}

func (l *peerLink) settledChild(t *testing.T, c *delegation.Client) *delegation.Source {
	t.Helper()
	call := l.seed(t, returnDelegationID, nil)
	s := l.source(t, c, call)
	if err := s.Dispatch(t.Context(), "sub"); err != nil {
		t.Fatal(err)
	}
	l.confirmChild(t, s, c, call)
	l.completeChild(t, s)
	return s
}

func (l *peerLink) returnState(t *testing.T) (store.SessionSubagent, delegation.RemoteFacts) {
	t.Helper()
	row, err := l.db.GetSubagentByID(t.Context(), "sub")
	if err != nil {
		t.Fatal(err)
	}
	var f delegation.RemoteFacts
	if err := json.Unmarshal([]byte(row.RemoteJSON), &f); err != nil || f.Code == nil {
		t.Fatalf("missing return: %+v, %v", f, err)
	}
	return row, f
}

func peerInterruptedReport(t *testing.T) {
	t.Parallel()
	l, c := newPeerLink(t)
	l.prepareTree(t)
	if err := os.WriteFile(filepath.Join(l.childPath, "qa", "second"), []byte("two"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(l.target.Home, "delegations", "source", returnDelegationID, "output")
	targetStage := interruptedPackStage(t, dir, "collected", "qa/report")
	s := l.settledChild(t, c)
	stage := interruptedPackStage(t, filepath.Join(s.Home, "subagents", "sub"), "files", "qa/report")
	if err := os.MkdirAll(filepath.Join(s.Home, "delegation-returns", returnDelegationID), 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.Recover(t.Context(), slog.Default()); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{targetStage, stage} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("interrupted return: %v", err)
		}
	}
	if err := s.Dispatch(t.Context(), "sub"); err != nil {
		t.Fatal(err)
	}
	row, _ := l.returnState(t)
	files := session.SubagentFileReturn(&row)
	if files == nil || files.State != "returned" || files.FilesTotal != 2 {
		t.Fatalf("return: %+v", files)
	}
	for name, want := range map[string]string{"report": "original", "second": "two"} {
		if data, err := os.ReadFile(filepath.Join(files.Path, "qa", name)); err != nil || string(data) != want {
			t.Fatalf("file %s: %q %v", name, data, err)
		}
	}
}

func peerInterruptedReturn(t *testing.T) {
	t.Parallel()
	l, c := newPeerLink(t)
	git := l.prepareTree(t)
	root := l.childPath
	l.childPath = t.TempDir()
	git(root, "worktree", "add", "--detach", l.childPath, "HEAD")
	head := git(l.childPath, "rev-parse", "HEAD")
	s := l.settledChild(t, c)
	git(root, "worktree", "remove", l.childPath)
	s.Client = &interruptedExport{Client: c, part: "bundle", err: computers.ErrOffline}
	if err := s.Dispatch(t.Context(), "sub"); !errors.Is(err, computers.ErrOffline) {
		t.Fatal(err)
	}
	row, f := l.returnState(t)
	if row.SettledAt != nil || row.Status != store.SubagentStatusRunning || f.Connection != "offline" ||
		f.Code.State != "pending" {
		t.Fatalf("offline: %+v, status %s", f, row.Status)
	}
	s.Client = c
	if err := s.Dispatch(t.Context(), "sub"); err != nil {
		t.Fatal(err)
	}
	row, f = l.returnState(t)
	if row.SettledAt == nil || f.Connection != "connected" || f.Code.State != "returned" ||
		git(l.checkout, "rev-parse", f.Code.Ref) != head {
		t.Fatalf("reconnected: %+v, status %s", f, row.Status)
	}
}

func peerRemovedReturn(t *testing.T) {
	t.Parallel()
	l, c := newPeerLink(t)
	git := l.prepareTree(t)
	s := l.settledChild(t, c)
	s.Client = &interruptedExport{Client: c, part: "files", err: computers.ErrNotFound}
	if err := s.Dispatch(t.Context(), "sub"); err != nil {
		t.Fatal(err)
	}
	row, f := l.returnState(t)
	files := session.SubagentFileReturn(&row)
	if row.Status != store.SubagentStatusInterrupted || row.Result == nil || *row.Result != "answer" ||
		f.Connection != "removed" || f.Code.State != "returned" ||
		f.Failure == nil || f.Failure.Code != "removed" || row.Error == nil ||
		*row.Error != "lab is no longer linked to this computer." ||
		git(l.checkout, "rev-parse", f.Code.Ref) != git(l.childPath, "rev-parse", "HEAD") ||
		files == nil || files.State != "failed" || files.ExpiresAt != nil {
		t.Fatalf("removed: %+v, files %+v, status %s", f, files, row.Status)
	}
	if err := s.RetryReturn(t.Context(), "sub"); !errors.Is(err, session.ErrReturnNotNeeded) {
		t.Fatal(err)
	}
}

func peerCaptureFailure(t *testing.T) {
	t.Parallel()
	l, c := newPeerLink(t)
	l.prepareTree(t)
	l.input.Head = strings.Repeat("a", 40)
	l.input.Pack.Commit = l.input.Head
	s := l.settledChild(t, c)
	if err := s.Dispatch(t.Context(), "sub"); err != nil {
		t.Fatal(err)
	}
	row, f := l.returnState(t)
	files := session.SubagentFileReturn(&row)
	if row.Result == nil || *row.Result != "answer" || f.Code.State != "failed" || f.Code.ExpiresAt != nil ||
		files == nil || files.State != "failed" || files.ExpiresAt != nil {
		t.Fatalf("capture: %+v, files %+v", f, files)
	}
	if err := s.RetryReturn(t.Context(), "sub"); !errors.Is(err, session.ErrReturnNotNeeded) {
		t.Fatal(err)
	}
}

func peerMissingParent(t *testing.T) {
	t.Parallel()
	l, c := newPeerLink(t)
	git := l.prepareTree(t)
	l.checkout = t.TempDir()
	git(l.projectRoot, "worktree", "add", "--detach", l.checkout, "HEAD")
	s := l.settledChild(t, c)
	git(l.projectRoot, "worktree", "remove", l.checkout)
	if err := s.Dispatch(t.Context(), "sub"); err != nil {
		t.Fatal(err)
	}
	row, f := l.returnState(t)
	files := session.SubagentFileReturn(&row)
	if f.Code.State != "returned" || f.Code.Merge != "unknown" || files == nil || files.State != "returned" ||
		git(l.projectRoot, "rev-parse", f.Code.Ref) != git(l.childPath, "rev-parse", "HEAD") {
		t.Fatalf("missing parent: %+v, files %+v", f.Code, files)
	}
	data, err := os.ReadFile(filepath.Join(files.Path, "qa", "report"))
	if err != nil || string(data) != "original" {
		t.Fatalf("returned report: %q, %v", data, err)
	}
}

type shortBundle struct {
	*delegation.Client
	link *peerLink
}

func (c shortBundle) Send(
	ctx context.Context,
	target, op string,
	call *delegation.Call,
	path string,
) (delegation.Answer, error) {
	if call.Export == "bundle" {
		c.link.cutExport = true
	}
	return c.Client.Send(ctx, target, op, call, path)
}

func peerShortExport(t *testing.T) {
	t.Parallel()
	for _, disconnect := range []bool{false, true} {
		l, c := newPeerLink(t)
		l.prepareTree(t)
		s := l.settledChild(t, c)
		l.disconnect = disconnect
		s.Client = shortBundle{Client: c, link: l}
		err := s.Dispatch(t.Context(), "sub")
		row, f := l.returnState(t)
		if !disconnect {
			files := session.SubagentFileReturn(&row)
			if err != nil || row.SettledAt == nil || f.Code.State != "failed" || f.Code.ExpiresAt == nil ||
				files == nil ||
				files.State != "returned" {
				t.Fatalf("short export on a current link: %+v, files %+v, %v", f, files, err)
			}
			continue
		}
		if !errors.Is(err, computers.ErrOffline) || row.SettledAt != nil || f.Connection != "offline" ||
			f.Code.State != "pending" {
			t.Fatalf("lost tunnel: %+v, %v", f, err)
		}
		l.offline = false
		s.Client = c
		if err := s.Dispatch(t.Context(), "sub"); err != nil {
			t.Fatal(err)
		}
		row, f = l.returnState(t)
		if row.SettledAt == nil || f.Code.State != "returned" {
			t.Fatalf("resume: %+v", f.Code)
		}
	}
}

func peerDirectoryReturn(t *testing.T) {
	t.Parallel()
	for _, part := range []string{"bundle", "files"} {
		t.Run(part, func(t *testing.T) {
			t.Parallel()
			l, client := newPeerLink(t)
			l.prepareTree(t)
			s := l.settledChild(t, client)
			roster := &returnRoster{}
			s.Roster = roster
			l.unavailablePart = part
			if err := s.Dispatch(t.Context(), "sub"); !errors.Is(err, computers.ErrRequestFailed) {
				t.Fatalf("directory unavailable: %v", err)
			}
			row, f := l.returnState(t)
			files := session.SubagentFileReturn(&row)
			if row.SettledAt != nil || roster.results != 0 || files == nil || files.State != "pending" ||
				part == "bundle" && f.Code.State != "pending" || part == "files" && f.Code.State != "returned" {
				t.Fatalf("premature settlement: %+v, %+v", f, files)
			}
			l.unavailablePart = ""
			if err := s.Dispatch(t.Context(), "sub"); err != nil {
				t.Fatal(err)
			}
			row, f = l.returnState(t)
			files = session.SubagentFileReturn(&row)
			if row.SettledAt == nil || roster.results != 1 || f.Code.State != "returned" ||
				files == nil || files.State != "returned" {
				t.Fatalf("retry: %+v, %+v", f, files)
			}
		})
	}
}

type targetEvents struct {
	delegation.Journals
	phase string
	saved chan struct{}
	once  sync.Once
}

func (db *targetEvents) SaveTargetDelegation(ctx context.Context, old, next *store.TargetDelegation) error {
	err := db.Journals.SaveTargetDelegation(ctx, old, next)
	if err == nil && next.Phase == db.phase {
		db.once.Do(func() { close(db.saved) })
	}
	return err
}

func (l *peerLink) runUntil(t *testing.T, phase string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	events := &targetEvents{Journals: l.db, phase: phase, saved: make(chan struct{})}
	l.target.DB = events
	if err := l.target.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Go(func() { l.target.Run(ctx, slog.Default()) })
	select {
	case <-events.saved:
	case <-ctx.Done():
		t.Fatalf("target did not reach %s", phase)
	}
}

func peerTimeoutReturn(t *testing.T) {
	t.Parallel()
	l, client := newPeerLink(t)
	git := l.prepareTree(t)
	call := l.seed(t, "first", nil)
	s := l.source(t, client, call)
	ctx := t.Context()
	l.lost = true
	if err := s.Dispatch(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	child := &peerChild{expectedID: "child-" + call.ID}
	l.target.Children, l.target.Slots = child, child
	l.runUntil(t, "running")
	future := time.Now().Add(25 * time.Hour)
	l.target.Now = func() time.Time { return future }
	l.runUntil(t, "settled")
	replay, err := client.Send(ctx, "target", "start", call, "")
	if err != nil || replay.Refusal != "" || replay.State == nil ||
		replay.State.Status != store.SubagentStatusCanceled {
		t.Fatalf("replay after timeout: %+v %v", replay, err)
	}
	for range 2 {
		if err := s.Dispatch(ctx, "sub"); err != nil {
			t.Fatal(err)
		}
	}
	row, f := l.returnState(t)
	target, err := l.db.TargetDelegation(ctx, "source", call.ID)
	if err != nil || target.Phase != "closed" || row.Status != store.SubagentStatusCanceled ||
		f.Code.State != "returned" || git(l.checkout, "rev-parse", f.Code.Ref) != git(l.childPath, "rev-parse", "HEAD") ||
		child.creates.Load() != 1 || child.prompts.Load() != 1 || child.stops.Load() != 1 {
		t.Fatalf("timeout: %+v, target %s, error %v", f, target.Phase, err)
	}
}
