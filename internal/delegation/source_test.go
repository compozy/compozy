package delegation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

type sendFunc func(context.Context, string, string, *Call, string) (Answer, error)

func (f sendFunc) Send(ctx context.Context, target, op string, c *Call, path string) (Answer, error) {
	return f(ctx, target, op, c, path)
}

func seedSource(t *testing.T, phase string) (*Source, *globaldb.GlobalDB) {
	t.Helper()
	return seedSourceRequest(t, phase, nil)
}

func seedSourceRequest(t *testing.T, phase string, request *sourceRequest) (*Source, *globaldb.GlobalDB) {
	t.Helper()
	return seedSourceWithID(t, phase, request, "first")
}

func seedSourceWithID(t *testing.T, phase string, request *sourceRequest, id string) (*Source, *globaldb.GlobalDB) {
	t.Helper()
	target, _, call := testTarget(t)
	call.ID = id
	db := target.DB.(*globaldb.GlobalDB)
	now := time.Now().UTC()
	ctx := t.Context()
	if err := db.InsertWorkspace(
		ctx,
		workspace.Workspace{ID: "project", Name: "project", RootDir: t.TempDir(), CreatedAt: now, UpdatedAt: now},
	); err != nil {
		t.Fatal(err)
	}
	if err := db.RegisterSession(
		ctx,
		&store.SessionInfo{
			ID:            "parent",
			WorkspaceID:   "project",
			ProfileID:     store.DefaultProfileID,
			AgentName:     "coder",
			Provider:      "claude",
			RuntimeStatus: store.SessionRuntimeUnbound,
			SessionType:   "user",
			State:         "stopped",
			CreatedAt:     now,
			UpdatedAt:     now,
		},
	); err != nil {
		t.Fatal(err)
	}
	r := store.SessionSubagent{ID: "sub", WorkspaceID: "project", ParentSessionID: "parent", ParentTurnID: "turn",
		Depth: 1, Origin: store.SubagentOriginDelegated, WakePolicy: store.SubagentWakePolicySettledOnly,
		RequestFingerprint: "original", IdempotencyKey: "same", PendingTask: new("task"), RemoteJSON: "{}"}
	at := timestamp(now)
	if phase == running {
		r.Status = store.SubagentStatusRunning
		r.StartedAt = &now
	}
	g, err := encode(&call.Admission.Grant)
	if err != nil {
		t.Fatal(err)
	}
	j := store.SourceDelegation{
		DelegationID:  call.ID,
		SubagentID:    r.ID,
		Attached:      1,
		ComputerID:    "target",
		Phase:         phase,
		CreatedAt:     at,
		UpdatedAt:     at,
		LastContactAt: at,
		GrantJSON:     g,
		RequestJSON:   "{}",
	}
	if request != nil {
		if err := place(&r, request, &request.Choice); err != nil {
			t.Fatal(err)
		}
		j.RequestJSON, err = encode(request)
		if err != nil {
			t.Fatal(err)
		}
		pack := request.Wire.Pack
		pack.Path = request.PackPath
		r.FilesJSON, err = encode(pack)
		if err != nil {
			t.Fatal(err)
		}
		r.Isolation = session.SubagentIsolationWorktree
	}
	if phase == starting || phase == running {
		j.StartSentAt = at
		r.RemoteJSON = `{"start":"unknown"}`
	}
	if _, _, err := db.ReserveRemoteSubagent(ctx, &r, &j); err != nil {
		t.Fatal(err)
	}
	return &Source{DB: db, Now: time.Now, Home: target.Home}, db
}

