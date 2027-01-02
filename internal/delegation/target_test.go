package delegation

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

func testTarget(t *testing.T) (*Target, remotehost.VerifiedCaller, *Call) {
	t.Helper()
	home := t.TempDir()
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(home, store.GlobalDatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := db.Close(ctx); err != nil {
			t.Error(err)
		}
	})
	target := &Target{
		DB:   db,
		Now:  time.Now,
		Home: home,
		Check: func(context.Context, *Admission, string) (Check, error) {
			return Check{WorkspaceID: "project", ProfileID: "default", Limit: 2}, nil
		},
	}
	caller := remotehost.VerifiedCaller{Kind: remotehost.CallerComputer, ComputerID: "source"}
	call := &Call{ID: "first", Admission: &Admission{
		Grant: Grant{
			SessionID:   "parent",
			WorkspaceID: "source-project",
			ProfileID:   "default",
			Agent:       "coder",
			Depth:       1,
			Level:       config.PermissionModeApproveAll,
			Approvals:   "any",
			Tools:       Bound{Mode: store.PermissionList},
			Skills: Bound{
				Mode: store.PermissionInherit,
			},
			MCPServers: Bound{Mode: store.PermissionInherit, Names: []string{"linear"}},
		},
		Request: Request{
			Task:          "Inspect",
			Choice:        Named,
			Head:          "head",
			RepositoryKey: "repository",
			Pack:          worktree.FilePack{Commit: "head"},
		},
	}}
	return target, caller, call
}

