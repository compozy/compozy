package swarm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

var errInterrupted = errors.New("provider interrupted")

type testHost struct {
	mu                                 sync.Mutex
	annotations                        map[string]contracts.SessionAnnotationPayload
	badges                             map[string]contracts.PanelsBadgeParams
	children                           map[string]contracts.SessionsChildCreateResult
	creates                            []contracts.SessionsChildCreateParams
	prompts                            []contracts.SessionsPromptParams
	admitted                           map[string]bool
	senderReservations                 map[string]contracts.SessionsPromptParams
	retired                            []sdk.HostAPIMethod
	annotateErr                        error
	onAnnotate                         func(contracts.SessionsAnnotateParams)
	onCreate                           func()
	onPrompt                           func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error)
	onPromptStatus                     func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error)
	onList                             func(contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error)
	onRequest                          func(sdk.HostAPIMethod, any, any) (bool, error)
	sessionActivities                  map[string]string
	failStatus, failCreate, failPrompt bool
	childErr                           error
	lastResult                         contracts.SessionChildWorktreeInfo
}

var _ sessionHost = (*testHost)(nil)

func (h *testHost) AnnotateSession(
	_ context.Context, p contracts.SessionsAnnotateParams,
) (contracts.SessionsAnnotateResult, error) {
	if h.onAnnotate != nil {
		h.onAnnotate(p)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.annotateErr != nil {
		return contracts.SessionsAnnotateResult{}, h.annotateErr
	}
	id := firstNonempty(p.SessionID, p.InvocationID)
	current, exists := h.annotations[id]
	if (!exists && p.ExpectKey != nil) || (exists && (p.ExpectKey == nil || current.Key != *p.ExpectKey)) {
		return contracts.SessionsAnnotateResult{}, hostFailure("annotation_conflict", "")
	}
	if p.Clear {
		// The host shows a badge only for the annotation that it was set for.
		delete(h.annotations, id)
		delete(h.badges, id)
	} else {
		h.annotations[id] = *p.Annotation
	}
	return contracts.SessionsAnnotateResult{SessionID: id, Annotation: p.Annotation}, nil
}

func (h *testHost) CreateChildSession(
	_ context.Context, p contracts.SessionsChildCreateParams,
) (contracts.SessionsChildCreateResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.creates = append(h.creates, p)
	if h.childErr != nil {
		return contracts.SessionsChildCreateResult{}, h.childErr
	}
	key := p.Annotation.Key + "/" + p.Annotation.Name
	child, exists := h.children[key]
	if !exists {
		child = contracts.SessionsChildCreateResult{SessionID: "sess-" + p.Annotation.Name, Grant: "applied"}
		if p.Worktree != nil {
			h.lastResult = contracts.SessionChildWorktreeInfo{
				ID:         p.Worktree.ID,
				Path:       filepath.Join("test", p.Worktree.Name),
				Branch:     p.Worktree.Branch,
				BaseCommit: "abc",
			}
			child.Worktree, child.UncommittedInCaller = &h.lastResult, 2
		} else if p.LandingWorktreeID != "" {
			child.Worktree = &contracts.SessionChildWorktreeInfo{
				ID:   p.LandingWorktreeID,
				Path: filepath.Join("test", "integration"),
			}
		}
		h.children[key] = child
	}
	if h.onCreate != nil {
		h.onCreate()
	}
	if h.failCreate {
		h.failCreate = false
		return contracts.SessionsChildCreateResult{}, errInterrupted
	}
	return child, nil
}

// A guarded retry must match a request that the original session authorized.
func (h *testHost) reserveSender(t testing.TB, original contracts.SessionsPromptParams) {
	t.Helper()
	if original.InvocationID == "" || original.RequireSenderReservation || original.IdempotencyKey == "" {
		t.Fatalf("expected an invocation-bound request, got %+v", original)
	}
	original.InvocationID, original.ExtensionNotice, original.RequireSenderReservation = "", false, true
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.senderReservations == nil {
		h.senderReservations = make(map[string]contracts.SessionsPromptParams)
	}
	h.senderReservations[original.IdempotencyKey] = original
}

func (h *testHost) PromptSession(
	_ context.Context,
	p contracts.SessionsPromptParams,
) (contracts.SessionPromptResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failPrompt {
		h.failPrompt = false
		return contracts.SessionPromptResult{}, errInterrupted
	}
	h.prompts = append(h.prompts, p)
	if p.RequireSenderReservation && !reflect.DeepEqual(h.senderReservations[p.IdempotencyKey], p) {
		return contracts.SessionPromptResult{}, hostFailure(wakeIdentityConflict, "")
	}
	if h.onPrompt != nil {
		return h.onPrompt(p)
	}
	h.admitted[p.IdempotencyKey] = true
	return contracts.SessionPromptResult{Disposition: "started", TurnID: "turn-1"}, nil
}

func (h *testHost) SessionPromptStatus(
	_ context.Context, p contracts.SessionPromptStatusParams,
) (contracts.SessionPromptStatusResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.onPromptStatus != nil {
		return h.onPromptStatus(p)
	}
	if h.admitted[p.IdempotencyKey] {
		return contracts.SessionPromptStatusResult{State: "completed", TurnID: "turn-1"}, nil
	}
	if original, ok := h.senderReservations[p.IdempotencyKey]; ok &&
		original.SessionID == p.SessionID && original.WorkspaceID == p.WorkspaceID {
		return contracts.SessionPromptStatusResult{State: promptStateUnknown, ReservationRetryable: true}, nil
	}
	return contracts.SessionPromptStatusResult{State: "unknown"}, nil
}

func (h *testHost) ListAnnotatedSessions(
	_ context.Context, p contracts.SessionsListParams,
) (contracts.SessionsAnnotatedListResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.onList != nil {
		return h.onList(p)
	}
	var rows []contracts.AnnotatedSessionSummary
	for id, annotation := range h.annotations {
		if p.Annotation.Key == "" || annotation.Key == p.Annotation.Key {
			rows = append(rows, contracts.AnnotatedSessionSummary{
				ID: id, Annotation: annotation, Activity: firstNonempty(h.sessionActivities[id], "working"),
			})
		}
	}
	return contracts.SessionsAnnotatedListResult{Sessions: rows, Complete: true}, nil
}

func (h *testHost) Request(_ context.Context, method sdk.HostAPIMethod, params any, result any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.onRequest != nil {
		if handled, err := h.onRequest(method, params, result); handled {
			return err
		}
	}
	if method == sdk.HostAPIMethodSessionsUsageSummary || method == sdk.HostAPIMethodSessionsUsage {
		return nil
	}
	if method == sdk.HostAPIMethodSessionsStatus {
		if h.failStatus {
			h.failStatus = false
			return errInterrupted
		}
		status := result.(*contracts.SessionStatus)
		status.Runtime.Effective = &contracts.RuntimeSelectionPayload{
			Provider:        "codex",
			Model:           "test",
			ReasoningEffort: "high",
		}
		return nil
	}
	h.retired = append(h.retired, method)
	return nil
}

func hostFailure(code, namespace string) error {
	return sdk.NewRPCError(-32602, "host refused request", details{"code": code, "namespace": namespace})
}

func lifecycleTargetID(t *testing.T, args any) string {
	t.Helper()
	switch target := args.(type) {
	case contracts.SessionArchiveParams:
		if target.Processes != "terminate" {
			t.Errorf("Swarm archive used process policy %q", target.Processes)
		}
		return target.SessionID
	case contracts.SessionTargetParams:
		return target.SessionID
	default:
		t.Errorf("unexpected session lifecycle target %T", args)
		return ""
	}
}

func newTestSwarm(t *testing.T) (*provider, call, *testHost) {
	t.Helper()
	db, err := openStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	h := &testHost{
		annotations: make(map[string]contracts.SessionAnnotationPayload),
		children:    make(map[string]contracts.SessionsChildCreateResult),
		admitted:    make(map[string]bool),
	}
	return freshProvider(), call{
		db: db, host: h, workspace: "workspace", invocation: "sess-lead",
		caller: sdk.ToolCaller{Kind: callerSession, SessionID: "sess-lead"},
	}, h
}

func freshProvider() *provider {
	return &provider{}
}

func startTestSwarm(t *testing.T, p *provider, c call) startResult {
	t.Helper()
	result, err := p.start(t.Context(), c, startInput{RequestID: "start", Objective: "Migrate billing"})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func addTestInput(name string) addInput {
	return addInput{
		Name:       name,
		Assignment: "Update billing",
		Brief:      "Use v2 for invoices.",
		Workspace:  "own",
		RequestID:  name,
	}
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if got := domainError(err); got != code {
		t.Fatalf("error code = %q, want %q (error: %v)", got, code, err)
	}
}

func applySQL(t *testing.T, db *swarmStore, command string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), command, args...); err != nil {
		t.Fatal(err)
	}
}

