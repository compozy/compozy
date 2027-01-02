//go:build integration

package delegation_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/httpapi"
	apitestutil "github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/delegation"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

type peerLink struct {
	target                *delegation.Target
	unavailablePart       string
	ctx                   context.Context
	router                http.Handler
	key                   ed25519.PrivateKey
	db                    *globaldb.GlobalDB
	lost                  bool
	fullGrant             bool
	inheritedTools        []string
	offline               bool
	checkout, childPath   string
	projectRoot           string
	cutExport, disconnect bool
	input                 *delegation.Request
}

func (l *peerLink) Link(context.Context, remoteproto.ComputerID) (computers.Link, error) {
	return l, nil
}
func (l *peerLink) ID() remoteproto.ComputerID       { return "target" }
func (l *peerLink) Current(ctx context.Context) bool { return ctx.Err() == nil && !l.offline }
func (l *peerLink) Reach(context.Context) (remoteproto.AgentReach, error) {
	return remoteproto.AgentReach{Protocol: remoteproto.AgentReachProtocol, Nonce: "current"}, nil
}
func (l *peerLink) RefreshReach(ctx context.Context) (remoteproto.AgentReach, error) {
	return l.Reach(ctx)
}

func (l *peerLink) SignDelegation(
	_ context.Context,
	id remoteproto.ComputerID,
	op, nonce string,
	raw []byte,
) (string, error) {
	return remoteproto.SignDelegation(l.key, remoteproto.AgentCallProof{Protocol: remoteproto.DelegationProtocol,
		AccountID: "account", DeviceID: "device", SourceComputerID: "source", TargetComputerID: id, ID: rand.Text(),
		IssuedAt: time.Now().Unix(), CallDigest: remoteproto.AgentCallDigest(op, []byte(nonce), raw)})
}

func (l *peerLink) VerifyDelegation(
	_ context.Context,
	_ remotehost.Principal,
	op, nonce, proof string,
	raw []byte,
) (remotehost.VerifiedCaller, error) {
	if op == "export" && l.unavailablePart != "" {
		var call delegation.Call
		if err := json.Unmarshal(raw, &call); err != nil {
			return remotehost.VerifiedCaller{}, err
		}
		if call.Export == l.unavailablePart {
			return remotehost.VerifiedCaller{}, remotehost.ErrCallerUnavailable
		}
	}
	b := remoteproto.AgentCallBinding{AccountID: "account", DeviceID: "device", TargetComputerID: l.ID(),
		CallDigest: remoteproto.AgentCallDigest(op, []byte(nonce), raw)}
	parsed, err := remoteproto.ParseDelegation(proof, b, time.Now())
	if err != nil {
		return remotehost.VerifiedCaller{}, err
	}
	jwk, err := remoteproto.NewPublicJWK(l.key.Public())
	if err != nil {
		return remotehost.VerifiedCaller{}, err
	}
	p, err := parsed.Verify(jwk, time.Now())
	return remotehost.VerifiedCaller{Kind: remotehost.CallerComputer, ComputerID: p.SourceComputerID}, err
}
func (l *peerLink) RoundTrip(req *http.Request, wait computers.WaitClass) (resp *http.Response, err error) {
	deadline, ok := req.Context().Deadline()
	if !ok {
		return nil, errors.New("missing peer deadline")
	}
	if req.Body != nil {
		defer func() { err = errors.Join(err, req.Body.Close()) }()
	}
	if l.offline {
		return nil, computers.ErrOffline
	}
	switch req.URL.Path {
	case delegation.PeerPath + "prepare":
		if wait != computers.WaitLong || time.Until(deadline) < 40*time.Second {
			return nil, computers.ErrOffline
		}
	case delegation.PeerPath + "follow":
		if wait != computers.WaitPatient || time.Until(deadline) < 25*time.Second {
			return nil, computers.ErrOffline
		}
	}
	ctx, cancel := context.WithDeadline(l.ctx, deadline)
	defer cancel()
	rec := httptest.NewRecorder()
	l.router.ServeHTTP(rec, req.WithContext(ctx))
	if l.lost && req.URL.Path == delegation.PeerPath+"start" {
		l.lost = false
		return nil, computers.ErrRequestFailed
	}
	return l.response(rec, req.URL.Path), nil
}

func (l *peerLink) response(rec *httptest.ResponseRecorder, path string) *http.Response {
	if l.cutExport && path == delegation.PeerPath+"export" && rec.Body.Len() > 0 {
		rec.Body.Truncate(rec.Body.Len() - 1)
		l.cutExport = false
		l.offline = l.disconnect
	}
	return rec.Result()
}

