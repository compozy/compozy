//go:build integration

package delegation_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/delegation"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

type distributionParent struct{ root string }

func (p distributionParent) StoredStatus(context.Context, string) (*session.Info, error) {
	return &session.Info{ID: "parent", WorkspaceID: "project", Workspace: p.root, ProfileID: store.DefaultProfileID,
		AgentName: "coder", State: session.StateActive, EffectivePermissions: "approve-all"}, nil
}
func (distributionParent) EffectiveMCPAuthority(context.Context, string) (store.SessionPermissionPolicy, error) {
	return store.SessionPermissionPolicy{WorkspacePathsMode: store.PermissionInherit}, nil
}

type recursiveParent struct {
	distributionParent
	remote bool
}

func (p recursiveParent) StoredStatus(ctx context.Context, id string) (*session.Info, error) {
	info, err := p.distributionParent.StoredStatus(ctx, id)
	if err != nil {
		return nil, err
	}
	info.ID = id
	if id == "parent" {
		info.Type = session.SessionTypeSpawned
		info.Lineage = &store.SessionLineage{
			Kind:            store.LineageKindSpawn,
			SpawnRole:       store.SubagentSpawnRole,
			SpawnDepth:      1,
			ParentSessionID: "root",
			RootSessionID:   "root",
		}
	} else if p.remote {
		info.Type = session.SessionTypeSpawned
		info.Lineage = &store.SessionLineage{
			Kind:          store.LineageKindSpawn,
			SpawnRole:     store.SubagentSpawnRole,
			SpawnDepth:    1,
			RootSessionID: id,
		}
	}
	return info, nil
}

type autoPeers struct {
	link          *peerLink
	source        *delegation.Source
	local, remote *session.Manager
	git           func(string, ...string) string
	runner        *worktree.RealGitRunner
	head          string
}