func number(t *testing.T, q rowQuery, query string, args ...any) int {
	t.Helper()
	var n int
	if err := q.QueryRowContext(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestStart(t *testing.T) {
	t.Parallel()
	t.Run("Should page an older open swarm before a newer finished swarm", func(t *testing.T) {
		t.Parallel()
		p, c, _ := newTestSwarm(t)
		first := startTestSwarm(t, p, c)
		applySQL(
			t,
			c.db,
			"UPDATE swarms SET state = 'finished', created_at = '2099-01-01T00:00:00Z' WHERE id = ?",
			first.SwarmID,
		)
		second, err := p.start(t.Context(), c, startInput{RequestID: "next-page", Objective: "New swarm"})
		if err != nil {
			t.Fatal(err)
		}
		page, err := list(t.Context(), c, listInput{Limit: 1})
		if err != nil || len(page.Swarms) != 1 || page.Swarms[0].SwarmID != second.SwarmID || page.NextCursor == "" {
			t.Fatalf("first page = %+v, %v", page, err)
		}
		rejectCursor := func(input listInput) {
			t.Helper()
			_, err := list(t.Context(), c, input)
			wantCode(t, err, "invalid_input")
			rpc, ok := errors.AsType[*sdk.RPCError](err)
			var payload struct {
				Details struct {
					Field string `json:"field"`
				} `json:"details"`
			}
			if !ok || json.Unmarshal(rpc.Data, &payload) != nil || payload.Details.Field != "cursor" {
				t.Fatalf("expected a cursor error, got %v", err)
			}
		}
		rejectCursor(listInput{State: stateFinished, Cursor: page.NextCursor})
		legacy := base64.RawURLEncoding.EncodeToString([]byte(`{"created":"2099-01-01T00:00:00Z","row":1}`))
		rejectCursor(listInput{Cursor: legacy})
		if _, err := base64.RawURLEncoding.DecodeString(page.NextCursor); err == nil {
			t.Fatal("creation-order reader accepted a state-ranked cursor")
		}
		last, err := list(t.Context(), c, listInput{Limit: 1, Cursor: page.NextCursor})
		if err != nil || len(last.Swarms) != 1 || last.Swarms[0].SwarmID != first.SwarmID || last.NextCursor != "" {
			t.Fatalf("last page = %+v, %v", last, err)
		}
		applySQL(t, c.db, "UPDATE swarms SET lead_session_id = 'other', state = 'paused' WHERE id = ?", first.SwarmID)
		paused, err := list(t.Context(), c, listInput{Limit: 1})
		if err != nil || paused.NextCursor == "" || len(paused.Swarms) != 1 ||
			paused.Swarms[0].SwarmID != second.SwarmID {
			t.Fatalf("page before resume = %+v, %v", paused, err)
		}
		applySQL(t, c.db, "UPDATE swarms SET state = 'open' WHERE id = ?", first.SwarmID)
		rejectCursor(listInput{Cursor: paused.NextCursor})
		fresh, err := list(t.Context(), c, listInput{})
		if err != nil || len(fresh.Swarms) != 2 || fresh.Swarms[0].SwarmID != first.SwarmID ||
			fresh.Swarms[1].SwarmID != second.SwarmID {
			t.Fatalf("restart after resume = %+v, %v", fresh, err)
		}
	})
	t.Run("Should preserve the landing checkout across replay, child creation and retirement", func(t *testing.T) {
		t.Parallel()
		p, c, h := newTestSwarm(t)
		ctx := t.Context()
		in := startInput{Objective: "Build invoices", RequestID: "spec", LandingWorktreeID: "wt-integration"}
		h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
			if method == sdk.HostAPIMethodWorktreesGet {
				params := args.(contracts.WorktreesGetParams)
				if params.LandingInvocationID != c.invocation || params.WorkspaceID != c.workspace {
					t.Errorf("landing scope = %+v", params)
				}
				out.(*contracts.WorktreesGetResult).ID = params.WorktreeID
				return true, nil
			}
			return false, nil
		}
		run, err := p.start(ctx, c, in)
		if err != nil {
			t.Fatal(err)
		}
		var removals []contracts.WorktreesRemoveParams
		h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
			switch method {
			case sdk.HostAPIMethodWorktreesGet:
				if args.(contracts.WorktreesGetParams).LandingInvocationID != "" {
					return true, hostFailure(codeWorktreeNotFound, "")
				}
				out.(*contracts.WorktreesGetResult).Path = h.lastResult.Path
				return true, nil
			case sdk.HostAPIMethodWorktreesRemove:
				removals = append(removals, args.(contracts.WorktreesRemoveParams))
				out.(*contracts.WorktreesRemoveResult).Removed = true
				return true, nil
			}
			return false, nil
		}
		resumed, err := freshProvider().start(ctx, c, in)
		if err != nil || resumed.SwarmID != run.SwarmID || resumed.LandingWorktreeID != "wt-integration" {
			t.Fatalf("resume = %+v, %v", resumed, err)
		}
		for _, mode := range []string{checkoutOwn, checkoutShared} {
			input := addTestInput("worker-" + mode)
			input.Workspace = mode
			if _, err := p.add(ctx, c, input); err != nil {
				t.Fatal(err)
			}
			got := h.creates[len(h.creates)-1]
			if got.LandingWorktreeID != resumed.LandingWorktreeID || (got.Worktree != nil) != (mode == checkoutOwn) {
				t.Fatalf("child = %+v", got)
			}
		}
		for _, mode := range []string{checkoutOwn, checkoutShared} {
			result, err := retire(ctx, c, retireInput{Name: "worker-" + mode})
			if err != nil || result.State != stateRetired || result.Worktree.Removed != (mode == checkoutOwn) {
				t.Fatalf("retire %s = %+v, %v", mode, result, err)
			}
		}
		if len(removals) != 1 || removals[0].WorktreeID != h.lastResult.ID || removals[0].LandedIn == nil ||
			*removals[0].LandedIn != (contracts.WorktreeLandedIn{WorktreeID: resumed.LandingWorktreeID}) {
			t.Fatalf("retirement requests = %+v", removals)
		}
	})
	t.Run("Should cancel a waiting start without blocking another workspace", func(t *testing.T) {
		t.Parallel()
		p, c, _ := newTestSwarm(t)
		unlock, err := p.intents.lock(t.Context(), "start\x00"+c.workspace+"\x00"+c.caller.SessionID)
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err = p.start(ctx, c, startInput{RequestID: "canceled", Objective: "Canceled start"})
		if !errors.Is(err, context.Canceled) || number(t, c.db, "SELECT COUNT(*) FROM swarms") != 0 {
			t.Fatalf("canceled start = %v", err)
		}
		c.workspace = "another-workspace"
		startTestSwarm(t, p, c)
	})
	t.Run("Should replay a start and keep previous finished swarms", func(t *testing.T) {
		t.Parallel()
		p, c, _ := newTestSwarm(t)
		started := startTestSwarm(t, p, c)
		replay := startTestSwarm(t, p, c)
		if started.NextStep == "" || replay.NextStep != "" {
			t.Fatalf("plan guidance on first start and replay = %q, %q", started.NextStep, replay.NextStep)
		}
		if started.SwarmID != replay.SwarmID || number(t, c.db, "SELECT COUNT(*) FROM members") != 1 {
			t.Fatalf("start = %#v, replay = %#v", started, replay)
		}
		next := startInput{RequestID: "second", Objective: "New objective"}
		existing, err := p.start(t.Context(), c, next)
		if err != nil || !existing.Existing || existing.SwarmID != started.SwarmID || existing.NextStep != "" {
			t.Fatalf("existing = %#v, %v", existing, err)
		}
		applySQL(t, c.db, "UPDATE swarms SET state = 'finished' WHERE id = ?", started.SwarmID)
		current, err := p.start(t.Context(), c, next)
		if err != nil || current.SwarmID == started.SwarmID || current.State != stateOpen {
			t.Fatalf("new swarm = %#v, %v", current, err)
		}
		rows, err := list(t.Context(), c, listInput{})
		if err != nil || len(rows.Swarms) != 2 || rows.Swarms[0].SwarmID != current.SwarmID {
			t.Fatalf("list = %#v, %v", rows, err)
		}
	})
	t.Run("Should refuse a member starting their own swarm", func(t *testing.T) {
		t.Parallel()
		p, c, _ := newTestSwarm(t)
		startTestSwarm(t, p, c)
		member, err := p.add(t.Context(), c, addTestInput("api"))
		if err != nil {
			t.Fatal(err)
		}
		c.caller.SessionID = member.SessionID
		_, err = p.start(t.Context(), c, startInput{RequestID: "member-start", Objective: "Other objective"})
		wantCode(t, err, "already_in_swarm")
		rpc, ok := errors.AsType[*sdk.RPCError](err)
		if !ok || !strings.Contains(string(rpc.Data), "sess-lead") {
			t.Fatalf("want lead session in error details, got %v", err)
		}
	})
	t.Run("Should clear a start journal when the session belongs to another extension", func(t *testing.T) {
		t.Parallel()
		p, c, h := newTestSwarm(t)
		h.annotateErr = hostFailure("annotation_conflict", "another-extension")
		_, err := p.start(t.Context(), c, startInput{RequestID: "start", Objective: "Migrate billing"})
		wantCode(t, err, "session_annotated_by_other")
		rpc, ok := errors.AsType[*sdk.RPCError](err)
		if !ok || !strings.Contains(string(rpc.Data), "another-extension") ||
			number(t, c.db, "SELECT COUNT(*) FROM swarms") != 0 {
			t.Fatalf("conflict data or journal cleanup invalid: %v", err)
		}
	})
	t.Run("Should repair a restart before and after lead annotation", testStartRepair)
	t.Run("Should release only the original lead reservation when its landing disappears", func(t *testing.T) {
		t.Parallel()
		p, c, h := newTestSwarm(t)
		ctx := t.Context()
		in := startInput{Objective: "Build invoices", RequestID: "spec", LandingWorktreeID: "wt-integration"}
		available := true
		h.onRequest = func(method sdk.HostAPIMethod, _, out any) (bool, error) {
			switch method {
			case sdk.HostAPIMethodWorktreesGet:
				if !available {
					return true, hostFailure(codeWorktreeNotFound, "")
				}
				out.(*contracts.WorktreesGetResult).ID = in.LandingWorktreeID
				return true, nil
			case sdk.HostAPIMethodSessionsUsage:
				return true, errInterrupted
			default:
				return false, nil
			}
		}
		if _, err := p.start(ctx, c, in); !errors.Is(err, errInterrupted) {
			t.Fatal(err)
		}
		id := h.annotations[c.caller.SessionID].Key
		available = false
		_, err := p.start(ctx, c, in)
		code, _ := hostError(err)
		if code != codeWorktreeNotFound || id == "" || number(t, c.db, "SELECT COUNT(*) FROM members") != 0 {
			t.Fatalf("unavailable landing = %q, %v", id, err)
		}
		cancel := finishInput{SwarmID: id, Summary: "Landing removed", Outcome: outcomeCancelled}
		other := c
		other.caller.SessionID, other.invocation = "other", "other"
		_, err = p.finishOrCancelStart(ctx, other, cancel)
		wantCode(t, err, "forbidden")
		h.annotateErr = errInterrupted
		if _, err := p.finishOrCancelStart(ctx, c, cancel); !errors.Is(err, errInterrupted) ||
			number(t, c.db, "SELECT COUNT(*) FROM swarms WHERE state='starting'") != 1 {
			t.Fatalf("interrupted cleanup = %v", err)
		}
		h.annotateErr = nil
		result, err := p.finishOrCancelStart(ctx, c, cancel)
		if err != nil || result.Outcome != outcomeCancelled || len(h.annotations) != 0 {
			t.Fatalf("cancel = %+v, %v, annotations = %+v", result, err, h.annotations)
		}
		h.onRequest = nil
		next := startTestSwarm(t, p, c)
		if next.SwarmID == id || next.State != stateOpen || next.LandingWorktreeID != "" {
			t.Fatalf("new start = %+v", next)
		}
	})
	t.Run("Should restore the previous lead annotation when the next start is canceled", func(t *testing.T) {
		t.Parallel()
		p, c, h := newTestSwarm(t)
		ctx := t.Context()
		prior := startTestSwarm(t, p, c)
		if _, err := finish(ctx, c, finishInput{Summary: "Done", Outcome: outcomeDelivered}); err != nil {
			t.Fatal(err)
		}
		h.onRequest = func(method sdk.HostAPIMethod, _, out any) (bool, error) {
			switch method {
			case sdk.HostAPIMethodWorktreesGet:
				out.(*contracts.WorktreesGetResult).ID = "wt-next"
				return true, nil
			case sdk.HostAPIMethodSessionsUsage:
				// Interrupt the start after the lead receives the new annotation.
				return true, errInterrupted
			default:
				return false, nil
			}
		}
		in := startInput{Objective: "Second run", RequestID: "second", LandingWorktreeID: "wt-next"}
		if _, err := p.start(ctx, c, in); !errors.Is(err, errInterrupted) {
			t.Fatal(err)
		}
		pending := h.annotations[c.caller.SessionID]
		if pending.Key == "" || pending.Key == prior.SwarmID || !isSwarmLead(pending.Key, pending) {
			t.Fatalf("pending lead annotation = %+v", pending)
		}
		cancel := finishInput{Summary: "Cancel reservation", Outcome: outcomeCancelled}
		if _, err := p.finishOrCancelStart(ctx, c, cancel); err != nil {
			t.Fatal(err)
		}
		got := h.annotations[c.caller.SessionID]
		if !isSwarmLead(prior.SwarmID, got) || got.Outcome != string(outcomeDelivered) {
			t.Fatalf("restored annotation = %+v", got)
		}
	})
	t.Run("Should validate the reserved landing after an interrupted start", func(t *testing.T) {
		t.Parallel()
		p, c, h := newTestSwarm(t)
		ctx := t.Context()
		const landing = "wt-integration"
		available := true
		h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
			if method != sdk.HostAPIMethodWorktreesGet {
				return false, nil
			}
			id := args.(contracts.WorktreesGetParams).WorktreeID
			if id != landing {
				t.Fatalf("retry selected %s instead of %s", id, landing)
			}
			if !available {
				return true, hostFailure(codeWorktreeNotFound, "")
			}
			out.(*contracts.WorktreesGetResult).ID = id
			return true, nil
		}
		in := startInput{Objective: "Build invoices", RequestID: "spec", LandingWorktreeID: landing}
		h.annotateErr = errInterrupted
		if _, err := p.start(ctx, c, in); !errors.Is(err, errInterrupted) {
			t.Fatalf("start = %v", err)
		}
		h.annotateErr, available = nil, false
		saved, err := existingStart(ctx, c.db, c, in)
		if err != nil || saved.State != stateStarting {
			t.Fatalf("reservation = %+v, %v", saved, err)
		}
		check := swarmCheck{id: saved.SwarmID, lead: c.caller.SessionID}
		if err := p.recoverStart(ctx, c, check, contracts.AnnotatedSessionSummary{}, check.createdAt); err != nil {
			t.Fatal(err)
		}
		for _, retry := range []string{"", "wt-alternate", landing} {
			in.LandingWorktreeID = retry
			_, err := freshProvider().start(ctx, c, in)
			if code, _ := hostError(err); code != codeWorktreeNotFound || len(h.annotations) != 0 {
				t.Fatalf("retry with %q = %v, annotations = %+v", retry, err, h.annotations)
			}
		}
		available = true
		in.LandingWorktreeID = ""
		resumed, err := freshProvider().start(ctx, c, in)
		if err != nil || resumed.SwarmID != saved.SwarmID ||
			resumed.LandingWorktreeID != landing || resumed.State != stateOpen {
			t.Fatalf("resumed = %+v, %v", resumed, err)
		}
	})
}