func newPeerLink(t *testing.T) (*peerLink, *delegation.Client) {
	t.Helper()
	home := t.TempDir()
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(home, store.GlobalDatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	link := &peerLink{
		db:  db,
		key: key,
		ctx: apitestutil.RemoteRequestContext(t, remoteproto.ScopeSessions, remoteproto.ScopeFilesW),
	}
	target := &delegation.Target{Home: home, DB: db, Timeout: time.Minute, Now: time.Now,
		Check: func(context.Context, *delegation.Admission, string) (delegation.Check, error) {
			return delegation.Check{WorkspaceID: "project", ProfileID: "profile"}, nil
		}}
	link.target = target
	peer := &delegation.Peer{
		Host:   link,
		Target: target,
	}
	link.router = httpapi.NewRemoteOperatorHandler(false, httpapi.WithDelegationPeer(peer))
	return link, &delegation.Client{Host: link, Links: link, Timeout: time.Minute}
}

func (l *peerLink) seed(t *testing.T, id string, files []worktree.PackedFile) *delegation.Call {
	t.Helper()
	grant := delegation.Grant{
		SessionID:   "parent",
		ProfileID:   "profile",
		Agent:       "agent",
		WorkspaceID: "project",
		Depth:       1,
		Level:       config.PermissionModeDenyAll,
		Approvals:   "none",
		Tools:       delegation.Bound{Mode: store.PermissionList},
		Skills:      delegation.Bound{Mode: store.PermissionList},
		MCPServers:  delegation.Bound{Mode: store.PermissionList},
	}
	if l.inheritedTools != nil {
		grant.Tools = delegation.Bound{Mode: store.PermissionInherit, Names: l.inheritedTools}
	}
	if l.fullGrant {
		grant.Level = config.PermissionModeApproveAll
	}
	a := delegation.Admission{Grant: grant, Request: delegation.Request{Choice: delegation.Named, Task: "Inspect",
		Pack: worktree.FilePack{Commit: "head", Listed: []string{"notes"}, Files: files}}}
	if l.input != nil {
		a.Request = *l.input
	}
	manifest, err := json.Marshal(&a)
	if err != nil {
		t.Fatal(err)
	}
	at := store.FormatTimestamp(time.Now())
	state, err := json.Marshal(&delegation.State{ID: id, Phase: "reserved", Revision: 1})
	if err != nil {
		t.Fatal(err)
	}
	row := store.TargetDelegation{
		StateJSON:        string(state),
		SourceComputerID: "source",
		DelegationID:     id,
		WorkspaceID:      "project",
		SessionID:        "child-" + id,
		Phase:            "reserved",
		PreparedJSON:     "{}",
		ManifestJSON:     string(manifest),
		ProgressJSON:     `{"ProfileID":"profile","Files":true,"Checked":true,"MessageID":"message"}`,
		Revision:         1,
		CreatedAt:        at,
		UpdatedAt:        at,
		LastSeenAt:       at,
	}
	if l.childPath != "" {
		row.ProgressJSON = fmt.Sprintf(
			`{"ProfileID":"profile","Path":%q,"Files":true,"Checked":true,"MessageID":"message"}`,
			l.childPath,
		)
	}
	if err := l.db.InsertTargetDelegation(t.Context(), &row); err != nil {
		t.Fatal(err)
	}
	return &delegation.Call{ID: id, Grant: &grant}
}

type callerVerifier struct {
	delegation.Verifier
	caller remotehost.VerifiedCaller
	err    error
}

func (v callerVerifier) VerifyDelegation(
	context.Context, remotehost.Principal, string, string, string, []byte,
) (remotehost.VerifiedCaller, error) {
	return v.caller, v.err
}

func peerCallerFailures(t *testing.T) {
	t.Parallel()
	device := remotehost.VerifiedCaller{Kind: remotehost.CallerDevice, ComputerID: "source"}
	empty := remotehost.VerifiedCaller{Kind: remotehost.CallerComputer}
	for _, tc := range []struct {
		name    string
		caller  remotehost.VerifiedCaller
		err     error
		status  int
		refusal string
	}{
		{"device", device, nil, http.StatusForbidden, "computer_not_ready"},
		{"missing ID", empty, nil, http.StatusForbidden, "computer_not_ready"},
		{"bad proof", empty, remotehost.ErrCallerInvalid, http.StatusForbidden, "remote_caller_invalid"},
		{"stale nonce", empty, remotehost.ErrCallerStale, http.StatusConflict, "remote_caller_stale"},
		{"directory offline", empty, remotehost.ErrCallerUnavailable, http.StatusServiceUnavailable, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			link, client := newPeerLink(t)
			peer := &delegation.Peer{Host: callerVerifier{link, tc.caller, tc.err}, Target: link.target}
			link.router = httpapi.NewRemoteOperatorHandler(false, httpapi.WithDelegationPeer(peer))
			req := httptest.NewRequestWithContext(
				link.ctx,
				http.MethodPost,
				delegation.PeerPath+"admit",
				strings.NewReader("{}"),
			)
			req.Header.Set("X-Compozy-Delegation-Proof", "proof")
			rec := httptest.NewRecorder()
			link.router.ServeHTTP(rec, req)
			var answer delegation.Answer
			if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil ||
				rec.Code != tc.status || answer.Refusal != tc.refusal {
				t.Fatalf("status %d, answer %+v, error %v", rec.Code, answer, err)
			}
			if tc.status == http.StatusServiceUnavailable {
				got, err := client.Send(t.Context(), "target", "admit", &delegation.Call{ID: "retry"}, "")
				if !errors.Is(err, computers.ErrRequestFailed) || got.Refusal != "" {
					t.Fatalf("expected a retryable failure, got %+v, %v", got, err)
				}
			}
		})
	}
}

func interruptedPackStage(t *testing.T, dir, base, first string) string {
	t.Helper()
	stage := filepath.Join(dir, ".compozy-pack-"+base+"-"+strings.Repeat("a", 32))
	path := filepath.Join(stage, "data", first)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	return stage
}

