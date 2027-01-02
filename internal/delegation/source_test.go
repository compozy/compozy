package delegation

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/config"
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
	target, _, call := testTarget(t)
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
	t.Parallel()
	t.Run("Should keep one identity through a lost start and concurrent recovery (UT-021, UT-046)", func(t *testing.T) {
		t.Parallel()
		s, db := seedSource(t, starting)
		ctx := t.Context()
		calls := 0
		s.Client = sendFunc(func(_ context.Context, target, op string, c *Call, _ string) (Answer, error) {
			calls++
			if target != "target" || c.ID != "first" || op != start {
				t.Errorf("unexpected dispatch: %s %s %s", target, op, c.ID)
			}
			if calls == 1 {
				return Answer{}, context.DeadlineExceeded
			}
			return Answer{State: &State{ID: c.ID, Phase: running, Revision: 3, SessionID: "child"}}, nil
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
		if err != nil || j.Revision != 3 || j.Phase != running || calls != 2 {
			t.Fatalf("replay: %d %+v %v", calls, j, err)
		}
	})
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

func TestSourceGrant(t *testing.T) {
	t.Parallel()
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

func TestDurableRemoteStop(t *testing.T) {
	t.Parallel()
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
func (*grantParent) RemoteChildDepth(context.Context, *session.Info) (int, error) { return 1, nil }

func TestSourceRecovery(t *testing.T) {
	t.Parallel()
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
		grant, _, err := s.currentGrant(ctx, "parent", "target")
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