func testStartRepair(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                              string
		afterAnnotation, differentRequest bool
	}{
		{"Should retry without a prior annotation", false, false},
		{"Should adopt the prior annotation", true, false},
		{"Should omit fresh guidance for another request that adopts the prior annotation", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, c, h := newTestSwarm(t)
			if tc.afterAnnotation {
				applySQL(t, c.db, `CREATE TRIGGER fail_open BEFORE UPDATE OF state ON swarms
					BEGIN SELECT RAISE(ABORT,'interrupt open'); END`)
			} else {
				h.annotateErr = errInterrupted
			}
			input := startInput{RequestID: "start", Objective: "Migrate billing"}
			_, err := p.start(t.Context(), c, input)
			if err == nil || number(t, c.db, "SELECT COUNT(*) FROM swarms WHERE state='starting'") != 1 {
				t.Fatalf("expected a journaled interruption, got %v", err)
			}
			h.annotateErr = nil
			applySQL(t, c.db, "DROP TRIGGER IF EXISTS fail_open")
			if tc.differentRequest {
				input.RequestID = "different-request"
			}
			result, err := freshProvider().start(t.Context(), c, input)
			if err != nil || result.Existing != tc.differentRequest || (result.NextStep == "") != tc.differentRequest {
				t.Fatalf("repaired start guidance = %#v, %v", result, err)
			}
			if result.State != stateOpen || number(t, c.db, "SELECT COUNT(*) FROM members") != 1 ||
				len(h.annotations) != 1 {
				t.Fatalf("repaired start = %#v", result)
			}
		})
	}
}