func peerInterruptedPack(t *testing.T) {
	t.Parallel()
	link, client := newPeerLink(t)
	digest := func(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }
	call := link.seed(t, "first", []worktree.PackedFile{
		{Path: "notes/a", Size: 3, Digest: digest("one")},
		{Path: "notes/b", Size: 3, Digest: digest("two")},
	})
	dir := filepath.Join(link.target.Home, "delegations", "source", call.ID)
	stage := interruptedPackStage(t, dir, "files", "notes/a")
	if err := link.target.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stage); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("interrupted input: %v", err)
	}
	path := filepath.Join(t.TempDir(), "payload")
	if err := os.WriteFile(path, []byte("onetwo"), 0600); err != nil {
		t.Fatal(err)
	}
	call.Part = &delegation.Part{Kind: "files", Size: 6, Digest: digest("onetwo")}
	reply, err := client.Send(t.Context(), "target", "payload", call, path)
	if err != nil || reply.State == nil || reply.State.Phase != "received" {
		t.Fatalf("replay: %+v %v", reply, err)
	}
	for name, want := range map[string]string{"a": "one", "b": "two"} {
		if data, err := os.ReadFile(filepath.Join(dir, "files", "notes", name)); err != nil || string(data) != want {
			t.Fatalf("file %s: %q %v", name, data, err)
		}
	}
}

type peerSpawnPolicy struct {
	session.SpawnHooks
	calls   int
	deny    bool
	folders []string
	payload hooks.SpawnPreCreatePayload
}

func (h *peerSpawnPolicy) DispatchSpawnPreCreate(
	_ context.Context,
	p hooks.SpawnPreCreatePayload,
) (hooks.SpawnPreCreatePayload, error) {
	h.calls++
	h.payload = p
	p.Denied, p.DenyReason = h.deny, "private diagnostic"
	p.ChildPermissions = &hooks.PermissionSet{Tools: []string{spawnStatusTool}, WorkspacePaths: h.folders}
	return p, nil
}

func bindPeerSpawnWorker(t *testing.T, link *peerLink, manager *session.Manager) *sync.WaitGroup {
	t.Helper()
	var workers sync.WaitGroup
	t.Cleanup(workers.Wait)
	link.target.Children = delegation.ManagerChildren{Manager: manager}
	link.target.RunSpawnHook = func(run func(context.Context)) bool {
		workers.Go(func() { run(t.Context()) })
		return true
	}
	return &workers
}

const (
	spawnCreateTool = "compozy__session_create"
	spawnListTool   = "compozy__session_list"
	spawnStatusTool = "compozy__session_status"
	retrySpawnSave  = "retry decision write"
)

type peerHookGates struct {
	calls                   atomic.Int32
	resume, waiting, finish chan struct{}
}

func slowPeerHooks(t *testing.T, disconnect context.CancelFunc, gates *peerHookGates) *hooks.Hooks {
	t.Helper()
	exec := hooks.NewTypedNativeExecutor(
		func(ctx context.Context, _ hooks.RegisteredHook, p hooks.SpawnPreCreatePayload) (hooks.SpawnCreatePatch, error) {
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) <= 6*time.Second {
				return hooks.SpawnCreatePatch{}, errors.New("hook inherited the peer request deadline")
			}
			var gate <-chan struct{}
			var patch hooks.SpawnCreatePatch
			switch gates.calls.Add(1) {
			case 1:
				disconnect()
				gate = gates.resume
				// An unchanged folder list is not a limit, also when the next hook omits it.
				patch.ChildPermissions = p.ChildPermissions
				if p.ChildPermissions == nil || len(p.ChildPermissions.WorkspacePaths) != 1 {
					return hooks.SpawnCreatePatch{}, errors.New("the target named no project folder")
				}
			case 2:
				close(gates.waiting)
				gate = gates.finish
				patch.ChildPermissions = &hooks.PermissionSet{Tools: []string{spawnListTool, spawnStatusTool}}
			default:
				return hooks.SpawnCreatePatch{}, errors.New("spawn hook ran twice")
			}
			select {
			case <-gate:
				return patch, nil
			case <-ctx.Done():
				return hooks.SpawnCreatePatch{}, ctx.Err()
			}
		},
	)
	var declarations []hooks.HookDecl
	for _, name := range []string{"first-spawn", "second-spawn"} {
		declarations = append(declarations, hooks.HookDecl{
			Name: name, Event: hooks.HookSpawnPreCreate, Mode: hooks.HookModeSync,
			Required: true, Timeout: 20 * time.Second, ExecutorKind: hooks.HookExecutorNative,
		})
	}
	policy := hooks.NewHooks(hooks.WithNativeDeclarations(declarations),
		hooks.WithExecutorResolver(func(hooks.HookDecl) (hooks.Executor, error) { return exec, nil }))
	t.Cleanup(policy.Close)
	if err := policy.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	return policy
}

type failSpawnSave struct {
	delegation.Journals
	failed atomic.Bool
}

func (db *failSpawnSave) SaveTargetDelegation(ctx context.Context, old, next *store.TargetDelegation) error {
	if next.RequestJSON != "" && !db.failed.Swap(true) {
		return errors.New("cannot save the first spawn decision")
	}
	return db.Journals.SaveTargetDelegation(ctx, old, next)
}

func retryPendingSpawn(t *testing.T, client *delegation.Client, call *delegation.Call) {
	t.Helper()
	grant := *call.Grant
	retry := &delegation.Call{ID: call.ID, Grant: &grant}
	grant.SessionID = "other-parent"
	answer, err := client.Send(t.Context(), "target", "start", retry, "")
	if err != nil || answer.Refusal != "not_permitted" {
		t.Fatal(answer, err)
	}
	grant.SessionID = call.Grant.SessionID
	grant.Tools.Names = []string{spawnCreateTool, spawnStatusTool}
	if _, err := client.Send(t.Context(), "target", "start", retry, ""); !errors.Is(err, computers.ErrRequestFailed) {
		t.Fatalf("expected a retryable response during the second hook, got %v", err)
	}
}