func TestSourceDispatch(t *testing.T) {
	t.Run("Should replace stale account and availability on a new revision (IT-005)", func(t *testing.T) {
		t.Parallel()
		s, db := seedSource(t, running)
		ctx := t.Context()
		row, err := db.AttachedDelegation(ctx, "sub")
		if err != nil {
			t.Fatal(err)
		}
		e, err := loadSend(row)
		if err != nil {
			t.Fatal(err)
		}
		for i, label := range []string{"A", "B", ""} {
			state := State{
				ID:           row.DelegationID,
				Phase:        running,
				Revision:     int64(i + 1),
				SessionID:    "child",
				AccountLabel: label,
			}
			if i == 0 {
				state.AbsentSkills = []string{"earlier"}
			} else {
				state.AbsentMCPServers = []string{"later"}
			}
			if err := s.apply(ctx, e, &state); err != nil {
				t.Fatal(err)
			}
			got, err := db.GetSubagentByID(ctx, "sub")
			var f RemoteFacts
			if err != nil || decode(got.RemoteJSON, &f) != nil || f.AccountLabel != label ||
				!slices.Equal(
					f.AbsentSkills,
					state.AbsentSkills,
				) || !slices.Equal(f.AbsentMCPServers, state.AbsentMCPServers) {
				t.Fatalf("account %q: %+v %v", label, f, err)
			}
		}
	})
	t.Run("Should preserve remote failure details at each step", sourceFailureDetails)
	t.Run("Should retry a named transfer when the directory is unavailable", retryNamedTransfer)
	t.Run("Should keep a lost connection offline after an earlier part arrives", lostTransferConnection)
	t.Run("Should keep provider text separate from a remote failure", sourceFailureReceipt)
	t.Run("Should retry locally with reduced access when reach changes before start (UT-050)", retryReach)
	t.Run("Should fail a named choice or invalid parent without another choice (UT-022)", rejectInvalidAuthority)
	t.Run("Should retain the original bytes after a failed transfer (UT-050)", retryTransfer)
	t.Run("Should try every candidate before a local queue or failure (UT-050)", retryAutomatic)
	t.Run("Should keep one local row and only retry cancellation after a restart (UT-050)", retryLocal)

	t.Parallel()
	t.Run("Should keep one identity through a lost start and concurrent recovery (UT-021, UT-046)", func(t *testing.T) {
		t.Parallel()
		s, db := seedSource(t, starting)
		ctx := t.Context()
		parent := allowTestParent(s)
		parent.info.EffectivePermissions = "deny-all"
		calls := 0
		s.Client = sendFunc(func(_ context.Context, target, op string, c *Call, _ string) (Answer, error) {
			if target != "target" {
				t.Errorf("unexpected target: %s", target)
			}
			if op == follow {
				if _, ok := c.Cursors["first"]; !ok {
					t.Error("missing original cursor")
				}
				state := State{ID: "first", Phase: reserved, Revision: 1}
				if calls > 0 {
					state = State{ID: "first", Phase: running, Revision: 3, SessionID: "child"}
				}
				return Answer{Changes: []State{state}}, nil
			}
			calls++
			if op != start || c.ID != "first" || c.Grant == nil || c.Grant.Level != config.PermissionModeDenyAll {
				t.Errorf("unexpected dispatch: %s %+v", op, c)
			}
			return Answer{}, context.DeadlineExceeded
		})
		if err := s.Dispatch(ctx, "sub"); err != nil {
			t.Fatal(err)
		}
		r, err := db.GetSubagentByID(ctx, "sub")
		var f RemoteFacts
		if err != nil || r.Status != store.SubagentStatusQueued || decode(r.RemoteJSON, &f) != nil ||
			f.Start != unknown {
			t.Fatalf("unknown: %+v %v", f, err)
		}
		parent.info.State = session.StateStopped
		var wg sync.WaitGroup
		for range 3 {
			wg.Go(func() {
				if err := s.Dispatch(ctx, "sub"); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		j, err := db.AttachedDelegation(ctx, "sub")
		if err != nil || j.Revision != 3 || j.Phase != running || calls != 1 {
			t.Fatalf("replay: %d %+v %v", calls, j, err)
		}
	})
	t.Run("Should restore contact when a pending hook denies the start after the parent stops", func(t *testing.T) {
		t.Parallel()
		for _, phase := range []string{reserved, received, closed} {
			t.Run(phase, func(t *testing.T) {
				s, db := seedSource(t, starting)
				parent := allowTestParent(s)
				now := time.Now().UTC().Add(time.Minute)
				s.Now = func() time.Time { return now }
				pending := true
				s.Client = sendFunc(func(_ context.Context, _, op string, _ *Call, _ string) (Answer, error) {
					if op == start && pending {
						pending = false
						return Answer{}, errPeerUnavailable
					}
					if op == cancelOp && phase != closed {
						return Answer{State: &State{ID: "first", Phase: closed}}, nil
					}
					if op != follow {
						t.Fatalf("unexpected %s", op)
					}
					if pending {
						return Answer{Changes: []State{{ID: "first", Phase: reserved, Revision: 1}}}, nil
					}
					state := State{
						ID:       "first",
						Phase:    phase,
						Revision: 2,
						Failure:  failure{code: spawnHookDenied}.payload(),
					}
					return Answer{Changes: []State{state}}, nil
				})
				ctx := t.Context()
				if err := s.Dispatch(ctx, "sub"); err != nil {
					t.Fatal(err)
				}
				r, err := db.GetSubagentByID(ctx, "sub")
				var f RemoteFacts
				if err != nil || pending || r.SettledAt != nil || decode(r.RemoteJSON, &f) != nil ||
					f.Connection != offline || f.LastContact != timestamp(now) {
					t.Fatalf("pending hook: %+v %v", f, err)
				}
				parent.info.State = session.StateStopped
				now = now.Add(5 * time.Second)
				if err := s.Dispatch(ctx, "sub"); err != nil {
					t.Fatal(err)
				}
				r, err = db.GetSubagentByID(ctx, "sub")
				if err != nil || r.Status != store.SubagentStatusFailed || decode(r.RemoteJSON, &f) != nil ||
					f.Failure == nil || f.Failure.Code != spawnHookDenied ||
					f.Connection != connected || f.LastContact != timestamp(now) {
					t.Fatalf("lost refusal: %+v %v", r, err)
				}
				if err := s.dispatch(t.Context(), "first"); err != nil {
					t.Fatal(err)
				}
				j, err := db.SourceDelegation(t.Context(), "first")
				if err != nil || j.Phase != closed || j.LastContactAt != timestamp(now) {
					t.Fatalf("cleanup: %+v %v", j, err)
				}
			})
		}
	})
	t.Run("Should keep an explicit stop when a hook refusal is saved (UT-020)", func(t *testing.T) {
		t.Parallel()
		s, db := seedSource(t, starting)
		ctx := t.Context()
		s.Client = sendFunc(func(_ context.Context, _, op string, c *Call, _ string) (Answer, error) {
			if op != cancelOp {
				t.Fatalf("unexpected operation %s", op)
			}
			return Answer{State: &State{ID: c.ID, Phase: closed, Revision: 3,
				Status: store.SubagentStatusCanceled, Failure: failure{code: spawnHookDenied}.payload()}}, nil
		})
		if err := s.Cancel(ctx, "sub", "stop"); err != nil {
			t.Fatal(err)
		}
		if err := s.Dispatch(ctx, "sub"); err != nil {
			t.Fatal(err)
		}
		r, err := db.GetSubagentByID(ctx, "sub")
		var f RemoteFacts
		if err != nil || r.Status != store.SubagentStatusCanceled || decode(r.RemoteJSON, &f) != nil ||
			f.Failure != nil ||
			f.Stop != confirmed {
			t.Fatalf("explicit stop: %+v %v", r, err)
		}
	})
	t.Run("Should cancel an unsent start after loss of reach (UT-022)", func(t *testing.T) {
		t.Parallel()
		s, db := seedSource(t, starting)
		allowTestParent(s)
		s.Reach = func(context.Context, *session.Info, string) bool { return false }
		cancels := 0
		s.Client = sendFunc(func(_ context.Context, _, op string, _ *Call, _ string) (Answer, error) {
			switch op {
			case follow:
				return Answer{Changes: []State{{ID: "first", Phase: received, Revision: 2}}}, nil
			case cancelOp:
				cancels++
				if cancels == 1 {
					return Answer{}, computers.ErrOffline
				}
				return Answer{State: &State{ID: "first", Phase: closed, Revision: 3}}, nil
			default:
				t.Fatalf("unexpected %s", op)
				return Answer{}, errInvalid
			}
		})
		ctx := t.Context()
		if err := s.Dispatch(ctx, "sub"); err != nil {
			t.Fatal(err)
		}
		j, err := db.AttachedDelegation(ctx, "sub")
		if err != nil || j.Phase != starting || j.CancelRequestedAt != "" || j.CancelReason != notPermitted {
			t.Fatalf("lost cancel intent: %+v %v", j, err)
		}
		restarted := &Source{Client: s.Client, DB: db, Now: s.Now}
		if err := restarted.Dispatch(ctx, "sub"); err != nil {
			t.Fatal(err)
		}
		r, err := db.GetSubagentByID(ctx, "sub")
		var f RemoteFacts
		if err != nil || cancels != 2 || r.Status != store.SubagentStatusFailed ||
			r.Delivery != store.SubagentDeliveryPending ||
			decode(r.RemoteJSON, &f) != nil ||
			f.Failure == nil ||
			f.Failure.Code != notPermitted {
			t.Fatalf("unexpected settlement: %+v %v", r, err)
		}
	})
	t.Run("Should return a late start after loss of reach (UT-022, UT-046)", lateStartAfterRevocation)
	t.Run("Should interrupt a missing start without another admission (UT-021)", func(t *testing.T) {
		t.Parallel()
		s, db := seedSource(t, starting)
		s.Client = sendFunc(func(context.Context, string, string, *Call, string) (Answer, error) {
			return Answer{}, store.ErrDelegationNotFound
		})
		if err := s.Dispatch(t.Context(), "sub"); err != nil {
			t.Fatal(err)
		}
		r, err := db.GetSubagentByID(t.Context(), "sub")
		if err != nil || r.Status != store.SubagentStatusInterrupted || r.Delivery != store.SubagentDeliveryPending {
			t.Fatalf("missing: %s %v", r.Status, err)
		}
	})
	t.Run("Should ignore older revisions and distinguish removal from silence (UT-019, UT-045)", func(t *testing.T) {
		t.Parallel()
		s, db := seedSource(t, running)
		ctx := t.Context()
		for _, revision := range []int64{3, 2, 3, 0, -1, -2} {
			j, err := db.AttachedDelegation(ctx, "sub")
			if err != nil {
				t.Fatal(err)
			}
			s.Client = sendFunc(func(_ context.Context, _, op string, c *Call, _ string) (Answer, error) {
				if op != follow || c.Cursors["first"] != j.Revision {
					t.Fatal("wrong cursor")
				}
				switch revision {
				case 0:
					return Answer{}, nil
				case -1:
					return Answer{}, computers.ErrOffline
				case -2:
					return Answer{}, computers.ErrNotFound
				}
				return Answer{Changes: []State{{ID: "first", Revision: revision, Phase: running}}}, nil
			})
			if err := s.Follow(ctx, "target", []store.SourceDelegation{j}); err != nil {
				t.Fatal(err)
			}
			after, err := db.SourceDelegation(ctx, "first")
			if err != nil || after.Revision != 3 || revision == 0 && after.LastContactAt == j.LastContactAt {
				t.Fatalf("follow: %+v %v", after, err)
			}
			row, err := db.GetSubagentByID(ctx, "sub")
			if err != nil || revision == -2 && row.Status != store.SubagentStatusInterrupted ||
				revision != -2 && row.Status != store.SubagentStatusRunning {
				t.Fatalf("status: %s %v", row.Status, err)
			}
		}
	})
}

type blockedStartSave struct {
	Journals
	blocked, resume chan struct{}
}

func (b *blockedStartSave) SaveTargetDelegation(ctx context.Context, old, next *store.TargetDelegation) error {
	if old.Phase == reserved && next.Phase == starting {
		close(b.blocked)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-b.resume:
		}
	}
	return b.Journals.SaveTargetDelegation(ctx, old, next)
}

func lateStartAfterRevocation(t *testing.T) {
	t.Parallel()
	s, db := seedSource(t, starting)
	allowTestParent(s)
	s.Reach = func(context.Context, *session.Info, string) bool { return false }
	target, owner, call := testTarget(t)
	preparedEntry(t, target, owner, call)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	gate := &blockedStartSave{Journals: target.DB, blocked: make(chan struct{}), resume: make(chan struct{})}
	target.DB = gate
	call.Grant = &call.Admission.Grant
	done := make(chan error, 1)
	go func() {
		_, err := target.Handle(ctx, owner, start, call, nil)
		done <- err
	}()
	select {
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case err := <-done:
		t.Fatalf("start ended before the journal write: %v", err)
	case <-gate.blocked:
	}
	s.Client = sendFunc(func(ctx context.Context, _, op string, c *Call, path string) (Answer, error) {
		if op == cancelOp {
			row, err := db.AttachedDelegation(ctx, "sub")
			if err != nil || row.CancelRequestedAt != "" || row.Phase != starting {
				t.Fatalf("premature settlement: %+v %v", row, err)
			}
			close(gate.resume)
		}
		answer, err := target.Handle(ctx, owner, op, c, nil)
		if op == exportOp && err == nil {
			err = os.WriteFile(path, []byte(answer.body), 0600)
		}
		return answer, err
	})
	if err := s.Dispatch(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	row, err := db.AttachedDelegation(ctx, "sub")
	if err != nil || row.Phase != returning || row.CancelRequestedAt != "" {
		t.Fatalf("lost late start: %+v %v", row, err)
	}
	if err := s.Dispatch(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	r, err := db.GetSubagentByID(ctx, "sub")
	if err != nil || r.Status != store.SubagentStatusCanceled || r.Delivery != store.SubagentDeliveryPending ||
		r.Result == nil {
		t.Fatalf("lost target result: %+v %v", r, err)
	}
	got, err := target.DB.TargetDelegation(ctx, string(owner.ComputerID), call.ID)
	if err != nil || got.Phase != closed || got.RequestJSON == "" {
		t.Fatalf("unconfirmed target: %+v %v", got, err)
	}
}

func TestSourceGrant(t *testing.T) {
	t.Parallel()
	t.Run("Should reject invalid authority before automatic placement", func(t *testing.T) {
		t.Parallel()
		s := &Source{Parents: &grantParent{session.Info{ID: "parent", State: session.StateActive}},
			Reach: func(context.Context, *session.Info, string) bool { return true }}
		row := &store.SessionSubagent{ParentSessionID: "parent"}
		to := &session.RemoteTarget{Request: session.SubagentRequest{Isolation: session.SubagentIsolationWorktree}}
		if _, err := s.Plan(t.Context(), row, to); !errors.Is(err, errDenied) || row.PlacementJSON != "" {
			t.Fatalf("unexpected local fallback: %s %v", row.PlacementJSON, err)
		}
	})
	_, _, call := testTarget(t)
	grant := call.Admission.Grant
	grant.Tools = Bound{Mode: store.PermissionInherit, Names: []string{"read"}}
	req := session.SubagentRequest{
		Narrowing: &session.SubagentPermissionNarrowing{Skills: []string{}, MCPServers: []string{"linear"}},
	}
	if err := grant.restrict(&req); err != nil {
		t.Fatal(err)
	}
	if grant.Tools.Mode != store.PermissionInherit || grant.Skills.Mode != store.PermissionList ||
		len(grant.Skills.Names) != 0 ||
		grant.MCPServers.Mode != store.PermissionList {
		t.Fatalf("UT-044: %+v", grant)
	}
	current := grant
	current.Level = config.PermissionModeDenyAll
	current.Tools.Names = nil
	if err := grant.narrow(&current); err != nil || grant.Level != current.Level || len(grant.Tools.Names) > 0 {
		t.Fatalf("UT-022: %+v %v", grant, err)
	}
	current.MCPServers.Names = nil
	if err := grant.narrow(&current); !errors.Is(err, errDenied) {
		t.Fatal(err)
	}
}

func TestLocalConstraint(t *testing.T) {
	t.Parallel()
	t.Run("Should keep unusable origins local only for automatic choices (UT-016)", unusableOrigins)
	t.Run("Should propagate unrelated failures and context cancellation", func(t *testing.T) {
		t.Parallel()
		req := session.SubagentRequest{Computer: "auto", Isolation: session.SubagentIsolationWorktree}
		for _, cause := range []error{store.ErrDelegationConflict, worktree.ErrRefInvalid,
			originConstraint("", context.Canceled), errors.Join(errCheckoutLocal, context.DeadlineExceeded)} {
			p, err := LocalConstraint(&req, "", false, false, false, cause)
			if !errors.Is(err, cause) || p.Reason != "" {
				t.Fatalf("unexpected fallback for %v: %+v %v", cause, p, err)
			}
		}
	})
	for _, tc := range []struct {
		computer, isolation      string
		remote, checkIn, folders bool
		git                      error
		reason, cause, code      string
	}{
		{reason: "shared_checkout"},
		{computer: "local", reason: Named},
		{computer: "target", code: "computer_requires_worktree"},
		{computer: "target", remote: true, code: "computer_not_transitive"},
		{computer: "auto", remote: true, reason: "not_permitted"},
		{isolation: "worktree", checkIn: true, reason: "not_permitted"},
		{isolation: "worktree", folders: true, reason: "not_permitted"},
		{isolation: "worktree", git: worktree.ErrMoveNoOrigin, reason: "local_checkout_state", cause: "no_origin"},
		{isolation: "worktree", git: worktree.ErrMoveOperationInProgress,
			reason: "local_checkout_state", cause: "operation_in_progress"},
		{isolation: "worktree", git: worktree.ErrMoveLFSUnpushed, reason: "local_checkout_state", cause: "lfs_changes"},
		{isolation: "worktree", git: worktree.ErrSubagentSubmodule,
			reason: "local_checkout_state", cause: "submodule_changes"},
		{isolation: "worktree", git: errors.Join(errCheckoutLocal, worktree.ErrStatusUnreadable), reason: "local_resource"},
		{isolation: "worktree", computer: "auto"},
	} {
		got, err := LocalConstraint(
			&session.SubagentRequest{Computer: tc.computer, Isolation: tc.isolation},
			"lab",
			tc.remote,
			tc.checkIn,
			tc.folders,
			tc.git,
		)
		if got.Reason != tc.reason || got.Cause != tc.cause || (err != nil) != (tc.code != "") ||
			err != nil && err.Error() != tc.code {
			t.Fatalf("UT-016: %+v: %+v %v", tc, got, err)
		}
	}
}

func unusableOrigins(t *testing.T) {
	t.Parallel()
	for _, cause := range []error{
		&worktree.ErrMoveOriginTransportUnsupported{Scheme: "file"},
		&worktree.ErrMoveOriginTransportUnsupported{Scheme: "http"},
		originConstraint(worktree.NormalizeRepoKey("https://example.org/repo.git")),
		originConstraint("", nil),
	} {
		for _, computer := range []string{"", "auto", "target"} {
			req := session.SubagentRequest{Computer: computer, Isolation: session.SubagentIsolationWorktree}
			p, err := LocalConstraint(&req, "lab", false, false, false, cause)
			if p.Reason != "local_checkout_state" || p.Cause != "no_origin" {
				t.Fatalf("origin %v, computer %q: %+v", cause, computer, p)
			}
			if computer == "target" {
				refusal, ok := errors.AsType[*Refusal](err)
				if !ok || refusal.Code != notReady || refusal.State != p.Cause {
					t.Fatalf("named computer: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestDurableRemoteStop(t *testing.T) {
	t.Parallel()
	t.Run("Should commit a stop before an interrupted sender returns (UT-046)", func(t *testing.T) {
		t.Parallel()
		s, db := seedSource(t, starting)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		row, err := db.AttachedDelegation(ctx, "sub")
		if err != nil {
			t.Fatal(err)
		}
		e, err := loadSend(row)
		if err != nil {
			t.Fatal(err)
		}
		admitted := make(chan struct{})
		resume := make(chan struct{})
		s.Client = sendFunc(func(send context.Context, _, op string, _ *Call, _ string) (Answer, error) {
			if op != start {
				return Answer{}, errInvalid
			}
			close(admitted)
			select {
			case <-resume:
				return Answer{}, send.Err()
			case <-ctx.Done():
				return Answer{}, ctx.Err()
			}
		})
		result := make(chan error, 1)
		go func() { _, err := s.sendStart(ctx, e); result <- err }()
		select {
		case <-admitted:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if err := s.Cancel(ctx, "sub", "stop"); err != nil {
			t.Fatal(err)
		}
		current, err := db.AttachedDelegation(ctx, "sub")
		if err != nil || current.CancelRequestedAt == "" {
			t.Fatalf("stop not stored: %+v %v", current, err)
		}
		close(resume)
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("sender: %v", err)
		}
		if _, err := s.sendStart(ctx, e); !errors.Is(err, store.ErrDelegationConflict) {
			t.Fatalf("stale intent: %v", err)
		}
	})
	t.Run("Should retain a stop offline and preserve an earlier result (UT-020)", func(t *testing.T) {
		t.Parallel()
		s, db := seedSource(t, running)
		ctx := t.Context()
		tries := 0
		s.Client = sendFunc(func(_ context.Context, _, op string, c *Call, _ string) (Answer, error) {
			tries++
			if op != cancelOp || c.ID != "first" {
				t.Fatalf("unexpected operation %s on %s", op, c.ID)
			}
			if tries == 1 {
				return Answer{}, computers.ErrOffline
			}
			return Answer{
				State: &State{ID: c.ID, Revision: 4, Phase: settled, Status: store.SubagentStatusCompleted},
			}, nil
		})
		if err := s.Cancel(ctx, "sub", "stop"); err != nil {
			t.Fatal(err)
		}
		if err := s.Dispatch(ctx, "sub"); err != nil {
			t.Fatal(err)
		}
		r, err := db.GetSubagentByID(ctx, "sub")
		var f RemoteFacts
		if err != nil || r.Status != store.SubagentStatusRunning || decode(r.RemoteJSON, &f) != nil ||
			f.Stop != "requested" ||
			f.Connection != offline {
			t.Fatalf("stop: %+v %v", f, err)
		}
		restarted := &Source{DB: db, Client: s.Client, Now: time.Now}
		if err := restarted.Dispatch(ctx, "sub"); err != nil {
			t.Fatal(err)
		}
		j, err := db.AttachedDelegation(ctx, "sub")
		var result State
		if err != nil || j.Phase != returning || decode(j.ReturnJSON, &result) != nil ||
			result.Status != store.SubagentStatusCompleted ||
			tries != 2 {
			t.Fatalf("result: %+v %v", result, err)
		}
	})
	t.Run("Should send only a cancel after deletion (UT-020, UT-054)", func(t *testing.T) {
		t.Parallel()
		s, db := seedSource(t, starting)
		ctx := t.Context()
		if err := db.DeleteSubagent(ctx, "project", "sub"); err != nil {
			t.Fatal(err)
		}
		calls := 0
		s.Client = sendFunc(func(_ context.Context, _, op string, c *Call, _ string) (Answer, error) {
			calls++
			if op != cancelOp || c.ID != "first" {
				t.Fatalf("unexpected %s on %s", op, c.ID)
			}
			return Answer{State: &State{ID: c.ID, Phase: closed, Status: store.SubagentStatusCanceled}}, nil
		})
		for range 2 {
			if err := s.dispatch(ctx, "first"); err != nil {
				t.Fatal(err)
			}
		}
		j, err := db.SourceDelegation(ctx, "first")
		if err != nil || j.Attached != 0 || j.Phase != closed || calls != 1 {
			t.Fatalf("deleted: %+v %v", j, err)
		}
	})
}

type grantParent struct{ info session.Info }

func (p *grantParent) StoredStatus(context.Context, string) (*session.Info, error) {
	return &p.info, nil
}
func (*grantParent) EffectiveMCPAuthority(context.Context, string) (store.SessionPermissionPolicy, error) {
	return store.SessionPermissionPolicy{
		MCPServers:         []string{"linear"},
		WorkspacePathsMode: store.PermissionInherit,
	}, nil
}

type pinWorkspace struct {
	worktree.WorkspaceResolver
	root string
	err  error
}

func (w *pinWorkspace) ResolveWorktreeWorkspace(context.Context, string, string) (worktree.Workspace, error) {
	if w.err != nil {
		return worktree.Workspace{}, w.err
	}
	return worktree.Workspace{ID: "project", Root: w.root}, nil
}

func pinRepository(t *testing.T) (*worktree.Service, *pinWorkspace, func(...string) string) {
	t.Helper()
	ws := &pinWorkspace{root: t.TempDir()}
	runner, err := worktree.NewRealGitRunner(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		out, stderr, err := runner.Run(t.Context(), ws.root, args...)
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, stderr)
		}
		return strings.TrimSpace(string(out))
	}
	git("init")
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
		"base",
	)
	trees := worktree.NewService(
		nil,
		runner,
		worktree.WithWorkspaceResolver(ws),
		worktree.WithMoveLoopbackHTTPForTests(),
	)
	t.Cleanup(trees.Close)
	return trees, ws, git
}

func TestSourceRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should release only pins without a committed reservation", func(t *testing.T) {
		t.Parallel()
		const live = "del-ABCDEFGHIJKLMNOPQRSTUVWXYZ"
		const interrupted = "del-BCDEFGHIJKLMNOPQRSTUVWXYZA"
		s, _ := seedSourceWithID(t, starting, nil, live)
		trees, ws, git := pinRepository(t)
		s.Trees = trees
		ctx := t.Context()
		head := git("rev-parse", "HEAD")
		for _, id := range []string{interrupted, live} {
			if err := s.trackInputPin(id, ws.root); err != nil {
				t.Fatal(err)
			}
			if err := trees.PinSubagentCommit(ctx, ws.root, id, head); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.Recover(ctx, slog.Default()); err != nil {
			t.Fatal(err)
		}
		if refs := git(
			"for-each-ref",
			"--format=%(refname)",
			"refs/compozy/",
		); refs != "refs/compozy/delegations/"+live+"/"+head {
			t.Fatal(refs)
		}
		if _, err := os.Stat(filepath.Join(s.Home, inputStageRoot, interrupted)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	})
	t.Run("Should close removed attempts and a detached cancel (UT-020)", func(t *testing.T) {
		t.Parallel()
		s, db := seedSource(t, starting)
		ctx := t.Context()
		row, err := db.AttachedDelegation(ctx, "sub")
		if err != nil {
			t.Fatal(err)
		}
		next := row
		next.AttemptsJSON = `[{"Computer":"old","Pending":true}]`
		if err := db.SaveSourceDelegation(ctx, &row, &next, nil); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteSubagent(ctx, "project", "sub"); err != nil {
			t.Fatal(err)
		}
		calls := 0
		s.Client = sendFunc(func(_ context.Context, _, op string, _ *Call, _ string) (Answer, error) {
			calls++
			if op != cancelOp {
				t.Fatal(op)
			}
			return Answer{}, computers.ErrNotFound
		})
		if err := s.dispatch(ctx, "first"); err != nil {
			t.Fatal(err)
		}
		got, err := db.SourceDelegation(ctx, "first")
		if err != nil || got.Phase != closed || calls != 2 {
			t.Fatalf("removed: %s %d %v", got.Phase, calls, err)
		}
	})
	t.Run("Should retry an uncertain admission once across a restart (UT-050)", func(t *testing.T) {
		t.Parallel()
		s, db := seedSource(t, admitting)
		parent := &grantParent{
			session.Info{
				Name:                 "Original review",
				ID:                   "parent",
				AgentName:            "coder",
				ProfileID:            "default",
				WorkspaceID:          "source-project",
				State:                session.StateActive,
				EffectivePermissions: "approve-all",
			},
		}
		s.Parents = parent
		s.Reach = func(context.Context, *session.Info, string) bool { return true }
		ctx := t.Context()
		grant, _, err := s.parentGrant(ctx, "parent")
		if err != nil || grant.Title != parent.info.Name {
			t.Fatalf("parent title: %q, %v", grant.Title, err)
		}
		row, err := db.AttachedDelegation(ctx, "sub")
		if err != nil {
			t.Fatal(err)
		}
		next := row
		next.GrantJSON, err = encode(&grant)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SaveSourceDelegation(ctx, &row, &next, nil); err != nil {
			t.Fatal(err)
		}
		calls := 0
		s.Client = sendFunc(func(_ context.Context, target, op string, c *Call, _ string) (Answer, error) {
			calls++
			if target != "target" || op != admit || c.ID != "first" || c.Admission.Grant.Title != grant.Title {
				t.Fatal("changed admission")
			}
			return Answer{}, computers.ErrOffline
		})
		if err := s.Dispatch(ctx, "sub"); !errors.Is(err, computers.ErrOffline) {
			t.Fatal(err)
		}
		j, err := db.SourceDelegation(ctx, "first")
		if err != nil {
			t.Fatal(err)
		}
		e, err := loadSend(j)
		if err != nil || e.transfer.Unanswered != 1 {
			t.Fatalf("lost retry: %+v %v", e, err)
		}
		parent.info.Name = "Renamed review"
		restarted := &Source{DB: db, Parents: s.Parents, Client: s.Client, Reach: s.Reach, Now: time.Now}
		if err := restarted.admit(ctx, e); err != nil {
			t.Fatal(err)
		}
		if e.row.Attached != 0 || !e.pending() || calls != 2 {
			t.Fatalf("retry: %+v %d", e, calls)
		}
	})
	t.Run("Should abort a payload and deliver the stored cancel (UT-020, UT-046)", func(t *testing.T) {
		t.Parallel()
		s, db := seedSource(t, sending)
		allowTestParent(s)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		row, err := db.AttachedDelegation(ctx, "sub")
		if err != nil {
			t.Fatal(err)
		}
		next := row
		next.BundleJSON = `{"Prepared":{},"Bundle":{"Path":"bundle","SHA256":"digest","Size":10}}`
		if err := db.SaveSourceDelegation(ctx, &row, &next, nil); err != nil {
			t.Fatal(err)
		}
		upload := make(chan struct{})
		result := make(chan error, 1)
		s.Client = sendFunc(func(ctx context.Context, _, op string, c *Call, _ string) (Answer, error) {
			switch op {
			case payload:
				close(upload)
				<-ctx.Done()
				return Answer{}, ctx.Err()
			case cancelOp:
				return Answer{State: &State{ID: c.ID, Phase: closed}}, nil
			default:
				return Answer{}, errInvalid
			}
		})
		go func() { result <- s.Dispatch(ctx, "sub") }()
		select {
		case <-upload:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if err := s.Cancel(ctx, "sub", "stop"); err != nil {
			t.Fatal(err)
		}
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		got, err := db.SourceDelegation(ctx, "first")
		if err != nil || got.Phase != closed || got.StartSentAt != "" {
			t.Fatalf("stop: %+v %v", got, err)
		}
	})
}

func TestFollowMembership(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	started := make(chan context.Context, 2)
	s := &Source{
		Now: time.Now,
		Client: sendFunc(func(child context.Context, _, _ string, _ *Call, _ string) (Answer, error) {
			started <- child
			<-child.Done()
			return Answer{}, child.Err()
		}),
	}
	pages := map[string]page{}
	rows := map[string][]store.SourceDelegation{
		"target": {{DelegationID: "one", ComputerID: "target", Attached: 1, Phase: running}},
	}
	s.followGroups(ctx, &wg, slog.Default(), pages, rows)
	var original context.Context
	select {
	case original = <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	s.followGroups(ctx, &wg, slog.Default(), pages, rows)
	if original.Err() != nil {
		t.Fatal("unchanged cursors interrupted a follow")
	}
	rows["target"] = append(
		rows["target"],
		store.SourceDelegation{DelegationID: "two", ComputerID: "target", Attached: 1, Phase: running},
	)
	s.followGroups(ctx, &wg, slog.Default(), pages, rows)
	if !errors.Is(original.Err(), context.Canceled) {
		t.Fatal("a new child must interrupt the old follow")
	}
}

func retrySource(t *testing.T, choice string, ids ...string) (*Source, *globaldb.GlobalDB, *grantParent) {
	t.Helper()
	var candidates []computers.PlacementCandidate
	for i, id := range ids {
		preference := 100
		if id == string(computers.LocalID) {
			preference = 50
		}
		candidates = append(candidates, computers.PlacementCandidate{
			ComputerID: remoteproto.ComputerID(id), Name: fmt.Sprintf("peer-%d", i),
			WorkspaceID: "project", Preference: preference, Limit: 1,
		})
	}
	d, err := computers.SelectPlacement(candidates)
	if err != nil {
		t.Fatal(err)
	}
	in := t.TempDir()
	if err := os.WriteFile(filepath.Join(in, "notes"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	pack := worktree.FilePack{Commit: "head", Requested: true, Listed: []string{"notes"},
		Files: []worktree.PackedFile{{Path: "notes", Size: 8, Digest: digest([]byte("original"))}}}
	s, db := seedSourceRequest(
		t,
		admitting,
		&sourceRequest{Choice: d, PackPath: in, Local: session.SubagentCaller{SessionID: "parent"},
			Wire: Request{Choice: choice, Head: "head", Pack: pack}},
	)
	return s, db, allowTestParent(s)
}

func allowTestParent(s *Source) *grantParent {
	parent := &grantParent{session.Info{ID: "parent", WorkspaceID: "source-project", ProfileID: "default",
		AgentName: "coder", State: session.StateActive, EffectivePermissions: "approve-all"}}
	s.Parents = parent
	s.Reach = func(context.Context, *session.Info, string) bool { return true }
	return parent
}

type localQueue struct {
	session.RemoteRoster
	calls int
	mode  config.PermissionMode
}

func (q *localQueue) ScheduleLocal(
	_ context.Context,
	req session.SubagentRequest,
	id string,
	detach func() (*store.SessionSubagent, error),
) error {
	if req.BaseRef != "head" || id != "sub" {
		return errInvalid
	}
	q.calls++
	q.mode = req.PermissionMode
	row, err := detach()
	if err == nil && (row == nil || row.ID != id || row.RemoteJSON != "" || row.Status != store.SubagentStatusQueued) {
		return errInvalid
	}
	return err
}
func (*localQueue) RemoteChanged(context.Context, *store.SessionSubagent) {}

func retryAutomatic(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		ids            []string
		refusal, final string
	}{
		{"fourth", []string{"target", "b", "c", "d"}, "provider_unavailable", "d"},
		{"full", []string{"target", "b", "local"}, "automatic_limit_reached", "local"},
		{"none", []string{"target", "b"}, "provider_unavailable", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, db, _ := retrySource(t, Automatic, tc.ids...)
			q := &localQueue{}
			s.Roster = q
			s.Slots = limitedSourceSlots{}
			var attempts []string
			s.Client = sendFunc(func(ctx context.Context, id, op string, c *Call, path string) (Answer, error) {
				r, err := db.GetSubagentByID(ctx, "sub")
				if err != nil || r.Status != store.SubagentStatusQueued {
					t.Fatalf("early transition: %s %v", r.Status, err)
				}
				switch op {
				case admit:
					attempts = append(attempts, id)
					if c.Admission.Request.Head != "head" {
						t.Fatal("new starting commit")
					}
					if id != tc.final {
						return Answer{Refusal: tc.refusal}, nil
					}
				case prepare:
					return Answer{Prepared: &worktree.SubagentPreparation{}}, nil
				case payload:
					data, err := os.ReadFile(path)
					if err != nil || string(data) != "original" {
						t.Fatalf("changed bytes: %v", err)
					}
				case start:
					return Answer{State: &State{ID: c.ID, Phase: running, Revision: 1}}, nil
				default:
					t.Fatal(op)
				}
				return Answer{State: &State{ID: c.ID}}, nil
			})
			if err := s.Dispatch(t.Context(), "sub"); err != nil {
				t.Fatal(err)
			}
			r, err := db.GetSubagentByID(t.Context(), "sub")
			if err != nil {
				t.Fatal(err)
			}
			checkRetryResult(t, &r, tc.ids, tc.final, q.calls, attempts)
		})
	}
}

func checkRetryResult(
	t *testing.T,
	r *store.SessionSubagent,
	ids []string,
	final string,
	calls int,
	attempts []string,
) {
	t.Helper()
	want := ids
	switch final {
	case "local":
		want = ids[:2]
		var p store.ComputerPlacement
		if calls != 1 || r.RemoteJSON != "" || decode(r.PlacementJSON, &p) != nil || p.Reason != "all_full" {
			t.Fatal(r)
		}
	case "":
		var f RemoteFacts
		if decode(r.RemoteJSON, &f) != nil || f.Failure == nil || f.Failure.Code != noEligible ||
			r.Error == nil || !strings.Contains(*r.Error, f.Name) || !strings.Contains(*r.Error, "can run this project") ||
			r.Status != store.SubagentStatusFailed {
			t.Fatal(r)
		}
	default:
		if r.Status != store.SubagentStatusRunning {
			t.Fatal(r)
		}
	}
	if !slices.Equal(attempts, want) {
		t.Fatalf("attempts %v, want %v", attempts, want)
	}
}

type limitedSourceSlots struct{ Slots }

func (limitedSourceSlots) ReserveSlot(session.SlotRequest, int) (session.SlotGrant, error) {
	return session.SlotGrant{}, session.ErrAutomaticLimit
}

func retryReach(t *testing.T) {
	t.Parallel()
	s, db, parent := retrySource(t, Automatic, "target", "local")
	q := &localQueue{}
	s.Roster = q
	s.Slots = limitedSourceSlots{}
	reachable := true
	s.Reach = func(context.Context, *session.Info, string) bool { return reachable }
	var calls []string
	s.Client = sendFunc(func(_ context.Context, id, op string, c *Call, _ string) (Answer, error) {
		if id != "target" {
			t.Fatal(id)
		}
		calls = append(calls, op)
		switch op {
		case admit:
		case prepare:
			return Answer{Prepared: &worktree.SubagentPreparation{}}, nil
		case payload:
			parent.info.EffectivePermissions = string(config.PermissionModeApproveReads)
			reachable = false
		case cancelOp:
			return Answer{State: &State{ID: c.ID, Phase: closed}}, nil
		default:
			t.Fatal(op)
		}
		return Answer{State: &State{ID: c.ID}}, nil
	})
	if err := s.Dispatch(t.Context(), "sub"); err != nil {
		t.Fatal(err)
	}
	row, err := db.GetSubagentByID(t.Context(), "sub")
	if err != nil || row.Status != store.SubagentStatusQueued || row.RemoteJSON != "" ||
		q.calls != 1 || q.mode != config.PermissionModeApproveReads ||
		!slices.Equal(calls, []string{admit, prepare, payload, cancelOp}) {
		t.Fatalf("calls %v, queue %+v, row %+v, error %v", calls, q, row, err)
	}
	j, err := db.SourceDelegation(t.Context(), "first")
	if err != nil || j.Phase != closed || j.Attached != 0 || j.StartSentAt != "" {
		t.Fatal(j, err)
	}
}

func rejectInvalidAuthority(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{Named, "stopped", "invalid grant"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			choice := Automatic
			if scenario == Named {
				choice = Named
			}
			s, db, parent := retrySource(t, choice, "target", "local")
			switch scenario {
			case "stopped":
				parent.info.State = session.StateStopped
			case "invalid grant":
				parent.info.WorkspaceID = "another-project"
			}
			s.Reach = func(context.Context, *session.Info, string) bool { return false }
			q := &localQueue{}
			s.Roster = q
			s.Slots = limitedSourceSlots{}
			s.Client = sendFunc(func(_ context.Context, _, op string, c *Call, _ string) (Answer, error) {
				if op != cancelOp {
					t.Fatal(op)
				}
				return Answer{State: &State{ID: c.ID, Phase: closed}}, nil
			})
			if err := s.Dispatch(t.Context(), "sub"); err != nil {
				t.Fatal(err)
			}
			row, err := db.GetSubagentByID(t.Context(), "sub")
			var f RemoteFacts
			if err != nil || row.Status != store.SubagentStatusFailed || row.Error == nil ||
				*row.Error != "This session cannot run a subagent on peer-0." ||
				decode(row.RemoteJSON, &f) != nil || f.Failure == nil || f.Failure.Code != notPermitted ||
				q.calls != 0 {
				t.Fatal(row, err)
			}
		})
	}
}

func retryLocal(t *testing.T) {
	t.Parallel()
	s, db, _ := retrySource(t, Automatic, "target", "local")
	q := &localQueue{}
	s.Roster = q
	s.Slots = limitedSourceSlots{}
	ctx := t.Context()
	s.Client = sendFunc(func(_ context.Context, _, op string, c *Call, path string) (Answer, error) {
		switch op {
		case admit:
			return Answer{State: &State{ID: c.ID}}, nil
		case prepare:
			return Answer{Prepared: &worktree.SubagentPreparation{}}, nil
		case payload:
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "original" {
				t.Fatalf("payload: %s %v", data, err)
			}
		case cancelOp:
		default:
			t.Fatal(op)
		}
		return Answer{}, computers.ErrOffline
	})
	if err := s.Dispatch(ctx, "sub"); !errors.Is(err, computers.ErrRequestFailed) {
		t.Fatal(err)
	}
	r, err := db.GetSubagentByID(ctx, "sub")
	var pack worktree.FilePack
	if err != nil || q.calls != 1 || r.RemoteJSON != "" || r.Status != store.SubagentStatusQueued ||
		decode(r.FilesJSON, &pack) != nil || r.FileReturnJSON == "" {
		t.Fatalf("local row: %+v %v", r, err)
	}
	data, err := os.ReadFile(filepath.Join(pack.Path, "notes"))
	if err != nil || string(data) != "original" {
		t.Fatal("missing initial pack")
	}
	restarted := &Source{DB: db, Now: time.Now}
	calls := 0
	restarted.Client = sendFunc(func(_ context.Context, id, op string, c *Call, _ string) (Answer, error) {
		calls++
		if op != cancelOp || id != "target" {
			t.Fatal("restarted work")
		}
		return Answer{State: &State{ID: c.ID, Phase: closed}}, nil
	})
	for range 2 {
		if err := restarted.dispatch(ctx, "first"); err != nil {
			t.Fatal(err)
		}
	}
	j, err := db.SourceDelegation(ctx, "first")
	if err != nil || calls != 1 || j.Attached != 0 || j.Phase != closed || q.calls != 1 {
		t.Fatal(j, err)
	}
}

func retryTransfer(t *testing.T) {
	t.Parallel()
	s, db, _ := retrySource(t, Automatic, "target", "b")
	var sent []string
	canceled := false
	s.Client = sendFunc(func(ctx context.Context, id, op string, c *Call, path string) (Answer, error) {
		switch op {
		case admit:
			if c.Admission.Request.Head != "head" {
				t.Fatal("changed commit")
			}
		case prepare:
			return Answer{Prepared: &worktree.SubagentPreparation{}}, nil
		case payload:
			r, err := db.GetSubagentByID(ctx, "sub")
			if err != nil || r.Status != store.SubagentStatusQueued {
				t.Fatal(r, err)
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "original" {
				t.Fatalf("payload: %s %v", data, err)
			}
			sent = append(sent, id)
			if id == "target" {
				var pack worktree.FilePack
				if err := decode(r.FilesJSON, &pack); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(pack.Path, "notes"), []byte("edited"), 0600); err != nil {
					t.Fatal(err)
				}
				return Answer{}, computers.ErrOffline
			}
		case cancelOp:
			if id != "target" {
				t.Fatal(id)
			}
			canceled = true
			return Answer{State: &State{ID: c.ID, Phase: closed}}, nil
		case start:
			if id != "b" {
				t.Fatal(id)
			}
			return Answer{State: &State{ID: c.ID, Phase: running, Revision: 1}}, nil
		default:
			t.Fatal(op)
		}
		return Answer{State: &State{ID: c.ID}}, nil
	})
	if err := s.Dispatch(t.Context(), "sub"); err != nil {
		t.Fatal(err)
	}
	row, err := db.GetSubagentByID(t.Context(), "sub")
	if err != nil || row.Status != store.SubagentStatusRunning || !canceled ||
		!slices.Equal(sent, []string{"target", "b"}) {
		t.Fatalf("transfer: %v %v %+v %v", sent, canceled, row, err)
	}
}

func sourceFailureDetails(t *testing.T) {
	t.Parallel()
	t.Run("Should name the computer and keep the bundle size and limit", func(t *testing.T) {
		t.Parallel()
		f := RemoteFacts{Name: "lab"}
		row := store.SessionSubagent{}
		failure{code: tooLarge, large: &worktree.ErrCodeTooLarge{Size: 312 << 20, Limit: 200 << 20}}.record(&row, &f)
		const want = "The commits for lab need 312 MB and the limit is 200 MB (session.move.max_bundle_bytes)."
		if row.Error == nil || *row.Error != want || f.Failure == nil || f.Failure.Code != tooLarge ||
			f.Failure.Name != "" {
			t.Fatalf("row %+v, failure %+v", row, f.Failure)
		}
	})
	for _, tc := range []struct {
		op, code, name, item string
	}{
		{admit, "skill_unavailable", "review", "skill"},
		{prepare, "agent_unavailable", "reviewer", "agent"},
		{payload, "model_unavailable", "vendor/model", "model"},
		{start, "mcp_server_unavailable", "linear", "MCP server"},
		{start, spawnHookDenied, "", "spawn hook"},
	} {
		t.Run(tc.op, func(t *testing.T) {
			t.Parallel()
			s, db, _ := retrySource(t, Named, "target")
			now := time.Now().UTC().Add(time.Minute)
			s.Now = func() time.Time { return now }
			s.Client = sendFunc(func(_ context.Context, _, op string, c *Call, _ string) (Answer, error) {
				switch op {
				case tc.op:
					now = now.Add(time.Second)
					return Answer{Refusal: tc.code, Name: tc.name}, nil
				case cancelOp:
					return Answer{State: &State{ID: c.ID, Phase: closed}}, nil
				case prepare:
					return Answer{Prepared: &worktree.SubagentPreparation{}}, nil
				default:
					return Answer{State: &State{ID: c.ID}}, nil
				}
			})
			if err := s.Dispatch(t.Context(), "sub"); err != nil {
				t.Fatal(err)
			}
			r, err := db.GetSubagentByID(t.Context(), "sub")
			var f RemoteFacts
			want := fmt.Sprintf("The requested %s %s is unavailable on peer-0.", tc.item, tc.name)
			if tc.code == spawnHookDenied {
				want = "A spawn hook on peer-0 denied this subagent."
			}
			if err != nil || r.Error == nil || *r.Error != want || r.Status != store.SubagentStatusFailed {
				t.Fatalf("unexpected subagent %+v, error %v", r, err)
			}
			if decode(r.RemoteJSON, &f) != nil || f.Failure == nil ||
				f.Failure.Code != tc.code || f.Failure.Name != tc.name ||
				f.Connection != connected || f.LastContact != timestamp(now) {
				t.Fatalf("row %+v, failure %+v, error %v", r, f.Failure, err)
			}
		})
	}
}

func retryNamedTransfer(t *testing.T) {
	t.Parallel()
	s, db, _ := retrySource(t, Named, "target")
	unavailable := true
	s.Client = sendFunc(func(_ context.Context, _, op string, c *Call, _ string) (Answer, error) {
		switch op {
		case prepare:
			if unavailable {
				return Answer{}, errPeerUnavailable
			}
			return Answer{Prepared: &worktree.SubagentPreparation{}}, nil
		case start:
			return Answer{State: &State{ID: c.ID, Phase: running, Revision: 1}}, nil
		default:
			return Answer{State: &State{ID: c.ID}}, nil
		}
	})
	ctx := t.Context()
	if err := s.Dispatch(ctx, "sub"); !errors.Is(err, computers.ErrRequestFailed) {
		t.Fatal(err)
	}
	r, err := db.GetSubagentByID(ctx, "sub")
	if err != nil || r.SettledAt != nil || r.Error != nil || r.Status != store.SubagentStatusQueued {
		t.Fatal(r, err)
	}
	unavailable = false
	if err := s.Dispatch(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	r, err = db.GetSubagentByID(ctx, "sub")
	var f RemoteFacts
	if err != nil || r.Status != store.SubagentStatusRunning || decode(r.RemoteJSON, &f) != nil || f.Failure != nil {
		t.Fatal(r, err)
	}
}

func lostTransferConnection(t *testing.T) {
	t.Parallel()
	s, db, _ := retrySource(t, Named, "target")
	lost := errPeerUnavailable
	now := time.Now().UTC().Add(time.Minute)
	s.Now = func() time.Time { return now }
	s.Client = sendFunc(func(_ context.Context, _, op string, c *Call, _ string) (Answer, error) {
		switch {
		case op == prepare:
			return Answer{Prepared: &worktree.SubagentPreparation{}}, nil
		case op == payload && c.Part.Kind == filesPart:
			now = now.Add(time.Second)
			return Answer{}, lost
		case op == cancelOp:
			return Answer{State: &State{ID: c.ID, Phase: closed}}, nil
		default:
			return Answer{State: &State{ID: c.ID}}, nil
		}
	})
	ctx := t.Context()
	if err := s.Dispatch(ctx, "sub"); !errors.Is(err, computers.ErrRequestFailed) {
		t.Fatal(err)
	}
	row, err := db.SourceDelegation(ctx, "first")
	if err != nil {
		t.Fatal(err)
	}
	e, err := loadSend(row)
	if err != nil {
		t.Fatal(err)
	}
	// The bundle arrives before the connection ends.
	e.transfer.Bundle.SHA256 = "bundle"
	next := e.row
	if err := s.save(ctx, e, &next, nil); err != nil {
		t.Fatal(err)
	}
	lost = computers.ErrOffline
	bundleReply := timestamp(now)
	if err := s.Dispatch(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	r, err := db.GetSubagentByID(ctx, "sub")
	var f RemoteFacts
	if err != nil || r.Status != store.SubagentStatusFailed || decode(r.RemoteJSON, &f) != nil ||
		f.Failure == nil || f.Failure.Code != transferFailed || f.Connection != offline ||
		f.LastContact != bundleReply {
		t.Fatalf("lost transfer: %+v %+v %v", r, f, err)
	}
	row, err = db.SourceDelegation(ctx, "first")
	if err != nil || row.LastContactAt != bundleReply {
		t.Fatalf("last contact = %q, want %q: %v", row.LastContactAt, bundleReply, err)
	}
}

func sourceFailureReceipt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		code, name, message string
	}{
		{"", "", "The provider stopped."},
		{"agent_unavailable", "writer", "The requested agent writer is unavailable on peer-0."},
		{"skill_unavailable", "/private/workspace", "The requested skill is unavailable on peer-0."},
		{notReady, "dial tcp: private", "peer-0 is not ready to run this subagent."},
		{failedDelegation, "", "peer-0 could not run this subagent."},
	} {
		t.Run(tc.message, func(t *testing.T) {
			t.Parallel()
			s, db, _ := retrySource(t, Named, "target")
			ctx := t.Context()
			row, err := db.AttachedDelegation(ctx, "sub")
			if err != nil {
				t.Fatal(err)
			}
			e, err := loadSend(row)
			if err != nil {
				t.Fatal(err)
			}
			r := receipt{
				Failure: failure{code: tc.code, name: tc.name}.payload(),
				Result:  &Result{Status: store.SubagentStatusFailed, Error: "The provider stopped."},
			}
			if err := s.settleReturn(ctx, e, &r); err != nil {
				t.Fatal(err)
			}
			got, err := db.GetSubagentByID(ctx, "sub")
			var f RemoteFacts
			if err != nil || got.Error == nil || *got.Error != tc.message || decode(got.RemoteJSON, &f) != nil ||
				(f.Failure == nil) != (tc.code == "") || f.Failure != nil && f.Failure.Code != tc.code ||
				strings.Contains(got.RemoteJSON, "private") {
				t.Fatalf("row %+v, failure %+v, error %v", got, f.Failure, err)
			}
		})
	}
}