func preparedEntry(t *testing.T, target *Target, caller remotehost.VerifiedCaller, call *Call) *entry {
	t.Helper()
	ctx := t.Context()
	if _, err := target.Handle(ctx, caller, admit, call, nil); err != nil {
		t.Fatal(err)
	}
	e, err := target.load(ctx, string(caller.ComputerID), call.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.row.PreparedJSON = "{}"
	if err := target.save(ctx, e, reserved, false); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestTargetProtocol(t *testing.T) {
	t.Run("Should attribute only a stable account to the child process (IT-005)", targetAccount)
	t.Parallel()
	t.Run("Should retain the first parent title across admission and start retries", func(t *testing.T) {
		t.Parallel()
		target, owner, call := testTarget(t)
		ctx := t.Context()
		child := &Child{Admission: call.Admission}
		if got := child.startedBy().Title; got != call.Admission.Grant.Agent {
			t.Fatalf("fallback: %q", got)
		}
		const title = "Inspect checkout"
		call.Admission.Grant.Title = title
		preparedEntry(t, target, owner, call)
		call.Admission.Grant.Title = "New title"
		if _, err := target.Handle(ctx, owner, admit, call, nil); err != nil {
			t.Fatal(err)
		}
		call.Grant = &call.Admission.Grant
		if _, err := target.Handle(ctx, owner, start, call, nil); err != nil {
			t.Fatal(err)
		}
		e, err := target.load(ctx, string(owner.ComputerID), call.ID)
		if err != nil {
			t.Fatal(err)
		}
		by := e.child().startedBy()
		if by.Title != title || by.SessionID != call.Grant.SessionID || by.Kind != "computer" {
			t.Fatalf("changed attribution: %+v", by)
		}
	})
	t.Run("Should refuse a late admission after cancel and isolate the verified owner (UT-046)", func(t *testing.T) {
		t.Parallel()
		target, owner, call := testTarget(t)
		ctx := t.Context()
		for range 2 {
			answer, err := target.Handle(ctx, owner, cancelOp, call, nil)
			if err != nil || answer.State.Phase != closed {
				t.Fatalf("cancel: %+v %v", answer, err)
			}
		}
		if _, err := target.Handle(ctx, owner, admit, call, nil); !errors.Is(err, errCanceled) {
			t.Fatalf("late admission: %v", err)
		}
		owner.ComputerID = "other"
		if _, err := target.Handle(ctx, owner, admit, call, nil); err != nil {
			t.Fatal(err)
		}
		owner.Kind = remotehost.CallerDevice
		if _, err := target.Handle(ctx, owner, admit, call, nil); !errors.Is(err, errDenied) {
			t.Fatal(err)
		}
	})
	t.Run(
		"Should refuse setup with reduced access and persist only a narrower grant (UT-022, UT-044)",
		func(t *testing.T) {
			t.Parallel()
			target, owner, call := testTarget(t)
			preparedEntry(t, target, owner, call)
			ctx := t.Context()
			grant := call.Admission.Grant
			grant.Level = config.PermissionModeDenyAll
			grant.MCPServers.Names = nil
			grant.Tools.Names = []string{"additional"}
			call.Grant = &grant
			check := target.Check
			target.Check = func(context.Context, *Admission, string) (Check, error) {
				return Check{WorkspaceID: "project", ProfileID: "default", Setup: true}, nil
			}
			if _, err := target.Handle(ctx, owner, start, call, nil); !errors.Is(err, errDenied) {
				t.Fatal(err)
			}
			target.Check = check
			for range 2 {
				if _, err := target.Handle(ctx, owner, start, call, nil); err != nil {
					t.Fatal(err)
				}
			}
			e, err := target.load(ctx, "source", call.ID)
			if err != nil {
				t.Fatal(err)
			}
			g := e.admission.Grant
			if e.row.Phase != starting || len(g.Tools.Names) != 0 || g.Level != grant.Level ||
				len(g.MCPServers.Names) != 0 {
				t.Fatalf("grant changed: %+v", g)
			}
			grant.Tools.Names = []string{"*"}
			if grant.valid() {
				t.Fatal("wildcard in a signed bound")
			}
		},
	)
	t.Run("Should stage a required file once and retain the original preparation (UT-047)", func(t *testing.T) {
		t.Parallel()
		target, owner, call := testTarget(t)
		body := []byte("content")
		pack := &call.Admission.Request.Pack
		pack.Listed = []string{"notes"}
		pack.Files = []worktree.PackedFile{{Path: "notes", Size: int64(len(body)), Digest: digest(body)}}
		preparedEntry(t, target, owner, call)
		ctx := t.Context()
		call.Grant = &call.Admission.Grant
		if _, err := target.Handle(ctx, owner, start, call, nil); !errors.Is(err, errMissing) {
			t.Fatal(err)
		}
		call.Part = &Part{Kind: filesPart, Digest: digest(body), Size: int64(len(body))}
		if _, err := target.Handle(ctx, owner, payload, call, io.LimitReader(bytes.NewReader(body), 2)); err == nil {
			t.Fatal("partial upload")
		}
		for range 2 {
			if _, err := target.Handle(ctx, owner, payload, call, bytes.NewReader(body)); err != nil {
				t.Fatal(err)
			}
		}
		call.Part.Digest = "changed"
		if _, err := target.Handle(ctx, owner, payload, call, nil); !errors.Is(err, errInvalid) {
			t.Fatal(err)
		}
		answer, err := target.Handle(ctx, owner, prepare, call, nil)
		if err != nil || answer.Prepared == nil || answer.Prepared.NeedsBundle {
			t.Fatalf("prepare: %+v %v", answer, err)
		}
		if _, err := target.Handle(ctx, owner, start, call, nil); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should compare each cursor independently (UT-045)", func(t *testing.T) {
		t.Parallel()
		target, owner, call := testTarget(t)
		ctx := t.Context()
		for id, revision := range map[string]int64{"first": 9, "second": 2} {
			call.ID = id
			e := preparedEntry(t, target, owner, call)
			e.state.Revision = revision
			next := e.row
			next.Revision = revision
			raw, err := encode(&e.state)
			if err != nil {
				t.Fatal(err)
			}
			next.StateJSON = raw
			if err := target.DB.SaveTargetDelegation(ctx, &e.row, &next); err != nil {
				t.Fatal(err)
			}
		}
		call.Cursors = map[string]int64{"first": 8, "second": 1}
		answer, err := target.Handle(ctx, owner, follow, call, nil)
		if err != nil || len(answer.Changes) != 2 {
			t.Fatalf("follow: %+v %v", answer, err)
		}
		revisions := []int64{answer.Changes[0].Revision, answer.Changes[1].Revision}
		slices.Sort(revisions)
		if !slices.Equal(revisions, []int64{2, 9}) {
			t.Fatal(revisions)
		}
	})
	t.Run("Should reject a disabled skill before child creation (UT-057)", func(t *testing.T) {
		t.Parallel()
		target, owner, call := testTarget(t)
		e := preparedEntry(t, target, owner, call)
		e.progress.Files = true
		e.progress.Path = "checkout"
		ctx := t.Context()
		if err := target.save(ctx, e, starting, false); err != nil {
			t.Fatal(err)
		}
		target.Check = func(_ context.Context, _ *Admission, path string) (Check, error) {
			if path != "checkout" {
				t.Fatalf("unexpected path %s", path)
			}
			return Check{}, errDenied
		}
		if err := target.advance(ctx, "source", call.ID); err != nil {
			t.Fatal(err)
		}
		got, err := target.load(ctx, "source", call.ID)
		if err != nil || got.state.Status != store.SubagentStatusFailed || got.progress.Child {
			t.Fatalf("state: %+v %v", got, err)
		}
	})
}

type accountChild struct {
	childRecorder
	generation int64
}

func (c *accountChild) RuntimeGeneration(*Child) int64 {
	if c.creates == 0 {
		return 0
	}
	return c.generation
}

func targetAccount(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ before, after, want string }{
		{"B", "B", "B"}, {"B", "C", ""}, {"B", "", ""}, {"", "", ""},
	} {
		target, owner, call := testTarget(t)
		child := &accountChild{generation: 1}
		child.result.Status = store.SubagentStatusRunning
		target.Children, target.Slots = child, directSlots{}
		target.Check = func(_ context.Context, _ *Admission, path string) (Check, error) {
			check := Check{
				WorkspaceID:  "project",
				ProfileID:    "default",
				AccountLabel: "A",
				AbsentSkills: []string{"earlier"},
			}
			if path != "" {
				check.AccountLabel = tc.before
				check.AbsentSkills = nil
				check.AbsentMCPServers = []string{"later"}
			}
			if child.creates > 0 {
				check.AccountLabel = tc.after
				check.AbsentMCPServers = nil
			}
			return check, nil
		}
		e := preparedEntry(t, target, owner, call)
		if e.state.AccountLabel != "" || len(e.state.AbsentSkills) != 0 {
			t.Fatal("published admission facts")
		}
		e.progress.Files = true
		e.progress.Path = "checkout"
		ctx := t.Context()
		if err := target.save(ctx, e, starting, false); err != nil {
			t.Fatal(err)
		}
		if err := target.advance(ctx, "source", call.ID); err != nil {
			t.Fatal(err)
		}
		state, err := target.current(ctx, "source", call.ID, false)
		if err != nil || state.AccountLabel != tc.want || len(state.AbsentSkills) != 0 ||
			!slices.Equal(state.AbsentMCPServers, []string{"later"}) {
			t.Fatalf("before %q, after %q: %+v %v", tc.before, tc.after, state, err)
		}
		child.generation++
		if err := target.advance(ctx, "source", call.ID); err != nil {
			t.Fatal(err)
		}
		state, err = target.current(ctx, "source", call.ID, false)
		if err != nil || state.AccountLabel != "" {
			t.Fatalf("replacement: %+v %v", state, err)
		}
	}
}

type childRecorder struct {
	creates, prompts, stops int
	result                  Result
}

func (r *childRecorder) Create(context.Context, *Child) error            { r.creates++; return nil }
func (r *childRecorder) Prompt(context.Context, *Child) error            { r.prompts++; return nil }
func (r *childRecorder) Observe(context.Context, string) (Result, error) { return r.result, nil }
func (r *childRecorder) Stop(context.Context, string) error              { r.stops++; return nil }
func (r *childRecorder) Resume(context.Context, string) error            { return nil }

type directSlots struct{ Slots }

func (directSlots) TryDelegationSlot(ctx context.Context, _, _ string, _ int) (context.Context, func(), error) {
	return ctx, func() {}, nil
}

type recentContact struct {
	Journals
	at string
}

func (db recentContact) CancelSilentTargetDelegation(ctx context.Context, old, next *store.TargetDelegation) error {
	if err := db.TouchTargetDelegation(ctx, old.SourceComputerID, old.DelegationID, db.at); err != nil {
		return err
	}
	return db.Journals.CancelSilentTargetDelegation(ctx, old, next)
}

func TestTargetRecovery(t *testing.T) {
	t.Run("Should schedule one release after the winning settlement unlocks", func(t *testing.T) {
		t.Parallel()
		target, owner, call := testTarget(t)
		e := preparedEntry(t, target, owner, call)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		e.progress.Prompt = true
		if err := target.save(ctx, e, running, true); err != nil {
			t.Fatal(err)
		}
		releases := 0
		target.Children = &childRecorder{result: Result{Status: store.SubagentStatusCompleted, release: func() {
			unlock, err := target.locks.acquire(ctx, "source/"+call.ID)
			if err != nil {
				t.Fatal(err)
			}
			defer unlock()
			row, err := target.DB.TargetDelegation(ctx, "source", call.ID)
			if err != nil || row.Phase != settled || row.ResultJSON == "" {
				t.Fatalf("release before commit: %+v %v", row, err)
			}
			releases++
		}}}
		if err := target.advance(ctx, "source", call.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := target.Handle(ctx, owner, cancelOp, call, nil); err != nil || releases != 1 {
			t.Fatalf("releases=%d err=%v", releases, err)
		}
	})
	t.Run("Should preserve a contact that races the silence timeout (UT-031)", func(t *testing.T) {
		t.Parallel()
		target, owner, call := testTarget(t)
		now := time.Now().UTC()
		target.Now = func() time.Time { return now }
		e := preparedEntry(t, target, owner, call)
		child := &childRecorder{result: Result{Status: store.SubagentStatusRunning}}
		target.Children = child
		e.progress.Child, e.progress.Prompt = true, true
		ctx := t.Context()
		if err := target.save(ctx, e, running, true); err != nil {
			t.Fatal(err)
		}
		now = now.Add(24 * time.Hour)
		at := timestamp(now.Add(-time.Second))
		target.DB = recentContact{target.DB, at}
		if _, err := target.step(ctx, "source", call.ID); err != nil {
			t.Fatal(err)
		}
		got, err := target.load(ctx, "source", call.ID)
		if err != nil || got.row.LastSeenAt != at || got.row.CancelRequestedAt != "" || child.stops != 0 {
			t.Fatalf("unexpected timeout: %+v %v", got, err)
		}
		if _, err := target.Handle(ctx, owner, cancelOp, call, nil); err != nil || child.stops != 1 {
			t.Fatalf("explicit stop: %+v %v", child, err)
		}
	})
	t.Parallel()
	t.Run("Should serialize start and cancel between child creation and prompt admission (UT-046)", func(t *testing.T) {
		t.Parallel()
		target, owner, call := testTarget(t)
		e := preparedEntry(t, target, owner, call)
		child := &childRecorder{}
		target.Children = child
		target.Slots = directSlots{}
		ctx := t.Context()
		e.progress.Files = true
		e.progress.Checked = true
		if err := target.save(ctx, e, starting, false); err != nil {
			t.Fatal(err)
		}
		if _, err := target.step(ctx, "source", call.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := target.Handle(ctx, owner, cancelOp, call, nil); err != nil {
			t.Fatal(err)
		}
		if err := target.Recover(ctx); err != nil {
			t.Fatal(err)
		}
		if err := target.advance(ctx, "source", call.ID); err != nil {
			t.Fatal(err)
		}
		if child.creates != 1 || child.prompts != 0 || child.stops != 1 {
			t.Fatalf("unexpected work: %+v", child)
		}
	})
	t.Run("Should reuse the saved identifiers across each target restart (UT-018, UT-046)", func(t *testing.T) {
		t.Parallel()
		target, owner, call := testTarget(t)
		e := preparedEntry(t, target, owner, call)
		child := &childRecorder{result: Result{Status: store.SubagentStatusRunning}}
		target.Children = child
		target.Slots = directSlots{}
		ctx := t.Context()
		e.progress.Files = true
		if err := target.save(ctx, e, starting, false); err != nil {
			t.Fatal(err)
		}
		for range 5 {
			if err := target.Recover(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := target.step(ctx, "source", call.ID); err != nil {
				t.Fatal(err)
			}
		}
		got, err := target.load(ctx, "source", call.ID)
		if err != nil || got.row.Phase != running || got.row.SessionID != e.row.SessionID ||
			got.progress.MessageID != e.progress.MessageID ||
			child.creates != 1 ||
			child.prompts != 1 {
			t.Fatalf("restart: %+v %v", child, err)
		}
	})
	t.Run("Should stop only at the 24 hour boundary and retain the session (UT-031)", func(t *testing.T) {
		t.Parallel()
		target, owner, call := testTarget(t)
		now := time.Now().UTC()
		target.Now = func() time.Time { return now }
		e := preparedEntry(t, target, owner, call)
		child := &childRecorder{result: Result{Status: store.SubagentStatusRunning}}
		target.Children = child
		e.progress.Child = true
		e.progress.Prompt = true
		ctx := t.Context()
		if err := target.save(ctx, e, running, true); err != nil {
			t.Fatal(err)
		}
		now = now.Add(24*time.Hour - time.Minute)
		if err := target.advance(ctx, "source", call.ID); err != nil || child.stops != 0 {
			t.Fatalf("premature stop: %v", err)
		}
		now = now.Add(time.Minute)
		if err := target.advance(ctx, "source", call.ID); err != nil {
			t.Fatal(err)
		}
		got, err := target.load(ctx, "source", call.ID)
		if err != nil || child.stops != 1 || got.row.SessionID != e.row.SessionID ||
			got.state.Status != store.SubagentStatusCanceled {
			t.Fatalf("expiry: %+v %v", got, err)
		}
	})
	t.Run("Should retain an earlier result across a stop and restart (UT-020)", func(t *testing.T) {
		t.Parallel()
		target, owner, call := testTarget(t)
		e := preparedEntry(t, target, owner, call)
		child := &childRecorder{result: Result{Status: store.SubagentStatusCompleted, Text: "original"}}
		target.Children = child
		e.progress.Prompt = true
		ctx := t.Context()
		if err := target.save(ctx, e, running, true); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, err := target.Handle(ctx, owner, cancelOp, call, nil); err != nil {
				t.Fatal(err)
			}
			child.result.Text = "another"
			if err := target.Recover(ctx); err != nil {
				t.Fatal(err)
			}
		}
		row, err := target.DB.TargetDelegation(ctx, "source", call.ID)
		if err != nil {
			t.Fatal(err)
		}
		var result Result
		if err := decode(row.ResultJSON, &result); err != nil || result.Text != "original" || child.stops != 0 {
			t.Fatalf("result: %+v %v", result, err)
		}
	})
}

func TestTargetRecoveryIsolation(t *testing.T) {
	t.Parallel()
	target, owner, call := testTarget(t)
	ctx := t.Context()
	bad := preparedEntry(t, target, owner, call)
	broken := bad.row
	broken.ProgressJSON = "{"
	if err := target.DB.SaveTargetDelegation(ctx, &bad.row, &broken); err != nil {
		t.Fatal(err)
	}
	call.ID = "second"
	good := preparedEntry(t, target, owner, call)
	good.progress.Installing = true
	good.progress.SetupRuns = 2
	if err := target.save(ctx, good, starting, false); err != nil {
		t.Fatal(err)
	}
	if err := target.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := target.load(ctx, "source", call.ID)
	if err != nil || got.state.Status != store.SubagentStatusFailed {
		t.Fatalf("lost recovery after corrupt row: %v %v", got, err)
	}
	unlock, err := target.locks.acquire(ctx, "source/"+call.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	bounded, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	state, err := target.current(bounded, "source", call.ID, true)
	if err != nil || state.Revision != got.row.Revision {
		t.Fatalf("contact blocked by unrelated work: %+v %v", state, err)
	}
}

func TestPeerRefusals(t *testing.T) {
	t.Run("Should omit paths outside the manifest and invalid relative paths (UT-035)", func(t *testing.T) {
		t.Parallel()
		for _, name := range []string{"qa/other", "/private/file", "../file", `C:\private\file`, "qa/./notes", "qa/private\nlog"} {
			files := []worktree.PackedFile{{Path: "qa/in/notes"}}
			if name != "qa/other" {
				files = append(files, worktree.PackedFile{Path: name})
			}
			got := failure{code: pathConflict, name: name, files: files}.payload()
			if got.Code != pathConflict || got.Name != "" {
				t.Fatalf("unsafe conflict: %+v", got)
			}
		}
	})
	t.Parallel()
	t.Run("Should retain the missing item after a target worker failure", func(t *testing.T) {
		t.Parallel()
		target, owner, call := testTarget(t)
		e := preparedEntry(t, target, owner, call)
		ctx := t.Context()
		if err := target.fail(ctx, e, &Refusal{Code: "skill_unavailable", Name: "review"}); err != nil {
			t.Fatal(err)
		}
		got, err := target.load(ctx, "source", call.ID)
		if err != nil || got.state.Error != "" || got.state.Failure == nil ||
			got.state.Failure.Code != "skill_unavailable" || got.state.Failure.Name != "review" {
			t.Fatalf("target failure = %+v, error %v", got, err)
		}
	})
	if answer := refusal(errors.New("cannot write /private/workspace")); answer.Refusal != "" || answer.Name != "" {
		t.Fatalf("leaked local error: %+v", answer)
	}
	missing := &Refusal{Code: "agent_unavailable", Name: "reviewer"}
	if answer := refusal(missing); answer.Refusal != missing.Code || answer.Name != missing.Name {
		t.Fatalf("wrong refusal: %+v", answer)
	}
}

type missingChild struct{ childRecorder }

func (*missingChild) Resume(context.Context, string) error { return session.ErrSessionNotFound }

func TestRemovedRemoteChild(t *testing.T) {
	t.Parallel()
	target, owner, call := testTarget(t)
	e := preparedEntry(t, target, owner, call)
	target.Children = &missingChild{}
	e.progress.Child = true
	e.progress.Prompt = true
	ctx := t.Context()
	if err := target.save(ctx, e, running, true); err != nil {
		t.Fatal(err)
	}
	if err := target.advance(ctx, "source", call.ID); err != nil {
		t.Fatal(err)
	}
	got, err := target.load(ctx, "source", call.ID)
	if err != nil || got.row.Phase != settled || got.state.Status != store.SubagentStatusFailed ||
		got.state.Error != "The remote child session was deleted." || got.state.Failure != nil {
		t.Fatalf("missing child: %+v %v", got, err)
	}
}

type fullSlots struct{ Slots }

func (fullSlots) TryDelegationSlot(context.Context, string, string, int) (context.Context, func(), error) {
	return nil, nil, session.ErrAutomaticLimit
}

func TestTargetSlotWait(t *testing.T) {
	t.Parallel()
	target, owner, call := testTarget(t)
	ctx := t.Context()
	preparedEntry(t, target, owner, call)
	call.Grant = &call.Admission.Grant
	answer, err := target.Handle(ctx, owner, start, call, nil)
	if err != nil || answer.State == nil || answer.State.WaitingFor != "" {
		t.Fatalf("premature wait: %+v %v", answer, err)
	}
	e, err := target.load(ctx, "source", call.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.progress.Files = true
	e.progress.Checked = true
	if err := target.save(ctx, e, starting, false); err != nil {
		t.Fatal(err)
	}
	target.Slots = fullSlots{}
	if err := target.advance(ctx, "source", call.ID); err != nil {
		t.Fatal(err)
	}
	state, err := target.current(ctx, "source", call.ID, false)
	if err != nil || state.WaitingFor != "slot" || state.SessionID != "" {
		t.Fatalf("slot wait: %+v %v", state, err)
	}
	target.Slots = directSlots{}
	child := &childRecorder{}
	target.Children = child
	if err := target.advance(ctx, "source", call.ID); err != nil {
		t.Fatal(err)
	}
	state, err = target.current(ctx, "source", call.ID, false)
	if err != nil || state.WaitingFor != "" || state.Phase != running || child.creates != 1 {
		t.Fatalf("slot acquired: %+v %v", state, err)
	}
}

type interruptPreparation struct{ Journals }

func (db interruptPreparation) SaveTargetDelegation(ctx context.Context, old, next *store.TargetDelegation) error {
	if next.PreparedJSON != "" {
		return io.ErrUnexpectedEOF
	}
	return db.Journals.SaveTargetDelegation(ctx, old, next)
}

func TestTargetRetention(t *testing.T) {
	t.Parallel()
	t.Run("Should release pins on cancellation after an interrupted prepare", func(t *testing.T) {
		t.Parallel()
		target, owner, call := testTarget(t)
		trees, ws, git := pinRepository(t)
		target.Trees = trees
		server := httptest.NewServer(http.NotFoundHandler())
		t.Cleanup(server.Close)
		git("remote", "add", "origin", server.URL+"/org/repo")
		ctx := t.Context()
		head := git("rev-parse", "HEAD")
		call.Admission.Request.Head, call.Admission.Request.Pack.Commit = head, head
		if _, err := target.Handle(ctx, owner, admit, call, nil); err != nil {
			t.Fatal(err)
		}
		db := target.DB
		target.DB = interruptPreparation{db}
		if _, err := target.Handle(ctx, owner, prepare, call, nil); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatal(err)
		}
		target.DB = db
		if refs := git("for-each-ref", "--format=%(objectname)", "refs/compozy/"); refs != head {
			t.Fatal(refs)
		}
		ws.err = workspace.ErrWorkspaceNotFound
		if _, err := target.Handle(ctx, owner, cancelOp, call, nil); err != nil {
			t.Fatal(err)
		}
		if refs := git("for-each-ref", "refs/compozy/"); refs != "" {
			t.Fatal(refs)
		}
	})
	t.Run("Should preserve a replacement repository at the recorded path", func(t *testing.T) {
		t.Parallel()
		target, owner, call := testTarget(t)
		trees, ws, git := pinRepository(t)
		target.Trees = trees
		ctx := t.Context()
		original := git("rev-parse", "HEAD")
		call.Admission.Request.Head, call.Admission.Request.Pack.Commit = original, original
		e := preparedEntry(t, target, owner, call)
		e.progress.PinRoot = ws.root
		if err := target.save(ctx, e, reserved, false); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(ws.root, ".git"), filepath.Join(ws.root, "old")); err != nil {
			t.Fatal(err)
		}
		git("init")
		git("remote", "add", "origin", "https://example.org/org/new")
		git(
			"-c",
			"user.name=Test",
			"-c",
			"user.email=test@example.org",
			"-c",
			"commit.gpgsign=false",
			"commit",
			"--allow-empty",
			"-m",
			"new",
		)
		head := git("rev-parse", "HEAD")
		// The replacement has a different object at the exact name from the journal.
		git("update-ref", "refs/compozy/delegations/"+e.progress.MessageID+"/"+original, head)
		ws.err = workspace.ErrWorkspaceNotFound
		if _, err := target.Handle(ctx, owner, cancelOp, call, nil); err != nil {
			t.Fatal(err)
		}
		if refs := git("for-each-ref", "--format=%(objectname)", "refs/compozy/"); refs != head {
			t.Fatal(refs)
		}
	})
	for _, remount := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should try a missing repository at expiry with remount=%t (UT-046)", remount),
			func(t *testing.T) {
				t.Parallel()
				target, owner, call := testTarget(t)
				trees, ws, git := pinRepository(t)
				target.Trees = trees
				ctx := t.Context()
				now := time.Now().UTC()
				target.Now = func() time.Time { return now }
				head := git("rev-parse", "HEAD")
				call.Admission.Request.Head, call.Admission.Request.Pack.Commit = head, head
				e := preparedEntry(t, target, owner, call)
				e.progress.Child, e.progress.Path, e.progress.PinRoot = true, ws.root, ws.root
				e.progress.PinRepository = "old-device:old-inode"
				if err := trees.PinSubagentCommit(ctx, ws.root, e.progress.MessageID, head); err != nil {
					t.Fatal(err)
				}
				e.row.ResultJSON = "{}"
				if err := target.save(ctx, e, settled, false); err != nil {
					t.Fatal(err)
				}
				offline := ws.root + "-offline"
				if err := os.Rename(ws.root, offline); err != nil {
					t.Fatal(err)
				}
				if !remount {
					if err := os.Mkdir(ws.root, 0700); err != nil {
						t.Fatal(err)
					}
				}
				call.Received = []string{bundlePart}
				if _, err := target.Handle(ctx, owner, closeOp, call, nil); err != nil {
					t.Fatal(err)
				}
				saved, err := target.load(ctx, "source", call.ID)
				if err != nil || saved.row.Phase != closed || saved.progress.PinsReleased {
					t.Fatal(saved, err)
				}
				if remount {
					if err := os.Rename(offline, ws.root); err != nil {
						t.Fatal(err)
					}
				}
				now = now.Add(retentionPeriod + time.Second)
				if err := target.retention(ctx, slog.Default()); err != nil {
					t.Fatal(err)
				}
				if _, err := target.load(ctx, "source", call.ID); !errors.Is(err, store.ErrDelegationNotFound) {
					t.Fatal(err)
				}
				if _, err := os.Stat(target.directory(e)); !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				if remount && git("for-each-ref", "refs/compozy/") != "" {
					t.Fatal("retained pins after remount")
				}
			},
		)
	}
	for _, when := range []string{"before", "after"} {
		t.Run("Should retire a project removed "+when+" close", func(t *testing.T) {
			t.Parallel()
			target, owner, call := testTarget(t)
			trees, ws, git := pinRepository(t)
			target.Trees = trees
			ctx := t.Context()
			now := time.Now().UTC()
			target.Now = func() time.Time { return now }
			e := preparedEntry(t, target, owner, call)
			e.progress.Child, e.progress.Path, e.progress.PinRoot = true, ws.root, ws.root
			e.progress.PinRepository = "previous-device:inode"
			if err := trees.PinSubagentCommit(
				ctx,
				ws.root,
				e.progress.MessageID,
				git("rev-parse", "HEAD"),
			); err != nil {
				t.Fatal(err)
			}
			e.row.ResultJSON = "{}"
			if err := target.save(ctx, e, settled, false); err != nil {
				t.Fatal(err)
			}
			if when == "before" {
				ws.err = workspace.ErrWorkspaceNotFound
			}
			call.Received = []string{bundlePart}
			if _, err := target.Handle(ctx, owner, closeOp, call, nil); err != nil {
				t.Fatal(err)
			}
			ws.err = workspace.ErrWorkspaceNotFound
			saved, err := target.load(ctx, "source", call.ID)
			if err != nil || !saved.progress.PinsReleased || git("for-each-ref", "refs/compozy/") != "" {
				t.Fatal(saved, err)
			}
			now = now.Add(retentionPeriod + time.Second)
			if err := target.retention(ctx, slog.Default()); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(target.directory(e)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			if _, err := target.load(ctx, "source", call.ID); !errors.Is(err, store.ErrDelegationNotFound) {
				t.Fatal(err)
			}
		})
	}
	target, owner, call := testTarget(t)
	ctx := t.Context()
	now := time.Now().UTC()
	target.Now = func() time.Time { return now }
	e := preparedEntry(t, target, owner, call)
	if err := target.freeze(ctx, e, Result{Status: store.SubagentStatusCompleted}); err != nil {
		t.Fatal(err)
	}
	dir := target.directory(e)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".incoming-1", "files.part"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := target.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".incoming-1")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("interrupted upload: %v", err)
	}
	bad := e.row
	bad.DelegationID = "bad"
	bad.Phase = closed
	bad.ProgressJSON = "{"
	if err := target.DB.InsertTargetDelegation(ctx, &bad); err != nil {
		t.Fatal(err)
	}
	now = now.Add(30 * 24 * time.Hour)
	target.AccountLink = func(context.Context, string) error { return computers.ErrOffline }
	if err := target.retention(ctx, slog.Default()); err != nil {
		t.Fatal(err)
	}
	row, err := target.DB.TargetDelegation(ctx, "source", call.ID)
	if err != nil || row.SourceUnlinkedAt != "" {
		t.Fatalf("offline: %+v %v", row, err)
	}
	target.AccountLink = func(context.Context, string) error { return computers.ErrNotFound }
	if err := target.retention(ctx, slog.Default()); err != nil {
		t.Fatal(err)
	}
	now = now.Add(14*24*time.Hour - time.Second)
	if err := target.retention(ctx, slog.Default()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "files.part")); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	if err := target.retention(ctx, slog.Default()); err != nil {
		t.Fatal(err)
	}
	if _, err := target.DB.TargetDelegation(ctx, "source", call.ID); !errors.Is(err, store.ErrDelegationNotFound) {
		t.Fatalf("expired row: %v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired parts: %v", err)
	}
	if _, err := target.DB.TargetDelegation(ctx, "source", bad.DelegationID); err != nil {
		t.Fatalf("lost cleanup owner: %v", err)
	}
}