func assertPeerSpawnOutcome(
	t *testing.T,
	link *peerLink,
	client *delegation.Client,
	call *delegation.Call,
	outcome string,
) {
	t.Helper()
	want := []string{spawnStatusTool}
	if outcome == retrySpawnSave {
		// A different reduction after a failed write must not restore the lost tool.
		grant := *call.Grant
		grant.Tools.Names = []string{spawnCreateTool, spawnListTool}
		retry := &delegation.Call{ID: call.ID, Grant: &grant}
		answer, err := client.Send(t.Context(), "target", "start", retry, "")
		if err != nil || answer.State == nil || answer.State.Phase != "starting" {
			t.Fatal(answer, err)
		}
		want = nil
	}
	answer, err := client.Send(t.Context(), "target", "start", call, "")
	if err != nil {
		t.Fatal(err)
	}
	row, err := link.db.TargetDelegation(t.Context(), "source", call.ID)
	if err != nil {
		t.Fatal(err)
	}
	if outcome == "stop" || outcome == "expire" {
		if row.RequestJSON != "" || row.Phase != "closed" || answer.Refusal != "canceled" {
			t.Fatal(answer, row)
		}
		return
	}
	var accepted delegation.Admission
	if err := json.Unmarshal([]byte(row.RequestJSON), &accepted); err != nil {
		t.Fatal(err)
	}
	tools := accepted.Grant.Tools
	if answer.State == nil || answer.State.Phase != "starting" || tools.Mode != store.PermissionList ||
		!slices.Equal(tools.Names, want) {
		t.Fatal(answer, tools)
	}
	child := &peerChild{expectedID: row.SessionID}
	link.target.Children, link.target.Slots = child, child
	link.runUntil(t, "running")
	if child.creates.Load() != 1 || child.prompts.Load() != 1 {
		t.Fatal(child.creates.Load(), child.prompts.Load())
	}
}