func slotHost(t *testing.T, limit int, options ...session.Option) *session.Manager {
	t.Helper()
	home, err := config.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	options = append(options, session.WithHomePaths(home), session.WithAgentLimit(limit))
	m, err := session.NewManager(options...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := m.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	return m
}

func automaticPeers(t *testing.T) *autoPeers {
	t.Helper()
	l, client := newPeerLink(t)
	git := l.prepareTree(t)
	l.registerParent(t, l.checkout)
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	origin := server.URL + "/team/repo.git"
	git(l.checkout, "remote", "add", "origin", origin)
	git(l.childPath, "remote", "set-url", "origin", origin)
	git(l.checkout, "update-ref", "refs/remotes/origin/main", l.input.Head)
	git(
		l.checkout,
		"-c",
		"user.name=Test",
		"-c",
		"user.email=test@example.org",
		"commit",
		"--allow-empty",
		"-m",
		"unpushed",
	)
	runner, err := worktree.NewRealGitRunner(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	trees := func(root string) *worktree.Service {
		return worktree.NewService(
			l.db.WorktreeStore(),
			runner,
			worktree.WithWorkspaceResolver(peerWorkspace{root: root}),
			worktree.WithConfig(config.DefaultWorktreesConfig(), t.TempDir()),
			worktree.WithMoveLoopbackHTTPForTests(),
		)
	}
	l.target.Trees = trees(l.childPath)
	t.Cleanup(l.target.Trees.Close)
	f := &autoPeers{
		link:   l,
		git:    git,
		local:  slotHost(t, 3),
		remote: slotHost(t, 2),
		runner: runner,
		head:   git(l.checkout, "rev-parse", "HEAD"),
	}
	f.occupy(t, "parent")
	l.target.Slots = f.remote
	l.target.Check = func(context.Context, *delegation.Admission, string) (delegation.Check, error) {
		return delegation.Check{WorkspaceID: "project", ProfileID: store.DefaultProfileID, Limit: 2}, nil
	}
	f.source = &delegation.Source{
		Home:    t.TempDir(),
		DB:      l.db,
		Now:     time.Now,
		Trees:   trees(l.checkout),
		Slots:   f.local,
		Client:  client,
		Parents: distributionParent{l.checkout},
		Reach:   func(context.Context, *session.Info, string) bool { return true },
		Roster:  &returnRoster{},
		Probe:   f.probe,
	}
	t.Cleanup(f.source.Trees.Close)
	return f
}

func (f *autoPeers) occupy(t *testing.T, id string) {
	t.Helper()
	if _, err := f.local.ReserveSlot(session.SlotRequest{Owner: "local", RequestID: id}, 3); err != nil {
		t.Fatal(err)
	}
}

func (f *autoPeers) probe(_ context.Context, _ *delegation.Grant, r *delegation.Request,
	d *computers.PlacementDecision, _ string, _ func(string) bool) error {
	if r.Choice != delegation.Automatic || r.Head != f.head {
		return errors.New("unexpected automatic request")
	}
	var err error
	*d, err = computers.SelectPlacement([]computers.PlacementCandidate{
		{
			ComputerID:  computers.LocalID,
			Name:        "A",
			WorkspaceID: "project",
			Preference:  50,
			Limit:       3,
			Occupied:    f.local.OccupiedSlots(),
		},
		{
			ComputerID:  "target",
			Name:        "B",
			WorkspaceID: "project",
			Preference:  50,
			Limit:       2,
			Occupied:    f.remote.OccupiedSlots(),
		},
	})
	return err
}

func (f *autoPeers) plan(
	ctx context.Context,
	id, files string,
) (*store.SessionSubagent, session.DelegationPlan, error) {
	row := store.SessionSubagent{
		ID:                 id,
		IdempotencyKey:     id,
		RequestFingerprint: id,
		ParentSessionID:    "parent",
		ParentTurnID:       "turn",
		WorkspaceID:        "project",
		Depth:              1,
		Origin:             store.SubagentOriginDelegated,
		WakePolicy:         store.SubagentWakePolicyAlways,
		Isolation:          session.SubagentIsolationWorktree,
		FilesJSON:          files,
		Title:              id,
		CreatedAt:          time.Now().UTC(),
		PendingTask:        new("Inspect"),
	}
	to := &session.RemoteTarget{
		Profile: "default",
		Branch:  "run/" + id,
		Prompt:  "Inspect",
		Request: session.SubagentRequest{
			Isolation: row.Isolation,
			Caller:    session.SubagentCaller{SessionID: "parent", WorkspaceID: "project", TurnID: "turn"},
		},
	}
	plan, err := f.source.Plan(ctx, &row, to)
	return &row, plan, err
}

func (f *autoPeers) delegate(ctx context.Context, id, files string) (store.ComputerPlacement, error) {
	var p store.ComputerPlacement
	request, plan, err := f.plan(ctx, id, files)
	row := *request
	if err != nil {
		return p, err
	}
	if plan.Reserve != nil {
		_, created, err := plan.Reserve(ctx, nil)
		if err != nil {
			return p, err
		}
		if !created {
			return p, fmt.Errorf("duplicate reservation for %s", id)
		}
		if err := f.source.Dispatch(ctx, id); err != nil {
			return p, err
		}
		row, err = f.link.db.GetSubagentByID(ctx, id)
		if err != nil {
			return p, err
		}
		if row.Status != store.SubagentStatusRunning {
			return p, fmt.Errorf("dispatch %s: unexpected status %s", id, row.Status)
		}
	} else {
		if plan.BaseRef != f.head {
			return p, errors.New("lost the local commit")
		}
		if _, _, err := f.link.db.ReserveSubagent(ctx, &row); err != nil {
			return p, err
		}
	}
	err = json.Unmarshal([]byte(row.PlacementJSON), &p)
	return p, err
}

type stalledRetirement struct {
	delegation.Sender
	blocked, resume chan struct{}
	once            sync.Once
	starts          int
}

func (c *stalledRetirement) Send(
	ctx context.Context,
	target, op string,
	call *delegation.Call,
	path string,
) (delegation.Answer, error) {
	if target == "old" && op == "cancel" {
		c.once.Do(func() { close(c.blocked) })
		select {
		case <-c.resume:
			return delegation.Answer{}, computers.ErrOffline
		case <-ctx.Done():
			return delegation.Answer{}, ctx.Err()
		}
	}
	if op == "start" {
		c.starts++
	}
	return c.Sender.Send(ctx, target, op, call, path)
}

func stopBeforeStart(t *testing.T) {
	t.Parallel()
	link, client := newPeerLink(t)
	call := link.seed(t, "first", nil)
	source := link.source(t, client, call)
	// The fixture migrates its databases. Only the stop has this limit.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	row, err := link.db.SourceDelegation(ctx, call.ID)
	if err != nil {
		t.Fatal(err)
	}
	next := row
	next.Attempt++
	next.AttemptsJSON = `[{"Computer":"old","Pending":true}]`
	if err := link.db.SaveSourceDelegation(ctx, &row, &next, nil); err != nil {
		t.Fatal(err)
	}
	stall := &stalledRetirement{Sender: client, blocked: make(chan struct{}), resume: make(chan struct{})}
	source.Client = stall
	result := make(chan error, 1)
	go func() { result <- source.Dispatch(ctx, "sub") }()
	select {
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case <-stall.blocked:
	}
	if err := source.Cancel(ctx, "sub", "stop"); err != nil {
		t.Fatal(err)
	}
	close(stall.resume)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	target, err := link.db.TargetDelegation(ctx, "source", call.ID)
	if err != nil || stall.starts != 0 || target.RequestJSON != "" || target.CancelRequestedAt == "" {
		t.Fatalf("starts=%d target=%+v err=%v", stall.starts, target, err)
	}
}

type heldStartReply struct {
	delegation.Sender
	accepted chan struct{}
}

func (h heldStartReply) Send(
	ctx context.Context,
	target, op string,
	call *delegation.Call,
	path string,
) (delegation.Answer, error) {
	answer, err := h.Sender.Send(ctx, target, op, call, path)
	if op != "start" || err != nil || answer.State == nil {
		return answer, err
	}
	close(h.accepted)
	<-ctx.Done()
	return delegation.Answer{}, ctx.Err()
}

func stopDuringStart(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	l, client := newPeerLink(t)
	call := l.seed(t, "first", nil)
	s := l.source(t, client, call)
	held := heldStartReply{Sender: client, accepted: make(chan struct{})}
	s.Client = held
	done := make(chan error, 1)
	go func() { done <- s.Dispatch(ctx, "sub") }()
	select {
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case err := <-done:
		t.Fatalf("dispatch ended before start: %v", err)
	case <-held.accepted:
	}
	stopCtx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	if err := s.Cancel(stopCtx, "sub", "stop"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("start: %v", err)
	}
	for range 2 {
		if err := s.Dispatch(ctx, "sub"); err != nil {
			t.Fatal(err)
		}
	}
	row, err := l.db.GetSubagentByID(ctx, "sub")
	if err != nil || row.Status != store.SubagentStatusCanceled || row.SettledAt == nil {
		t.Fatalf("source: %+v %v", row, err)
	}
	target, err := l.db.TargetDelegation(ctx, "source", call.ID)
	if err != nil || target.RequestJSON == "" || target.CancelRequestedAt == "" || target.Phase != "closed" {
		t.Fatalf("target: %+v %v", target, err)
	}
}

func peerDistribution(t *testing.T) {
	t.Parallel()
	t.Run("Should interrupt a pending start reply and recover its result (IT-008)", stopDuringStart)
	t.Run("Should honor a stop while the previous target is offline (IT-008)", stopBeforeStart)
	t.Run("Should release a fallback slot if the original parent runtime is gone (UT-050)", func(t *testing.T) {
		t.Parallel()
		f := automaticPeers(t)
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		f.source.Probe = func(_ context.Context, _ *delegation.Grant, _ *delegation.Request,
			d *computers.PlacementDecision, _ string, _ func(string) bool) error {
			var err error
			*d, err = computers.SelectPlacement([]computers.PlacementCandidate{
				{ComputerID: computers.LocalID, Name: "A", WorkspaceID: "project", Preference: 50, Limit: 3},
				{ComputerID: "target", Name: "B", WorkspaceID: "project", Preference: 100, Limit: 2},
			})
			return err
		}
		_, plan, err := f.plan(ctx, "sub", "")
		if err != nil || plan.Reserve == nil {
			t.Fatalf("remote plan: %v", err)
		}
		accepted, created, err := plan.Reserve(ctx, nil)
		if err != nil || !created {
			t.Fatalf("reserve: %v", err)
		}
		// A replacement service has the journal and the ledger but no live parent grant.
		service, err := session.NewSubagentService(f.link.db, f.local)
		if err != nil {
			t.Fatal(err)
		}
		f.source.Roster = service.(session.RemoteRoster)
		// Loss of reach leaves a cancel pending. Closing the remote row also clears its attachment.
		f.source.Reach = func(context.Context, *session.Info, string) bool { return false }
		if err := f.source.Dispatch(ctx, accepted.ID); err != nil {
			t.Fatal(err)
		}
		row, err := f.link.db.GetSubagentByID(ctx, accepted.ID)
		if err != nil || row.Status != store.SubagentStatusFailed || row.SettledAt == nil ||
			row.RequestFingerprint != accepted.RequestFingerprint || f.local.OccupiedSlots() != 1 {
			t.Fatalf("fallback: %+v, slots %d, error %v", row, f.local.OccupiedSlots(), err)
		}
	})
	t.Run("Should keep recursive placement eligible here and prevent another hop R13", func(t *testing.T) {
		t.Parallel()
		f := automaticPeers(t)
		parent := recursiveParent{distributionParent: distributionParent{f.link.checkout}}
		f.source.Parents = parent
		probes := 0
		f.source.Probe = func(_ context.Context, g *delegation.Grant, _ *delegation.Request, d *computers.PlacementDecision, _ string, _ func(string) bool) error {
			probes++
			if g.Depth != 2 {
				t.Fatal(g.Depth)
			}
			var err error
			*d, err = computers.SelectPlacement(
				[]computers.PlacementCandidate{
					{ComputerID: computers.LocalID, Name: "Here", WorkspaceID: "project", Preference: 50, Limit: 3},
				},
			)
			return err
		}
		if p, err := f.delegate(
			t.Context(),
			"recursive",
			"",
		); err != nil || p.Reason != "local_available" ||
			probes != 1 {
			t.Fatal(p, err, probes)
		}
		parent.remote = true
		f.source.Parents = parent
		row := store.SessionSubagent{ParentSessionID: "parent", WorkspaceID: "project"}
		to := session.RemoteTarget{
			Request: session.SubagentRequest{
				Isolation: "worktree",
				Caller:    session.SubagentCaller{SessionID: "parent"},
			},
		}
		if plan, err := f.source.Plan(
			t.Context(),
			&row,
			&to,
		); err != nil || plan.Reserve != nil || probes != 1 ||
			!strings.Contains(row.PlacementJSON, "not_permitted") {
			t.Fatal(row, err, probes)
		}
		to.Request.Computer = "third"
		_, err := f.source.Plan(t.Context(), &row, &to)
		if refusal, ok := errors.AsType[*delegation.Refusal](
			err,
		); !ok || refusal.Code != "computer_not_transitive" ||
			probes != 1 {
			t.Fatal(err, probes)
		}
	})
	t.Run("Should use two local slots, two remote slots and the local queue", func(t *testing.T) {
		t.Parallel()
		f := automaticPeers(t)
		reasons := []string{"local_available", "local_available", "local_full", "local_full", "all_full", "all_full"}
		for i, want := range reasons {
			p, err := f.delegate(t.Context(), fmt.Sprintf("sub-%d", i), "")
			remote := i == 2 || i == 3
			if err != nil || p.Reason != want || (p.Computer == "B") != remote {
				t.Fatalf("request %d: %+v %v", i, p, err)
			}
		}
		if f.local.OccupiedSlots() != 3 || f.remote.OccupiedSlots() != 2 {
			t.Fatal("incorrect slot ownership")
		}
	})
	t.Run("Should resolve two simultaneous choices of the last slot", func(t *testing.T) {
		t.Parallel()
		f := automaticPeers(t)
		f.occupy(t, "second")
		if _, err := f.remote.ReserveSlot(session.SlotRequest{Owner: "local", RequestID: "other"}, 2); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		barrier := make(chan struct{}, 2)
		resume := make(chan struct{})
		f.source.Probe = func(
			ctx context.Context, g *delegation.Grant, r *delegation.Request,
			d *computers.PlacementDecision, root string, reach func(string) bool,
		) error {
			err := f.probe(ctx, g, r, d, root, reach)
			barrier <- struct{}{}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-resume:
				return err
			}
		}
		var wg sync.WaitGroup
		var choices [2]store.ComputerPlacement
		var errs [2]error
		for i := range choices {
			wg.Go(func() { choices[i], errs[i] = f.delegate(ctx, fmt.Sprintf("sub-%d", i), "") })
		}
		for range 2 {
			select {
			case <-barrier:
			case <-ctx.Done():
				wg.Wait()
				t.Fatalf("probe: %v", errs)
			}
		}
		close(resume)
		wg.Wait()
		if errs[0] != nil || errs[1] != nil || choices[0].Computer == choices[1].Computer ||
			f.local.OccupiedSlots() != 3 || f.remote.OccupiedSlots() != 2 {
			t.Fatalf("choices=%+v errors=%v", choices, errs)
		}
	})
}

type reportChild struct {
	peerChild
	peers *autoPeers
}

func (c *reportChild) Create(ctx context.Context, child *delegation.Child) error {
	c.creates.Add(1)
	tree, err := c.peers.link.target.Trees.Resolve(ctx, child.WorkspaceID, child.WorktreeID)
	if err != nil {
		return err
	}
	head, _, err := c.peers.runner.Run(ctx, tree.Path, "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(string(head)) != c.peers.head {
		return errors.New("the child did not receive the unpushed commit")
	}
	data, err := os.ReadFile(filepath.Join(tree.Path, "qa", "in", "notes"))
	if err != nil || string(data) != "original" {
		return errors.New("incorrect input")
	}
	if err := os.WriteFile(filepath.Join(tree.Path, "qa", "report"), data, 0600); err != nil {
		return err
	}
	_, _, err = c.peers.runner.Run(
		ctx,
		tree.Path,
		"-c",
		"user.name=Test",
		"-c",
		"user.email=test@example.org",
		"commit",
		"--allow-empty",
		"-m",
		"answer",
	)
	return err
}

func peerAutomaticReturn(t *testing.T) {
	t.Parallel()
	f := automaticPeers(t)
	f.occupy(t, "second")
	f.occupy(t, "third")
	l, s := f.link, f.source
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	raw := f.automaticInput(t, ctx)
	child := &reportChild{peers: f}
	child.result = delegation.Result{Status: store.SubagentStatusCompleted, Text: "answer"}
	l.target.Children = child
	if err := l.target.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	p, err := f.delegate(ctx, "sub", raw)
	if err != nil || p.Computer != "B" || p.Reason != "local_full" {
		t.Fatal(p, err)
	}
	wg.Go(func() { l.target.Run(ctx, slog.Default()) })
	for range 4 {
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
	if err := s.Dispatch(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	row, facts := l.returnState(t)
	files := session.SubagentFileReturn(&row)
	if row.Result == nil || *row.Result != "answer" || files == nil || files.State != "returned" ||
		facts.Code == nil || facts.Code.State != "returned" || child.creates.Load() != 1 || child.prompts.Load() != 1 || s.Roster.(*returnRoster).results != 1 {
		t.Fatalf("return: %+v files=%+v code=%+v", row, files, facts.Code)
	}
	data, err := os.ReadFile(filepath.Join(files.Path, "qa", "report"))
	if err != nil || string(data) != "original" || f.git(l.checkout, "rev-parse", facts.Code.Ref+"^") != f.head ||
		f.git(
			l.checkout,
			"rev-parse",
			"HEAD",
		) != f.head || strings.TrimSpace(f.git(l.checkout, "status", "--porcelain")) != "" {
		t.Fatalf("checkout or returned report changed: %s %v", data, err)
	}
}

func (f *autoPeers) automaticInput(t *testing.T, ctx context.Context) string {
	t.Helper()
	l, s := f.link, f.source
	input := filepath.Join(l.checkout, "qa", "in")
	if err := os.MkdirAll(input, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(input, "notes"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	pack, err := s.Trees.PackFiles(ctx, worktree.PackInput{ProjectRoot: l.checkout, CheckoutRoot: l.checkout,
		WorkingDir: l.checkout, Commit: f.head, Files: []string{"qa/in"}, ReturnFiles: []string{"qa/report"},
		Destination: filepath.Join(s.Home, "subagents", "sub", "in")})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(&pack)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(input, "notes"), []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