func TestTargetReturn(t *testing.T) {
	t.Parallel()
	t.Run("Should abort the stream when a snapshot ends before its signed size", func(t *testing.T) {
		t.Parallel()
		defer func() {
			if got := recover(); got != http.ErrAbortHandler {
				t.Fatalf("expected an HTTP abort, got %v", got)
			}
		}()
		writeExportFrame(io.Discard, []byte("{}"), &Part{Size: 8}, bytes.NewBufferString("short"))
	})
	t.Run("Should refuse an export outside the source directory", func(t *testing.T) {
		t.Parallel()
		target, owner, _ := testTarget(t)
		peer := &Peer{Target: target}
		path := filepath.Join(target.Home, "delegations", "other", "snapshot")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("private"), 0600); err != nil {
			t.Fatal(err)
		}
		file, err := peer.openExport(owner.ComputerID, path)
		if err == nil {
			t.Fatalf("unexpected open: %v", file.Close())
		}
		if !errors.Is(err, os.ErrPermission) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	target, caller, call := testTarget(t)
	e := preparedEntry(t, target, caller, call)
	ctx := t.Context()
	if err := target.freeze(ctx, e, Result{Text: "answer", Status: store.SubagentStatusCompleted}); err != nil {
		t.Fatal(err)
	}
	call.Export = factsPart
	first, err := target.Handle(ctx, caller, exportOp, call, nil)
	if err != nil || first.Part == nil || first.Part.Digest != digest([]byte(first.body)) {
		t.Fatalf("facts: %+v %v", first, err)
	}
	dir := filepath.Join(target.directory(e), outputDir)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{bundlePart, filesPart} {
		if err := os.WriteFile(filepath.Join(dir, part), []byte("snapshot"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	call.Received = []string{factsPart, bundlePart}
	for range 2 {
		if _, err := target.Handle(ctx, caller, closeOp, call, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, bundlePart)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("received bundle: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, filesPart)); err != nil {
		t.Fatal(err)
	}
	again, err := target.Handle(ctx, caller, exportOp, call, nil)
	if err != nil || again.body != first.body {
		t.Fatalf("changed facts: %v", err)
	}
	caller.ComputerID = "unrelated"
	if _, err := target.Handle(ctx, caller, exportOp, call, nil); !errors.Is(err, store.ErrDelegationNotFound) {
		t.Fatalf("other owner: %v", err)
	}
}