func bindPeerProject(t *testing.T, link *peerLink, root string) {
	t.Helper()
	runner, err := worktree.NewRealGitRunner(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	link.target.Trees = worktree.NewService(nil, runner, worktree.WithWorkspaceResolver(peerWorkspace{root: root}))
	t.Cleanup(link.target.Trees.Close)
}

func peerSlowSpawn(t *testing.T) {
	for _, outcome := range []string{"allow", retrySpawnSave, "stop", "expire"} {
		t.Run(outcome, func(t *testing.T) {
			link, client := newPeerLink(t)
			live := link.ctx
			disconnected, disconnect := context.WithCancel(live)
			defer disconnect()
			link.ctx = disconnected
			link.input = &delegation.Request{
				Choice:  delegation.Named,
				Task:    "Inspect",
				Runtime: session.SubagentTarget{Agent: "worker"},
			}
			link.inheritedTools = []string{spawnCreateTool, spawnListTool, spawnStatusTool}
			call := link.seed(t, "slow-spawn", nil)
			journal := &failSpawnSave{Journals: link.db}
			if outcome == retrySpawnSave {
				link.target.DB = journal
			}
			gates := &peerHookGates{
				resume:  make(chan struct{}),
				waiting: make(chan struct{}),
				finish:  make(chan struct{}),
			}
			bindPeerProject(t, link, t.TempDir())
			policy := slowPeerHooks(t, disconnect, gates)
			manager := slotHost(t, 2, session.WithHookSet(session.HookSet{Spawn: policy}))
			workers := bindPeerSpawnWorker(t, link, manager)
			_, err := client.Send(t.Context(), "target", "start", call, "")
			if !errors.Is(err, computers.ErrRequestFailed) {
				t.Fatalf("expected a retryable disconnect, got %v", err)
			}
			link.ctx = live
			close(gates.resume)
			select {
			case <-gates.waiting:
			case <-time.After(5 * time.Second):
				t.Fatal("the second hook did not start after disconnect")
			}
			switch outcome {
			case "stop":
				answer, err := client.Send(t.Context(), "target", "cancel", call, "")
				if err != nil || answer.State == nil || answer.State.Phase != "closed" {
					t.Fatal(answer, err)
				}
			case "expire":
				link.target.Now = func() time.Time { return time.Now().Add(25 * time.Hour) }
			default:
				retryPendingSpawn(t, client, call)
			}
			close(gates.finish)
			workers.Wait()
			if outcome == retrySpawnSave && !journal.failed.Load() {
				t.Fatal("the target did not attempt the first decision write")
			}
			// The stub child has no worktree.
			link.target.Trees = nil
			assertPeerSpawnOutcome(t, link, client, call, outcome)
			if gates.calls.Load() != 2 {
				t.Fatalf("expected each of the two hooks once, got %d calls", gates.calls.Load())
			}
		})
	}
}

func peerSpawnDecision(t *testing.T) {
	for _, tc := range []struct {
		name         string
		deny, refuse bool
		folders      []string
	}{
		{name: "Should retain a denial", deny: true, refuse: true},
		{name: "Should retain a tool limit"},
		{name: "Should refuse a child that no folder can hold", refuse: true, folders: []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			link, client := newPeerLink(t)
			root := t.TempDir()
			bindPeerProject(t, link, root)
			policy := &peerSpawnPolicy{deny: tc.deny, folders: tc.folders}
			manager := slotHost(t, 2, session.WithHookSet(session.HookSet{Spawn: policy}))
			bindPeerSpawnWorker(t, link, manager)
			grant := delegation.Grant{
				SessionID:   "parent",
				WorkspaceID: "source-project",
				ProfileID:   "source-profile",
				Agent:       "owner",
				Depth:       3,
				Level:       config.PermissionModeDenyAll,
				Approvals:   "none",
				Tools: delegation.Bound{
					Mode:  store.PermissionInherit,
					Names: []string{spawnStatusTool, spawnListTool},
				},
				Skills:     delegation.Bound{Mode: store.PermissionInherit, Names: []string{"review"}},
				MCPServers: delegation.Bound{Mode: store.PermissionInherit, Names: []string{"server"}},
			}
			admission := delegation.Admission{
				Grant: grant,
				Request: delegation.Request{
					Choice:        delegation.Named,
					RepositoryKey: "repo",
					Head:          "head",
					Pack:          worktree.FilePack{Commit: "head"},
					Runtime: session.SubagentTarget{
						Agent: "worker",
					},
					Role:      "review",
					Title:     "Inspect",
					Task:      "Inspect",
					TaskChars: 7,
				},
			}
			call := &delegation.Call{ID: "policy", Admission: &admission}
			if answer, err := client.Send(ctx, "target", "admit", call, ""); err != nil || answer.State == nil {
				t.Fatal(answer, err)
			}
			row, err := link.db.TargetDelegation(ctx, "source", call.ID)
			if err != nil {
				t.Fatal(err)
			}
			prepared := row
			prepared.PreparedJSON = "{}"
			if err := link.db.SaveTargetDelegation(ctx, &row, &prepared); err != nil {
				t.Fatal(err)
			}
			call.Admission, call.Grant = nil, &grant
			link.lost = true
			if _, err := client.Send(ctx, "target", "start", call, ""); err == nil {
				t.Fatal("expected a lost reply")
			}
			policy.deny = !tc.deny
			answer, err := client.Send(ctx, "target", "start", call, "")
			if err != nil || policy.calls != 1 {
				t.Fatal(answer, err, policy.calls)
			}
			hook := policy.payload
			if hook.ParentSessionID != "parent" || hook.SpawnDepth != 3 || hook.WorkspaceID != "project" ||
				hook.ProfileID != "profile" ||
				hook.AgentName != "worker" ||
				hook.Subagent == nil ||
				hook.Subagent.WorktreeID != row.WorktreeID ||
				hook.Subagent.Role != "review" ||
				hook.Subagent.TaskChars != 7 ||
				!slices.Equal(hook.ParentPermissions.WorkspacePaths, []string{root}) {
				t.Fatal(hook)
			}
			saved, err := link.db.TargetDelegation(ctx, "source", call.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.refuse {
				if answer.Refusal != "spawn_hook_denied" || answer.Name != "" || saved.RequestJSON != "" ||
					strings.Contains(saved.StateJSON, "private diagnostic") {
					t.Fatal(answer, saved)
				}
				return
			}
			var accepted delegation.Admission
			if err := json.Unmarshal([]byte(saved.RequestJSON), &accepted); err != nil {
				t.Fatal(err)
			}
			g := accepted.Grant
			if answer.State == nil || answer.State.Phase != "starting" || g.Tools.Mode != store.PermissionList ||
				len(g.Tools.Names) != 1 ||
				g.Tools.Names[0] != spawnStatusTool ||
				g.MCPServers.Mode != store.PermissionList ||
				len(g.MCPServers.Names) != 0 ||
				g.Skills.Mode != store.PermissionList ||
				len(g.Skills.Names) != 0 {
				t.Fatal(answer, g)
			}
		})
	}
}

func TestPrivateDelegationRoute(t *testing.T) {
	t.Run("Should keep a slow hook chain independent of the start request", peerSlowSpawn)
	t.Run("Should name a nested setup conflict without creating a child (UT-035, IT-005)", peerSetupConflict)
	t.Run("Should recheck authority before the first send after a crash (IT-007)", func(t *testing.T) {
		t.Parallel()
		link, client := newPeerLink(t)
		link.fullGrant = true
		call := link.seed(t, "first", nil)
		source := link.source(t, client, call)
		link.target.Check = func(_ context.Context, a *delegation.Admission, _ string) (delegation.Check, error) {
			return delegation.Check{WorkspaceID: "project", ProfileID: "profile", Setup: true}, nil
		}
		if err := source.Dispatch(t.Context(), "sub"); err != nil {
			t.Fatal(err)
		}
		target, err := link.db.TargetDelegation(t.Context(), "source", call.ID)
		if err != nil || target.RequestJSON != "" {
			t.Fatalf("unexpected start: %+v %v", target, err)
		}
		row, err := link.db.GetSubagentByID(t.Context(), "sub")
		if err != nil || row.Status != store.SubagentStatusFailed {
			t.Fatalf("unexpected result: %+v %v", row, err)
		}
	})
	t.Run("Should recover an accepted start after a silence timeout (IT-007)", peerTimeoutReturn)
	t.Run("Should keep binary returns pending during directory outages", peerDirectoryReturn)
	t.Run("Should replay a pack after the first file write (UT-046)", peerInterruptedPack)
	t.Run("Should recover a partial report on both computers (UT-046)", peerInterruptedReport)

	t.Run("Should apply the target spawn policy once before creation", peerSpawnDecision)
	t.Run("Should distinguish invalid callers from an unavailable directory", peerCallerFailures)
	t.Run("Should distribute six isolated requests and arbitrate the last local slot (IT-010)", peerDistribution)
	t.Run("Should return the report and commit from automatic placement (IT-017)", peerAutomaticReturn)

	t.Run("Should return a frozen tree and retry only a lost file export (IT-006, IT-009, IT-013)", peerReturns)
	t.Run("Should store offline stops before and after child creation (IT-008)", peerStops)
	t.Run("Should preserve the files and answer when the private ref is occupied (IT-009)", peerBlockedImport)
	t.Run("Should resume a pending export after the target worktree is gone", peerInterruptedReturn)
	t.Run("Should keep text and imported code after unlink during the file return", peerRemovedReturn)
	t.Run("Should exclude an unavailable snapshot from retry", peerCaptureFailure)
	t.Run("Should return both parts without the parent checkout", peerMissingParent)
	t.Run("Should distinguish a lost tunnel from a short export on an open link", peerShortExport)
	t.Parallel()
	t.Run(
		"Should accept the file limit, reject excess bytes and recover a partial upload (IT-015)",
		func(t *testing.T) {
			t.Parallel()
			link, client := newPeerLink(t)
			for _, size := range []int64{5 << 20, worktree.MaxPackBytes, worktree.MaxPackBytes + 1} {
				path := filepath.Join(t.TempDir(), "payload")
				file, err := os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				hash := sha256.New()
				_, err = io.CopyN(io.MultiWriter(file, hash), zeroStream{}, size)
				if err := errors.Join(err, file.Close()); err != nil {
					t.Fatal(err)
				}
				digest := hex.EncodeToString(hash.Sum(nil))
				call := link.seed(
					t,
					fmt.Sprintf("pack-%d", size),
					[]worktree.PackedFile{{Path: "notes", Size: size, Digest: digest}},
				)
				call.Part = &delegation.Part{Kind: "files", Size: size, Digest: digest}
				ctx := t.Context()
				if size == 5<<20 {
					partial := filepath.Join(t.TempDir(), "partial")
					if err := os.WriteFile(partial, []byte("short"), 0600); err != nil {
						t.Fatal(err)
					}
					answer, err := client.Send(ctx, "target", "payload", call, partial)
					if err != nil || answer.Refusal == "" {
						t.Fatalf("partial: %+v %v", answer, err)
					}
					row, err := link.db.TargetDelegation(ctx, "source", call.ID)
					if err != nil || row.PartsJSON != "" {
						t.Fatalf("accepted partial: %v", err)
					}
				}
				answer, err := client.Send(ctx, "target", "payload", call, path)
				if err != nil || (answer.Refusal != "") != (size > worktree.MaxPackBytes) {
					t.Fatalf("size %d: %+v %v", size, answer, err)
				}
				if size <= worktree.MaxPackBytes && (answer.State == nil || answer.State.Phase != "received") {
					t.Fatal("missing receipt")
				}
			}
		},
	)
	t.Run("Should keep the peer online during a 40 second Git fetch (IT-025)", slowPeerFetch)
	t.Run("Should preserve long peer deadlines and replay a lost start (IT-007, IT-025)", func(t *testing.T) {
		t.Parallel()
		link, client := newPeerLink(t)
		ctx := t.Context()
		call := link.seed(t, "first", nil)
		plan, err := client.Send(ctx, "target", "prepare", call, "")
		if err != nil || plan.Prepared == nil {
			t.Fatalf("prepare: %+v %v", plan, err)
		}
		link.lost = true
		source := link.source(t, client, call)
		if err := source.Dispatch(ctx, "sub"); err != nil {
			t.Fatal(err)
		}
		row, err := link.db.GetSubagentByID(ctx, "sub")
		var facts delegation.RemoteFacts
		if err != nil || row.Status != store.SubagentStatusQueued ||
			json.Unmarshal([]byte(row.RemoteJSON), &facts) != nil ||
			facts.Start != "unknown" {
			t.Fatalf("lost start: %+v %v", facts, err)
		}
		before, err := link.db.TargetDelegation(ctx, "source", call.ID)
		if err != nil || before.RequestJSON == "" {
			t.Fatal("start did not commit")
		}
		source.Reach = func(context.Context, *session.Info, string) bool { return false }
		if err := source.Dispatch(ctx, "sub"); err != nil {
			t.Fatal(err)
		}
		confirmed, err := link.db.AttachedDelegation(ctx, "sub")
		if err != nil || confirmed.Phase != "running" || confirmed.Revision != before.Revision ||
			confirmed.DelegationID != call.ID {
			t.Fatalf("confirmation: %+v %v", confirmed, err)
		}
		replay, err := client.Send(ctx, "target", "start", call, "")
		if err != nil || replay.State == nil || replay.State.Revision != before.Revision {
			t.Fatalf("replay: %+v %v", replay, err)
		}
		call.Cursors = map[string]int64{call.ID: before.Revision}
		answer, err := client.Send(ctx, "target", "follow", call, "")
		if err != nil || answer.Refusal != "" || len(answer.Changes) != 0 {
			t.Fatalf("follow: %+v %v", answer, err)
		}
		link.confirmChild(t, source, client, call)
	})
}

type zeroStream struct{}

func (zeroStream) Read(p []byte) (int, error) { clear(p); return len(p), nil }

type peerParent struct{ distributionParent }

func (peerParent) StoredStatus(context.Context, string) (*session.Info, error) {
	return &session.Info{
		ID:                   "parent",
		WorkspaceID:          "project",
		ProfileID:            "profile",
		AgentName:            "agent",
		State:                session.StateActive,
		EffectivePermissions: "deny-all",
	}, nil
}

func (l *peerLink) source(t *testing.T, client *delegation.Client, call *delegation.Call) *delegation.Source {
	t.Helper()
	now := time.Now().UTC()
	ctx := t.Context()
	l.registerParent(t, t.TempDir())
	row := store.SessionSubagent{
		ID:                 "sub",
		WorkspaceID:        "project",
		ParentSessionID:    "parent",
		ParentTurnID:       "turn",
		Depth:              1,
		Origin:             store.SubagentOriginDelegated,
		WakePolicy:         store.SubagentWakePolicySettledOnly,
		RequestFingerprint: "original",
		IdempotencyKey:     "same",
		PendingTask:        new("task"),
		RemoteJSON:         `{"start":"unknown","computer_id":"target","name":"lab"}`,
	}
	grant, err := json.Marshal(call.Grant)
	if err != nil {
		t.Fatal(err)
	}
	at := store.FormatTimestamp(now)
	journal := store.SourceDelegation{
		DelegationID:  call.ID,
		SubagentID:    row.ID,
		Attached:      1,
		ComputerID:    "target",
		Phase:         "starting",
		CreatedAt:     at,
		UpdatedAt:     at,
		LastContactAt: at,
		StartSentAt:   at,
		GrantJSON:     string(grant),
		RequestJSON:   "{}",
	}
	if l.input != nil {
		raw, err := json.Marshal(map[string]any{"Wire": l.input, "Checkout": l.checkout, "ProjectRoot": l.projectRoot})
		if err != nil {
			t.Fatal(err)
		}
		journal.RequestJSON = string(raw)
	}
	if _, _, err := l.db.ReserveRemoteSubagent(ctx, &row, &journal); err != nil {
		t.Fatal(err)
	}
	return &delegation.Source{DB: l.db, Client: client, Now: time.Now, Home: t.TempDir(), Trees: l.target.Trees,
		Parents: peerParent{}, Reach: func(context.Context, *session.Info, string) bool { return true }}
}

func peerSetupConflict(t *testing.T) {
	t.Parallel()
	f := automaticPeers(t)
	f.occupy(t, "second")
	f.occupy(t, "third")
	l := f.link
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	child := &reportChild{peers: f}
	l.target.Children = child
	ws := peerWorkspace{root: l.childPath, setup: "mkdir -p qa/in && echo setup > qa/in/notes"}
	l.target.Trees = worktree.NewService(l.db.WorktreeStore(), f.runner, worktree.WithWorkspaceResolver(ws),
		worktree.WithConfig(config.DefaultWorktreesConfig(), t.TempDir()), worktree.WithMoveLoopbackHTTPForTests())
	t.Cleanup(l.target.Trees.Close)
	if _, err := f.delegate(ctx, "sub", f.automaticInput(t, ctx)); err != nil {
		t.Fatal(err)
	}
	l.runUntil(t, "settled")
	j, err := l.db.AttachedDelegation(ctx, "sub")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.source.Follow(ctx, "target", []store.SourceDelegation{j}); err != nil {
		t.Fatal(err)
	}
	if err := f.source.Dispatch(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	row, facts := l.returnState(t)
	if row.Status != store.SubagentStatusFailed || child.creates.Load() != 0 || facts.Failure == nil ||
		facts.Failure.Code != "file_path_conflict" || facts.Failure.Name != "qa/in/notes" ||
		row.Error == nil || *row.Error != "The file qa/in/notes on B conflicts with the file in the request." {
		t.Fatalf("conflict: %+v failure=%+v creates=%d", row, facts.Failure, child.creates.Load())
	}
}

type peerWorkspace struct {
	worktree.WorkspaceResolver
	root, setup string
}

func (w peerWorkspace) ResolveWorktreeWorkspace(context.Context, string, string) (worktree.Workspace, error) {
	settings := config.DefaultWorktreesConfig()
	settings.SetupCommand = w.setup
	return worktree.Workspace{
		ID:        "project",
		Name:      "project",
		Root:      w.root,
		Worktrees: settings,
	}, nil
}

func (w peerWorkspace) ListWorktreeWorkspaces(ctx context.Context) ([]worktree.Workspace, error) {
	ws, err := w.ResolveWorktreeWorkspace(ctx, "project", store.DefaultProfileID)
	return []worktree.Workspace{ws}, err
}

// The origin takes longer than a normal peer request. Its failure only requires a bundle.
func slowPeerFetch(t *testing.T) {
	t.Parallel()
	link, client := newPeerLink(t)
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(40 * time.Second):
			http.NotFound(w, r)
		}
	}))
	defer origin.Close()
	runner, err := worktree.NewRealGitRunner(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, args := range [][]string{{"init", "--object-format=sha1"}, {"remote", "add", "origin", origin.URL}} {
		if _, _, err := runner.Run(ctx, root, args...); err != nil {
			t.Fatal(err)
		}
	}
	trees := worktree.NewService(
		nil,
		runner,
		worktree.WithWorkspaceResolver(peerWorkspace{root: root}),
		worktree.WithMoveLoopbackHTTPForTests(),
	)
	defer trees.Close()
	link.target.Trees = trees
	head := strings.Repeat("a", 40)
	g := delegation.Grant{SessionID: "parent", ProfileID: "profile", Agent: "coder", WorkspaceID: "project", Depth: 1,
		Level: config.PermissionModeDenyAll, Approvals: "none", Tools: delegation.Bound{Mode: store.PermissionList},
		Skills: delegation.Bound{Mode: store.PermissionList}, MCPServers: delegation.Bound{Mode: store.PermissionList}}
	a := delegation.Admission{
		Grant: g,
		Request: delegation.Request{
			Choice:        delegation.Named,
			Task:          "Inspect",
			Head:          head,
			RepositoryKey: "repo",
			Pack:          worktree.FilePack{Commit: head},
		},
	}
	call := &delegation.Call{ID: "slow", Admission: &a}
	if ans, err := client.Send(ctx, "target", "admit", call, ""); err != nil || ans.State == nil {
		t.Fatalf("admit: %+v %v", ans, err)
	}
	start := time.Now()
	ans, err := client.Send(ctx, "target", "prepare", &delegation.Call{ID: call.ID}, "")
	if err != nil || ans.Prepared == nil || !ans.Prepared.NeedsBundle || ans.Prepared.Fetch != "failed" ||
		time.Since(start) < 40*time.Second {
		t.Fatalf("prepare: %+v %v", ans, err)
	}
}