func TestPlanAndCallerRoles(t *testing.T) {
	t.Parallel()
	t.Run("Should retain accepted legacy post fields and publish accurate execution policy", func(t *testing.T) {
		t.Parallel()
		raw, err := fs.ReadFile(FS(), "extension.json")
		if err != nil {
			t.Fatal(err)
		}
		type publishedTool struct {
			ReadOnly        bool `json:"read_only"`
			ConcurrencySafe bool `json:"concurrency_safe"`
			Destructive     bool `json:"destructive"`
			InputSchema     struct {
				AdditionalProperties *bool `json:"additionalProperties"`
				Properties           map[string]struct {
					MaxItems  int `json:"maxItems"`
					MaxLength int `json:"maxLength"`
				} `json:"properties"`
			} `json:"input_schema"`
		}
		var manifest struct {
			Resources struct {
				Tools map[string]publishedTool `json:"tools"`
			} `json:"resources"`
		}
		if err := json.Unmarshal(raw, &manifest); err != nil {
			t.Fatal(err)
		}
		tools := manifest.Resources.Tools
		post := tools["post"].InputSchema
		if post.AdditionalProperties == nil || !*post.AdditionalProperties ||
			post.Properties["captures"].MaxItems != 0 ||
			post.Properties["text"].MaxLength != maxMessageBytes {
			t.Fatalf("post contract = %+v", post)
		}
		for id, tool := range tools {
			destructive := id == "stop" || id == "retire" || id == "finish" || id == "restart"
			if tool.Destructive != destructive || tool.ConcurrencySafe != tool.ReadOnly {
				t.Errorf("%s execution policy = %+v", id, tool)
			}
		}
		if !tools["restart"].Destructive || tools["restart"].ReadOnly {
			t.Fatal("restart must be published as a destructive write")
		}
		if !tools["status"].ReadOnly {
			t.Fatal("status must be published as a read-only snapshot")
		}
	})

	t.Run("Should read stored status without making a Host API call or changing rows", func(t *testing.T) {
		t.Parallel()
		p, c, _ := newTestSwarm(t)
		id := startTestSwarm(t, p, c).SwarmID
		before := number(t, c.db, "SELECT total_changes()")
		c.host = nil
		got, err := status(t.Context(), c, statusInput{})
		if err != nil || got.SwarmID != id || got.State != stateOpen ||
			number(t, c.db, "SELECT total_changes()") != before {
			t.Fatalf("status changed the store: %+v, %v", got, err)
		}
	})
	t.Run("Should validate group names and keep the last valid plan", func(t *testing.T) {
		t.Parallel()
		p, c, _ := newTestSwarm(t)
		started := startTestSwarm(t, p, c)
		member, err := p.add(t.Context(), c, addTestInput("api"))
		if err != nil {
			t.Fatal(err)
		}
		groups := []group{{Name: "billing", Title: "Billing"}}
		if _, err := plan(t.Context(), c, planInput{Groups: &groups}); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"all", "lead", "operator", "api"} {
			groups = []group{{Name: name, Title: "Reserved"}}
			_, err := plan(t.Context(), c, planInput{Groups: &groups})
			wantCode(t, err, "name_invalid")
		}
		groups = make([]group, maxGroups+1)
		_, err = plan(t.Context(), c, planInput{Groups: &groups})
		wantCode(t, err, "too_large")
		c.caller.SessionID = member.SessionID
		_, err = plan(t.Context(), c, planInput{})
		wantCode(t, err, "forbidden")
		if number(t, c.db, "SELECT COUNT(*) FROM groups WHERE swarm_id=? AND name='billing'", started.SwarmID) != 1 {
			t.Fatal("rejected plan changed the valid groups")
		}
	})
	t.Run("Should scope reads and operator identity to daemon-stamped callers", func(t *testing.T) {
		t.Parallel()
		p, c, _ := newTestSwarm(t)
		started := startTestSwarm(t, p, c)
		c.subject = "sess-lead"
		for _, kind := range []string{"human", "automation", "daemon", "extension", callerSession} {
			c.caller = sdk.ToolCaller{Kind: kind}
			if kind == callerSession {
				c.caller.SessionID = "outsider"
			}
			a, err := c.actor(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			id := started.SwarmID
			if kind == "human" {
				if a.role != roleOperator {
					t.Fatalf("human actor = %#v", a)
				}
				id = ""
			} else if a.role == roleOperator {
				t.Fatalf("%s became the operator", kind)
			}
			got, err := status(t.Context(), c, statusInput{SwarmID: id})
			if err != nil || got.SwarmID != started.SwarmID {
				t.Fatalf("%s status = %#v, %v", kind, got, err)
			}
			if _, err := list(t.Context(), c, listInput{}); err != nil {
				t.Fatal(err)
			}
			if kind != "human" {
				_, err = configure(t.Context(), c, settingsInput{Set: &settingsUpdate{LiveMembers: new(3)}})
				wantCode(t, err, "forbidden")
			}
		}
		if number(t, c.db, "SELECT SUM(read_seq) FROM members") != 0 {
			t.Fatal("status or list advanced a cursor")
		}
		_, err := status(t.Context(), c, statusInput{SwarmID: "sw_missing"})
		wantCode(t, err, "swarm_not_found")
	})
}