type peerChild struct {
	expectedID string
	delegation.Children
	delegation.Slots
	creates, prompts, stops atomic.Int32
	result                  delegation.Result
}

func (*peerChild) TryDelegationSlot(ctx context.Context, _, _ string, _ int) (context.Context, func(), error) {
	return ctx, func() {}, nil
}
func (c *peerChild) Create(_ context.Context, child *delegation.Child) error {
	if child.SessionID != c.expectedID {
		return errors.New("unexpected child ID")
	}
	c.creates.Add(1)
	return nil
}
func (c *peerChild) Prompt(context.Context, *delegation.Child) error { c.prompts.Add(1); return nil }
func (*peerChild) Resume(context.Context, string) error              { return nil }
func (c *peerChild) Stop(context.Context, string) error              { c.stops.Add(1); return nil }
func (c *peerChild) Observe(context.Context, string) (delegation.Result, error) {
	if c.result.Status != "" {
		return c.result, nil
	}
	return delegation.Result{Status: store.SubagentStatusRunning}, nil
}

func (l *peerLink) confirmChild(
	t *testing.T,
	source *delegation.Source,
	client *delegation.Client,
	call *delegation.Call,
) {
	t.Helper()
	child := &peerChild{expectedID: "child-" + call.ID}
	l.target.Children = child
	l.target.Slots = child
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	if err := l.target.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Go(func() { l.target.Run(ctx, slog.Default()) })
	for range 3 {
		j, err := l.db.AttachedDelegation(ctx, "sub")
		if err != nil {
			t.Fatal(err)
		}
		if err := source.Follow(ctx, "target", []store.SourceDelegation{j}); err != nil {
			t.Fatal(err)
		}
		row, err := l.db.TargetDelegation(ctx, "source", call.ID)
		if err != nil {
			t.Fatal(err)
		}
		if row.Phase == "running" {
			break
		}
	}
	replay, err := client.Send(ctx, "target", "start", call, "")
	if err != nil || replay.State == nil || replay.State.SessionID != child.expectedID || child.creates.Load() != 1 ||
		child.prompts.Load() != 1 {
		t.Fatalf("confirmed child: %+v %v", replay, err)
	}
}

const replyOperation = "delegation-export-reply"

func (l *peerLink) SignExport(
	_ context.Context,
	id remoteproto.ComputerID,
	request string,
	raw []byte,
) (string, remoteproto.DeviceID, error) {
	token, err := remoteproto.SignDelegation(
		l.key,
		remoteproto.AgentCallProof{
			Protocol:         remoteproto.DelegationProtocol,
			AccountID:        "account",
			DeviceID:         "device",
			SourceComputerID: l.ID(),
			TargetComputerID: id,
			ID:               rand.Text(),
			IssuedAt:         time.Now().Unix(),
			CallDigest:       remoteproto.AgentCallDigest(replyOperation, []byte(request), raw),
		},
	)
	return token, "device", err
}

func (l *peerLink) VerifyExport(
	_ context.Context,
	id remoteproto.ComputerID,
	device remoteproto.DeviceID,
	request, token string,
	raw []byte,
) error {
	parsed, err := remoteproto.ParseDelegation(
		token,
		remoteproto.AgentCallBinding{
			AccountID:        "account",
			DeviceID:         device,
			TargetComputerID: "source",
			CallDigest:       remoteproto.AgentCallDigest(replyOperation, []byte(request), raw),
		},
		time.Now(),
	)
	if err != nil {
		return err
	}
	key, err := remoteproto.NewPublicJWK(l.key.Public())
	if err != nil {
		return err
	}
	proof, err := parsed.Verify(key, time.Now())
	if err != nil {
		return err
	}
	if proof.SourceComputerID != id {
		return remotehost.ErrCallerInvalid
	}
	return nil
}

func (l *peerLink) registerParent(t *testing.T, root string) {
	t.Helper()
	now := time.Now().UTC()
	ctx := t.Context()
	if err := l.db.InsertWorkspace(
		ctx,
		workspace.Workspace{ID: "project", Name: "project", RootDir: root, CreatedAt: now, UpdatedAt: now},
	); err != nil {
		t.Fatal(err)
	}
	if err := l.db.RegisterSession(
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
}
