package session

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"

	"github.com/compozy/compozy/internal/acp"
	attachmentspkg "github.com/compozy/compozy/internal/attachments"
	compozyconfig "github.com/compozy/compozy/internal/config"
	eventspkg "github.com/compozy/compozy/internal/events"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	deriveRouteOneCommand = "SEAT=1 codex --acp"
	deriveRouteTwoCommand = "SEAT=2 codex --acp"
)

type deriveHarness struct {
	*harness
	db *globaldb.GlobalDB
}

// newDeriveHarness wires a real global DB as catalog, creation/derivation store,
// prompt admission store, and ledger, plus a second agent "b" (codex) that declares two
// routes with distinct commands.
// Extra options receive the harness DB so fault-injecting wrappers can embed it; they
// override the default wiring.
func newDeriveHarness(t *testing.T, extraOpts ...func(*globaldb.GlobalDB) Option) *deriveHarness {
	t.Helper()
	h := newHarness(t)
	db := openManagerInputQueueStore(t)
	registerManagerInputQueueWorkspace(t, db, h)
	setDeriveAgentB(t, h, deriveRoutes(h, deriveRouteOneCommand, deriveRouteTwoCommand))
	dh := &deriveHarness{harness: h, db: db}
	dh.restartManager(t, extraOpts...)
	return dh
}

// restartManager replaces the harness manager with a fresh one over the same home and DB.
func (h *deriveHarness) restartManager(t *testing.T, extraOpts ...func(*globaldb.GlobalDB) Option) {
	t.Helper()
	opts := []Option{
		WithSessionCatalog(h.db), WithEventLedger(h.db), WithSessionPromptAdmissionStore(h.db),
	}
	for _, extra := range extraOpts {
		opts = append(opts, extra(h.db))
	}
	h.manager = newManagerWithHarness(t, h.harness, opts...)
	cleanupTestManager(t, h.manager)
}

func deriveRoutes(h *harness, commands ...string) []compozyconfig.RoleFallback {
	routes := make([]compozyconfig.RoleFallback, 0, len(commands))
	for _, command := range commands {
		routes = append(routes, compozyconfig.RoleFallback{
			Provider: "codex", Model: h.cfg.Providers["codex"].Models.Default, Command: command,
		})
	}
	return routes
}

func setDeriveAgentB(t *testing.T, h *harness, chain []compozyconfig.RoleFallback) {
	t.Helper()
	workspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	agents := make([]compozyconfig.AgentDef, 0, len(workspace.Agents)+1)
	for _, agent := range workspace.Agents {
		if agent.Name != "b" {
			agents = append(agents, agent)
		}
	}
	agents = append(agents, compozyconfig.AgentDef{
		Name: "b", Provider: "codex", Prompt: "You are agent b.", FallbackChain: chain,
	})
	workspace.Agents = agents
	h.resolver.upsert(&workspace)
}

// newDeriveSource creates a logical user session on "coder" and runs two settled turns.
func (h *deriveHarness) newDeriveSource(t *testing.T) *Session {
	t.Helper()
	created, err := h.manager.CreateAccepted(testutil.Context(t), new(CreateAcceptedOpts{
		Session: CreateOpts{AgentName: "coder", Name: "Migration cleanup", Workspace: h.workspaceID},
	}))
	if err != nil {
		t.Fatalf("CreateAccepted(source) error = %v", err)
	}
	source, ok := h.manager.Get(created.ID)
	if !ok {
		t.Fatalf("Get(%q) did not find the source", created.ID)
	}
	for _, text := range []string{"Start the migration", "Now run the tests"} {
		events, err := h.manager.Prompt(testutil.Context(t), source.ID, text)
		if err != nil {
			t.Fatalf("Prompt(%q) error = %v", text, err)
		}
		collectEvents(t, events)
	}
	return source
}

func (h *deriveHarness) continueOpts(source *Session, key string) ContinueSessionOpts {
	return ContinueSessionOpts{
		SourceSessionID: source.ID, WorkspaceID: h.workspaceID, AgentName: "b", IdempotencyKey: key,
	}
}

func (h *deriveHarness) promptMessages() []string {
	h.driver.mu.Lock()
	defer h.driver.mu.Unlock()
	messages := make([]string, 0, len(h.driver.promptCalls))
	for _, call := range h.driver.promptCalls {
		messages = append(messages, call.Message)
	}
	return messages
}

func (h *deriveHarness) waitForPromptCount(t *testing.T, want int) []string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		messages := h.promptMessages()
		if len(messages) >= want {
			return messages
		}
		if time.Now().After(deadline) {
			t.Fatalf("prompt calls = %d, want %d", len(messages), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (h *deriveHarness) derivedLedgerRows(t *testing.T, sessionID string) []store.EventSummary {
	t.Helper()
	rows, err := h.db.ListEventSummaries(testutil.Context(t), store.EventSummaryQuery{
		ReadScope: store.ReadScope{AllProfiles: true}, Type: eventspkg.SessionDerived,
		SessionID: sessionID, Limit: 10,
	})
	if err != nil {
		t.Fatalf("ListEventSummaries() error = %v", err)
	}
	return rows
}

func (h *deriveHarness) childMeta(t *testing.T, childID string) store.SessionMeta {
	t.Helper()
	child, ok := h.manager.Get(childID)
	if !ok {
		t.Fatalf("Get(%q) did not find the child", childID)
	}
	return readMeta(t, child.MetaPath())
}

// The selected source profile fences fresh derivations and receipt replay without changing
// persisted request fingerprints. Owning suite: manager derive integration with real SQLite.
func TestDeriveSourceProfileFence(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"continue", "fork"} {
		t.Run("Should fence "+kind+" before creation and after source deletion", func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			source := h.newDeriveSource(t)
			derive := func(key, profile string) (DeriveResult, error) {
				if kind == "continue" {
					opts := h.continueOpts(source, key)
					opts.SourceProfileID = profile
					return h.manager.ContinueSession(t.Context(), opts)
				}
				return h.manager.ForkSession(
					t.Context(),
					ForkSessionOpts{
						SourceSessionID: source.ID,
						WorkspaceID:     h.workspaceID,
						IdempotencyKey:  key,
						SourceProfileID: profile,
					},
				)
			}
			if _, err := derive("foreign-fresh", "foreign-profile"); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("foreign fresh = %v, want not found", err)
			}
			first, err := derive("owner-retry", "")
			if err != nil {
				t.Fatalf("initial derive: %v", err)
			}
			fresh, err := derive("owner-fresh", store.DefaultProfileID)
			if err != nil || fresh.Replayed || fresh.ChildSessionID == first.ChildSessionID {
				t.Fatalf("matching-profile fresh derive = %+v, %v, want a new child", fresh, err)
			}
			if err := h.manager.Stop(t.Context(), source.ID); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.Delete(t.Context(), source.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := derive("owner-retry", "foreign-profile"); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("foreign replay = %v, want not found", err)
			}
			replay, err := derive("owner-retry", store.DefaultProfileID)
			if err != nil || !replay.Replayed || replay.ChildSessionID != first.ChildSessionID {
				t.Fatalf("owner replay = %+v, %v, want original child", replay, err)
			}
		})
	}
}

func TestRemoteDeriveReceiptOwner(t *testing.T) {
	t.Parallel()
	for _, kind := range []store.LineageKind{store.LineageKindContinue, store.LineageKindFork} {
		t.Run("Should replay "+string(kind)+" only for the original sender after source deletion", func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			source := h.newDeriveSource(t)
			const key = "remote-retry"
			caller := func(computer string) context.Context {
				return WithToolActor(t.Context(), toolspkg.Scope{RemoteCaller: &toolspkg.RemoteCaller{
					ComputerID: computer, SessionID: "sender", AgentName: "builder",
				}})
			}
			derive := func(ctx context.Context) (DeriveResult, error) {
				workspace, profile, err := h.manager.RemoteDeriveOwner(ctx, source.ID, key, kind)
				if err != nil {
					return DeriveResult{}, err
				}
				if workspace != h.workspaceID || profile != store.DefaultProfileID {
					t.Fatalf("destination = %q, %q", workspace, profile)
				}
				if kind == store.LineageKindContinue {
					opts := h.continueOpts(source, key)
					opts.ProfileID, opts.SourceProfileID = profile, profile
					return h.manager.ContinueSession(ctx, opts)
				}
				return h.manager.ForkSession(ctx, ForkSessionOpts{
					SourceSessionID: source.ID, WorkspaceID: workspace, IdempotencyKey: key,
					ProfileID: profile, SourceProfileID: profile,
				})
			}
			first, err := derive(caller("studio"))
			if err != nil || first.ChildSessionID == "" {
				t.Fatalf("first derive = %+v, %v", first, err)
			}
			if err := h.manager.Stop(t.Context(), source.ID); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.Delete(t.Context(), source.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := derive(caller("other")); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("foreign sender = %v", err)
			}
			replay, err := derive(caller("studio"))
			if err != nil || !replay.Replayed || replay.ChildSessionID != first.ChildSessionID {
				t.Fatalf("replay = %+v, %v", replay, err)
			}
		})
	}
}

type workerResumeCatalog struct {
	*globaldb.GlobalDB
	fail atomic.Bool
}

func (c *workerResumeCatalog) RegisterSessionWithCreationIdentity(
	ctx context.Context, row *store.SessionInfo, identity store.SessionCreationIdentity,
) (store.SessionCreationRegistration, error) {
	if c.fail.Load() && row.SessionType == string(SessionTypeSpawned) && row.State == string(StateStarting) {
		return store.SessionCreationRegistration{}, errDeriveInjectedCrash
	}
	return c.GlobalDB.RegisterSessionWithCreationIdentity(ctx, row, identity)
}

func (c *workerResumeCatalog) RegisterSession(ctx context.Context, row *store.SessionInfo) error {
	if c.fail.Load() && row.SessionType == string(SessionTypeSpawned) && row.State == string(StateStarting) {
		return errDeriveInjectedCrash
	}
	return c.GlobalDB.RegisterSession(ctx, row)
}

const carriedWorkerMessage = "Keep this worker's history"

func (h *deriveHarness) stoppedReplacementWorker(ctx context.Context, t *testing.T, parentID string) *Session {
	t.Helper()
	worker, err := h.manager.Spawn(ctx, &SpawnOpts{ParentSessionID: parentID, AgentName: "coder", TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	events, err := h.manager.Prompt(ctx, worker.ID, carriedWorkerMessage)
	if err != nil {
		t.Fatal(err)
	}
	collectEvents(t, events)
	if err := h.manager.Stop(ctx, worker.ID); err != nil {
		t.Fatal(err)
	}
	return worker
}

func assertCarriedWorkerHistory(ctx context.Context, t *testing.T, h *deriveHarness, id string) {
	t.Helper()
	page, err := h.manager.TranscriptPage(ctx, id, transcript.PageQuery{})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(page.Entries)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(encoded, []byte(carriedWorkerMessage)) {
		t.Fatalf("worker transcript has lost its original message: %s", encoded)
	}
}

func deriveTestCreator(origin, level string, tools []string) Creator {
	creator := Creator{
		Origin: workspaceaccess.Origin{
			Kind:    workspaceaccess.ActorAgentSession,
			Ceiling: workspaceaccess.Unrestricted,
		},
		StartedBy: store.SessionStartedBy{
			Kind:        origin,
			SessionID:   "caller",
			Title:       "Review",
			WorkspaceID: "other",
		},
		Limits: &store.CreatorLimits{
			Level:           level,
			WorkspaceAccess: workspaceaccess.Unrestricted,
			Tools:           &tools,
			PathsMode:       store.PermissionInherit,
		},
	}
	if origin == "computer" {
		creator.StartedBy.ComputerID = "laptop"
		creator.Origin.Kind = workspaceaccess.ActorRemoteAgent
	}
	return creator
}

func (h *deriveHarness) deriveWithCreator(t *testing.T, kind string, source *Session, creator Creator) *Info {
	t.Helper()
	var result DeriveResult
	var err error
	if kind == "continue" {
		opts := h.continueOpts(source, "creator")
		opts.Creator = creator
		result, err = h.manager.ContinueSession(t.Context(), opts)
	} else {
		opts := h.forkOpts(source, "creator")
		opts.Creator = creator
		result, err = h.manager.ForkSession(t.Context(), opts)
	}
	if err != nil {
		t.Fatal(err)
	}
	info, err := h.manager.Status(t.Context(), result.ChildSessionID)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

// UT-011. A derived session cannot exceed the source or the initiating agent.
func TestDerivedCreatorLimits(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"continue", "fork"} {
		for _, origin := range []string{"session", "computer"} {
			t.Run("Should intersect the "+origin+" creator and source for "+kind, func(t *testing.T) {
				t.Parallel()
				h := newDeriveHarness(t, creatorTestTools)
				setHarnessAgentLevel(h.harness, compozyconfig.PermissionModeApproveAll)
				grantCreatorTestTargets(t, h.harness)
				source := h.newDeriveSource(t)
				authority := h.manager.mcpAuthorityResolver()
				h.manager.SetMCPAuthorityResolver(
					lineageAuthorityFunc(func(ctx context.Context, id string) (store.SessionPermissionPolicy, error) {
						policy, err := authority.EffectiveMCPAuthority(ctx, id)
						if id == source.ID {
							policy.ToolsMode = store.PermissionList
							policy.Tools = []string{toolspkg.ToolIDSkillView.String()}
						}
						return policy, err
					}),
				)
				creator := deriveTestCreator(origin, "approve-reads", []string{toolspkg.ToolIDTerminalExec.String()})
				child := h.deriveWithCreator(t, kind, source, creator)
				requireCreatorCeiling(t, h, child, source.ID, creator.StartedBy, nil)
			})
			t.Run("Should keep earlier remote limits for "+kind+" by a wider "+origin+" creator", func(t *testing.T) {
				t.Parallel()
				h, info, previous := newRemoteCreatorSession(t)
				h.promptSource(t, info.ID, "Review this change")
				source, ok := h.manager.Get(info.ID)
				if !ok {
					t.Fatalf("missing source %q", info.ID)
				}
				allowed := []string{toolspkg.ToolIDSkillView.String()}
				requireCreatorCeiling(t, h, source.Info(), "", previous.StartedBy, allowed)
				creator := deriveTestCreator(origin, "approve-all", []string{
					toolspkg.ToolIDSkillView.String(), toolspkg.ToolIDTerminalExec.String(),
				})
				child := h.deriveWithCreator(t, kind, source, creator)
				requireCreatorCeiling(t, h, child, source.ID, creator.StartedBy, allowed)
			})
		}
	}
}

func TestContinueSession(t *testing.T) {
	t.Parallel()

	// Invariant: the existing worker remains resumable, with intact history after a failed admission.
	// Owner: daemon start lifecycle. Suite: TestContinueSession.
	t.Run("Should preserve a carried worker across failed and successful resume", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		fault := &workerResumeCatalog{}
		h := newDeriveHarness(t, func(db *globaldb.GlobalDB) Option {
			fault.GlobalDB = db
			return WithSessionCatalog(fault)
		})
		source := h.newDeriveSource(t)
		worker := h.stoppedReplacementWorker(ctx, t, source.ID)
		opts := h.continueOpts(source, "worker-resume")
		opts.ReplaceSource = true
		if _, err := h.manager.ContinueSession(ctx, opts); err != nil {
			t.Fatal(err)
		}
		fault.fail.Store(true)
		_, err := h.manager.Resume(ctx, worker.ID)
		fault.fail.Store(false)
		if !errors.Is(err, errDeriveInjectedCrash) {
			t.Fatalf("worker resume failure = %v", err)
		}
		assertCarriedWorkerHistory(ctx, t, h, worker.ID)
		resumed, err := h.manager.Resume(ctx, worker.ID)
		if err != nil || resumed.Info().State != StateActive {
			t.Fatalf("worker resume = %v, %v", resumed, err)
		}
		assertCarriedWorkerHistory(ctx, t, h, worker.ID)
	})

	// Invariant: a running worker under any predecessor blocks replacement of the visible parent.
	// Owner: daemon replacement admission. Suite: TestContinueSession.
	t.Run("Should refuse replacement while a worker carried across two switches is active", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		ctx := t.Context()
		a := h.newDeriveSource(t)
		worker := h.stoppedReplacementWorker(ctx, t, a.ID)
		opts := h.continueOpts(a, "worker-chain-first")
		opts.ReplaceSource = true
		b, err := h.manager.ContinueSession(ctx, opts)
		if err != nil {
			t.Fatalf("replace A: %v", err)
		}
		opts.SourceSessionID, opts.IdempotencyKey, opts.AgentName = b.ChildSessionID, "worker-chain-second", "coder"
		c, err := h.manager.ContinueSession(ctx, opts)
		if err != nil {
			t.Fatalf("replace B: %v", err)
		}
		if _, err := h.manager.Resume(ctx, worker.ID); err != nil {
			t.Fatal(err)
		}
		opts.SourceSessionID, opts.IdempotencyKey, opts.AgentName = c.ChildSessionID, "worker-chain-retry", "b"
		_, err = h.manager.ContinueSession(ctx, opts)
		if blocked, ok := errors.AsType[*store.SessionReplacementBlockedError](err); !ok || blocked.Work != "children" {
			t.Fatalf("replace C with active worker: %v, want children refusal", err)
		}
		if err := h.manager.Stop(ctx, worker.ID); err != nil {
			t.Fatal(err)
		}
		if result, err := h.manager.ContinueSession(ctx, opts); err != nil || result.Replayed {
			t.Fatalf("replace C after worker stops = %+v, %v, want fresh success", result, err)
		}
	})

	// Invariant: a child successor's active runtime blocks replacement of the parent.
	// Owner: daemon replacement admission. Suite: TestContinueSession.
	t.Run("Should refuse replacement while the visible successor of a child is active", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		parent := h.newDeriveSource(t)
		child := h.newDeriveSource(t)
		if _, err := h.manager.AdoptSession(ctx, h.workspaceID, child.ID, parent.ID); err != nil {
			t.Fatal(err)
		}
		opts := h.continueOpts(child, "replace-child")
		opts.ReplaceSource = true
		replacement, err := h.manager.ContinueSession(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		opts.SourceSessionID, opts.IdempotencyKey = parent.ID, "replace-parent"
		_, err = h.manager.ContinueSession(ctx, opts)
		if blocked, ok := errors.AsType[*store.SessionReplacementBlockedError](err); !ok || blocked.Work != "children" {
			t.Fatalf("replace parent while %s is active = %v, want children refusal", replacement.ChildSessionID, err)
		}
	})

	// Invariant: replacement stops the previous runtime and preserves its read-only history.
	// Owner: daemon derive lifecycle. Suite: TestContinueSession.
	t.Run("Should replace an idle source and replay the same child", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		ctx := testutil.Context(t)
		opts := h.continueOpts(source, "replace-source")
		opts.ReplaceSource = true
		result, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || result.Child == nil {
			t.Fatalf("ContinueSession(replace) = %+v, %v", result, err)
		}
		history, err := h.manager.Status(ctx, source.ID)
		if err != nil || history == nil || history.State != StateStopped || history.ArchivedAt != nil {
			t.Fatalf("Status(source) = %+v, %v, want stopped, unarchived history", history, err)
		}
		page, _, err := h.manager.InheritedTranscript(ctx, result.Child, transcript.PageQuery{Limit: 10})
		if err != nil || len(page.Entries) < 4 {
			t.Fatalf("InheritedTranscript(child) = %+v, %v, want source turns", page, err)
		}
		rewind := h.rewindOpts(t, source.ID, "Start the migration", "rewind-replaced-source")
		_, clearErr := h.manager.ClearConversation(ctx, source.ID)
		_, rewindErr := h.manager.RewindConversation(ctx, source.ID, rewind)
		for _, err := range []error{clearErr, rewindErr} {
			if refusal, ok := errors.AsType[*store.SessionReplacedError](
				err,
			); !ok ||
				refusal.SuccessorID != result.Child.ID {
				t.Fatalf("history mutation error = %v, want successor %s", err, result.Child.ID)
			}
		}
		after, _, err := h.manager.InheritedTranscript(ctx, result.Child, transcript.PageQuery{Limit: 10})
		if err != nil || after.Generation != page.Generation || after.MaxSequence != page.MaxSequence ||
			len(after.Entries) != len(page.Entries) {
			t.Fatalf("InheritedTranscript after refused edits = %+v, %v", after, err)
		}

		replay, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || !replay.Replayed || replay.ChildSessionID != result.Child.ID {
			t.Fatalf("ContinueSession(replay) = %+v, %v, want %s", replay, err, result.Child.ID)
		}
		opts.ReplaceSource = false
		if _, err := h.manager.ContinueSession(ctx, opts); !errors.Is(err, ErrDeriveIdempotencyConflict) {
			t.Fatalf("ContinueSession(replay without replacement) error = %v", err)
		}
	})

	// Invariant: replacement freezes the source's name, and deletion restores the same name.
	// Owner: daemon replacement lifecycle. Suite: TestContinueSession.
	t.Run("Should preserve the source name through replacement and restore", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var sourceID string
		hooks := &spyHookDispatcher{
			dispatchSessionPreStopFn: func(_ context.Context, payload hookspkg.SessionPreStopPayload) (hookspkg.SessionPreStopPayload, error) {
				if payload.SessionID == sourceID {
					payload.SessionName = "Hook title"
				}
				return payload, nil
			},
		}
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option { return WithHookSet(fullHookSet(hooks)) })
		source := h.newDeriveSource(t)
		sourceID = source.ID
		originalName := source.Info().Name
		opts := h.continueOpts(source, "freeze-source-name")
		opts.ReplaceSource = true
		replacement, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || replacement.Child == nil {
			t.Fatalf("ContinueSession() = %+v, %v, want a replacement", replacement, err)
		}
		_, renameErr := h.manager.Rename(ctx, h.workspaceID, sourceID, "Manual title")
		_, titleErr := h.manager.ApplyAutomaticSessionTitle(ctx, sourceID, "Automatic title")
		for operation, err := range map[string]error{"rename": renameErr, "automatic title": titleErr} {
			if replaced, ok := errors.AsType[*store.SessionReplacedError](err); !ok ||
				replaced.SuccessorID != replacement.Child.ID {
				t.Fatalf("%s = %v, want successor %s", operation, err, replacement.Child.ID)
			}
		}
		if name := readMeta(t, source.MetaPath()).Name; name != originalName {
			t.Fatalf("replaced source name = %q, want %q", name, originalName)
		}
		if err := h.manager.Delete(ctx, replacement.Child.ID); err != nil {
			t.Fatal(err)
		}
		restored, err := h.manager.Status(ctx, sourceID)
		if err != nil || restored.ReplacedBySessionID != "" || restored.Name != originalName {
			t.Fatalf("restored source = %+v, %v, want name %q", restored, err, originalName)
		}
		renamed, err := h.manager.Rename(ctx, h.workspaceID, sourceID, "Restored title")
		if err != nil || renamed.Name != "Restored title" {
			t.Fatalf("Rename(restored) = %+v, %v, want the new name", renamed, err)
		}
	})

	// Invariant: list and detail reflect the same successor after a cleared child is deleted.
	// Owner: daemon replacement read model and delete publication. Suite: TestContinueSession.
	t.Run("Should restore the chain and publish its changes after deleting a cleared successor", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		ctx := testutil.Context(t)
		a := h.newDeriveSource(t)
		opts := h.continueOpts(a, "chain-a-b")
		opts.ReplaceSource = true
		b, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || b.Child == nil {
			t.Fatalf("ContinueSession(A→B) = %+v, %v", b, err)
		}
		opts.SourceSessionID, opts.IdempotencyKey, opts.AgentName = b.Child.ID, "chain-b-c", "coder"
		c, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || c.Child == nil {
			t.Fatalf("ContinueSession(B→C) = %+v, %v", c, err)
		}
		assertSuccessor := func(want string) {
			t.Helper()
			info, err := h.manager.Status(ctx, a.ID)
			if err != nil || info.ReplacedBySessionID != want {
				t.Fatalf("Status(A) = %+v, %v, want successor %s", info, err, want)
			}
			infos, err := h.manager.ListAll(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range infos {
				if entry.ID == a.ID && entry.ReplacedBySessionID == want {
					return
				}
			}
			t.Fatalf("ListAll() did not name %s as the current successor of %s", want, a.ID)
		}
		assertSuccessor(c.Child.ID)
		cleared, err := h.manager.ClearConversation(ctx, c.Child.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := waitForSessionStartRun(ctx, h.manager.sessionStartRun(cleared.ID)); err != nil {
			t.Fatal(err)
		}
		if cleared.Info().Derivation != nil {
			t.Fatal("Clear did not reset the successor's derivation metadata")
		}
		changes, closeChanges, err := h.manager.SubscribeSessionCatalogEvents(ctx, CatalogScope{
			WorkspaceID: h.workspaceID, ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer closeChanges()
		if err := h.manager.Delete(ctx, cleared.ID); err != nil {
			t.Fatal(err)
		}
		assertSuccessor(b.Child.ID)
		refreshed := map[string]bool{}
		for !refreshed[a.ID] || !refreshed[b.Child.ID] {
			select {
			case change, ok := <-changes:
				if !ok {
					t.Fatal("catalog subscription closed before the restoration")
				}
				if change.Kind == CatalogEventUpserted {
					refreshed[change.SessionID] = true
				}
			case <-ctx.Done():
				t.Fatalf("catalog did not publish both predecessor changes: %v", refreshed)
			}
		}
	})

	// Invariant: an unsettled prompt blocks replacement without committing a receipt.
	// Owner: daemon derive admission. Suite: TestContinueSession.
	t.Run("Should refuse replacement while a prompt is being admitted", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		if _, err := source.beginExclusivePromptSetup(); err != nil {
			t.Fatal(err)
		}
		defer source.finishPromptSetup()
		ctx := testutil.Context(t)
		opts := h.continueOpts(source, "busy-replacement")
		opts.ReplaceSource = true
		_, err := h.manager.ContinueSession(ctx, opts)
		if !errors.Is(err, ErrDeriveTurnInProgress) {
			t.Fatalf("ContinueSession(busy source) error = %v, want ErrDeriveTurnInProgress", err)
		}
		_, found, err := h.db.SessionDerivationReceipt(ctx, h.workspaceID, opts.IdempotencyKey, store.DefaultProfileID)
		if err != nil || found {
			t.Fatalf("SessionDerivationReceipt(busy source) = %t, %v, want no receipt", found, err)
		}
	})

	// #1644: a worker a daemon restart stopped, continued by its orchestrator, stays listed in
	// the orchestrator's thread while its lineage keeps naming the stopped worker as the source.
	t.Run("Should list a child continued after a restart stop under its original parent", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		ctx := testutil.Context(t)
		conductor := h.newDeriveSource(t)
		worker, err := h.manager.CreateAccepted(ctx, new(CreateAcceptedOpts{Session: CreateOpts{
			AgentName: "coder", Name: "Worker", Workspace: h.workspaceID,
			Lineage: &store.SessionLineage{ParentSessionID: conductor.ID, Kind: store.LineageKindProvenance},
		}}))
		if err != nil {
			t.Fatalf("CreateAccepted(worker) error = %v", err)
		}
		events, err := h.manager.Prompt(ctx, worker.ID, "Build the tab bar")
		if err != nil {
			t.Fatalf("Prompt(worker) error = %v", err)
		}
		collectEvents(t, events)
		cause, detail := DaemonShutdownStopCause(true)
		if err := h.manager.StopWithCause(ctx, worker.ID, cause, detail); err != nil {
			t.Fatalf("StopWithCause(worker) error = %v", err)
		}
		result, err := h.manager.ContinueSession(ctx, ContinueSessionOpts{
			SourceSessionID: worker.ID, WorkspaceID: h.workspaceID, AgentName: "coder",
			IdempotencyKey: "restart-continue",
		})
		if err != nil || result.Child == nil {
			t.Fatalf("ContinueSession(worker) = %+v, %v", result, err)
		}
		replacement, err := h.manager.ContinueSession(ctx, ContinueSessionOpts{
			SourceSessionID: worker.ID, WorkspaceID: h.workspaceID, AgentName: "coder",
			IdempotencyKey: "restart-replacement", ReplaceSource: true,
		})
		if err != nil || replacement.Child == nil {
			t.Fatalf("ContinueSession(replace worker) = %+v, %v", replacement, err)
		}
		page, err := h.manager.ListPage(ctx, ListQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: h.workspaceID,
		})
		if err != nil {
			t.Fatalf("ListPage() error = %v", err)
		}
		children := map[string]*Info{}
		for _, info := range page.Sessions {
			children[info.ID] = info
		}
		if parent := children[conductor.ID]; parent == nil || parent.Children == nil || parent.Children.Total() != 1 {
			t.Fatalf("conductor progress = %+v, want one visible replacement child", parent)
		}
		if children[worker.ID] != nil {
			t.Fatalf("replaced worker %s still appears in the catalog", worker.ID)
		}
		for _, id := range []string{result.Child.ID, replacement.Child.ID} {
			listed := children[id]
			if listed == nil || listed.TreeParentSessionID != conductor.ID || listed.Lineage == nil ||
				listed.Lineage.Kind != store.LineageKindContinue || listed.Lineage.ParentSessionID != worker.ID {
				t.Fatalf(
					"continued worker row = %+v, want listed under %s with source %s",
					listed,
					conductor.ID,
					worker.ID,
				)
			}
		}
		if err := h.manager.Stop(ctx, replacement.Child.ID); err != nil {
			t.Fatal(err)
		}
		stoppedPage, err := h.manager.ListPage(ctx, ListQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: h.workspaceID,
		})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, candidate := range stoppedPage.Sessions {
			if candidate.ID == conductor.ID {
				found = candidate.Children != nil && candidate.Children.Total() == 1
			}
		}
		if !found {
			t.Fatal("durable replacement is missing from the conductor's child progress")
		}
	})

	t.Run("Should continue a large transcript into another agent with its source history pointer", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		h.manager.hostedMCP = &recordingHostedMCPLauncher{server: compozyconfig.MCPServer{
			Name: "hosted", Transport: compozyconfig.MCPServerTransportStdio, Command: "/bin/compozy",
		}}
		h.manager.toolUniverse = []toolspkg.ToolID{toolspkg.ToolIDSessionHistory}
		workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
		if err != nil {
			t.Fatal(err)
		}
		for index := range workspace.Agents {
			if workspace.Agents[index].Name == "b" {
				workspace.Agents[index].Tools = []string{toolspkg.ToolIDSessionHistory.String()}
			}
		}
		h.resolver.upsert(&workspace)
		source := h.newDeriveSource(t)
		for index := range 300 {
			turnID := fmt.Sprintf("large-%d", index/2)
			eventType := acp.EventTypeUserMessage
			if index%2 == 1 {
				eventType = acp.EventTypeAgentMessage
			}
			if err := h.manager.recordEvent(t.Context(), source, acp.AgentEvent{
				Type: eventType, TurnID: turnID, Text: fmt.Sprintf("large-%d ", index) + strings.Repeat("x", 2048),
				Timestamp: time.Now().UTC().Add(time.Duration(index) * time.Second),
			}); err != nil {
				t.Fatal(err)
			}
			if index%2 == 1 {
				if err := h.manager.recordEvent(
					t.Context(),
					source,
					acp.AgentEvent{Type: acp.EventTypeDone, TurnID: turnID, Timestamp: time.Now().UTC()},
				); err != nil {
					t.Fatal(err)
				}
			}
		}
		result, err := h.manager.ContinueSession(t.Context(), h.continueOpts(source, "large-continue"))
		if err != nil {
			t.Fatal(err)
		}
		sendDeriveChildPrompt(t, h, result.Child.ID, "continue", "large-child", "large-child-admission")
		prompts := h.promptMessages()
		block := prompts[len(prompts)-1]
		messages := resumeReplayMessagesFromPrompt(t, block)
		if !strings.Contains(messages[0].Content, "Start the migration") || messages[1].ID != deriveOmittedMessageID ||
			replayArrayBytes(messages) > compozyconfig.DefaultSessionDeriveMaxReplayBytes {
			t.Fatalf(
				"large continue replay lost pin, note, or bound: bytes=%d count=%d",
				replayArrayBytes(messages),
				len(messages),
			)
		}
		if !strings.Contains(block, "session_id: "+source.ID) || !strings.Contains(block, deriveWorkspaceLine) {
			t.Fatalf("child replay lacks source history pointer or workspace authority: %s", block)
		}
	})

	t.Run("Should commit the child, carry the context in its first prompt, and leave the source untouched",
		func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			source := h.newDeriveSource(t)
			sourceMetaBefore, err := os.ReadFile(source.MetaPath())
			if err != nil {
				t.Fatalf("ReadFile(source meta) error = %v", err)
			}
			sourceEventsBefore := len(readStoredEvents(t, source))
			sourceInfoBefore := source.Info()
			promptsBefore := len(h.promptMessages())

			opts := h.continueOpts(source, "idem_continue_1")
			opts.Message = "go"
			result, err := h.manager.ContinueSession(testutil.Context(t), opts)
			if err != nil {
				t.Fatalf("ContinueSession() error = %v", err)
			}
			child := result.Child
			lineage := store.NormalizeSessionLineage(child.ID, child.Lineage)
			if child.AgentName != "b" || lineage.ParentSessionID != source.ID || lineage.SpawnDepth != 1 ||
				lineage.Kind != store.LineageKindContinue || lineage.OriginAgentName != "coder" {
				t.Fatalf("child = %s lineage %+v, want agent b continued from %s", child.AgentName, lineage, source.ID)
			}
			if result.Seed != DeriveSeedReplay || result.FirstPrompt != store.SessionDerivationFirstPromptAdmitted ||
				result.Replayed || result.ReplayMessageCount != 4 || result.ThroughTurnID == "" {
				t.Fatalf("result = %+v, want replay seed, admitted, 4 messages, a through turn", result)
			}
			meta := h.childMeta(t, child.ID)
			if meta.Derivation == nil || meta.Derivation.IdempotencyKey != "idem_continue_1" ||
				meta.Derivation.FirstPrompt.AdmissionKey != "idem_continue_1:first" {
				t.Fatalf("child derivation = %+v, want key and first admission key", meta.Derivation)
			}
			imported := meta.ImportedContext
			if imported == nil || imported.MessageCount != 4 || imported.Bytes == 0 ||
				imported.ThroughTurnID != result.ThroughTurnID || imported.SourceMaxSequence == 0 {
				t.Fatalf("imported context = %+v, want 4 messages through %s", imported, result.ThroughTurnID)
			}

			prompts := h.waitForPromptCount(t, promptsBefore+1)
			first := prompts[promptsBefore]
			replayed, err := h.manager.ContinueSession(testutil.Context(t), opts)
			if err != nil || !replayed.Replayed || replayed.ChildSessionID != child.ID {
				t.Fatalf("ContinueSession(retry) = %+v, %v, want the recorded child", replayed, err)
			}
			if got := len(h.promptMessages()); got != promptsBefore+1 {
				t.Fatalf("prompt calls after retry = %d, want the first message sent once", got-promptsBefore)
			}
			for _, want := range []string{
				"Context rebuilt from log.\nThis session continues " + source.ID + " (agent: coder).",
				"Now run the tests",
				resumeReplayCloseTag + "\n\nUser request:\n\ngo",
			} {
				if !strings.Contains(first, want) {
					t.Fatalf("child first prompt = %q, want it to contain %q", first, want)
				}
			}
			waitForDeriveConsumption(t, h, child.ID)

			receipt, found, err := h.db.SessionDerivationReceipt(
				testutil.Context(t),
				h.workspaceID,
				"idem_continue_1",
				store.DefaultProfileID,
			)
			if err != nil || !found || receipt.ChildSessionID != child.ID ||
				receipt.Outcome.ReplayBytes != result.ReplayBytes {
				t.Fatalf("receipt = %+v found=%t err=%v, want the child's outcome", receipt, found, err)
			}
			rows := h.derivedLedgerRows(t, child.ID)
			if len(rows) != 1 {
				t.Fatalf("session.derived rows = %d, want 1", len(rows))
			}
			var payload map[string]any
			if err := json.Unmarshal(rows[0].ContentValue(), &payload); err != nil {
				t.Fatalf("decode session.derived payload: %v", err)
			}
			for _, key := range []string{
				"kind", "source_session_id", "origin_agent_name", "through_turn_id", "seed",
				"replay_message_count", "replay_bytes", "truncated", "omitted_count", "first_prompt",
				"idempotency_key",
			} {
				if _, ok := payload[key]; !ok {
					t.Fatalf("session.derived payload = %v, missing %q", payload, key)
				}
			}
			if _, err := store.LookupSessionOwner(testutil.Context(t), h.db, h.db, child.ID); err != nil {
				t.Fatalf("catalog row for child: %v", err)
			}

			sourceMetaAfter, err := os.ReadFile(source.MetaPath())
			if err != nil {
				t.Fatalf("ReadFile(source meta) error = %v", err)
			}
			sourceInfoAfter := source.Info()
			if !bytes.Equal(sourceMetaBefore, sourceMetaAfter) ||
				len(readStoredEvents(t, source)) != sourceEventsBefore ||
				sourceInfoAfter.TranscriptEpoch != sourceInfoBefore.TranscriptEpoch ||
				sourceInfoAfter.ACPSessionID != sourceInfoBefore.ACPSessionID ||
				sourceInfoAfter.RuntimeStatus != sourceInfoBefore.RuntimeStatus {
				t.Fatal("ContinueSession() changed the source session")
			}
		})

	t.Run("Should stage the context until the first prompt and carry it only once", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		result, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_staged"))
		if err != nil {
			t.Fatalf("ContinueSession() error = %v", err)
		}
		if result.FirstPrompt != store.SessionDerivationFirstPromptStaged {
			t.Fatalf("FirstPrompt = %q, want staged", result.FirstPrompt)
		}
		before := len(h.promptMessages())
		sendDeriveChildPrompt(t, h, result.Child.ID, "hi", "msg_hi", "idem_hi")
		sendDeriveChildPrompt(t, h, result.Child.ID, "again", "msg_again", "idem_again")
		prompts := h.promptMessages()
		if len(prompts) != before+2 {
			t.Fatalf("prompt calls = %d, want %d", len(prompts), before+2)
		}
		if !strings.Contains(prompts[before], resumeReplayOpenTag) || !strings.HasSuffix(prompts[before], "hi") {
			t.Fatalf("first child prompt = %q, want the carried context before hi", prompts[before])
		}
		if strings.Contains(prompts[before+1], resumeReplayOpenTag) {
			t.Fatalf("second child prompt = %q, want no carried context", prompts[before+1])
		}
		consumed := h.childMeta(t, result.Child.ID).ImportedContext.Consumed
		if consumed == nil || consumed.AdmissionKey != "idem_hi" || consumed.MessageID != "msg_hi" {
			t.Fatalf("consumed = %+v, want the hi admission", consumed)
		}
	})

	t.Run("Should return the recorded outcome on retry, conflict on a different request", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		first, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_retry"))
		if err != nil {
			t.Fatalf("ContinueSession() error = %v", err)
		}
		events, err := h.manager.Prompt(testutil.Context(t), source.ID, "source moved on")
		if err != nil {
			t.Fatalf("Prompt(source) error = %v", err)
		}
		collectEvents(t, events)
		stale := int64(0)
		retry := h.continueOpts(source, "idem_retry")
		retry.Fences = DeriveFences{ExpectedEpoch: &stale, ExpectedGeneration: &stale, ExpectedMaxSequence: &stale}
		second, err := h.manager.ContinueSession(testutil.Context(t), retry)
		if err != nil {
			t.Fatalf("ContinueSession(retry) error = %v", err)
		}
		if !second.Replayed || second.Child == nil || second.Child.ID != first.Child.ID ||
			second.ReplayBytes != first.ReplayBytes {
			t.Fatalf("retry = %+v, want the recorded outcome for %s", second, first.Child.ID)
		}
		conflict := h.continueOpts(source, "idem_retry")
		conflict.AgentName = "coder"
		if _, err := h.manager.ContinueSession(
			testutil.Context(t),
			conflict,
		); !errors.Is(
			err,
			ErrDeriveIdempotencyConflict,
		) {
			t.Fatalf("ContinueSession(conflict) error = %v, want ErrDeriveIdempotencyConflict", err)
		}
		if err := h.db.MarkDerivationChildDeleted(testutil.Context(t), first.Child.ID, time.Now()); err != nil {
			t.Fatalf("MarkDerivationChildDeleted() error = %v", err)
		}
		deleted, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_retry"))
		if err != nil || !deleted.Replayed || !deleted.ChildDeleted || deleted.Child != nil ||
			deleted.OriginAgentName == "" || deleted.OriginAgentName != first.OriginAgentName {
			t.Fatalf("retry after deletion = %+v, %v, want replayed child_deleted with the recorded origin agent %q",
				deleted, err, first.OriginAgentName)
		}
	})

	t.Run("Should create exactly one child for racing identical requests", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		const callers = 8
		ids := make([]string, callers)
		var wg sync.WaitGroup
		for index := range callers {
			wg.Go(func() {
				result, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_race"))
				if err != nil {
					t.Errorf("ContinueSession(%d) error = %v", index, err)
					return
				}
				ids[index] = result.ChildSessionID
			})
		}
		wg.Wait()
		for _, id := range ids[1:] {
			if id != ids[0] {
				t.Fatalf("child ids = %v, want one child", ids)
			}
		}
		if rows := h.derivedLedgerRows(t, ids[0]); len(rows) != 1 {
			t.Fatalf("session.derived rows = %d, want 1", len(rows))
		}
		entries, err := os.ReadDir(h.homePaths.SessionsDir)
		if err != nil {
			t.Fatalf("ReadDir(sessions) error = %v", err)
		}
		dirs := make([]string, 0, len(entries))
		for _, entry := range entries {
			if entry.IsDir() {
				dirs = append(dirs, entry.Name())
			}
		}
		if len(dirs) != 2 {
			t.Fatalf("session directories = %v, want only the source and the one child (losers swept)", dirs)
		}
	})

	t.Run("Should refuse unknown agents, archived sources, and stale fences without a receipt", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		unknown := h.continueOpts(source, "idem_unknown")
		unknown.AgentName = "nope"
		if _, err := h.manager.ContinueSession(testutil.Context(t), unknown); !errors.Is(err, ErrDeriveAgentNotFound) ||
			err.Error() != `no agent named "nope"` {
			t.Fatalf("ContinueSession(nope) error = %v, want agent not found", err)
		}
		stale := int64(99)
		fenced := h.continueOpts(source, "idem_fenced")
		fenced.Fences = DeriveFences{ExpectedEpoch: &stale, ExpectedGeneration: &stale, ExpectedMaxSequence: &stale}
		if _, err := h.manager.ContinueSession(testutil.Context(t), fenced); !errors.Is(err, ErrDeriveFenceConflict) {
			t.Fatalf("ContinueSession(stale fences) error = %v, want ErrDeriveFenceConflict", err)
		}
		unknown.Fences = fenced.Fences
		if _, err := h.manager.ContinueSession(testutil.Context(t), unknown); !errors.Is(err, ErrDeriveAgentNotFound) {
			t.Fatalf("ContinueSession(nope with stale fences) error = %v, want agent not found", err)
		}
		for _, key := range []string{"idem_unknown", "idem_fenced"} {
			if _, found, err := h.db.SessionDerivationReceipt(
				testutil.Context(t),
				h.workspaceID,
				key, store.DefaultProfileID); err != nil ||
				found {
				t.Fatalf("receipt %s found=%t err=%v, want none", key, found, err)
			}
		}
		if err := h.manager.Stop(testutil.Context(t), source.ID); err != nil {
			t.Fatalf("Stop(source) error = %v", err)
		}
		if _, err := h.manager.Archive(testutil.Context(t), h.workspaceID, source.ID); err != nil {
			t.Fatalf("Archive(source) error = %v", err)
		}
		archived := h.continueOpts(source, "idem_archived")
		for _, replaceSource := range []bool{false, true} {
			archived.ReplaceSource = replaceSource
			_, err := h.manager.ContinueSession(testutil.Context(t), archived)
			if !errors.Is(err, ErrDeriveSourceArchived) || !errors.Is(err, ErrSessionArchived) {
				t.Fatalf(
					"ContinueSession(archived, replace=%t) error = %v, want ErrDeriveSourceArchived",
					replaceSource,
					err,
				)
			}
		}
	})

	for _, firstMessage := range []string{"", "continue now"} {
		t.Run(
			"Should run the chosen cross-provider runtime with first message "+fmt.Sprintf("%q", firstMessage),
			func(t *testing.T) {
				t.Parallel()
				h := newDeriveHarness(t)
				source := h.newDeriveSource(t)
				opts := h.continueOpts(source, "idem_explicit_runtime")
				opts.AgentName = "coder"
				opts.Message = firstMessage
				opts.Runtime = &DeriveRuntime{
					Provider:        "codex",
					Model:           "gpt-6-astra",
					ReasoningEffort: "high",
					Speed:           "normal",
				}
				result, err := h.manager.ContinueSession(t.Context(), opts)
				if err != nil {
					t.Fatalf("ContinueSession() error = %v", err)
				}
				if firstMessage == "" {
					sendDeriveChildPrompt(t, h, result.Child.ID, "first", "msg_explicit_first", "idem_explicit_first")
				} else {
					h.waitForPromptCount(t, 3)
					waitForDeriveConsumption(t, h, result.Child.ID)
					child, _ := h.manager.Get(result.Child.ID)
					waitForCondition(t, "first derived turn settled", func() bool { return !child.IsPrompting() })
				}
				sendDeriveChildPrompt(t, h, result.Child.ID, "second", "msg_explicit_second", "idem_explicit_second")
				child, _ := h.manager.Get(result.Child.ID)
				info := child.Info()
				for _, runtime := range []RuntimeSelection{info.RequestedRuntime(), info.EffectiveRuntime()} {
					if runtime.Provider != "codex" || runtime.Model != "gpt-6-astra" ||
						runtime.ReasoningEffort != "high" || runtime.Speed != "normal" {
						t.Fatalf("child runtime = %+v, want codex/gpt-6-astra/high/normal", runtime)
					}
				}
				userEvents := 0
				for _, event := range readStoredEvents(t, child) {
					if event.Type != string(acp.EventTypeUserMessage) {
						continue
					}
					var payload struct {
						Runtime *acp.PromptRuntime `json:"prompt_runtime"`
					}
					if err := json.Unmarshal([]byte(event.Content), &payload); err != nil {
						t.Fatalf("Unmarshal(user event) error = %v", err)
					}
					if runtime := payload.Runtime; runtime == nil || runtime.Provider != "codex" ||
						runtime.Model != "gpt-6-astra" || runtime.ReasoningEffort != "high" || runtime.Speed != "normal" {
						t.Fatalf("prompt_runtime = %+v, want codex/gpt-6-astra/high/normal", runtime)
					}
					userEvents++
				}
				if userEvents != 2 {
					t.Fatalf("user events = %d, want first and second turns", userEvents)
				}
			},
		)
	}

	t.Run("Should select the chosen runtime on the unbound child and bind it", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		opts := h.continueOpts(source, "idem_runtime")
		opts.AgentName = compozyconfig.DefaultAgentName
		opts.Runtime = &DeriveRuntime{Provider: "codex", Model: "gpt-6-astra", ReasoningEffort: "high", Speed: "normal"}
		result, err := h.manager.ContinueSession(testutil.Context(t), opts)
		if err != nil {
			t.Fatalf("ContinueSession(runtime codex) error = %v", err)
		}
		assertSelected := func(t *testing.T, info *Info) {
			t.Helper()
			selected := info.SelectedRuntime
			if selected == nil || selected.Provider != "codex" || selected.ReasoningEffort != "high" ||
				info.RuntimeSelectionRevision != 1 {
				t.Fatalf("child selected runtime = %+v rev %d, want codex/high at rev 1",
					selected, info.RuntimeSelectionRevision)
			}
		}
		assertSelected(t, result.Child)
		if err := h.manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
		h.restartManager(t)
		resumed, err := h.manager.Resume(testutil.Context(t), result.Child.ID)
		if err != nil {
			t.Fatalf("Resume(child) error = %v", err)
		}
		assertSelected(t, resumed.Info())
		startsBefore := len(h.driver.startCalls)
		sendDeriveChildPrompt(t, h, result.Child.ID, "go", "msg_runtime_go", "idem_runtime_go")
		h.driver.mu.Lock()
		provider := h.driver.startCalls[startsBefore].ProviderName
		h.driver.mu.Unlock()
		if provider != "codex" {
			t.Fatalf("first bind provider = %q, want the chosen codex runtime", provider)
		}
	})

	// Invariant: continuation overlays merge with agent defaults at the first bind.
	// Owning layer and canonical suite: TestContinueSession, with driver I/O captured here.
	t.Run("Should retain inherited ACP mode when a continuation overrides thinking", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		for index := range workspace.Agents {
			if workspace.Agents[index].Name == "b" {
				workspace.Agents[index].Permissions = string(compozyconfig.PermissionModeApproveAll)
				workspace.Agents[index].SetACPOptions([]compozyconfig.ACPOptionSelection{
					{ID: "mode", ValueID: "agent-full-access"},
					{ID: "thinking", BoolValue: new(true)},
				})
			}
		}
		h.resolver.upsert(&workspace)
		opts := h.continueOpts(source, "idem_acp_overlay")
		opts.Runtime = &DeriveRuntime{
			Provider: "codex",
			ACPOptions: []acp.SessionConfigOptionSelection{
				{ID: "thinking", BoolValue: new(false)},
			},
		}
		result, err := h.manager.ContinueSession(t.Context(), opts)
		if err != nil {
			t.Fatalf("ContinueSession() error = %v", err)
		}
		startsBefore := len(h.driver.startCalls)
		sendDeriveChildPrompt(t, h, result.Child.ID, "go", "msg_acp_overlay", "idem_acp_prompt")
		h.driver.mu.Lock()
		options := h.driver.startCalls[startsBefore].ACPOptions
		h.driver.mu.Unlock()
		if len(options) != 2 || options[0].ID != "mode" || options[0].ValueID != "agent-full-access" ||
			options[1].ID != "thinking" || options[1].BoolValue == nil || *options[1].BoolValue {
			t.Fatalf("launch ACP options = %+v, want inherited mode and explicit thinking=false", options)
		}
	})

	for _, choice := range []string{"runtime", "route"} {
		t.Run(
			"Should refuse an unstartable chosen "+choice+" without falling back to the source provider",
			func(t *testing.T) {
				t.Parallel()
				h := newDeriveHarness(t)
				source := h.newDeriveSource(t)
				setDeriveAgentB(
					t,
					h.harness,
					[]compozyconfig.RoleFallback{
						{Provider: "codex", Model: "gpt-6-astra", ReasoningEffort: "high", Speed: "normal"},
						{Provider: "claude", Model: source.Info().Model},
					},
				)
				opts := h.continueOpts(source, "idem_runtime_refused")
				if choice == "route" {
					opts.Route = 1
				} else {
					opts.Runtime = &DeriveRuntime{
						Provider:        "codex",
						Model:           "gpt-6-astra",
						ReasoningEffort: "high",
						Speed:           "normal",
					}
				}
				result, err := h.manager.ContinueSession(t.Context(), opts)
				if err != nil {
					t.Fatalf("ContinueSession() error = %v", err)
				}
				refusal := errors.New("chosen provider cannot start")
				h.driver.mu.Lock()
				startsBefore := len(h.driver.startCalls)
				h.driver.startHook = func(start acp.StartOpts, sequence int) (*fakeProcess, error) {
					if start.ProviderName == "codex" {
						return nil, refusal
					}
					return newFakeProcess(
						start.AgentName, start.Command, start.Cwd, fmt.Sprintf("acp-%d", sequence),
					), nil
				}
				h.driver.mu.Unlock()
				_, err = h.manager.SendPrompt(t.Context(), result.Child.ID, SendPromptOpts{Message: "go"})
				if !errors.Is(err, refusal) {
					t.Fatalf("SendPrompt() error = %v, want chosen runtime refusal", err)
				}
				h.driver.mu.Lock()
				starts := append([]acp.StartOpts(nil), h.driver.startCalls[startsBefore:]...)
				h.driver.mu.Unlock()
				if len(starts) != 1 || starts[0].ProviderName != "codex" {
					t.Fatalf("start attempts = %+v, want only the chosen codex runtime", starts)
				}
				child, _ := h.manager.Get(result.Child.ID)
				info := child.Info()
				if info.RuntimeFailure == "" || info.RuntimeStatus != RuntimeStatusUnbound ||
					info.RequestedRuntime().Provider != "codex" || info.SelectedRuntime.Provider != "codex" ||
					info.ACPSessionID != "" {
					t.Fatalf("child after refusal = %+v, want visible failure and unbound chosen codex", info)
				}
				for _, event := range readStoredEvents(t, child) {
					if event.Type == string(acp.EventTypeUserMessage) {
						t.Fatal("refused runtime dispatched a user message")
					}
				}
			},
		)
	}
	t.Run("Should record the declared route and bind the first prompt on its command", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		outOfRange := h.continueOpts(source, "idem_route_3")
		outOfRange.Route = 3
		if _, err := h.manager.ContinueSession(
			testutil.Context(t),
			outOfRange,
		); !errors.Is(
			err,
			ErrDeriveRouteNotFound,
		) {
			t.Fatalf("ContinueSession(route 3) error = %v, want ErrDeriveRouteNotFound", err)
		}
		routed := h.continueOpts(source, "idem_route_2")
		routed.Route = 2
		result, err := h.manager.ContinueSession(testutil.Context(t), routed)
		if err != nil {
			t.Fatalf("ContinueSession(route 2) error = %v", err)
		}
		if selected := result.Child.SelectedRuntime; selected == nil || selected.Provider != "codex" {
			t.Fatalf("child selected runtime = %+v, want route 2's provider", selected)
		}
		pending := h.childMeta(t, result.Child.ID).Derivation.PendingRoute
		if pending == nil || pending.Index != 2 ||
			pending.CommandFingerprint != compozyconfig.CommandFingerprint(deriveRouteTwoCommand) {
			t.Fatalf("pending route = %+v, want route 2 with its fingerprint", pending)
		}
		startsBefore := len(h.driver.startCalls)
		sendDeriveChildPrompt(t, h, result.Child.ID, "go", "msg_route_go", "idem_route_go")
		h.driver.mu.Lock()
		command := h.driver.startCalls[startsBefore].Command
		h.driver.mu.Unlock()
		if command != deriveRouteTwoCommand {
			t.Fatalf("first bind command = %q, want route 2's command", command)
		}
		if h.childMeta(t, result.Child.ID).Derivation.PendingRoute != nil {
			t.Fatal("pending route kept after it bound")
		}
	})

	t.Run("Should fail the first bind with route_not_found when the route was removed", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		routed := h.continueOpts(source, "idem_route_removed")
		routed.Route = 2
		result, err := h.manager.ContinueSession(testutil.Context(t), routed)
		if err != nil {
			t.Fatalf("ContinueSession(route 2) error = %v", err)
		}
		setDeriveAgentB(t, h.harness, deriveRoutes(h.harness, deriveRouteOneCommand))
		startsBefore := len(h.driver.startCalls)
		_, err = h.manager.SendPrompt(testutil.Context(t), result.Child.ID, SendPromptOpts{Message: "go"})
		if !errors.Is(err, ErrDeriveRouteNotFound) {
			t.Fatalf("SendPrompt() error = %v, want ErrDeriveRouteNotFound", err)
		}
		child, _ := h.manager.Get(result.Child.ID)
		info := child.Info()
		if info.ACPSessionID != "" || len(h.driver.startCalls) != startsBefore ||
			!strings.HasPrefix(info.RuntimeFailure, "route_not_found: agent \"b\" declares 1 route(s); route 2") {
			t.Fatalf("child after failed bind = acp %q failure %q, want unbound with route_not_found",
				info.ACPSessionID, info.RuntimeFailure)
		}
	})
}

func TestDeriveCarriedContextLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("Should keep a staged context across a manager restart", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		result, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_restart"))
		if err != nil {
			t.Fatalf("ContinueSession() error = %v", err)
		}
		if err := h.manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
		h.restartManager(t)
		if _, err := h.manager.Resume(testutil.Context(t), result.Child.ID); err != nil {
			t.Fatalf("Resume(child) error = %v", err)
		}
		before := len(h.promptMessages())
		sendDeriveChildPrompt(t, h, result.Child.ID, "hi after restart", "msg_restart", "idem_restart_hi")
		prompts := h.promptMessages()
		if len(prompts) != before+1 || !strings.Contains(prompts[before], "Start the migration") ||
			!strings.HasSuffix(prompts[before], "hi after restart") {
			t.Fatalf("prompt after restart = %q, want the carried context before hi", prompts[len(prompts)-1])
		}
	})

	t.Run("Should flatten a continue of a continued child exactly once", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		b, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_ab"))
		if err != nil {
			t.Fatalf("ContinueSession(A→B) error = %v", err)
		}
		sendDeriveChildPrompt(t, h, b.Child.ID, "B own turn", "msg_b", "idem_b")
		childB, _ := h.manager.Get(b.Child.ID)
		c, err := h.manager.ContinueSession(testutil.Context(t), ContinueSessionOpts{
			SourceSessionID: childB.ID, WorkspaceID: h.workspaceID, AgentName: "coder", IdempotencyKey: "idem_bc",
		})
		if err != nil {
			t.Fatalf("ContinueSession(B→C) error = %v", err)
		}
		imported := h.childMeta(t, c.Child.ID).ImportedContext
		var messages []transcript.Message
		if err := json.Unmarshal([]byte(imported.MessagesJSON), &messages); err != nil {
			t.Fatalf("decode C imported context: %v", err)
		}
		contents := make([]string, 0, len(messages))
		for _, message := range messages {
			contents = append(contents, message.Content)
		}
		joined := strings.Join(contents, "|")
		if !strings.Contains(joined, "Start the migration") || !strings.Contains(joined, "B own turn") ||
			strings.Contains(joined, resumeReplayOpenTag) || strings.Contains(joined, "This session continues") {
			t.Fatalf("C carried = %q, want A's messages then B's own, never nested framing", joined)
		}
		if strings.Index(joined, "Start the migration") > strings.Index(joined, "B own turn") {
			t.Fatalf("C carried = %q, want A's messages before B's", joined)
		}
	})

	t.Run("Should retain inherited omissions when a nested continue fits its budget", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		h.manager.hostedMCP = &recordingHostedMCPLauncher{server: compozyconfig.MCPServer{
			Name: "hosted", Transport: compozyconfig.MCPServerTransportStdio, Command: "/bin/compozy",
		}}
		h.manager.toolUniverse = []toolspkg.ToolID{toolspkg.ToolIDSessionHistory}
		workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
		if err != nil {
			t.Fatal(err)
		}
		for index := range workspace.Agents {
			if workspace.Agents[index].Name == "b" {
				workspace.Agents[index].Tools = []string{toolspkg.ToolIDSessionHistory.String()}
			}
		}
		workspace.Config.Session.Derive = compozyconfig.SessionDeriveConfig{MaxReplayBytes: 8192, MaxMessageBytes: 4096}
		h.resolver.upsert(&workspace)
		source := h.newDeriveSource(t)
		timestamp := h.manager.now().UTC()
		for index := range 20 {
			turnID := fmt.Sprintf("inherited-%d", index/2)
			eventType := acp.EventTypeUserMessage
			if index%2 == 1 {
				eventType = acp.EventTypeAgentMessage
			}
			if err := h.manager.recordEvent(t.Context(), source, acp.AgentEvent{
				Type: eventType, TurnID: turnID, Text: strings.Repeat("x", 2048),
				Timestamp: timestamp.Add(time.Duration(index) * time.Second),
			}); err != nil {
				t.Fatal(err)
			}
			if index%2 == 1 {
				if err := h.manager.recordEvent(t.Context(), source, acp.AgentEvent{
					Type:      acp.EventTypeDone,
					TurnID:    turnID,
					Timestamp: timestamp.Add(time.Duration(index) * time.Second),
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
		b, err := h.manager.ContinueSession(t.Context(), h.continueOpts(source, "inherited-ab"))
		if err != nil {
			t.Fatal(err)
		}
		importedB := h.childMeta(t, b.Child.ID).ImportedContext
		if importedB.OmittedCount == 0 || !importedB.Truncated {
			t.Fatalf("B imported context = %+v, want omitted history", importedB)
		}
		workspace.Config.Session.Derive = compozyconfig.DefaultSessionDeriveConfig()
		h.resolver.upsert(&workspace)
		sendDeriveChildPrompt(t, h, b.Child.ID, "B own settled turn", "inherited-b", "inherited-b-admission")
		c, err := h.manager.ContinueSession(t.Context(), ContinueSessionOpts{
			SourceSessionID: b.Child.ID, WorkspaceID: h.workspaceID, AgentName: "b", IdempotencyKey: "inherited-bc",
		})
		if err != nil {
			t.Fatal(err)
		}
		importedC := h.childMeta(t, c.Child.ID).ImportedContext
		if importedC.SourceSessionID != b.Child.ID || importedC.OmittedCount != importedB.OmittedCount ||
			!importedC.Truncated || c.OmittedCount != importedB.OmittedCount || !c.Truncated {
			t.Fatalf("C imported = %+v outcome = %+v, want B's omission evidence with B as source", importedC, c)
		}
		messages, err := decodeImportedMessages(importedC)
		if err != nil {
			t.Fatal(err)
		}
		if messages[1].ID != deriveOmittedMessageID ||
			replayArrayBytes(messages) >= workspace.Config.Session.Derive.MaxReplayBytes {
			t.Fatalf("C flattened replay must retain omission note and fit without new omissions: %+v", messages)
		}
		sendDeriveChildPrompt(t, h, c.Child.ID, "C first turn", "inherited-c", "inherited-c-admission")
		prompts := h.promptMessages()
		block := prompts[len(prompts)-1]
		if !strings.Contains(block, "session_id: "+b.Child.ID) || strings.Contains(block, "session_id: "+source.ID) {
			t.Fatalf("C replay history pointer must target immediate source B: %s", block)
		}
	})

	t.Run("Should prepend the imported context when the child's history is rebuilt", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		result, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_rebuild"))
		if err != nil {
			t.Fatalf("ContinueSession() error = %v", err)
		}
		sendDeriveChildPrompt(t, h, result.Child.ID, "child turn", "msg_child", "idem_child")
		child, _ := h.manager.Get(result.Child.ID)
		block, count, err := h.manager.buildResumeReplay(testutil.Context(t), child)
		if err != nil {
			t.Fatalf("buildResumeReplay() error = %v", err)
		}
		if strings.Count(block, resumeReplayOpenTag) != 1 || !strings.HasPrefix(block, contextRebuiltMarkerSummary) ||
			strings.Index(block, "Start the migration") > strings.Index(block, "child turn") || count < 5 {
			t.Fatalf("rebuild block = %q (%d messages), want imported context before the child's own", block, count)
		}
	})

	t.Run("Should discard the imported context when the child conversation is cleared", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		result, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_clear"))
		if err != nil {
			t.Fatalf("ContinueSession() error = %v", err)
		}
		cleared, err := h.manager.ClearConversation(testutil.Context(t), result.Child.ID)
		if err != nil {
			t.Fatalf("ClearConversation() error = %v", err)
		}
		meta := readMeta(t, cleared.MetaPath())
		lineage := store.NormalizeSessionLineage(meta.ID, meta.Lineage)
		if meta.ImportedContext != nil || meta.Derivation != nil || lineage.Kind != store.LineageKindContinue {
			t.Fatalf("cleared meta derivation=%v imported=%v lineage=%+v, want both gone and lineage kept",
				meta.Derivation, meta.ImportedContext, lineage)
		}
	})
}

func TestDerivePreview(t *testing.T) {
	t.Parallel()

	t.Run("Should report the numbers the continue records without writing", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		sourceMetaBefore, err := os.ReadFile(source.MetaPath())
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		preview, err := h.manager.DerivePreview(testutil.Context(t), h.workspaceID, source.ID, "")
		if err != nil {
			t.Fatalf("DerivePreview() error = %v", err)
		}
		if preview.Cut != nil || preview.MaxSequence == 0 || preview.MessageCount != 4 ||
			preview.SourceMessageCount != 4 {
			t.Fatalf("preview = %+v, want whole-session numbers", preview)
		}
		sourceMetaAfter, _ := os.ReadFile(source.MetaPath())
		if !bytes.Equal(sourceMetaBefore, sourceMetaAfter) {
			t.Fatal("DerivePreview() changed the source meta")
		}
		opts := h.continueOpts(source, "idem_preview")
		opts.Fences = DeriveFences{
			ExpectedEpoch: &preview.Epoch, ExpectedGeneration: &preview.Generation,
			ExpectedMaxSequence: &preview.MaxSequence,
		}
		result, err := h.manager.ContinueSession(testutil.Context(t), opts)
		if err != nil {
			t.Fatalf("ContinueSession(preview fences) error = %v", err)
		}
		if result.ReplayMessageCount != preview.MessageCount || result.ReplayBytes != preview.ReplayBytes {
			t.Fatalf("result %d/%d, preview %d/%d, want equal", result.ReplayMessageCount, result.ReplayBytes,
				preview.MessageCount, preview.ReplayBytes)
		}
	})

	t.Run("Should bound the preview and the continue by the source workspace overlay", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		workspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		workspace.Config.Session.Derive = compozyconfig.SessionDeriveConfig{MaxReplayBytes: 400, MaxMessageBytes: 64}
		h.resolver.upsert(&workspace)

		preview, err := h.manager.DerivePreview(testutil.Context(t), h.workspaceID, source.ID, "")
		if err != nil {
			t.Fatalf("DerivePreview() error = %v", err)
		}
		if !preview.Truncated || preview.OmittedCount == 0 || preview.MessageCount == 0 {
			t.Fatalf("preview = %+v, want truncated by the workspace's 400-byte budget", preview)
		}
		result, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_overlay"))
		if err != nil {
			t.Fatalf("ContinueSession() error = %v", err)
		}
		if result.ReplayMessageCount != preview.MessageCount || result.ReplayBytes != preview.ReplayBytes ||
			!result.Truncated {
			t.Fatalf("result %+v, preview %+v, want the same bounded numbers", result, preview)
		}
	})

	t.Run("Should continue an empty source with an empty carried context", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		created, err := h.manager.CreateAccepted(testutil.Context(t), new(CreateAcceptedOpts{
			Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID},
		}))
		if err != nil {
			t.Fatalf("CreateAccepted() error = %v", err)
		}
		source, _ := h.manager.Get(created.ID)
		result, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_empty"))
		if err != nil || result.ReplayMessageCount != 0 || result.Truncated {
			t.Fatalf("ContinueSession(empty) = %+v, %v, want zero carried messages", result, err)
		}
		if imported := h.childMeta(
			t,
			result.Child.ID,
		).ImportedContext; imported == nil ||
			imported.MessagesJSON != "[]" {
			t.Fatalf("imported context = %+v, want an empty array", imported)
		}
	})

	t.Run("Should note an open source turn and exclude it", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent)
			go func() {
				defer close(events)
				close(entered)
				<-release
				emitDonePromptEvents(events, proc.handle.SessionID, req.TurnID)
			}()
			return events, nil
		}
		running, err := h.manager.Prompt(testutil.Context(t), source.ID, "still running")
		if err != nil {
			t.Fatalf("Prompt(running) error = %v", err)
		}
		<-entered
		result, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_running"))
		close(release)
		collectEvents(t, running)
		if err != nil {
			t.Fatalf("ContinueSession(running source) error = %v", err)
		}
		imported := h.childMeta(t, result.Child.ID).ImportedContext
		if !result.SourceTurnInProgress || !strings.Contains(imported.MessagesJSON, "compozy_turn_aborted") ||
			strings.Contains(imported.MessagesJSON, "still running") {
			t.Fatalf("imported = %s, want the aborted note and no open-turn content", imported.MessagesJSON)
		}
	})

	t.Run("Should read a crash-classifiable stopped source without repairing it", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		metaPath := source.MetaPath()
		if err := h.manager.Stop(testutil.Context(t), source.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		meta := readMeta(t, metaPath)
		meta.State = string(StateActive)
		meta.Liveness = &store.SessionLivenessMeta{SubprocessPID: 999999}
		if err := store.WriteSessionMeta(metaPath, &meta); err != nil {
			t.Fatalf("WriteSessionMeta() error = %v", err)
		}
		before, _ := os.ReadFile(metaPath)
		read, err := h.manager.readSessionMetaReadOnly(testutil.Context(t), source.ID)
		if err != nil || read.State != string(StateActive) {
			t.Fatalf("readSessionMetaReadOnly() = %s, %v, want the stored active document", read.State, err)
		}
		if _, err := h.manager.DerivePreview(testutil.Context(t), h.workspaceID, source.ID, ""); err != nil {
			t.Fatalf("DerivePreview(stopped) error = %v", err)
		}
		owner, err := h.manager.SessionOwner(testutil.Context(t), source.ID)
		if err != nil || owner.SessionID != source.ID || owner.WorkspaceID != h.workspaceID {
			t.Fatalf("SessionOwner(stopped) = %+v, %v, want %s in %s", owner, err, source.ID, h.workspaceID)
		}
		after, _ := os.ReadFile(metaPath)
		if !bytes.Equal(before, after) {
			t.Fatal("derive read path repaired the stopped source meta")
		}
	})
}

func sendDeriveChildPrompt(t *testing.T, h *deriveHarness, childID string, text string, messageID string, key string) {
	t.Helper()
	result, err := h.manager.SendPrompt(testutil.Context(t), childID, SendPromptOpts{
		Message: text, MessageID: messageID, IdempotencyKey: key,
	})
	if err != nil {
		t.Fatalf("SendPrompt(%q) error = %v", text, err)
	}
	if result.Events != nil {
		collectEvents(t, result.Events)
	}
}

func waitForDeriveConsumption(t *testing.T, h *deriveHarness, childID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		imported := h.childMeta(t, childID).ImportedContext
		if imported != nil && imported.Consumed != nil {
			if imported.Consumed.AdmissionKey == "" {
				t.Fatalf("consumed = %+v, want the first admission key", imported.Consumed)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("imported context was never marked consumed")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPromptProviderErrorHandoff(t *testing.T) {
	t.Parallel()

	t.Run("Should persist next_action handoff on a rate-limited user session turn", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() { cleanupSessionStop(t, h, sess.ID) })
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent, 1)
			events <- acp.AgentEvent{
				Type: acp.EventTypeError, SessionID: proc.handle.SessionID, TurnID: req.TurnID,
				Timestamp: time.Now().UTC(), Error: "HTTP 429 rate limit exceeded",
				ProviderError: &acp.ProviderErrorDiagnostic{
					Code: acp.ProviderErrorRateLimited, Provider: "claude",
					NextAction: acp.ProviderFailureActionRetry, Guidance: "retry later",
				},
			}
			close(events)
			return events, nil
		}
		events, err := h.manager.Prompt(testutil.Context(t), sess.ID, "hello")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		collectEvents(t, events)
		stored := storedEventByType(t, readStoredEvents(t, sess), acp.EventTypeError)
		payload := decodeStoredEventPayload(t, stored)
		providerError, _ := payload["provider_error"].(map[string]any)
		if providerError["next_action"] != string(acp.ProviderFailureActionHandoff) ||
			!strings.Contains(providerError["guidance"].(string), "compozy session continue "+sess.ID) {
			t.Fatalf("persisted provider_error = %v, want handoff naming the continue command", providerError)
		}
		if got := sess.Info().State; got != StateActive {
			t.Fatalf("session state = %s, want active after the failed turn", got)
		}
	})
}

var errDeriveInjectedCrash = errors.New("injected crash")

// deriveFaultStore is the creation/derivation store over the harness DB with a hook that
// runs right before the registration transaction.
type deriveFaultStore struct {
	*globaldb.GlobalDB
	mu     sync.Mutex
	calls  int
	after  func()
	before func(*store.SessionInfo, store.SessionCreationIdentity, store.SessionDerivationReceipt) error
}

func (s *deriveFaultStore) option(db *globaldb.GlobalDB) Option {
	s.GlobalDB = db
	return WithSessionCreationStore(s)
}

func (s *deriveFaultStore) RegisterDerivedSession(
	ctx context.Context,
	infoInput *store.SessionInfo,
	identity store.SessionCreationIdentity,
	receipt store.SessionDerivationReceipt,
) error {
	info := *infoInput

	s.mu.Lock()
	s.calls++
	hook := s.before
	s.mu.Unlock()
	if hook != nil {
		if err := hook(&(info), identity, receipt); err != nil {
			return err
		}
	}
	if err := s.GlobalDB.RegisterDerivedSession(ctx, &(info), identity, receipt); err != nil {
		return err
	}
	if s.after != nil {
		s.after()
	}
	return nil
}

// deriveAttentionFault fails attention reads for every session except spared while armed,
// a transient attention-store error right after a derived child's registration commits.
type deriveAttentionFault struct {
	*globaldb.GlobalDB
	armed  atomic.Bool
	spared atomic.Value
	failed atomic.Int32
}

func (a *deriveAttentionFault) option(db *globaldb.GlobalDB) Option {
	a.GlobalDB = db
	return WithSessionCatalog(a)
}

func (a *deriveAttentionFault) GetSessionAttention(
	ctx context.Context,
	sessionID string,
) (store.SessionAttention, error) {
	if spared, _ := a.spared.Load().(string); a.armed.Load() && sessionID != spared {
		a.failed.Add(1)
		return store.SessionAttention{}, errDeriveInjectedCrash
	}
	return a.GlobalDB.GetSessionAttention(ctx, sessionID)
}

// deriveQueueSummaryHook runs hook once, on the first input-queue read after it is set:
// the native gate's read, between the fork's source snapshot and its prompt slot.
type deriveQueueSummaryHook struct {
	*globaldb.GlobalDB
	hook atomic.Pointer[func()]
}

func (q *deriveQueueSummaryHook) option(db *globaldb.GlobalDB) Option {
	q.GlobalDB = db
	return WithSessionInputQueueStore(q)
}

func (q *deriveQueueSummaryHook) SessionInputQueueSummary(
	ctx context.Context,
	sessionID string,
) (store.SessionInputQueueSummary, error) {
	if hook := q.hook.Swap(nil); hook != nil {
		(*hook)()
	}
	return q.GlobalDB.SessionInputQueueSummary(ctx, sessionID)
}

// deriveLedgerFault drops session.derived writes while dropDerived is set, the durable
// state a crash between the child's commit and its event write leaves behind.
type deriveLedgerFault struct {
	*globaldb.GlobalDB
	dropDerived atomic.Bool
	reads       atomic.Int32
}

func (l *deriveLedgerFault) ListEventSummaries(
	ctx context.Context, query store.EventSummaryQuery,
) ([]store.EventSummary, error) {
	l.reads.Add(1)
	return l.GlobalDB.ListEventSummaries(ctx, query)
}

func (l *deriveLedgerFault) WriteEventSummary(ctx context.Context, summary store.EventSummary) error {
	if summary.Type == eventspkg.SessionDerived && l.dropDerived.Load() {
		return errDeriveInjectedCrash
	}
	return l.GlobalDB.WriteEventSummary(ctx, summary)
}

// deriveAdmissionFault fails the next claim of failKey, a crash before the admission.
type deriveAdmissionFault struct {
	*globaldb.GlobalDB
	mu      sync.Mutex
	failKey string
}

func (a *deriveAdmissionFault) ClaimSessionPromptAdmission(
	ctx context.Context,
	request store.SessionPromptAdmissionRequest,
) (store.SessionPromptAdmission, bool, error) {
	a.mu.Lock()
	fail := a.failKey != "" && request.IdempotencyKey == a.failKey
	if fail {
		a.failKey = ""
	}
	a.mu.Unlock()
	if fail {
		return store.SessionPromptAdmission{}, false, errDeriveInjectedCrash
	}
	return a.GlobalDB.ClaimSessionPromptAdmission(ctx, request)
}

func (h *deriveHarness) importedMessages(t *testing.T, childID string) []transcript.Message {
	t.Helper()
	imported := h.childMeta(t, childID).ImportedContext
	if imported == nil {
		t.Fatalf("child %s has no imported context", childID)
	}
	var messages []transcript.Message
	if err := json.Unmarshal([]byte(imported.MessagesJSON), &messages); err != nil {
		t.Fatalf("decode imported context: %v", err)
	}
	return messages
}

func importedContains(messages []transcript.Message, text string) bool {
	for _, message := range messages {
		if strings.Contains(message.Content, text) {
			return true
		}
	}
	return false
}

// rewindOpts resolves the durable user message with text and the current fences.
func (h *deriveHarness) rewindOpts(t *testing.T, sessionID string, text string, key string) ConversationRewindOptions {
	t.Helper()
	page, err := h.manager.TranscriptPage(testutil.Context(t), sessionID, transcript.PageQuery{Limit: 50})
	if err != nil {
		t.Fatalf("TranscriptPage() error = %v", err)
	}
	info, err := h.manager.Status(testutil.Context(t), sessionID)
	if err != nil {
		t.Fatalf("Status() error = %v", err)
	}
	for _, entry := range page.Entries {
		if transcript.UIMessageText(entry.Message) == text {
			return ConversationRewindOptions{
				MessageID: entry.Message.ID, IdempotencyKey: key, ExpectedEpoch: info.TranscriptEpoch,
				ExpectedGeneration: page.Generation, ExpectedMaxSequence: page.MaxSequence,
			}
		}
	}
	t.Fatalf("user message %q not found in %s", text, sessionID)
	return ConversationRewindOptions{}
}

func TestDeriveCommitBoundaries(t *testing.T) {
	t.Parallel()

	// Invariant: a committed switch admits the first message even if stopping the source fails.
	// Owner: daemon replacement settlement. Suite: TestDeriveCommitBoundaries.
	t.Run("Should return the admitted child and settle its accepted source at boot", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		var sourceID string
		hooks := &spyHookDispatcher{
			dispatchSessionPreStopFn: func(_ context.Context, payload hookspkg.SessionPreStopPayload) (hookspkg.SessionPreStopPayload, error) {
				if payload.SessionID == sourceID {
					return payload, errDeriveInjectedCrash
				}
				return payload, nil
			},
		}
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option { return WithHookSet(fullHookSet(hooks)) })
		source, err := h.manager.CreateAccepted(ctx, new(CreateAcceptedOpts{Session: CreateOpts{
			Workspace: h.workspaceID, AgentName: "coder",
		}}))
		if err != nil {
			t.Fatal(err)
		}
		sourceID = source.ID
		opts := ContinueSessionOpts{
			SourceSessionID: sourceID, WorkspaceID: h.workspaceID, AgentName: "b",
			ReplaceSource: true, Message: "keep going", IdempotencyKey: "settle-on-boot",
		}
		result, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || result.Child == nil || result.FirstPrompt != store.SessionDerivationFirstPromptAdmitted {
			t.Fatalf("ContinueSession() = %+v, %v, want committed child and admitted prompt", result, err)
		}
		status, err := h.manager.Status(ctx, sourceID)
		if err != nil || status.State != StateActive || status.RuntimeStatus != RuntimeStatusUnbound {
			t.Fatalf("source before reboot = %+v, %v, want accepted unbound session", status, err)
		}
		h.restartManager(t)
		if err := h.manager.RecoverPendingStops(ctx); err != nil {
			t.Fatal(err)
		}
		status, err = h.manager.Status(ctx, sourceID)
		if err != nil || status.State != StateStopped || status.ReplacedBySessionID != result.Child.ID {
			t.Fatalf("source after reboot = %+v, %v, want stopped with successor", status, err)
		}
	})

	// Invariant: a failed replacement stop leaves durable work and does not block other boot stops.
	// Owner: daemon stop recovery and session supervision. Suite: TestDeriveCommitBoundaries.
	t.Run("Should retry failed replacement stops and let boot recover the other sources", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		blocked := make(map[string]bool)
		hooks := &spyHookDispatcher{
			dispatchSessionPreStopFn: func(_ context.Context, payload hookspkg.SessionPreStopPayload) (hookspkg.SessionPreStopPayload, error) {
				if blocked[payload.SessionID] {
					return payload, errDeriveInjectedCrash
				}
				return payload, nil
			},
		}
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option { return WithHookSet(fullHookSet(hooks)) })
		first, second := h.newDeriveSource(t), h.newDeriveSource(t)
		for _, source := range []*Session{first, second} {
			blocked[source.ID] = true
			opts := h.continueOpts(source, "recover-"+source.ID)
			opts.ReplaceSource = true
			if child, err := h.manager.ContinueSession(ctx, opts); err != nil || child.Child == nil {
				t.Fatalf("ContinueSession() = %+v, %v", child, err)
			}
		}
		delete(blocked, second.ID)
		if err := h.manager.RecoverPendingStops(ctx); err != nil {
			t.Fatal(err)
		}
		pending, err := h.db.PendingReplacementStops(ctx)
		if err != nil || len(pending) != 1 || pending[0].SourceID != first.ID {
			t.Fatalf("PendingReplacementStops after recovery = %+v, %v", pending, err)
		}
		edge := store.SessionReplacementEdge{SourceID: first.ID, ChildID: pending[0].ChildID}
		retryAt := h.manager.replacementStopRetries[edge].next
		if err := h.manager.SweepReplacementStops(ctx, retryAt.Add(-time.Nanosecond)); err != nil {
			t.Fatal(err)
		}
		if got := h.manager.replacementStopRetries[edge].next; !got.Equal(retryAt) {
			t.Fatalf("retry before its deadline moved the next attempt to %v", got)
		}
		if err := h.manager.SweepReplacementStops(ctx, retryAt); err != nil {
			t.Fatal(err)
		}
		retry := h.manager.replacementStopRetries[edge]
		if retry.delay != 2*replacementStopRetryInitial {
			t.Fatalf("second failure delay = %v", retry.delay)
		}
		delete(blocked, first.ID)
		if err := h.manager.SweepReplacementStops(ctx, retry.next); err != nil {
			t.Fatal(err)
		}
		pending, err = h.db.PendingReplacementStops(ctx)
		if err != nil || len(pending) != 0 {
			t.Fatalf("PendingReplacementStops after eligible sweep = %+v, %v", pending, err)
		}
	})

	// Invariant: each failed stop receives its full backoff, even after a slow preceding stop.
	// Owner: daemon replacement supervision. Suite: TestDeriveCommitBoundaries.
	t.Run("Should start each replacement retry delay after its attempt", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		var elapsed atomic.Int64
		clock := func() time.Time { return base.Add(time.Duration(elapsed.Load())) }
		var firstID, secondID string
		var firstSlow atomic.Bool
		var secondAttempts atomic.Int64
		hooks := &spyHookDispatcher{
			dispatchSessionPreStopFn: func(_ context.Context, payload hookspkg.SessionPreStopPayload) (hookspkg.SessionPreStopPayload, error) {
				switch payload.SessionID {
				case firstID:
					if firstSlow.Swap(false) {
						elapsed.Add(int64(2 * replacementStopRetryInitial))
					}
				case secondID:
					secondAttempts.Add(1)
				default:
					return payload, nil
				}
				return payload, errDeriveInjectedCrash
			},
		}
		h := newDeriveHarness(t,
			func(*globaldb.GlobalDB) Option { return WithHookSet(fullHookSet(hooks)) },
			func(*globaldb.GlobalDB) Option { return WithNow(clock) },
		)
		first, second := h.newDeriveSource(t), h.newDeriveSource(t)
		firstID, secondID = min(first.ID, second.ID), max(first.ID, second.ID)
		for _, source := range []*Session{first, second} {
			opts := h.continueOpts(source, "backoff-"+source.ID)
			opts.ReplaceSource = true
			if result, err := h.manager.ContinueSession(ctx, opts); err != nil || result.Child == nil {
				t.Fatalf("ContinueSession() = %+v, %v", result, err)
			}
		}
		secondAttempts.Store(0)
		firstSlow.Store(true)
		if err := h.manager.SweepReplacementStops(ctx, clock()); err != nil {
			t.Fatal(err)
		}
		if count := secondAttempts.Load(); count != 1 {
			t.Fatalf("second stop attempts = %d, want 1", count)
		}
		elapsed.Add(int64(replacementStopRetryInitial - time.Nanosecond))
		if err := h.manager.SweepReplacementStops(ctx, clock()); err != nil {
			t.Fatal(err)
		}
		if count := secondAttempts.Load(); count != 1 {
			t.Fatalf("second stop attempts before its deadline = %d, want 1", count)
		}
		elapsed.Add(int64(time.Nanosecond))
		if err := h.manager.SweepReplacementStops(ctx, clock()); err != nil {
			t.Fatal(err)
		}
		if count := secondAttempts.Load(); count != 2 {
			t.Fatalf("second stop attempts at its deadline = %d, want 2", count)
		}
	})

	// Invariant: archive must refuse a replaced source before running another pre-stop hook.
	// Owner: daemon archive and replacement. Suite: TestDeriveCommitBoundaries.
	t.Run("Should refuse archive stop hooks after a replacement commits", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var sourceID string
		var hookCalls atomic.Int64
		hooks := &spyHookDispatcher{
			dispatchSessionPreStopFn: func(_ context.Context, payload hookspkg.SessionPreStopPayload) (hookspkg.SessionPreStopPayload, error) {
				if payload.SessionID == sourceID {
					hookCalls.Add(1)
					return payload, errDeriveInjectedCrash
				}
				return payload, nil
			},
		}
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option { return WithHookSet(fullHookSet(hooks)) })
		source := h.newDeriveSource(t)
		sourceID = source.ID
		opts := h.continueOpts(source, "archive-stop-after-replacement")
		opts.ReplaceSource = true
		replacement, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || replacement.Child == nil || source.Info().State != StateActive {
			t.Fatalf("ContinueSession() = %+v, %v, want a replacement with a live source", replacement, err)
		}
		calls := hookCalls.Load()
		// Simulate the live-member refusal from an archive attempt before the replacement committed.
		err = h.manager.archiveStoppingLiveMembers(ctx, sourceID, func(context.Context) error {
			return &archiveRequiresStoppedError{sessionID: sourceID, member: sourceID}
		}, nil)
		replaced, ok := errors.AsType[*store.SessionReplacedError](err)
		if !ok || replaced.SuccessorID != replacement.Child.ID || hookCalls.Load() != calls {
			t.Fatalf("archive stop = %v, hook calls = %d, want replacement refusal and %d calls",
				err, hookCalls.Load(), calls)
		}
	})

	// Invariant: archive applies a pre-stop patch only while the source can still stop for archive.
	// Owner: daemon guarded stop. Suite: TestDeriveCommitBoundaries.
	t.Run("Should discard an archive hook patch when replacement commits during the hook", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var replace func() error
		hooks := &spyHookDispatcher{
			dispatchSessionPreStopFn: func(_ context.Context, payload hookspkg.SessionPreStopPayload) (hookspkg.SessionPreStopPayload, error) {
				if replace == nil {
					return payload, nil
				}
				commit := replace
				replace = nil
				payload.SessionName = "Archive hook title"
				return payload, commit()
			},
		}
		const key = "replace-during-archive-hook"
		fault := &deriveAdmissionFault{failKey: deriveFirstAdmissionKey(key)}
		h := newDeriveHarness(t,
			func(*globaldb.GlobalDB) Option { return WithHookSet(fullHookSet(hooks)) },
			func(db *globaldb.GlobalDB) Option {
				fault.GlobalDB = db
				return WithSessionPromptAdmissionStore(fault)
			},
		)
		source := h.newDeriveSource(t)
		name := source.Info().Name
		var successor string
		replace = func() error {
			opts := h.continueOpts(source, key)
			opts.ReplaceSource, opts.Message = true, "Continue here"
			result, err := h.manager.ContinueSession(ctx, opts)
			if !errors.Is(err, errDeriveInjectedCrash) || result.Child == nil {
				return fmt.Errorf("ContinueSession() = %+v, %v, want committed child and failed admission", result, err)
			}
			successor = result.Child.ID
			return nil
		}
		_, err := h.manager.ArchiveWithStop(ctx, h.workspaceID, source.ID)
		replaced, ok := errors.AsType[*store.SessionReplacedError](err)
		if !ok || successor == "" || replaced.SuccessorID != successor {
			t.Fatalf("ArchiveWithStop() = %v, want replacement refusal naming %s", err, successor)
		}
		if info := source.Info(); info.Name != name || info.State != StateActive {
			t.Fatalf("source = %+v, want live with its original name %q", info, name)
		}
	})

	// Invariant: a verified stop can finish its durable receipt after the stopped row commits.
	// Owner: daemon stop settlement. Suite: TestDeriveCommitBoundaries.
	t.Run("Should settle a stopped predecessor on the next eligible sweep", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		var fail atomic.Bool
		fail.Store(true)
		h.manager.SetGoalCommandHandler(&stopGoalHandler{stop: func(_ context.Context, info *Info) error {
			if info.ID == source.ID && info.State == StateStopped && fail.Load() {
				return errDeriveInjectedCrash
			}
			return nil
		}})
		opts := h.continueOpts(source, "settle-after-stopped")
		opts.ReplaceSource = true
		result, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || result.Child == nil {
			t.Fatalf("ContinueSession() = %+v, %v", result, err)
		}
		status, err := h.manager.Status(ctx, source.ID)
		if err != nil || status.State != StateStopping || !h.manager.hasPendingStopSettlement(source.ID) {
			outcome, stopErr := h.manager.AwaitStopped(ctx, source.ID)
			t.Fatalf("source = %+v, %v, stop = %+v, %v, want stopping with pending settlement",
				status, err, outcome, stopErr)
		}
		if meta := readMeta(t, source.MetaPath()); meta.State != string(StateStopped) {
			t.Fatalf("persisted source state = %s, want stopped", meta.State)
		}
		receipt := h.manager.recoveredStopReceiptPath(source.ID)
		if _, err := os.Stat(receipt); err != nil {
			t.Fatal(err)
		}
		now := h.manager.now()
		if err := h.manager.SweepReplacementStops(ctx, now); err != nil {
			t.Fatal(err)
		}
		fail.Store(false)
		retryAt := h.manager.replacementStopRetries[store.SessionReplacementEdge{
			SourceID: source.ID, ChildID: result.Child.ID,
		}].next
		if retryAt.Before(now.Add(replacementStopRetryInitial)) {
			t.Fatalf("pending settlement did not enter backoff: %v", retryAt)
		}
		if err := h.manager.SweepReplacementStops(ctx, retryAt); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(
			receipt,
		); !errors.Is(err, os.ErrNotExist) ||
			h.manager.hasPendingStopSettlement(source.ID) {
			t.Fatalf("stop settlement remains pending: %v", err)
		}
		if count := countEventType(readStoredEvents(t, source), EventTypeSessionStopped); count != 1 {
			t.Fatalf("stop events = %d, want one", count)
		}
	})

	// Invariant: deleting the committed child can restore its source before a retry's stop commits.
	// Owner: guarded daemon stop. Suite: TestDeriveCommitBoundaries.
	t.Run("Should preserve a restored source when child deletion wins the stop race", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		var sourceID, childID string
		var beforeStop func() error
		var restoredPromptErr error
		var restoredPromptDone bool
		hooks := &spyHookDispatcher{
			dispatchSessionPreStopFn: func(_ context.Context, payload hookspkg.SessionPreStopPayload) (hookspkg.SessionPreStopPayload, error) {
				if payload.SessionID == sourceID && beforeStop != nil {
					return payload, beforeStop()
				}
				return payload, nil
			},
		}
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option { return WithHookSet(fullHookSet(hooks)) })
		source := h.newDeriveSource(t)
		sourceID = source.ID
		beforeStop = func() error { return errDeriveInjectedCrash }
		opts := h.continueOpts(source, "replacement-delete-race")
		opts.ReplaceSource = true
		result, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || result.Child == nil {
			t.Fatalf("ContinueSession() = %+v, %v", result, err)
		}
		childID = result.Child.ID
		beforeStop = func() error {
			beforeStop = nil
			if err := h.manager.Delete(ctx, childID); err != nil {
				return err
			}
			if _, err := h.manager.Resume(ctx, sourceID); err != nil {
				return err
			}
			events, err := h.manager.Prompt(ctx, sourceID, "work after restoration")
			restoredPromptErr = err
			if err == nil {
				restoredPromptDone = countAgentEvents(collectEvents(t, events), acp.EventTypeDone) == 1
			}
			return err
		}
		_, err = h.manager.ContinueSession(ctx, opts)
		if err != nil || beforeStop != nil {
			t.Fatalf("ContinueSession(replay) error = %v, want the deletion race exercised", err)
		}
		status, err := h.manager.Status(ctx, sourceID)
		if err != nil || status.State != StateActive || status.ReplacedBySessionID != "" {
			t.Fatalf("source after deleting the child = %+v, %v, want restored active session", status, err)
		}
		if restoredPromptErr != nil || !restoredPromptDone {
			t.Fatalf("restored source prompt completed = %t, error = %v", restoredPromptDone, restoredPromptErr)
		}
	})

	// Invariant: request cancellation after commit cannot leave the replaced source running.
	// Owner: daemon derive commit. Suite: TestDeriveCommitBoundaries.
	t.Run("Should stop a replaced source after the committed request is canceled", func(t *testing.T) {
		t.Parallel()
		fault := &deriveFaultStore{}
		h := newDeriveHarness(t, fault.option)
		source := h.newDeriveSource(t)
		ctx := testutil.Context(t)
		request, cancel := context.WithCancel(ctx)
		defer cancel()
		fault.after = cancel
		opts := h.continueOpts(source, "canceled-replacement")
		opts.ReplaceSource = true
		if _, err := h.manager.ContinueSession(request, opts); err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("ContinueSession(canceled after commit) = %v", err)
		}
		status, err := h.manager.Status(ctx, source.ID)
		if err != nil || status == nil || status.State != StateStopped {
			t.Fatalf("Status(canceled replacement) = %+v, %v, want stopped", status, err)
		}
		replayed, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || !replayed.Replayed || replayed.Child == nil {
			t.Fatalf("ContinueSession(replay after cancellation) = %+v, %v", replayed, err)
		}
	})

	t.Run("Should acknowledge the first message while binding and retain a failed bind on retry", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		binding := make(chan struct{})
		finish := make(chan struct{})
		release := sync.OnceFunc(func() { close(finish) })
		defer release()
		h.driver.startContextHook = func(ctx context.Context, _ acp.StartOpts, _ int) (*fakeProcess, error) {
			close(binding)
			select {
			case <-finish:
				return nil, errors.New("first bind fixture failed")
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		opts := h.continueOpts(source, "idem_async_bind")
		opts.Route = 1
		opts.Message = "start once"
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		result, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || result.Child == nil || result.FirstPrompt != store.SessionDerivationFirstPromptAdmitted {
			t.Fatalf("ContinueSession = %+v, %v, want the committed child before finishing bind", result, err)
		}
		select {
		case <-binding:
		case <-ctx.Done():
			t.Fatal("the detached bind did not start")
		}
		retry, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || !retry.Replayed || retry.ChildSessionID != result.Child.ID {
			t.Fatalf("ContinueSession during bind = %+v, %v, want the same child", retry, err)
		}
		release()
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
		retry, err = h.manager.ContinueSession(ctx, opts)
		if !errors.Is(err, ErrDeriveFirstPromptFailed) || retry.Child == nil ||
			retry.Child.ID != result.Child.ID || retry.Child.RuntimeFailure == "" {
			t.Fatalf(
				"ContinueSession after failed bind = %+v, %v, want a visible failure on the same child",
				retry,
				err,
			)
		}
	})

	t.Run("Should issue one registration transaction after the meta write with nothing observable yet",
		func(t *testing.T) {
			t.Parallel()
			fault := &deriveFaultStore{}
			h := newDeriveHarness(t, fault.option)
			source := h.newDeriveSource(t)
			var (
				gotInfo     store.SessionInfo
				gotIdentity store.SessionCreationIdentity
				gotReceipt  store.SessionDerivationReceipt
				metaExisted bool
				catalogRow  bool
				ledgerRows  int
				notified    bool
			)
			fault.before = func(
				infoInput *store.SessionInfo, identity store.SessionCreationIdentity, receipt store.SessionDerivationReceipt,
			) error {
				info := *infoInput

				gotInfo, gotIdentity, gotReceipt = info, identity, receipt
				_, statErr := os.Stat(filepath.Join(h.homePaths.SessionsDir, info.ID, store.SessionMetaName))
				metaExisted = statErr == nil
				_, lookupErr := store.LookupSessionOwner(testutil.Context(t), h.db, h.db, info.ID)
				catalogRow = lookupErr == nil
				ledgerRows = len(h.derivedLedgerRows(t, info.ID))
				h.notifier.mu.Lock()
				for _, created := range h.notifier.created {
					notified = notified || created.ID == info.ID
				}
				h.notifier.mu.Unlock()
				return nil
			}
			result, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_order"))
			if err != nil {
				t.Fatalf("ContinueSession() error = %v", err)
			}
			if fault.calls != 1 || gotInfo.ID != result.Child.ID || gotIdentity.CreationProfileRef == "" ||
				gotReceipt.ChildSessionID != result.Child.ID || gotReceipt.IdempotencyKey != "idem_order" {
				t.Fatalf("registration calls=%d info=%s identity=%+v receipt=%+v, want one transaction for %s",
					fault.calls, gotInfo.ID, gotIdentity, gotReceipt, result.Child.ID)
			}
			if !metaExisted || catalogRow || ledgerRows != 0 || notified {
				t.Fatalf("at registration: meta=%t catalog=%t session.derived=%d notified=%t, "+
					"want only the meta written", metaExisted, catalogRow, ledgerRows, notified)
			}
			err = h.db.RegisterDerivedSession(testutil.Context(t), &(gotInfo), gotIdentity, gotReceipt)
			if !errors.Is(err, store.ErrSessionDerivationExists) {
				t.Fatalf("RegisterDerivedSession(duplicate) error = %v, want ErrSessionDerivationExists", err)
			}
		})

	t.Run("Should sweep a child whose registration failed and create a fresh one on retry", func(t *testing.T) {
		t.Parallel()
		fault := &deriveFaultStore{}
		h := newDeriveHarness(t, fault.option)
		source := h.newDeriveSource(t)
		var failedID string
		fault.before = func(infoInput *store.SessionInfo, _ store.SessionCreationIdentity, _ store.SessionDerivationReceipt) error {
			info := *infoInput

			if failedID == "" {
				failedID = info.ID
				return errDeriveInjectedCrash
			}
			return nil
		}
		if _, err := h.manager.ContinueSession(
			testutil.Context(t), h.continueOpts(source, "idem_sweep"),
		); !errors.Is(err, errDeriveInjectedCrash) {
			t.Fatalf("ContinueSession(failing registration) error = %v, want the injected crash", err)
		}
		if _, err := os.Stat(filepath.Join(h.homePaths.SessionsDir, failedID)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("failed child directory stat error = %v, want swept", err)
		}
		if _, err := store.LookupSessionOwner(testutil.Context(t), h.db, h.db, failedID); err == nil {
			t.Fatal("failed child left a catalog row")
		}
		if _, found, err := h.db.SessionDerivationReceipt(
			testutil.Context(t), h.workspaceID, "idem_sweep", store.DefaultProfileID); err != nil || found {
			t.Fatalf("receipt after failed registration found=%t err=%v, want none", found, err)
		}
		retry, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_sweep"))
		if err != nil || retry.Replayed || retry.Child == nil || retry.Child.ID == failedID {
			t.Fatalf("ContinueSession(retry) = %+v, %v, want a fresh child", retry, err)
		}
		if rows := h.derivedLedgerRows(t, retry.Child.ID); len(rows) != 1 {
			t.Fatalf("session.derived rows = %d, want 1", len(rows))
		}
	})

	t.Run("Should never sweep a child whose registration committed before a failing projection",
		func(t *testing.T) {
			t.Parallel()
			fault := &deriveAttentionFault{}
			h := newDeriveHarness(t, fault.option)
			source := h.newDeriveSource(t)
			fault.spared.Store(source.ID)
			fault.armed.Store(true)
			result, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_post_commit"))
			fault.armed.Store(false)
			if fault.failed.Load() == 0 {
				t.Fatal("attention fault never fired after the registration")
			}
			receipt, found, receiptErr := h.db.SessionDerivationReceipt(
				testutil.Context(t), h.workspaceID, "idem_post_commit", store.DefaultProfileID)
			if receiptErr != nil || !found || receipt.ChildDeletedAt != nil {
				t.Fatalf("receipt found=%t err=%v tombstone=%v, want the committed receipt",
					found, receiptErr, receipt.ChildDeletedAt)
			}
			childID := receipt.ChildSessionID
			if err == nil {
				t.Fatal("ContinueSession() error = nil, want the post-commit activation failure")
			}
			if result.ChildSessionID != childID {
				t.Fatalf("ContinueSession() error result child = %q (err %v), want the committed child %s",
					result.ChildSessionID, err, childID)
			}
			assertCommittedChild := func(stage string) {
				t.Helper()
				metaPath := filepath.Join(h.homePaths.SessionsDir, childID, store.SessionMetaName)
				if _, statErr := os.Stat(metaPath); statErr != nil {
					t.Fatalf("%s: committed child meta stat error = %v, want it kept", stage, statErr)
				}
				if _, lookupErr := store.LookupSessionOwner(
					testutil.Context(t),
					h.db,
					h.db,
					childID,
				); lookupErr != nil {
					t.Fatalf("%s: committed child catalog row error = %v, want it kept", stage, lookupErr)
				}
			}
			assertCommittedChild("after the failing projection")
			fault.armed.Store(true)
			failedReplay, err := h.manager.ContinueSession(
				testutil.Context(t), h.continueOpts(source, "idem_post_commit"),
			)
			fault.armed.Store(false)
			if err == nil || failedReplay.ChildSessionID != childID {
				t.Fatalf("ContinueSession(failing replay read) child = %q (err %v), want the committed child %s",
					failedReplay.ChildSessionID, err, childID)
			}
			retry, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_post_commit"))
			if err != nil || !retry.Replayed || retry.ChildDeleted || retry.Child == nil || retry.Child.ID != childID {
				t.Fatalf("ContinueSession(retry) = %+v, %v, want the committed child %s replayed", retry, err, childID)
			}
			if err := h.manager.Shutdown(testutil.Context(t)); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}
			h.restartManager(t)
			assertCommittedChild("after restart")
			restarted, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_post_commit"))
			if err != nil || !restarted.Replayed || restarted.Child == nil || restarted.Child.ID != childID {
				t.Fatalf(
					"ContinueSession(after restart) = %+v, %v, want the committed child %s",
					restarted,
					err,
					childID,
				)
			}
		})

	t.Run("Should re-emit a session.derived lost after the commit exactly once after restart", func(t *testing.T) {
		t.Parallel()
		ledger := &deriveLedgerFault{}
		ledger.dropDerived.Store(true)
		h := newDeriveHarness(t, func(db *globaldb.GlobalDB) Option {
			ledger.GlobalDB = db
			return WithEventLedger(ledger)
		})
		source := h.newDeriveSource(t)
		result, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_lost_event"))
		if err != nil {
			t.Fatalf("ContinueSession() error = %v", err)
		}
		childID := result.Child.ID
		if rows := h.derivedLedgerRows(t, childID); len(rows) != 0 {
			t.Fatalf("session.derived rows before restart = %d, want the event lost", len(rows))
		}
		if err := h.manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
		h.restartManager(t)
		infos, err := h.manager.ListAll(testutil.Context(t))
		if err != nil {
			t.Fatalf("ListAll() error = %v", err)
		}
		listed := false
		for _, info := range infos {
			listed = listed || info.ID == childID
		}
		if !listed {
			t.Fatalf("child %s not listed after restart", childID)
		}
		for attempt, step := range []struct {
			retainedSince time.Time
			want          int
		}{
			// Retention removes the event of an older child, so its absence is no loss.
			{retainedSince: result.Child.CreatedAt.Add(time.Hour)},
			{want: 1},
			{},
		} {
			emitted, err := h.manager.ReconcileDerivedSessionEvents(testutil.Context(t), infos, step.retainedSince)
			if err != nil || emitted != step.want {
				t.Fatalf("ReconcileDerivedSessionEvents(#%d) = %d, %v, want %d", attempt+1, emitted, err, step.want)
			}
		}
		rows := h.derivedLedgerRows(t, childID)
		if len(rows) != 1 || !rows[0].Timestamp.Equal(result.Child.CreatedAt) {
			t.Fatalf("session.derived rows after reconciliation = %+v, want one at the creation of the child %s",
				rows, result.Child.CreatedAt)
		}
		var payload map[string]any
		if err := json.Unmarshal(rows[0].ContentValue(), &payload); err != nil {
			t.Fatalf("decode session.derived payload: %v", err)
		}
		if payload["source_session_id"] != source.ID || payload["idempotency_key"] != "idem_lost_event" ||
			payload["replay_bytes"] != float64(result.ReplayBytes) {
			t.Fatalf("re-emitted payload = %v, want the receipt outcome", payload)
		}
		if rows := h.derivedLedgerRows(t, source.ID); len(rows) != 0 {
			t.Fatalf("source session.derived rows = %d, want none", len(rows))
		}
	})

	// Invariant: each start checks every retained child, so the check reads the ledger once for all.
	t.Run("Should read the event ledger once for all derived children", func(t *testing.T) {
		t.Parallel()
		ledger := &deriveLedgerFault{}
		h := newDeriveHarness(t, func(db *globaldb.GlobalDB) Option {
			ledger.GlobalDB = db
			return WithEventLedger(ledger)
		})
		source := h.newDeriveSource(t)
		children := make([]*Info, 0, 2)
		for _, key := range []string{"idem_ledger_first", "idem_ledger_second"} {
			result, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, key))
			if err != nil {
				t.Fatalf("ContinueSession(%s) error = %v", key, err)
			}
			children = append(children, result.Child)
		}
		ledger.reads.Store(0)
		emitted, err := h.manager.ReconcileDerivedSessionEvents(testutil.Context(t), children, time.Time{})
		if err != nil || emitted != 0 || ledger.reads.Load() != 1 {
			t.Fatalf("ReconcileDerivedSessionEvents() = %d, %v with %d ledger reads, want 0 with 1 read",
				emitted, err, ledger.reads.Load())
		}
	})

	// Invariant: replacement stop waits for durable first-message admission, including during a sweep.
	// Owner: daemon derive commit and stop recovery. Suite: TestDeriveCommitBoundaries.
	t.Run("Should keep a replaced source live until a retry admits the first message",
		func(t *testing.T) {
			t.Parallel()
			admission := &deriveAdmissionFault{failKey: "idem_first_crash:first"}
			h := newDeriveHarness(t, func(db *globaldb.GlobalDB) Option {
				admission.GlobalDB = db
				return WithSessionPromptAdmissionStore(admission)
			})
			source := h.newDeriveSource(t)
			opts := h.continueOpts(source, "idem_first_crash")
			opts.Message = "go"
			opts.ReplaceSource = true
			ctx := t.Context()
			promptsBefore := len(h.promptMessages())
			result, err := h.manager.ContinueSession(ctx, opts)
			if !errors.Is(err, errDeriveInjectedCrash) || result.Child == nil {
				t.Fatalf("ContinueSession(crash before admission) = %+v, %v, want the child and the crash", result, err)
			}
			childID := result.Child.ID
			if state := h.childMeta(t, childID).Derivation.FirstPrompt.State; state !=
				store.SessionDerivationFirstPromptStaged {
				t.Fatalf("child first_prompt = %q, want staged before admission", state)
			}
			if err := h.manager.SweepReplacementStops(ctx, h.manager.now()); err != nil {
				t.Fatal(err)
			}
			before, err := h.manager.Status(ctx, source.ID)
			if err != nil || before.State != StateActive || before.ReplacedBySessionID != childID {
				t.Fatalf("source before admission = %+v, %v, want live with successor %s", before, err, childID)
			}
			retry, err := h.manager.ContinueSession(ctx, opts)
			if err != nil || !retry.Replayed || retry.ChildSessionID != childID {
				t.Fatalf("ContinueSession(retry) = %+v, %v, want the recorded child", retry, err)
			}
			after, err := h.manager.Status(ctx, source.ID)
			if err != nil || after.State != StateStopped {
				t.Fatalf("source after admission = %+v, %v, want stopped", after, err)
			}
			prompts := h.waitForPromptCount(t, promptsBefore+1)
			if !strings.HasSuffix(prompts[promptsBefore], "User request:\n\ngo") {
				t.Fatalf("child first prompt = %q, want the carried context then go", prompts[promptsBefore])
			}
			waitForDeriveConsumption(t, h, childID)
			if _, err := h.manager.ContinueSession(testutil.Context(t), opts); err != nil {
				t.Fatalf("ContinueSession(second retry) error = %v", err)
			}
			if got := len(h.promptMessages()) - promptsBefore; got != 1 {
				t.Fatalf("first message sent %d times, want once", got)
			}
			if state := h.childMeta(t, childID).Derivation.FirstPrompt.State; state !=
				store.SessionDerivationFirstPromptAdmitted {
				t.Fatalf("child first_prompt = %q, want admitted after the retry", state)
			}
		})
}

func TestDeriveSnapshotConcurrency(t *testing.T) {
	t.Parallel()

	t.Run("Should release the conversation lock during count work and reject a mixed generation", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		db, ok := source.recorderHandle().(*sessiondb.SessionDB)
		if !ok {
			t.Fatal("expected a real session DB")
		}
		rewind := h.rewindOpts(t, source.ID, "Now run the tests", "rewind-during-derive-shape")
		started, resume := make(chan struct{}), make(chan struct{})
		release := sync.OnceFunc(func() { close(resume) })
		defer release()
		source.setRecorder(&deriveReplayReadCounter{SessionDB: db, beforeShape: func(ctx context.Context) {
			close(started)
			select {
			case <-resume:
			case <-ctx.Done():
			}
		}})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		result := make(chan error, 1)
		go func() {
			_, err := h.manager.DerivePreview(ctx, h.workspaceID, source.ID, "")
			result <- err
		}()
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("preview did not reach the shape read")
		}
		if _, err := h.manager.RewindConversation(ctx, source.ID, rewind); err != nil {
			t.Fatalf("rewind during the paused read: %v", err)
		}
		release()
		select {
		case err := <-result:
			if !errors.Is(err, ErrDeriveFenceConflict) {
				t.Fatalf("preview after rewind = %v, want fence conflict", err)
			}
		case <-ctx.Done():
			t.Fatal("preview did not finish after rewind")
		}
	})

	t.Run("Should make a concurrent rewind wait for the snapshot and fence later derives", func(t *testing.T) {
		t.Parallel()
		fault := &deriveFaultStore{}
		h := newDeriveHarness(t, fault.option)
		source := h.newDeriveSource(t)
		preview, err := h.manager.DerivePreview(testutil.Context(t), h.workspaceID, source.ID, "")
		if err != nil {
			t.Fatalf("DerivePreview() error = %v", err)
		}
		rewind := h.rewindOpts(t, source.ID, "Now run the tests", "idem_rewind_during_derive")
		entered := make(chan struct{})
		release := make(chan struct{})
		var once sync.Once
		fault.before = func(_ *store.SessionInfo, _ store.SessionCreationIdentity, receipt store.SessionDerivationReceipt) error {
			if receipt.IdempotencyKey == "idem_held" {
				once.Do(func() { close(entered) })
				<-release
			}
			return nil
		}
		type deriveOutcome struct {
			result DeriveResult
			err    error
		}
		derived := make(chan deriveOutcome, 1)
		go func() {
			result, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_held"))
			derived <- deriveOutcome{result: result, err: err}
		}()
		<-entered
		rewound := make(chan error, 1)
		go func() {
			_, err := h.manager.RewindConversation(testutil.Context(t), source.ID, rewind)
			rewound <- err
		}()
		select {
		case err := <-rewound:
			close(release)
			t.Fatalf("RewindConversation() finished while the derive held the snapshot: %v", err)
		case <-time.After(200 * time.Millisecond):
		}
		close(release)
		held := <-derived
		if held.err != nil {
			t.Fatalf("ContinueSession(held) error = %v", held.err)
		}
		if err := <-rewound; err != nil {
			t.Fatalf("RewindConversation() error = %v", err)
		}
		if !importedContains(h.importedMessages(t, held.result.Child.ID), "Now run the tests") {
			t.Fatal("held derive child does not reflect the pre-rewind transcript")
		}
		stale := h.continueOpts(source, "idem_stale_fences")
		stale.Fences = DeriveFences{
			ExpectedEpoch: &preview.Epoch, ExpectedGeneration: &preview.Generation,
			ExpectedMaxSequence: &preview.MaxSequence,
		}
		if _, err := h.manager.ContinueSession(testutil.Context(t), stale); !errors.Is(err, ErrDeriveFenceConflict) {
			t.Fatalf("ContinueSession(pre-rewind fences) error = %v, want ErrDeriveFenceConflict", err)
		}
		fresh, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_fresh"))
		if err != nil {
			t.Fatalf("ContinueSession(no fences) error = %v", err)
		}
		messages := h.importedMessages(t, fresh.Child.ID)
		if importedContains(messages, "Now run the tests") || !importedContains(messages, "Start the migration") {
			t.Fatal("derive after the rewind did not take a new snapshot of the rewound transcript")
		}
	})
}

func TestDeriveReplayReadBudget(t *testing.T) {
	t.Parallel()
	t.Run("Should keep rich event reads bounded as uncarried tool history grows", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		db, ok := source.recorderHandle().(*sessiondb.SessionDB)
		if !ok {
			t.Fatal("expected a real session DB")
		}
		observed := &deriveReplayReadCounter{SessionDB: db}
		source.setRecorder(observed)
		const normalRows = 1200
		growBy, payloadBytes := normalRows, 512
		scale := os.Getenv("COMPOZY_DERIVE_SCALE_PROBE") == "1"
		if scale {
			growBy, payloadBytes = 30000, 8192
		}
		var initialRichRows int64
		var toolRows int
		for i, rows := range []int{normalRows, growBy} {
			recordDeriveToolHistory(t, db, i, rows, payloadBytes)
			toolRows += rows
			h.promptSource(t, source.ID, fmt.Sprintf("latest ordinary turn %d", i))
			observed.richRows.Store(0)
			measure := readDeriveProbe(t, "preview", func() {
				preview, err := h.manager.DerivePreview(t.Context(), h.workspaceID, source.ID, "")
				want := 2*toolRows + 4 + 2*(i+1)
				if err != nil || !preview.Truncated || preview.SourceMessageCount != want {
					t.Fatalf("preview = %+v, %v, want %d source messages", preview, err, want)
				}
			})
			previewRows := observed.richRows.Load()
			observed.richRows.Store(0)
			readDeriveProbe(t, "derive", func() {
				result, err := h.manager.ContinueSession(
					t.Context(),
					h.continueOpts(source, fmt.Sprintf("derive-scale-%d", i)),
				)
				if err != nil || result.Child == nil || !result.Truncated || result.ReplayMessageCount == 0 {
					t.Fatalf("derive = %+v, %v, want a child with bounded replay", result, err)
				}
			})
			deriveRows := observed.richRows.Load()
			if previewRows == 0 || previewRows > normalRows || deriveRows != previewRows {
				t.Fatalf("read %d preview and %d derive rich rows with %d ballast rows", previewRows, deriveRows, rows)
			}
			if i == 0 {
				initialRichRows = previewRows
			} else if previewRows > initialRichRows+4 {
				t.Fatalf("rich rows grew from %d to %d with the omitted prefix", initialRichRows, previewRows)
			}
			t.Logf("rich event rows preview=%d derive=%d, preview=%s", previewRows, deriveRows, measure)
			if scale && i == 1 {
				measureLegacyDeriveReplay(t, db, h.manager.deriveConfig)
			}
		}
	})
}

// Invariant: a bounded payload read gives the same replay bytes as a read of every payload.
// Owner: session replay window; canonical suite: this file, with the fork read budget.
func TestReplayWindowMatchesFullRead(t *testing.T) {
	t.Parallel()
	const turns = 240
	shared := strings.Repeat("the same tool output\n", 16)
	for _, tc := range []struct {
		name, command string
		rewound       bool
		output        func(turn int) string
		maxRichRows   int64
	}{
		{name: "Should count copies of a tool output before the window", output: func(int) string { return shared }},
		{
			name: "Should quote slash commands for a native agy route", command: "agy acp",
			output: func(turn int) string { return fmt.Sprintf("/output %d\n", turn%7) + shared },
		},
		{
			name: "Should count copies in a rewind baseline", rewound: true,
			output: func(turn int) string { return fmt.Sprintf("output %d\n", turn%9) + shared },
		},
		{
			name:   "Should leave older payloads unread when no duplicate is carried",
			output: func(turn int) string { return fmt.Sprintf("unique %d\n", turn) + shared }, maxRichRows: 300,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// The note of an open turn carries the current time.
			now := time.Now().UTC()
			h := newDeriveHarness(
				t,
				func(*globaldb.GlobalDB) Option { return WithNow(func() time.Time { return now }) },
			)
			workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
			if err != nil {
				t.Fatal(err)
			}
			workspace.Config.Session.Derive = compozyconfig.SessionDeriveConfig{
				MaxReplayBytes:  8192,
				MaxMessageBytes: 1024,
			}
			h.resolver.upsert(&workspace)
			source := h.newDeriveSource(t)
			db, ok := source.recorderHandle().(*sessiondb.SessionDB)
			if !ok {
				t.Fatal("expected a real session DB")
			}
			recordReplayWindowHistory(t, db, turns, tc.output)
			events, err := db.Query(t.Context(), store.EventQuery{Archive: store.EventArchiveUnarchived})
			if err != nil {
				t.Fatal(err)
			}
			observed := &replayWindowRecorder{deriveReplayReadCounter: &deriveReplayReadCounter{SessionDB: db}}
			var full []transcript.Message
			if tc.rewound {
				covered := events[len(events)/3].Sequence
				full, err = assembleConversationRewindPrefix(t.Context(), db, covered)
				if err != nil {
					t.Fatal(err)
				}
				encoded, err := json.Marshal(full)
				if err != nil {
					t.Fatal(err)
				}
				observed.rewind = &store.ConversationRewindState{
					MessagesJSON: string(encoded), CoveredThroughSequence: covered,
				}
				events = eventsAfter(events, covered)
			}
			source.setRecorder(observed)
			own, err := transcript.Assemble(events)
			if err != nil {
				t.Fatal(err)
			}
			full = transcript.Prune(append(full, own...), transcript.PruneOptions{Dedup: true})

			options := rebuildReplayContext{
				workspace: &workspace, historyAvailable: true, reason: "test", command: tc.command,
			}
			want, wantCount, err := h.manager.renderBoundedResumeReplay(source, full, nil, options)
			if err != nil {
				t.Fatal(err)
			}
			got, count, err := h.manager.buildResumeReplay(t.Context(), source, options)
			if err != nil {
				t.Fatal(err)
			}
			if got != want || count != wantCount {
				t.Fatalf("resume replay (%d messages) = %s\nwant (%d messages) %s", count, got, wantCount, want)
			}
			carriesDuplicate := strings.Contains(got, "Duplicate tool output")
			if carriesDuplicate == (tc.maxRichRows > 0) || !strings.Contains(got, "earlier messages omitted") {
				t.Fatalf("fixture does not cover a bounded replay with its duplicates: %s", got)
			}
			if rows := observed.richRows.Load(); tc.maxRichRows > 0 && rows > tc.maxRichRows {
				t.Fatalf("resume read %d payload rows of %d events, want at most %d", rows, len(events), tc.maxRichRows)
			}

			spec := deriveSpec{kind: store.LineageKindSide, workspaceID: h.workspaceID, sourceID: source.ID}
			observed.richRows.Store(0)
			snapshot, release, err := h.manager.readDeriveSnapshot(t.Context(), spec, &deriveTiming{})
			if err != nil {
				t.Fatal(err)
			}
			release()
			if rows := observed.richRows.Load(); rows == 0 || (tc.maxRichRows > 0 && rows > tc.maxRichRows) {
				t.Fatalf("side read %d payload rows of %d events, want at most %d", rows, len(events), tc.maxRichRows)
			}
			if snapshot.bodyStart == 0 || !snapshot.sourceTurnInProgress {
				t.Fatalf("side snapshot start=%d open=%t, want a window with an open turn",
					snapshot.bodyStart, snapshot.sourceTurnInProgress)
			}
			reference := snapshot
			reference.messages, reference.bodyStart = full, 0
			side, err := h.manager.buildImportedContext(t.Context(), &snapshot, spec, snapshot.budget)
			if err != nil {
				t.Fatal(err)
			}
			wantSide, err := h.manager.buildImportedContext(t.Context(), &reference, spec, snapshot.budget)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(side.MessagesJSON, "compozy_turn_in_progress") || !reflect.DeepEqual(side, wantSide) {
				t.Fatalf("side context = %+v\nwant %+v", side, wantSide)
			}
		})
	}
}

// recordReplayWindowHistory records turns with streamed text, a tool whose output is replaced, a tool
// that ends many turns later, archived events, and one open turn at the end. The final outputs use the
// canonical, the legacy, and the loose event form in turn.
func recordReplayWindowHistory(t *testing.T, db *sessiondb.SessionDB, turns int, output func(int) string) {
	t.Helper()
	sequence := 0
	event := func(turn int, kind string, fields map[string]any) store.SessionEvent {
		sequence++
		fields["schema"], fields["type"] = transcript.CanonicalSchema, kind
		content, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		return store.SessionEvent{
			ID: fmt.Sprintf("window-%d", sequence), TurnID: fmt.Sprintf("window-turn-%d", turn),
			Type: kind, AgentName: "coder", Content: string(content),
		}
	}
	result := func(turn int, id, body string) store.SessionEvent {
		return event(turn, acp.EventTypeToolResult, map[string]any{
			"tool_call_id": id, "tool_name": "read", "tool_result": map[string]any{"content": body},
		})
	}
	finalResult := func(turn int, id, body string) store.SessionEvent {
		stored := result(turn, id, body)
		var fields map[string]any
		switch turn % 3 {
		case 0:
			return stored
		case 1:
			fields = map[string]any{
				"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed", "title": "read",
				"content": []any{map[string]any{
					"type": "content", "content": map[string]any{"type": "text", "text": body},
				}},
			}
		default:
			fields = map[string]any{"toolCallId": id, "title": "read", "raw_output": map[string]any{"content": body}}
		}
		content, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		stored.Content = string(content)
		return stored
	}
	for turn := range turns {
		call, slow := fmt.Sprintf("call-%d", turn), fmt.Sprintf("slow-%d", turn)
		batch := []store.SessionEvent{
			event(turn, acp.EventTypeUserMessage, map[string]any{"text": fmt.Sprintf("/ask %d", turn)}),
			event(turn, acp.EventTypeThought, map[string]any{"text": "thinking"}),
			event(turn, acp.EventTypeAgentMessage, map[string]any{"text": fmt.Sprintf("reply %d", turn)}),
			event(turn, acp.EventTypeAgentMessage, map[string]any{"text": "\n"}),
			event(turn, acp.EventTypeAgentMessage, map[string]any{"text": "/end"}),
			event(turn, acp.EventTypeToolCall, map[string]any{
				"tool_call_id": call,
				"tool_name":    "read",
				"tool_input":   map[string]any{"path": strings.Repeat("p", 600)},
			}),
			event(turn, acp.EventTypeToolCall, map[string]any{"tool_call_id": slow, "tool_name": "wait"}),
			result(turn, call, fmt.Sprintf("partial %d", turn)),
			finalResult(turn, call, output(turn)),
		}
		if turn >= 100 {
			batch = append(batch, result(turn, fmt.Sprintf("slow-%d", turn-100), output(turn-100)))
		}
		if turn%11 == 0 {
			archived := event(turn, acp.EventTypeAgentMessage, map[string]any{"text": "archived"})
			archived.Archived = true
			batch = append(batch, archived)
		}
		if turn < turns-1 {
			batch = append(batch, event(turn, acp.EventTypeDone, map[string]any{}))
		}
		if _, err := db.RecordPersistedBatch(t.Context(), batch); err != nil {
			t.Fatal(err)
		}
	}
}

type replayWindowRecorder struct {
	*deriveReplayReadCounter
	rewind *store.ConversationRewindState
}

func (r *replayWindowRecorder) ConversationRewindState(
	ctx context.Context,
) (store.ConversationRewindState, bool, error) {
	if r.rewind != nil {
		return *r.rewind, true, nil
	}
	return r.deriveReplayReadCounter.ConversationRewindState(ctx)
}

type deriveReplayReadCounter struct {
	*sessiondb.SessionDB
	richRows    atomic.Int64
	beforeShape func(context.Context)
}

func (counter *deriveReplayReadCounter) Query(
	ctx context.Context,
	query store.EventQuery,
) ([]store.SessionEvent, error) {
	if query.ReplayShape && counter.beforeShape != nil {
		counter.beforeShape(ctx)
	}
	rows, err := counter.SessionDB.Query(ctx, query)
	if !query.ReplayShape {
		counter.richRows.Add(int64(len(rows)))
	}
	return rows, err
}

func recordDeriveToolHistory(t *testing.T, db *sessiondb.SessionDB, prefix, rows, payloadBytes int) {
	t.Helper()
	const batchSize = 64
	body := strings.Repeat("synthetic output line\n", payloadBytes/22)
	for start := 0; start < rows; start += batchSize {
		turnID := fmt.Sprintf("scale-turn-%d-%d", prefix, start)
		batch := make([]store.SessionEvent, 0, batchSize+1)
		for pos := start; pos < min(start+batchSize, rows); pos++ {
			id := fmt.Sprintf("scale-tool-%d-%d", prefix, pos)
			batch = append(batch, store.SessionEvent{
				ID: id, TurnID: turnID, Type: acp.EventTypeToolResult, AgentName: "coder",
				Content: fmt.Sprintf(`{"tool_call_id":%q,"tool_result":{"content":%q}}`, id, id+body),
			})
		}
		batch = append(batch, store.SessionEvent{
			ID: turnID + "-done", TurnID: turnID, Type: acp.EventTypeDone, AgentName: "coder",
		})
		if _, err := db.RecordPersistedBatch(t.Context(), batch); err != nil {
			t.Fatal(err)
		}
	}
}

func readDeriveProbe(t *testing.T, name string, run func()) time.Duration {
	t.Helper()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	started := time.Now()
	run()
	elapsed := time.Since(started)
	runtime.ReadMemStats(&after)
	t.Logf("%s elapsed=%s allocated_bytes=%d", name, elapsed, after.TotalAlloc-before.TotalAlloc)
	return elapsed
}

func measureLegacyDeriveReplay(t *testing.T, db *sessiondb.SessionDB, config compozyconfig.SessionDeriveConfig) {
	t.Helper()
	readDeriveProbe(t, "previous full-ledger replay", func() {
		events, err := db.Query(t.Context(), store.EventQuery{Archive: store.EventArchiveUnarchived})
		if err != nil {
			t.Fatal(err)
		}
		_, through, _ := lastSettledTurn(events)
		messages, err := assembleDeriveMessages(nil, events, 0, through)
		if err != nil {
			t.Fatal(err)
		}
		boundReplay(
			messages,
			replayBudget{MaxBytes: config.MaxReplayBytes, MaxMessageBytes: config.MaxMessageBytes, PinFirstUser: true},
		)
	})
}

func TestDeriveCarriedContextSurvivesRewind(t *testing.T) {
	t.Parallel()

	for _, kind := range []string{"fork", "continue"} {
		t.Run("Should begin the rewind replay with the imported context of a "+kind+" child", func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			source := h.newDeriveSource(t)
			var childID string
			if kind == "fork" {
				result, err := h.manager.ForkSession(t.Context(), h.forkOpts(source, "idem_rewind_fork"))
				if err != nil {
					t.Fatal(err)
				}
				childID = result.Child.ID
			} else {
				result, err := h.manager.ContinueSession(t.Context(), h.continueOpts(source, "idem_rewind_child"))
				if err != nil {
					t.Fatal(err)
				}
				childID = result.Child.ID
			}
			sendDeriveChildPrompt(t, h, childID, "child first ask", "msg_child_first", "idem_child_first")
			rewind := h.rewindOpts(t, childID, "child first ask", "idem_child_rewind")
			if _, err := h.manager.RewindConversation(testutil.Context(t), childID, rewind); err != nil {
				t.Fatalf("RewindConversation(child) error = %v", err)
			}
			before := len(h.promptMessages())
			sendDeriveChildPrompt(t, h, childID, "child second ask", "msg_child_second", "idem_child_second")
			prompts := h.promptMessages()
			if len(prompts) != before+1 {
				t.Fatalf("prompt calls = %d, want %d", len(prompts), before+1)
			}
			replay := prompts[before]
			if !strings.HasPrefix(replay, contextRebuiltMarkerSummary) ||
				strings.Count(replay, resumeReplayOpenTag) != 1 ||
				!strings.Contains(replay, "Start the migration") || strings.Contains(replay, "child first ask") ||
				!strings.HasSuffix(replay, "child second ask") {
				t.Fatalf("post-rewind prompt = %q, want the imported context replayed before the new ask", replay)
			}
		})
	}
}

func TestDeriveReceiptScope(t *testing.T) {
	t.Parallel()

	t.Run("Should derive independently when another workspace reuses the key", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		primary := h.newDeriveSource(t)
		const secondaryID = "ws-secondary"
		resolved, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		secondaryRoot := filepath.Join(h.homePaths.HomeDir, "workspace-secondary")
		if err := os.MkdirAll(secondaryRoot, 0o755); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		resolved.ID, resolved.RootDir, resolved.Name =
			secondaryID, secondaryRoot, "workspace-secondary"
		h.resolver.upsert(&resolved)
		if err := h.db.InsertWorkspace(testutil.Context(t), resolved.Workspace); err != nil {
			t.Fatalf("InsertWorkspace(secondary) error = %v", err)
		}
		created, err := h.manager.CreateAccepted(testutil.Context(t), new(CreateAcceptedOpts{
			Session: CreateOpts{AgentName: "coder", Name: "Other workspace", Workspace: secondaryID},
		}))
		if err != nil {
			t.Fatalf("CreateAccepted(secondary source) error = %v", err)
		}
		events, err := h.manager.Prompt(testutil.Context(t), created.ID, "Secondary work")
		if err != nil {
			t.Fatalf("Prompt(secondary source) error = %v", err)
		}
		collectEvents(t, events)

		first, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(primary, "idem_shared"))
		if err != nil {
			t.Fatalf("ContinueSession(primary) error = %v", err)
		}
		second, err := h.manager.ContinueSession(testutil.Context(t), ContinueSessionOpts{
			SourceSessionID: created.ID, WorkspaceID: secondaryID, AgentName: "b", IdempotencyKey: "idem_shared",
		})
		if err != nil {
			t.Fatalf("ContinueSession(secondary, same key) error = %v", err)
		}
		if second.Replayed || second.Child == nil || second.Child.ID == first.Child.ID ||
			second.Child.WorkspaceID != secondaryID {
			t.Fatalf("secondary derive = %+v, want an independent child in %s", second, secondaryID)
		}
		for workspaceID, childID := range map[string]string{h.workspaceID: first.Child.ID, secondaryID: second.Child.ID} {
			receipt, found, err := h.db.SessionDerivationReceipt(
				testutil.Context(t),
				workspaceID,
				"idem_shared",
				store.DefaultProfileID,
			)
			if err != nil || !found || receipt.ChildSessionID != childID {
				t.Fatalf("receipt(%s) = %+v found=%t err=%v, want child %s", workspaceID, receipt, found, err, childID)
			}
		}
	})
}

func TestDeriveLineageReadModel(t *testing.T) {
	t.Parallel()

	// Invariant: a continued worker resolves the current parent even when that parent is outside the page.
	// Owner: daemon catalog relations. Suite: TestDeriveLineageReadModel.
	t.Run("Should resolve a continued worker's replaced parent outside the page", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		ctx := testutil.Context(t)
		parent := h.newDeriveSource(t)
		worker, err := h.manager.CreateAccepted(ctx, new(CreateAcceptedOpts{Session: CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID,
			Lineage: &store.SessionLineage{Kind: store.LineageKindProvenance, ParentSessionID: parent.ID},
		}}))
		if err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Stop(ctx, worker.ID); err != nil {
			t.Fatal(err)
		}
		const name = "Worker continued outside parent page"
		continued, err := h.manager.ContinueSession(ctx, ContinueSessionOpts{
			WorkspaceID:     h.workspaceID,
			SourceSessionID: worker.ID,
			AgentName:       "b",
			Name:            name,
			IdempotencyKey:  "worker",
		})
		if err != nil || continued.Child == nil {
			t.Fatalf("ContinueSession(worker) = %+v, %v", continued, err)
		}
		opts := h.continueOpts(parent, "parent-replacement")
		opts.ReplaceSource = true
		successor, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || successor.Child == nil {
			t.Fatalf("ContinueSession(parent) = %+v, %v", successor, err)
		}
		page, err := h.manager.ListPage(ctx, ListQuery{
			ReadScope: store.ReadScope{
				ProfileID: store.DefaultProfileID,
			},
			WorkspaceID: h.workspaceID,
			Search:      name,
			Limit:       1,
		})
		if err != nil || len(page.Sessions) != 1 || page.Sessions[0].ID != continued.Child.ID ||
			page.Sessions[0].TreeParentSessionID != successor.Child.ID {
			t.Fatalf("ListPage(worker) = %+v, %v, want parent %s", page, err, successor.Child.ID)
		}
	})

	// Derivation provenance must not remove a user session's delegable native tools.
	for _, kind := range []store.LineageKind{store.LineageKindFork, store.LineageKindContinue} {
		t.Run("Should retain delegation tools after "+string(kind), func(t *testing.T) {
			t.Parallel()
			options := []func(*globaldb.GlobalDB) Option{func(*globaldb.GlobalDB) Option {
				return WithToolUniverse([]toolspkg.ToolID{toolspkg.ToolIDSkillView, toolspkg.ToolIDToolSearch})
			}, func(*globaldb.GlobalDB) Option {
				return WithHostedMCPLauncher(&recordingHostedMCPLauncher{server: compozyconfig.MCPServer{
					Name: "hosted", Transport: compozyconfig.MCPServerTransportStdio, Command: "/bin/compozy",
				}})
			}}
			h := newDeriveHarness(t, options...)
			source := h.newDeriveSource(t)
			var childID string
			if kind == store.LineageKindFork {
				result, err := h.manager.ForkSession(t.Context(), h.forkOpts(source, "delegation-fork"))
				if err != nil {
					t.Fatalf("ForkSession() error = %v", err)
				}
				childID = result.Child.ID
			} else {
				result, err := h.manager.ContinueSession(t.Context(), h.continueOpts(source, "delegation-continue"))
				if err != nil {
					t.Fatalf("ContinueSession() error = %v", err)
				}
				childID = result.Child.ID
			}
			events, err := h.manager.Prompt(t.Context(), childID, "Delegate the next slice")
			if err != nil {
				t.Fatalf("Prompt(child) error = %v", err)
			}
			collectEvents(t, events)
			info, err := h.manager.Status(t.Context(), childID)
			if err != nil {
				t.Fatalf("Status(child) error = %v", err)
			}
			want := []string{toolspkg.ToolIDSkillView.String(), toolspkg.ToolIDToolSearch.String()}
			if got := info.Lineage.PermissionPolicy.Thaw().Tools; !testutil.EqualStringSlices(got, want) {
				t.Fatalf("derived delegation budget = %v, want %v", got, want)
			}
			_, policy, err := subagentPermissions(
				info,
				SubagentRequest{},
				SubagentPermissionLimit{Mode: permissionMode(info)},
			)
			if err != nil || !testutil.EqualStringSlices(policy.Tools, want) {
				t.Fatalf("inherited subagent policy = %+v, error = %v", policy, err)
			}
			if got := h.childMeta(
				t,
				childID,
			).Lineage.PermissionPolicy.Thaw().Tools; !testutil.EqualStringSlices(
				got,
				want,
			) {
				t.Fatalf("durable delegation budget = %v, want %v", got, want)
			}
			if err := h.manager.Stop(t.Context(), childID); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.Shutdown(t.Context()); err != nil {
				t.Fatal(err)
			}
			// Older derived sessions have no materialized delegation tools on disk.
			metaPath := store.SessionMetaFile(filepath.Join(h.homePaths.SessionsDir, childID))
			meta := readMeta(t, metaPath)
			{
				changedPolicy := meta.Lineage.PermissionPolicy.Thaw()
				changedPolicy.Tools = nil
				meta.Lineage.PermissionPolicy = store.FreezePermissionPolicy(changedPolicy)
			}
			if err := store.WriteSessionMeta(metaPath, &meta); err != nil {
				t.Fatal(err)
			}
			h.restartManager(t, options...)
			resumed, err := h.manager.Resume(t.Context(), childID)
			if err != nil {
				t.Fatal(err)
			}
			if got := resumed.Info().Lineage.PermissionPolicy.Thaw().Tools; !testutil.EqualStringSlices(got, want) {
				t.Fatalf("resumed legacy delegation budget = %v, want %v", got, want)
			}
		})
	}

	for _, kind := range []store.LineageKind{store.LineageKindFork, store.LineageKindContinue} {
		t.Run("Should derive "+string(kind)+" after the root ancestor was deleted", func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			root := h.newDeriveSource(t)
			source := root
			for i := range 2 {
				result, err := h.manager.ForkSession(t.Context(), h.forkOpts(source, fmt.Sprintf("ancestor-%d", i)))
				if err != nil {
					t.Fatalf("ForkSession(ancestor) error = %v", err)
				}
				var ok bool
				source, ok = h.manager.Get(result.Child.ID)
				if !ok {
					t.Fatal("forked source is missing")
				}
			}
			if err := h.manager.Delete(t.Context(), root.ID); err != nil {
				t.Fatalf("Delete(root) error = %v", err)
			}
			before := h.childMeta(t, source.ID)
			if before.Lineage.RootSessionID != root.ID {
				t.Fatalf("source root = %q, want deleted root %q", before.Lineage.RootSessionID, root.ID)
			}
			var childID string
			if kind == store.LineageKindFork {
				result, err := h.manager.ForkSession(t.Context(), h.forkOpts(source, "after-delete"))
				if err != nil {
					t.Fatalf("ForkSession(deleted root) error = %v", err)
				}
				childID = result.Child.ID
			} else {
				result, err := h.manager.ContinueSession(t.Context(), h.continueOpts(source, "after-delete"))
				if err != nil {
					t.Fatalf("ContinueSession(deleted root) error = %v", err)
				}
				childID = result.Child.ID
			}
			lineage := h.childMeta(t, childID).Lineage
			if lineage.ParentSessionID != source.ID || lineage.RootSessionID != source.ID ||
				lineage.Kind != kind || lineage.SpawnDepth != before.Lineage.SpawnDepth+1 {
				t.Fatalf("child lineage = %+v, want %s parent/root %s and preserved depth", lineage, kind, source.ID)
			}
			after := h.childMeta(t, source.ID)
			if after.Lineage.RootSessionID != before.Lineage.RootSessionID {
				t.Fatal("derivation rewrote the source root")
			}
			if len(h.importedMessages(t, childID)) == 0 {
				t.Fatal("derived child lost the carried conversation")
			}
		})
	}

	t.Run("Should expose lineage on catalog list rows and derivation on the child read", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		result, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_list"))
		if err != nil {
			t.Fatalf("ContinueSession() error = %v", err)
		}
		if err := h.manager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
		h.restartManager(t)
		page, err := h.manager.ListPage(testutil.Context(t), ListQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: h.workspaceID, Limit: 20,
		})
		if err != nil {
			t.Fatalf("ListPage() error = %v", err)
		}
		kinds := map[string]store.LineageKind{}
		for _, info := range page.Sessions {
			if lineage := store.NormalizeSessionLineage(info.ID, info.Lineage); lineage != nil {
				kinds[info.ID] = lineage.Kind
			} else {
				kinds[info.ID] = ""
			}
		}
		if kind, ok := kinds[result.Child.ID]; !ok || kind != store.LineageKindContinue {
			t.Fatalf("list page kinds = %v, want child %s with kind continue", kinds, result.Child.ID)
		}
		if kind, ok := kinds[source.ID]; !ok || kind != "" {
			t.Fatalf("list page kinds = %v, want root source %s without a kind", kinds, source.ID)
		}
		child, err := h.manager.Status(testutil.Context(t), result.Child.ID)
		if err != nil {
			t.Fatalf("Status(child) error = %v", err)
		}
		lineage := store.NormalizeSessionLineage(child.ID, child.Lineage)
		if lineage == nil || lineage.OriginAgentName != "coder" || child.Derivation == nil ||
			child.Derivation.Kind != store.LineageKindContinue || child.Derivation.SourceSessionID != source.ID {
			t.Fatalf("child read lineage=%+v derivation=%+v, want origin coder and the continue derivation",
				lineage, child.Derivation)
		}
	})
}

func TestDeriveCarriesAttachmentMetadata(t *testing.T) {
	t.Parallel()

	t.Run("Should carry attachment metadata without copying attachment bytes", func(t *testing.T) {
		t.Parallel()
		data := map[string][]byte{
			"att_" + strings.Repeat("a", 64): []byte("first attachment"),
			"att_" + strings.Repeat("b", 64): []byte("second attachment"),
		}
		opener := &promptAttachmentOpenerStub{
			data: map[string][]byte{}, refs: map[string]attachmentspkg.AttachmentRef{},
		}
		metas := make([]AttachmentMeta, 0, len(data))
		for id, content := range data {
			name := id[:8] + ".txt"
			opener.data[id] = content
			opener.refs[id] = storedPromptAttachmentRef(t, id, name, "text/plain", content)
			metas = append(metas, promptAttachmentMeta(t, id, name, "text/plain", content))
		}
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option { return WithAttachmentOpener(opener) })
		created, err := h.manager.CreateAccepted(testutil.Context(t), new(CreateAcceptedOpts{
			Session: CreateOpts{AgentName: "coder", Name: "With files", Workspace: h.workspaceID},
		}))
		if err != nil {
			t.Fatalf("CreateAccepted() error = %v", err)
		}
		sent, err := h.manager.SendPrompt(testutil.Context(t), created.ID, SendPromptOpts{
			Message: "Review these files", MessageID: "msg_files", IdempotencyKey: "idem_files", Attachments: metas,
		})
		if err != nil {
			t.Fatalf("SendPrompt(attachments) error = %v", err)
		}
		collectEvents(t, sent.Events)
		source, _ := h.manager.Get(created.ID)
		openerCalls := opener.calls
		result, err := h.manager.ContinueSession(testutil.Context(t), h.continueOpts(source, "idem_attachments"))
		if err != nil {
			t.Fatalf("ContinueSession() error = %v", err)
		}
		if opener.calls != openerCalls {
			t.Fatalf("attachment reads during derive = %d, want none", opener.calls-openerCalls)
		}
		var carried *transcript.Message
		for _, message := range h.importedMessages(t, result.Child.ID) {
			if strings.Contains(message.Content, "Review these files") {
				carried = &message
			}
		}
		if carried == nil || len(carried.Attachments) != 2 {
			t.Fatalf("carried user message = %+v, want two attachment metadata entries", carried)
		}
		for _, attachment := range carried.Attachments {
			if _, ok := data[attachment.ID]; !ok || attachment.Name == "" {
				t.Fatalf("carried attachment = %+v, want the source attachment metadata", attachment)
			}
		}
		child, _ := h.manager.Get(result.Child.ID)
		for _, event := range readStoredEvents(t, child) {
			if strings.Contains(event.Content, "att_") {
				t.Fatalf("child event %s references an attachment, want none copied", event.Type)
			}
		}
	})
}

func (h *deriveHarness) forkOpts(source *Session, key string) ForkSessionOpts {
	return ForkSessionOpts{SourceSessionID: source.ID, WorkspaceID: h.workspaceID, IdempotencyKey: key}
}

func (h *deriveHarness) promptSource(t *testing.T, sessionID string, texts ...string) {
	t.Helper()
	for _, text := range texts {
		events, err := h.manager.Prompt(testutil.Context(t), sessionID, text)
		if err != nil {
			t.Fatalf("Prompt(%q) error = %v", text, err)
		}
		collectEvents(t, events)
	}
}

func (h *deriveHarness) startCallsSnapshot() []acp.StartOpts {
	h.driver.mu.Lock()
	defer h.driver.mu.Unlock()
	return append([]acp.StartOpts(nil), h.driver.startCalls...)
}

func TestForkSession(t *testing.T) {
	t.Parallel()

	t.Run("Should page a source prefix through the cut and hide a source after archive", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		opts := h.forkOpts(source, "idem_inherited_page")
		opts.MessageID = h.rewindOpts(t, source.ID, "Start the migration", "unused").MessageID
		result, err := h.manager.ForkSession(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		h.promptSource(t, source.ID, "A later append")
		page, epoch, err := h.manager.InheritedTranscript(t.Context(), result.Child, transcript.PageQuery{Limit: 1})
		if err != nil || len(page.Entries) != 1 || !page.HasOlder || page.NextBeforeSequence == 0 ||
			page.Entries[0].Message.Role != transcript.UIRoleAssistant || epoch != source.Info().TranscriptEpoch {
			t.Fatalf("InheritedTranscript(tail) = %+v, epoch %d, %v, want the reply to the cut turn", page, epoch, err)
		}
		prior, _, err := h.manager.InheritedTranscript(t.Context(), result.Child, transcript.PageQuery{
			Limit: 1, BeforeSequence: page.NextBeforeSequence,
		})
		if err != nil || len(prior.Entries) != 1 || prior.HasOlder || prior.Entries[0].Message.ID != opts.MessageID {
			t.Fatalf("InheritedTranscript(older) = %+v, %v, want just the cut prompt", prior, err)
		}
		wrongWorkspace := *result.Child
		wrongWorkspace.WorkspaceID = "ws-other"
		_, _, err = h.manager.InheritedTranscript(t.Context(), &wrongWorkspace, transcript.PageQuery{})
		if !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("InheritedTranscript(wrong workspace) = %v, want not found", err)
		}
		if _, err := h.manager.ArchiveWithStop(t.Context(), h.workspaceID, source.ID); err != nil {
			t.Fatal(err)
		}
		_, _, err = h.manager.InheritedTranscript(t.Context(), result.Child, transcript.PageQuery{})
		if !errors.Is(err, ErrInheritedTranscriptUnavailable) {
			t.Fatalf("InheritedTranscript(archived source) = %v, want unavailable", err)
		}
	})

	t.Run("Should fork the whole session on the source agent and runtime and leave the source untouched",
		func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			source := h.newDeriveSource(t)
			sourceMetaBefore, err := os.ReadFile(source.MetaPath())
			if err != nil {
				t.Fatalf("ReadFile(source meta) error = %v", err)
			}
			sourceEventsBefore := len(readStoredEvents(t, source))
			result, err := h.manager.ForkSession(testutil.Context(t), h.forkOpts(source, "idem_fork_whole"))
			if err != nil {
				t.Fatalf("ForkSession() error = %v", err)
			}
			child := result.Child
			lineage := store.NormalizeSessionLineage(child.ID, child.Lineage)
			sourceInfo := source.Info()
			if child.AgentName != "coder" || lineage.Kind != store.LineageKindFork || lineage.OriginMessageID != "" ||
				lineage.OriginAgentName != "coder" || result.OriginMessageID != "" || result.ThroughTurnID == "" {
				t.Fatalf("child = %s lineage %+v result %+v, want a whole-session fork on coder",
					child.AgentName, lineage, result)
			}
			meta := h.childMeta(t, child.ID)
			if meta.Provider != sourceInfo.Provider || meta.Model != sourceInfo.Model {
				t.Fatalf("child runtime = %s/%s, want the source runtime %s/%s",
					meta.Provider, meta.Model, sourceInfo.Provider, sourceInfo.Model)
			}
			// The unbound fork publishes no effective runtime: prompt surfaces read the
			// selection, so it must name the source runtime, not the agent default.
			if selected := child.SelectedRuntime; selected == nil || selected.Provider != sourceInfo.Provider ||
				selected.Model != sourceInfo.Model || child.RuntimeSelectionRevision != 1 {
				t.Fatalf("child selected runtime = %+v rev %d, want the source runtime %s/%s at rev 1",
					selected, child.RuntimeSelectionRevision, sourceInfo.Provider, sourceInfo.Model)
			}
			if result.Seed != DeriveSeedReplay || result.ReplayMessageCount != 4 || h.driver.forkCallCount() != 0 {
				t.Fatalf("result = %+v fork calls = %d, want replay of 4 messages without session/fork",
					result, h.driver.forkCallCount())
			}
			sourceMetaAfter, err := os.ReadFile(source.MetaPath())
			if err != nil {
				t.Fatalf("ReadFile(source meta) error = %v", err)
			}
			if !bytes.Equal(sourceMetaBefore, sourceMetaAfter) ||
				len(readStoredEvents(t, source)) != sourceEventsBefore {
				t.Fatal("ForkSession() changed the source meta or events")
			}
		})

	t.Run("Should fork a stopped source through the read-only path", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		if err := h.manager.Stop(testutil.Context(t), source.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		before, err := os.ReadFile(source.MetaPath())
		if err != nil {
			t.Fatalf("ReadFile(source meta) error = %v", err)
		}
		result, err := h.manager.ForkSession(testutil.Context(t), h.forkOpts(source, "idem_fork_stopped"))
		if err != nil || result.Seed != DeriveSeedReplay || result.Child.AgentName != "coder" {
			t.Fatalf("ForkSession(stopped) = %+v, %v, want a replay fork on coder", result, err)
		}
		after, err := os.ReadFile(source.MetaPath())
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("stopped source meta changed (err=%v)", err)
		}
	})

	t.Run("Should cut through the chosen message's turn inclusively", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		h.promptSource(t, source.ID, "Third step", "Fourth step", "Fifth step")
		third := h.rewindOpts(t, source.ID, "Third step", "unused").MessageID
		cutPreview, err := h.manager.DerivePreview(testutil.Context(t), h.workspaceID, source.ID, third)
		if err != nil || cutPreview.MessageCount != 6 || cutPreview.SourceMessageCount != 10 ||
			cutPreview.NativeForkRefusalReason != nativeForkReasonMessageCut {
			t.Fatalf("DerivePreview(third) = %+v, %v, want 6 of 10 source messages", cutPreview, err)
		}
		opts := h.forkOpts(source, "idem_fork_third")
		opts.MessageID = third
		result, err := h.manager.ForkSession(testutil.Context(t), opts)
		if err != nil {
			t.Fatalf("ForkSession(msg) error = %v", err)
		}
		messages := h.importedMessages(t, result.Child.ID)
		if len(messages) != 6 || !importedContains(messages, "Third step") ||
			importedContains(messages, "Fourth step") || importedContains(messages, "Fifth step") ||
			messages[len(messages)-1].Role != "assistant" {
			t.Fatalf("carried messages = %+v, want t1..t3 ending with t3's reply", messages)
		}
		lineage := store.NormalizeSessionLineage(result.Child.ID, result.Child.Lineage)
		if lineage.OriginMessageID != third || result.OriginMessageID != third || result.ThroughTurnID == "" {
			t.Fatalf("lineage = %+v result = %+v, want origin %s", lineage, result, third)
		}

		last := h.forkOpts(source, "idem_fork_last")
		last.MessageID = h.rewindOpts(t, source.ID, "Fifth step", "unused").MessageID
		lastResult, err := h.manager.ForkSession(testutil.Context(t), last)
		if err != nil {
			t.Fatalf("ForkSession(last message) error = %v", err)
		}
		whole, err := h.manager.ForkSession(testutil.Context(t), h.forkOpts(source, "idem_fork_all"))
		if err != nil {
			t.Fatalf("ForkSession(whole) error = %v", err)
		}
		if lastResult.ReplayMessageCount != whole.ReplayMessageCount ||
			lastResult.ThroughTurnID != whole.ThroughTurnID {
			t.Fatalf("last-message fork %d/%s, whole fork %d/%s, want equal", lastResult.ReplayMessageCount,
				lastResult.ThroughTurnID, whole.ReplayMessageCount, whole.ThroughTurnID)
		}
	})

	t.Run("Should refuse a cut whose turn has not settled and report it in the preview", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent)
			go func() {
				defer close(events)
				close(entered)
				<-release
				emitDonePromptEvents(events, proc.handle.SessionID, req.TurnID)
			}()
			return events, nil
		}
		running, err := h.manager.Prompt(testutil.Context(t), source.ID, "still running")
		if err != nil {
			t.Fatalf("Prompt(running) error = %v", err)
		}
		<-entered
		defer func() {
			close(release)
			collectEvents(t, running)
		}()
		messageID := h.rewindOpts(t, source.ID, "still running", "unused").MessageID
		preview, err := h.manager.DerivePreview(testutil.Context(t), h.workspaceID, source.ID, messageID)
		if err != nil || preview.Cut == nil || preview.Cut.TurnSettled || preview.NativeForkPossible {
			t.Fatalf("DerivePreview(open turn) = %+v, %v, want an unsettled cut", preview, err)
		}
		opts := h.forkOpts(source, "idem_fork_running")
		opts.MessageID = messageID
		_, err = h.manager.ForkSession(testutil.Context(t), opts)
		if !errors.Is(err, ErrDeriveTurnInProgress) || !strings.Contains(err.Error(), "has not settled") {
			t.Fatalf("ForkSession(open turn) error = %v, want ErrDeriveTurnInProgress", err)
		}
	})

	t.Run("Should refuse stale fences and unknown messages and record the snapshot fences", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		preview, err := h.manager.DerivePreview(testutil.Context(t), h.workspaceID, source.ID, "")
		if err != nil {
			t.Fatalf("DerivePreview() error = %v", err)
		}
		stale := preview.MaxSequence - 1
		opts := h.forkOpts(source, "idem_fork_stale")
		opts.Fences = DeriveFences{
			ExpectedEpoch: &preview.Epoch, ExpectedGeneration: &preview.Generation, ExpectedMaxSequence: &stale,
		}
		if _, err := h.manager.ForkSession(testutil.Context(t), opts); !errors.Is(err, ErrDeriveFenceConflict) {
			t.Fatalf("ForkSession(stale fences) error = %v, want ErrDeriveFenceConflict", err)
		}
		if _, found, err := h.db.SessionDerivationReceipt(
			testutil.Context(t), h.workspaceID, "idem_fork_stale", store.DefaultProfileID); err != nil || found {
			t.Fatalf("receipt after fence conflict found=%t err=%v, want none", found, err)
		}
		unknown := h.forkOpts(source, "idem_fork_unknown")
		unknown.MessageID = "msg_missing"
		_, err = h.manager.ForkSession(testutil.Context(t), unknown)
		if !errors.Is(err, ErrDeriveMessageNotFound) ||
			err.Error() != "message msg_missing not found in session "+source.ID {
			t.Fatalf("ForkSession(unknown message) error = %v, want ErrDeriveMessageNotFound", err)
		}
		if _, err := h.manager.ForkSession(testutil.Context(t), h.forkOpts(source, "idem_fork_nofence")); err != nil {
			t.Fatalf("ForkSession(no fences) error = %v", err)
		}
		receipt, found, err := h.db.SessionDerivationReceipt(
			testutil.Context(t),
			h.workspaceID,
			"idem_fork_nofence",
			store.DefaultProfileID,
		)
		if err != nil || !found || receipt.Outcome.SourceMaxSequence != preview.MaxSequence ||
			receipt.Outcome.SourceGeneration != preview.Generation || receipt.Kind != store.LineageKindFork {
			t.Fatalf("receipt = %+v found=%t err=%v, want the snapshot fences", receipt, found, err)
		}
	})

	t.Run("Should cut a retained pre-rewind anchor through its own turn", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		h.promptSource(t, source.ID, "Third step")
		rewind := h.rewindOpts(t, source.ID, "Third step", "idem_rewind_retained")
		if _, err := h.manager.RewindConversation(testutil.Context(t), source.ID, rewind); err != nil {
			t.Fatalf("RewindConversation() error = %v", err)
		}
		opts := h.forkOpts(source, "idem_fork_retained")
		opts.MessageID = h.rewindOpts(t, source.ID, "Start the migration", "unused").MessageID
		result, err := h.manager.ForkSession(testutil.Context(t), opts)
		if err != nil {
			t.Fatalf("ForkSession(retained anchor) error = %v", err)
		}
		messages := h.importedMessages(t, result.Child.ID)
		if !importedContains(messages, "Start the migration") || importedContains(messages, "Now run the tests") ||
			importedContains(messages, "Third step") {
			t.Fatalf("carried = %+v, want only the retained first turn", messages)
		}
		if result.ReplayMessageCount != len(messages) {
			t.Fatalf("replay message count = %d, want %d", result.ReplayMessageCount, len(messages))
		}
	})

	t.Run("Should accept anchors after a compacted prefix and after a rewind with new turns", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		h.promptSource(t, source.ID, "Third step")
		events := readStoredEvents(t, source)
		firstTurn := events[0].TurnID
		var through int64
		for _, event := range events {
			if event.TurnID == firstTurn {
				through = max(through, event.Sequence)
			}
		}
		archiver, ok := source.recorderHandle().(store.EventArchiver)
		if !ok {
			t.Fatal("source recorder cannot archive events")
		}
		if _, err := archiver.ArchiveEvents(testutil.Context(t), store.EventArchiveRequest{
			FromSequence: events[0].Sequence, ToSequence: through,
		}); err != nil {
			t.Fatalf("ArchiveEvents(prefix) error = %v", err)
		}
		third := h.rewindOpts(t, source.ID, "Third step", "idem_rewind_compacted")
		opts := h.forkOpts(source, "idem_fork_compacted")
		opts.MessageID = third.MessageID
		result, err := h.manager.ForkSession(testutil.Context(t), opts)
		if err != nil || !importedContains(h.importedMessages(t, result.Child.ID), "Third step") {
			t.Fatalf("ForkSession(after compaction) = %+v, %v, want the anchor accepted", result, err)
		}

		third = h.rewindOpts(t, source.ID, "Third step", "idem_rewind_compacted")
		if _, err := h.manager.RewindConversation(testutil.Context(t), source.ID, third); err != nil {
			t.Fatalf("RewindConversation(after archived prefix) error = %v", err)
		}
		retained := checkpointPage(t, h.manager, source.ID, 1)
		if retained.Checkpoints[0].PromptPreview != "Now run the tests" {
			t.Fatalf("retained prompt after compaction and rewind = %+v", retained.Checkpoints)
		}
		h2 := newDeriveHarness(t)
		rewound := h2.newDeriveSource(t)
		rewind := h2.rewindOpts(t, rewound.ID, "Now run the tests", "idem_rewind_then_turns")
		if _, err := h2.manager.RewindConversation(testutil.Context(t), rewound.ID, rewind); err != nil {
			t.Fatalf("RewindConversation() error = %v", err)
		}
		h2.promptSource(t, rewound.ID, "New direction", "Keep going")
		newTurn := h2.forkOpts(rewound, "idem_fork_after_rewind")
		newTurn.MessageID = h2.rewindOpts(t, rewound.ID, "New direction", "unused").MessageID
		forked, err := h2.manager.ForkSession(testutil.Context(t), newTurn)
		if err != nil {
			t.Fatalf("ForkSession(after rewind) error = %v", err)
		}
		messages := h2.importedMessages(t, forked.Child.ID)
		if !importedContains(messages, "Start the migration") || !importedContains(messages, "New direction") ||
			importedContains(messages, "Keep going") || importedContains(messages, "Now run the tests") {
			t.Fatalf("carried = %+v, want the rewind baseline plus the new turn through the cut", messages)
		}
	})
}

// newNativeForkHarness is a derive harness whose fake processes advertise session/fork
// and session/load, with a bound, idle source.
func newNativeForkHarness(t *testing.T, extraOpts ...func(*globaldb.GlobalDB) Option) (*deriveHarness, *Session) {
	t.Helper()
	h := newDeriveHarness(t, extraOpts...)
	h.driver.mu.Lock()
	h.driver.advertiseFork = true
	h.driver.mu.Unlock()
	source := h.newDeriveSource(t)
	return h, source
}

func (h *deriveHarness) childNative(t *testing.T, childID string) store.SessionNativeBootstrap {
	t.Helper()
	derivation := h.childMeta(t, childID).Derivation
	if derivation == nil || derivation.Native == nil {
		t.Fatalf("child %s derivation = %+v, want a native bootstrap", childID, derivation)
	}
	return *derivation.Native
}

func TestForkNativeSeed(t *testing.T) {
	t.Parallel()

	// The native clone loads in its bound checkout with the workspace roots resolved at launch.
	t.Run("Should clone natively, keep the carried context, and load the clone at the first bind",
		func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			ctx := testutil.Context(t)
			h.driver.mu.Lock()
			h.driver.advertiseFork = true
			h.driver.mu.Unlock()
			worktrees := newFakeProfileMoveWorktrees(t, h.db, h.workspaceID)
			WithWorktreeResolver(worktrees)(h.manager)
			worktreeID := worktrees.add(t, store.DefaultProfileID)
			source, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Workspace: h.workspaceID, Worktree: worktreeID,
			}))
			if err != nil {
				t.Fatalf("Create(source) error = %v", err)
			}
			h.promptSource(t, source.ID, "Start the migration", "Now run the tests")
			preview, err := h.manager.DerivePreview(ctx, h.workspaceID, source.ID, "")
			if err != nil || !preview.NativeForkPossible {
				t.Fatalf("DerivePreview() = %+v, %v, want native_fork_possible", preview, err)
			}
			sourceEvents := len(readStoredEvents(t, source))
			result, err := h.manager.ForkSession(ctx, h.forkOpts(source, "idem_native"))
			if err != nil {
				t.Fatalf("ForkSession() error = %v", err)
			}
			if result.Child == nil || result.Child.WorktreeID != worktreeID {
				t.Fatalf("fork child = %+v, want worktree %q", result.Child, worktreeID)
			}
			clone := source.Info().ACPSessionID + "-fork"
			if result.Seed != DeriveSeedNativeFork || result.NativeState != store.SessionNativeStatePending ||
				result.ACPSessionID != clone || result.ReplayBytes == 0 || h.driver.forkCallCount() != 1 {
				t.Fatalf("result = %+v fork calls = %d, want a pending native fork of %s",
					result, h.driver.forkCallCount(), clone)
			}
			native := h.childNative(t, result.Child.ID)
			if native.ACPSessionID != clone || native.State != store.SessionNativeStatePending ||
				native.Provider == "" || native.CommandFingerprint == "" {
				t.Fatalf("child native = %+v, want the pinned pending clone", native)
			}
			if imported := h.childMeta(t, result.Child.ID).ImportedContext; imported == nil || imported.Bytes == 0 {
				t.Fatalf("imported context = %+v, want it persisted for fallback", imported)
			}
			if got := len(readStoredEvents(t, source)); got != sourceEvents {
				t.Fatalf("source events = %d, want %d unchanged", got, sourceEvents)
			}
			workspace, err := h.resolver.Resolve(ctx, h.workspaceID)
			if err != nil {
				t.Fatalf("Resolve(workspace) error = %v", err)
			}
			additionalDir := t.TempDir()
			workspace.AdditionalDirs = []string{additionalDir}
			h.resolver.upsert(&workspace)

			before := len(h.promptMessages())
			sendDeriveChildPrompt(t, h, result.Child.ID, "child ask", "msg_native_child", "idem_native_child")
			starts := h.startCallsSnapshot()
			childStart := starts[len(starts)-1]
			if childStart.ResumeSessionID != clone {
				t.Fatalf("child bind resume id = %q, want the clone %q", childStart.ResumeSessionID, clone)
			}
			if got := childStart.AdditionalDirs; !slices.Equal(got, []string{additionalDir}) {
				t.Fatalf("child bind additional dirs = %q, want [%q]", got, additionalDir)
			}
			if prompts := h.promptMessages(); len(prompts) != before+1 || prompts[before] != "child ask" {
				t.Fatalf("child prompts = %q, want the bare message without a replay block", prompts[before:])
			}
			loaded := h.childNative(t, result.Child.ID)
			if loaded.State != store.SessionNativeStateLoaded || loaded.SettledAt == nil || loaded.Error != "" {
				t.Fatalf("child native after bind = %+v, want loaded", loaded)
			}
			child, _ := h.manager.Get(result.Child.ID)
			replay, _, err := h.manager.buildResumeReplay(testutil.Context(t), child)
			if err != nil || !strings.Contains(replay, "This session was forked from "+source.ID) {
				t.Fatalf("rebuild of a loaded child = %q, %v, want the carried context prepended", replay, err)
			}
		})

	t.Run("Should replay without calling session/fork when the clone is not possible", func(t *testing.T) {
		t.Parallel()
		plain := newDeriveHarness(t)
		plainSource := plain.newDeriveSource(t)
		preview, err := plain.manager.DerivePreview(testutil.Context(t), plain.workspaceID, plainSource.ID, "")
		if err != nil || preview.NativeForkPossible {
			t.Fatalf("DerivePreview(no fork caps) = %+v, %v, want not possible", preview, err)
		}
		result, err := plain.manager.ForkSession(testutil.Context(t), plain.forkOpts(plainSource, "idem_plain"))
		if err != nil || result.Seed != DeriveSeedReplay || plain.driver.forkCallCount() != 0 {
			t.Fatalf("ForkSession(no fork caps) = %+v, %v, want replay without session/fork", result, err)
		}

		h, source := newNativeForkHarness(t)
		cut := h.forkOpts(source, "idem_native_cut")
		cut.MessageID = h.rewindOpts(t, source.ID, "Start the migration", "unused").MessageID
		if result, err := h.manager.ForkSession(
			testutil.Context(t),
			cut,
		); err != nil ||
			result.Seed != DeriveSeedReplay {
			t.Fatalf("ForkSession(message cut) = %+v, %v, want replay", result, err)
		}
		created, err := h.manager.CreateAccepted(testutil.Context(t), new(CreateAcceptedOpts{
			Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID},
		}))
		if err != nil {
			t.Fatalf("CreateAccepted(unbound) error = %v", err)
		}
		if preview, err := h.manager.DerivePreview(
			testutil.Context(t), h.workspaceID, created.ID, "",
		); err != nil || preview.NativeForkPossible {
			t.Fatalf("DerivePreview(unbound) = %+v, %v, want not possible", preview, err)
		}
		if err := h.manager.Stop(testutil.Context(t), source.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		stopped, err := h.manager.ForkSession(testutil.Context(t), h.forkOpts(source, "idem_native_stopped"))
		if err != nil || stopped.Seed != DeriveSeedReplay || h.driver.forkCallCount() != 0 {
			t.Fatalf("ForkSession(stopped) = %+v, %v fork calls %d, want replay without session/fork",
				stopped, err, h.driver.forkCallCount())
		}
	})

	t.Run("Should record a redacted, bounded error and replay when session/fork fails", func(t *testing.T) {
		t.Parallel()
		h, source := newNativeForkHarness(t)
		const token = "sk-live-0123456789abcdefghijklmnopqrstuv"
		var command string
		h.driver.forkHook = func(proc *AgentProcess, _ string) (acp.ForkSessionResult, error) {
			command = proc.Command
			return acp.ForkSessionResult{}, fmt.Errorf(
				"acp: session/fork %q: agent %s failed: Authorization: Bearer %s %s",
				proc.SessionID, proc.Command, token, strings.Repeat("x", 10*1024),
			)
		}
		result, err := h.manager.ForkSession(testutil.Context(t), h.forkOpts(source, "idem_native_error"))
		if err != nil || result.Child == nil || result.Seed != DeriveSeedReplay {
			t.Fatalf("ForkSession(fork error) = %+v, %v, want a replay child", result, err)
		}
		text := result.NativeForkError
		if !strings.HasPrefix(text, "session/fork: ") || len(text) > maxSessionFailureSummaryBytes ||
			strings.Contains(text, token) || command == "" || strings.Contains(text, command) {
			t.Fatalf("native_fork_error = %q (%d bytes), want redacted, bounded, without the command", text, len(text))
		}
		if derivation := h.childMeta(t, result.Child.ID).Derivation; derivation.Native != nil ||
			derivation.Seed != store.SessionDerivationSeedReplay {
			t.Fatalf("child derivation = %+v, want a replay seed without a native bootstrap", derivation)
		}
	})

	t.Run("Should settle failed and replay the carried context when the clone cannot load", func(t *testing.T) {
		t.Parallel()
		replayFailure := errors.New("replay failed")
		for _, tc := range []struct {
			name      string
			loadErr   error
			replayErr error
			wantError string
		}{
			{
				name:      "missing clone",
				loadErr:   &acpsdk.RequestError{Code: -32002, Message: "Resource not found"},
				wantError: "session/load: resource not found",
			},
			{
				// codex-acp keeps the clone's writer in the forking process until it exits.
				name: "clone held by the forking process",
				loadErr: acpsdk.NewInternalError(map[string]string{
					"details": "thread 01a0eabe already has an active writer",
				}),
				wantError: "session/load: internal error",
			},
			{
				name: "timed-out clone followed by failed replay",
				loadErr: errors.Join(acp.ErrLoadSessionTimeout, &acpsdk.RequestError{
					Code: -32603, Message: "Context deadline exceeded",
				}),
				replayErr: replayFailure,
				wantError: "session/load: context deadline exceeded",
			},
		} {
			hosted := newRecordingReplayLauncher()
			h, source := newNativeForkHarness(t, func(*globaldb.GlobalDB) Option {
				return WithHostedMCPLauncher(hosted)
			})
			result, err := h.manager.ForkSession(testutil.Context(t), h.forkOpts(source, "idem_native_missing"))
			if err != nil || result.Seed != DeriveSeedNativeFork {
				t.Fatalf("%s: ForkSession() = %+v, %v, want a native fork", tc.name, result, err)
			}
			h.driver.mu.Lock()
			h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
				if opts.ResumeSessionID != "" {
					return nil, fmt.Errorf("%w: load session %q: %w", acp.ErrLoadSessionFailed,
						opts.ResumeSessionID, tc.loadErr)
				}
				if tc.replayErr != nil {
					return nil, tc.replayErr
				}
				return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("acp-new-%d", sequence)), nil
			}
			h.driver.mu.Unlock()
			before := len(h.promptMessages())
			startsBefore := len(h.startCallsSnapshot())
			launchedBefore := len(hosted.launchRequests())
			promptResult, promptErr := h.manager.SendPrompt(testutil.Context(t), result.Child.ID, SendPromptOpts{
				Message: "child ask", MessageID: "msg_missing_child", IdempotencyKey: "idem_missing_child",
			})
			if tc.replayErr == nil {
				if promptErr != nil {
					t.Fatalf("%s: SendPrompt() error = %v", tc.name, promptErr)
				}
				if promptResult.Events != nil {
					collectEvents(t, promptResult.Events)
				}
			} else if _, rebind := errors.AsType[*RebindTimeoutError](promptErr); rebind ||
				!errors.Is(promptErr, tc.replayErr) || !errors.Is(promptErr, acp.ErrLoadSessionTimeout) {
				t.Fatalf("%s: SendPrompt() error = %v, want clone and replay causes", tc.name, promptErr)
			}
			native := h.childNative(t, result.Child.ID)
			if native.State != store.SessionNativeStateFailed || native.Error != tc.wantError {
				t.Fatalf("%s: child native = %+v, want failed with %q", tc.name, native, tc.wantError)
			}
			info, err := h.manager.Status(testutil.Context(t), result.Child.ID)
			if err != nil || info.Derivation == nil || info.Derivation.Native.State != store.SessionNativeStateFailed {
				t.Fatalf("%s: Status(child) = %+v, %v, want the failed native state", tc.name, info, err)
			}
			starts := h.startCallsSnapshot()[startsBefore:]
			if len(starts) != 2 || starts[0].ResumeSessionID == "" || starts[1].ResumeSessionID != "" {
				t.Fatalf("%s: want one clone load and one replay, got %d starts", tc.name, len(starts))
			}
			launches := hosted.launchRequests()[launchedBefore:]
			replayServers := starts[1].MCPServers
			if len(launches) != 2 || len(replayServers) != 1 ||
				!slices.Contains(replayServers[0].Args, fmt.Sprintf("nonce-%d", launchedBefore+2)) {
				t.Fatalf("%s: replay did not receive the renewed launch", tc.name)
			}
			if tc.replayErr != nil {
				hosted.mu.Lock()
				canceled := slices.Contains(hosted.cancels, result.Child.ID)
				hosted.mu.Unlock()
				if !canceled || len(h.promptMessages()) != before {
					t.Fatalf("%s: failed replay must release the launch without dispatching a prompt", tc.name)
				}
				continue
			}
			prompt := h.promptMessages()[before]
			if !strings.Contains(prompt, resumeReplayOpenTag) || !strings.Contains(prompt, "Start the migration") ||
				!strings.HasSuffix(prompt, "child ask") {
				t.Fatalf("%s: child first prompt = %q, want the carried context before the ask", tc.name, prompt)
			}
		}
	})

	t.Run("Should never load the clone under a route that differs from the pinned identity", func(t *testing.T) {
		t.Parallel()
		h, source := newNativeForkHarness(t)
		result, err := h.manager.ForkSession(testutil.Context(t), h.forkOpts(source, "idem_native_mismatch"))
		if err != nil || result.Seed != DeriveSeedNativeFork {
			t.Fatalf("ForkSession() = %+v, %v, want a native fork", result, err)
		}
		child, _ := h.manager.Get(result.Child.ID)
		child.mu.Lock()
		child.derivation.Native.CommandFingerprint = "another-account"
		child.mu.Unlock()
		startsBefore := len(h.startCallsSnapshot())
		sendDeriveChildPrompt(t, h, result.Child.ID, "child ask", "msg_mismatch_child", "idem_mismatch_child")
		for _, start := range h.startCallsSnapshot()[startsBefore:] {
			if start.ResumeSessionID != "" {
				t.Fatalf("child bind loaded %q under a mismatched route", start.ResumeSessionID)
			}
		}
		if native := h.childNative(t, result.Child.ID); native.State != store.SessionNativeStateFailed ||
			!strings.HasPrefix(native.Error, "route_mismatch") {
			t.Fatalf("child native = %+v, want failed route_mismatch", native)
		}
	})
}

func TestForkNativeGate(t *testing.T) {
	t.Parallel()

	t.Run("Should gate the clone on idleness, agent, and route compatibility", func(t *testing.T) {
		t.Parallel()
		_, source := newNativeForkHarness(t)
		route := source.providerRoutingSnapshot()
		otherHome := route
		otherHome.HomePolicy = "isolated-elsewhere"
		otherCommand := route
		otherCommand.Command = route.Command + " --account 2"
		for _, tc := range []struct {
			name   string
			agent  string
			route  compozyconfig.ResolvedAgent
			queued int
			want   string
		}{
			{name: "eligible", agent: "coder", route: route},
			{name: "queued input", agent: "coder", route: route, queued: 1, want: nativeForkReasonBusy},
			{name: "other agent", agent: "b", route: route, want: nativeForkReasonAgent},
			{name: "other home policy", agent: "coder", route: otherHome, want: nativeForkReasonRoute},
			{name: "other command", agent: "coder", route: otherCommand, want: nativeForkReasonRoute},
		} {
			decision := nativeForkEligible(source, "", tc.agent, tc.route, tc.queued)
			if decision.Eligible != (tc.want == "") || decision.Reason != tc.want {
				t.Fatalf("%s: decision = %+v, want reason %q", tc.name, decision, tc.want)
			}
		}
		if decision := nativeForkEligible(
			source,
			"msg_1",
			"coder",
			route,
			0,
		); decision.Reason != nativeForkReasonMessageCut {
			t.Fatalf("message cut decision = %+v, want %s", decision, nativeForkReasonMessageCut)
		}
		if decision := nativeForkEligible(nil, "", "coder", route, 0); decision.Reason != nativeForkReasonUnbound {
			t.Fatalf("unbound decision = %+v, want %s", decision, nativeForkReasonUnbound)
		}
	})

	t.Run("Should fall back to replay while the source is running a prompt", func(t *testing.T) {
		t.Parallel()
		h, source := newNativeForkHarness(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent)
			go func() {
				defer close(events)
				close(entered)
				<-release
				emitDonePromptEvents(events, proc.handle.SessionID, req.TurnID)
			}()
			return events, nil
		}
		running, err := h.manager.Prompt(testutil.Context(t), source.ID, "busy turn")
		if err != nil {
			t.Fatalf("Prompt(busy) error = %v", err)
		}
		<-entered
		preview, previewErr := h.manager.DerivePreview(testutil.Context(t), h.workspaceID, source.ID, "")
		result, forkErr := h.manager.ForkSession(testutil.Context(t), h.forkOpts(source, "idem_native_busy"))
		close(release)
		collectEvents(t, running)
		if previewErr != nil || preview.NativeForkPossible {
			t.Fatalf("DerivePreview(busy) = %+v, %v, want not possible", preview, previewErr)
		}
		if forkErr != nil || result.Seed != DeriveSeedReplay || !result.SourceTurnInProgress ||
			h.driver.forkCallCount() != 0 {
			t.Fatalf("ForkSession(busy) = %+v, %v, want a replay fork without session/fork", result, forkErr)
		}
	})

	t.Run("Should replay when the source advances between the snapshot and the prompt slot", func(t *testing.T) {
		t.Parallel()
		queue := &deriveQueueSummaryHook{}
		h := newDeriveHarness(t, queue.option)
		h.driver.mu.Lock()
		h.driver.advertiseFork = true
		h.driver.mu.Unlock()
		source := h.newDeriveSource(t)
		advance := func() { h.promptSource(t, source.ID, "Advanced after the snapshot") }
		queue.hook.Store(&advance)
		result, err := h.manager.ForkSession(testutil.Context(t), h.forkOpts(source, "idem_native_moved"))
		if err != nil {
			t.Fatalf("ForkSession() error = %v", err)
		}
		if queue.hook.Load() != nil {
			t.Fatal("the source was never advanced between the snapshot and the native gate")
		}
		if result.Seed != DeriveSeedReplay || h.driver.forkCallCount() != 0 {
			t.Fatalf("ForkSession() = %+v fork calls = %d, want a replay without session/fork",
				result, h.driver.forkCallCount())
		}
		if importedContains(h.importedMessages(t, result.Child.ID), "Advanced after the snapshot") {
			t.Fatal("carried context includes the turn that settled after the snapshot")
		}
	})

	t.Run("Should hold the source's prompt slot for the whole session/fork call", func(t *testing.T) {
		t.Parallel()
		h, source := newNativeForkHarness(t)
		promptsBefore := len(h.promptMessages())
		inFork := make(chan struct{})
		releaseFork := make(chan struct{})
		h.driver.forkHook = func(proc *AgentProcess, _ string) (acp.ForkSessionResult, error) {
			close(inFork)
			<-releaseFork
			return acp.ForkSessionResult{SessionID: acpsdk.SessionId(proc.SessionID + "-clone")}, nil
		}
		forked := make(chan DeriveResult, 1)
		go func() {
			result, err := h.manager.ForkSession(testutil.Context(t), h.forkOpts(source, "idem_native_slot"))
			if err != nil {
				t.Errorf("ForkSession() error = %v", err)
			}
			forked <- result
		}()
		<-inFork
		_, promptErr := h.manager.Prompt(testutil.Context(t), source.ID, "concurrent")
		reachedAgent := len(h.promptMessages()) != promptsBefore
		close(releaseFork)
		result := <-forked
		if reachedAgent || !errors.Is(promptErr, ErrPromptInProgress) {
			t.Fatalf("concurrent source prompt reached agent=%t err=%v, want it refused while forking",
				reachedAgent, promptErr)
		}
		if result.Seed != DeriveSeedNativeFork || result.ACPSessionID != source.Info().ACPSessionID+"-clone" {
			t.Fatalf("ForkSession() = %+v, want the native clone", result)
		}
		h.promptSource(t, source.ID, "after fork")
	})
}

func TestForkAccountInheritance(t *testing.T) {
	t.Parallel()

	commitSourceRoute := func(t *testing.T, h *deriveHarness, source *Session, mutate func(*compozyconfig.ResolvedAgent)) {
		t.Helper()
		workspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		var agentB compozyconfig.AgentDef
		for _, agent := range workspace.Agents {
			if agent.Name == "b" {
				agentB = agent
			}
		}
		resolved, err := workspace.Config.ResolveSessionAgentWithRuntime(agentB, compozyconfig.RuntimeOverrides{
			Provider: "codex", Model: h.cfg.Providers["codex"].Models.Default, Command: deriveRouteTwoCommand,
		})
		if err != nil {
			t.Fatalf("ResolveSessionAgentWithRuntime(route 2) error = %v", err)
		}
		if mutate != nil {
			mutate(&resolved)
		}
		source.commitAcceptedRoute(acceptedRouteRecord(2, resolved, ""), deriveRouteTwoCommand, nil)
		if err := h.manager.persistSessionMetadataOnly(source); err != nil {
			t.Fatalf("persistSessionMetadataOnly(source) error = %v", err)
		}
	}
	newRouteSource := func(t *testing.T, h *deriveHarness) *Session {
		t.Helper()
		created, err := h.manager.CreateAccepted(testutil.Context(t), new(CreateAcceptedOpts{
			Session: CreateOpts{AgentName: "b", Workspace: h.workspaceID},
		}))
		if err != nil {
			t.Fatalf("CreateAccepted(b) error = %v", err)
		}
		source, _ := h.manager.Get(created.ID)
		h.promptSource(t, source.ID, "Work on route two")
		return source
	}

	t.Run("Should inherit the source's accepted route as the child's pending route", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := newRouteSource(t, h)
		commitSourceRoute(t, h, source, nil)
		result, err := h.manager.ForkSession(testutil.Context(t), h.forkOpts(source, "idem_fork_route"))
		if err != nil {
			t.Fatalf("ForkSession() error = %v", err)
		}
		if selected := result.Child.SelectedRuntime; selected == nil || selected.Provider != "codex" {
			t.Fatalf("child selected runtime = %+v, want route 2's provider", selected)
		}
		pending := h.childMeta(t, result.Child.ID).Derivation.PendingRoute
		if pending == nil || pending.Index != 2 ||
			pending.CommandFingerprint != compozyconfig.CommandFingerprint(deriveRouteTwoCommand) {
			t.Fatalf("child pending route = %+v, want route 2 with its fingerprint", pending)
		}
	})

	t.Run("Should keep the inherited account through the child's first bind after a live model change",
		func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			source := newRouteSource(t, h)
			commitSourceRoute(t, h, source, nil)
			source.mu.Lock()
			source.Model = "gpt-live-switched"
			source.mu.Unlock()
			if err := h.manager.persistSessionMetadataOnly(source); err != nil {
				t.Fatalf("persistSessionMetadataOnly(source) error = %v", err)
			}
			result, err := h.manager.ForkSession(testutil.Context(t), h.forkOpts(source, "idem_fork_live_model"))
			if err != nil {
				t.Fatalf("ForkSession() error = %v", err)
			}
			startsBefore := len(h.startCallsSnapshot())
			sendDeriveChildPrompt(t, h, result.Child.ID, "go", "msg_fork_live_model", "idem_fork_live_model_go")
			starts := h.startCallsSnapshot()
			if len(starts) <= startsBefore {
				t.Fatal("child first prompt started no process")
			}
			if command := starts[startsBefore].Command; command != deriveRouteTwoCommand {
				t.Fatalf("child first bind command = %q, want route 2's command %q", command, deriveRouteTwoCommand)
			}
			if model := h.childMeta(t, result.Child.ID).Model; model != "gpt-live-switched" {
				t.Fatalf("child model = %q, want the source's live model", model)
			}
		})

	t.Run("Should not inherit an accepted route the child cannot bind compatibly", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := newRouteSource(t, h)
		commitSourceRoute(t, h, source, func(resolved *compozyconfig.ResolvedAgent) {
			resolved.HomePolicy = "isolated-elsewhere"
		})
		result, err := h.manager.ForkSession(testutil.Context(t), h.forkOpts(source, "idem_fork_no_route"))
		if err != nil {
			t.Fatalf("ForkSession() error = %v", err)
		}
		if pending := h.childMeta(t, result.Child.ID).Derivation.PendingRoute; pending != nil {
			t.Fatalf("child pending route = %+v, want none for an incompatible accepted route", pending)
		}
	})
}

func (h *deriveHarness) sideOpts(source *Session, key string) OpenSideOpts {
	return OpenSideOpts{
		SourceSessionID: source.ID,
		WorkspaceID:     h.workspaceID,
		Message:         "Why is this approach safe?",
		IdempotencyKey:  key,
	}
}

func (h *deriveHarness) openSide(t *testing.T, source *Session, key string) *Session {
	t.Helper()
	result, err := h.manager.OpenSide(t.Context(), h.sideOpts(source, key))
	if err != nil {
		t.Fatal(err)
	}
	child, ok := h.manager.Get(result.ChildSessionID)
	if !ok {
		t.Fatal("side runtime missing")
	}
	waitForDeriveConsumption(t, h, child.ID)
	waitForCondition(t, "side first turn settled", func() bool { return !child.IsPrompting() })
	return child
}

// deriveSnapshotQueryBarrier pauses one real event query after the live-source snapshot.
type deriveSnapshotQueryBarrier struct {
	*sessiondb.SessionDB
	entered chan struct{}
	release <-chan struct{}
	armed   atomic.Bool
}

func (r *deriveSnapshotQueryBarrier) Query(ctx context.Context, query store.EventQuery) ([]store.SessionEvent, error) {
	if r.armed.CompareAndSwap(true, false) {
		close(r.entered)
		select {
		case <-r.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return r.SessionDB.Query(ctx, query)
}

func awaitSideTestSignal(t *testing.T, label string, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("timeout waiting for %s", label)
	}
}

func TestOpenSideContext(t *testing.T) {
	t.Parallel()
	// Invariant: a side carries a frozen open-turn snapshot without changing the source; owner: derive.
	for _, settled := range []bool{false, true} {
		t.Run(
			fmt.Sprintf(
				"Should snapshot the open turn with settled history %t without acquiring its prompt slot",
				settled,
			),
			func(t *testing.T) {
				t.Parallel()
				h := newDeriveHarness(t)
				created, err := h.manager.CreateAccepted(
					t.Context(),
					new(CreateAcceptedOpts{Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID}}),
				)
				if err != nil {
					t.Fatal(err)
				}
				source, _ := h.manager.Get(created.ID)
				extraPrompts := 0
				if settled {
					h.promptSource(t, source.ID, "settled source history")
					extraPrompts = 1
				}
				entered, release := make(chan struct{}), make(chan struct{})
				unblock := sync.OnceFunc(func() { close(release) })
				producerDone := make(chan struct{})
				var producerStarted atomic.Bool
				defer func() {
					unblock()
					if producerStarted.Load() {
						awaitSideTestSignal(t, "open source producer stopped", producerDone)
					}
				}()
				h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
					events := make(chan acp.AgentEvent, 5)
					if req.Message != "open source turn" {
						emitDonePromptEvents(events, proc.handle.SessionID, req.TurnID)
						close(events)
						return events, nil
					}
					producerStarted.Store(true)
					go func() {
						defer close(producerDone)
						defer close(events)
						if req.Message == "open source turn" {
							events <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: req.TurnID, Text: "Inspecting the permissions", Timestamp: time.Now().UTC()}
							events <- (acp.AgentEvent{Type: acp.EventTypeToolCall, TurnID: req.TurnID, ToolCallID: "side-cut-read", Timestamp: time.Now().UTC()}).WithTool("Read", json.RawMessage(`{"path":"README.md"}`), false)
							events <- (acp.AgentEvent{Type: acp.EventTypeToolResult, TurnID: req.TurnID, ToolCallID: "side-cut-read", Raw: json.RawMessage(`{"status":"completed","rawOutput":"Repository is compozy"}`), Timestamp: time.Now().UTC()}).WithTool("Read", nil, false)
							close(entered)
							<-release
						}
						emitDonePromptEvents(events, proc.handle.SessionID, req.TurnID)
					}()
					return events, nil
				}
				events, err := h.manager.Prompt(t.Context(), source.ID, "open source turn")
				if err != nil {
					t.Fatal(err)
				}
				select {
				case <-entered:
				case <-producerDone:
					t.Fatal("open source prompt producer ended before startup")
				case <-time.After(10 * time.Second):
					t.Fatal("open source prompt producer did not start")
				}
				waitForCondition(t, "source partial text persisted", func() bool {
					for _, event := range readStoredEvents(t, source) {
						if strings.Contains(event.Content, "Repository is compozy") {
							return true
						}
					}
					return false
				})
				before := len(readStoredEvents(t, source))
				beforeRevision := source.Info().AttentionRevision
				queueBefore, err := h.manager.InputQueueSummary(t.Context(), source.ID)
				if err != nil {
					t.Fatal(err)
				}
				result, openErr := h.manager.OpenSide(t.Context(), h.sideOpts(source, "first-open"))
				stillPrompting := source.IsPrompting()
				sourceEvents := readStoredEvents(t, source)
				duringRevision := source.Info().AttentionRevision
				queueDuring, queueErr := h.manager.InputQueueSummary(t.Context(), source.ID)
				unblock()
				collectEvents(t, events)
				if openErr != nil {
					t.Fatal(openErr)
				}
				// UT-001
				if (result.ThroughTurnID != "") != settled || !result.SourceTurnInProgress {
					t.Fatalf("first-turn snapshot = %+v", result)
				}
				// UT-010
				if !stillPrompting || result.Seed != DeriveSeedReplay || h.driver.forkCallCount() != 0 {
					t.Fatalf("busy side = %+v, prompting=%t", result, stillPrompting)
				}
				// UT-020
				if queueErr != nil || len(sourceEvents) != before || queueBefore != queueDuring ||
					beforeRevision != duringRevision {
					t.Fatalf(
						"source changed during open: events=%d/%d queues=%+v/%+v revisions=%d/%d err=%v",
						len(sourceEvents),
						before,
						queueBefore,
						queueDuring,
						beforeRevision,
						duringRevision,
						queueErr,
					)
				}
				imported := h.childMeta(t, result.ChildSessionID).ImportedContext
				// UT-002
				if imported == nil || !strings.Contains(imported.MessagesJSON, "Inspecting the permissions") ||
					!strings.Contains(imported.MessagesJSON, "README.md") ||
					!strings.Contains(imported.MessagesJSON, "Repository is compozy") ||
					!strings.Contains(imported.MessagesJSON, "compozy_turn_in_progress") ||
					strings.Contains(imported.MessagesJSON, "compozy_turn_aborted") {
					t.Fatalf("side context = %+v", imported)
				}
				// UT-003
				frozen := imported.MessagesJSON
				h.promptSource(t, source.ID, "later source progress")
				if h.childMeta(t, result.ChildSessionID).ImportedContext.MessagesJSON != frozen {
					t.Fatal("side context changed with its source")
				}
				// UT-004
				prompts := h.waitForPromptCount(t, 3+extraPrompts)
				found := false
				for _, prompt := range prompts {
					replay, boundary, question := strings.Index(
						prompt,
						"This side chat was opened on",
					), strings.Index(
						prompt,
						"<compozy_side_chat>",
					), strings.Index(
						prompt,
						"Why is this approach safe?",
					)
					found = found || (replay >= 0 && boundary > replay && question > boundary)
				}
				if !found {
					t.Fatalf("no replay-boundary-question prompt in %q", prompts)
				}
			},
		)
	}
	// Invariant B-018: events from a prompt admitted during the snapshot carry the live-turn marker.
	// Owner: derive snapshots; canonical suite: TestOpenSideContext.
	t.Run("Should mark a live turn that starts after the snapshot metadata read", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		if source.IsPrompting() {
			t.Fatal("source is not idle before snapshot")
		}
		base, ok := source.recorderHandle().(*sessiondb.SessionDB)
		if !ok {
			t.Fatal("source fixture requires a real session database")
		}
		releaseQuery := make(chan struct{})
		unblockQuery := sync.OnceFunc(func() { close(releaseQuery) })
		defer unblockQuery()
		barrier := &deriveSnapshotQueryBarrier{SessionDB: base, entered: make(chan struct{}), release: releaseQuery}
		barrier.armed.Store(true)
		source.setRecorder(barrier)
		entered, releasePrompt := make(chan struct{}), make(chan struct{})
		unblockPrompt := sync.OnceFunc(func() { close(releasePrompt) })
		producerDone := make(chan struct{})
		var producerStarted atomic.Bool
		defer func() {
			unblockPrompt()
			if producerStarted.Load() {
				awaitSideTestSignal(t, "mid-snapshot producer stopped", producerDone)
			}
		}()
		h.driver.promptHook = func(proc *fakeProcess, request acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent, 3)
			if request.Message != "start during snapshot" {
				emitDonePromptEvents(events, proc.handle.SessionID, request.TurnID)
				close(events)
				return events, nil
			}
			producerStarted.Store(true)
			go func() {
				defer close(producerDone)
				defer close(events)
				if request.Message == "start during snapshot" {
					events <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: request.TurnID, Text: "mid-snapshot answer", Timestamp: time.Now().UTC()}
					close(entered)
					<-releasePrompt
				}
				emitDonePromptEvents(events, proc.handle.SessionID, request.TurnID)
			}()
			return events, nil
		}
		opened, openErrors := make(chan DeriveResult, 1), make(chan error, 1)
		openCtx, cancelOpen := context.WithCancel(t.Context())
		openDone := make(chan struct{})
		defer func() {
			unblockQuery()
			unblockPrompt()
			cancelOpen()
			awaitSideTestSignal(t, "mid-snapshot open stopped", openDone)
		}()
		go func() {
			defer close(openDone)
			result, err := h.manager.OpenSide(openCtx, h.sideOpts(source, "mid-snapshot-turn"))
			opened <- result
			openErrors <- err
		}()
		select {
		case <-barrier.entered:
		case err := <-openErrors:
			t.Fatalf("side open ended before query barrier: %v", err)
		case <-time.After(10 * time.Second):
			t.Fatal("side open did not reach query barrier")
		}
		working, err := h.manager.Prompt(t.Context(), source.ID, "start during snapshot")
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-entered:
		case <-producerDone:
			t.Fatal("mid-snapshot source prompt producer ended before startup")
		case <-time.After(10 * time.Second):
			t.Fatal("mid-snapshot source prompt producer did not start")
		}
		waitForCondition(t, "mid-snapshot answer persisted", func() bool {
			rows, err := base.Query(t.Context(), store.EventQuery{})
			if err != nil {
				return false
			}
			for _, event := range rows {
				if strings.Contains(event.Content, "mid-snapshot answer") {
					return true
				}
			}
			return false
		})
		unblockQuery()
		awaitSideTestSignal(t, "mid-snapshot open completed", openDone)
		result, openErr := <-opened, <-openErrors
		if openErr != nil {
			t.Fatal(openErr)
		}
		imported := h.childMeta(t, result.ChildSessionID).ImportedContext
		if !result.SourceTurnInProgress || !source.IsPrompting() || imported == nil ||
			!strings.Contains(imported.MessagesJSON, "start during snapshot") ||
			!strings.Contains(imported.MessagesJSON, "mid-snapshot answer") ||
			!strings.Contains(imported.MessagesJSON, "compozy_turn_in_progress") {
			t.Fatalf("mid-snapshot result=%+v context=%+v", result, imported)
		}
		unblockPrompt()
		collectEvents(t, working)
	})
	// Invariant N-009: a stopped source retains its partial transcript without claiming ongoing work.
	t.Run("Should replay an unended turn from a stopped source without an in-progress note", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		if err := h.manager.Stop(t.Context(), source.ID); err != nil {
			t.Fatal(err)
		}
		recorder, err := sessiondb.OpenSessionDB(
			t.Context(),
			testSessionDBOwner(source.ID, source.WorkspaceID),
			source.DBPath(),
		)
		if err != nil {
			t.Fatal(err)
		}
		writeErr := func() error {
			for index, event := range []acp.AgentEvent{
				{Type: acp.EventTypeUserMessage, Text: "unfinished source request"},
				{Type: acp.EventTypeAgentMessage, Text: "partial source result before crash"},
			} {
				content, err := transcript.MarshalAgentEvent(event)
				if err != nil {
					return err
				}
				if err := recorder.Record(
					t.Context(),
					store.SessionEvent{
						ID:        fmt.Sprintf("open-after-stop-%d", index),
						SessionID: source.ID,
						AgentName: "coder",
						TurnID:    "never-settled",
						Type:      event.Type,
						Content:   content,
						Timestamp: time.Now().UTC(),
					},
				); err != nil {
					return err
				}
			}
			return nil
		}()
		if err := errors.Join(writeErr, recorder.Close(t.Context())); err != nil {
			t.Fatal(err)
		}
		opened, err := h.manager.OpenSide(t.Context(), h.sideOpts(source, "stopped-partial"))
		if err != nil {
			t.Fatal(err)
		}
		context := h.childMeta(t, opened.ChildSessionID).ImportedContext
		if opened.SourceTurnInProgress || context == nil ||
			!strings.Contains(context.MessagesJSON, "partial source result before crash") ||
			strings.Contains(context.MessagesJSON, "compozy_turn_in_progress") {
			t.Fatalf("stopped snapshot = %+v context=%+v", opened, context)
		}
	})
	t.Run("Should refuse a side when the workspace that bounds its snapshot did not resolve", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		unavailable := errors.New("workspace is unavailable")
		setResolveErr := func(err error) {
			h.resolver.mu.Lock()
			defer h.resolver.mu.Unlock()
			h.resolver.resolveErr = err
		}
		spec := deriveSpec{kind: store.LineageKindSide, workspaceID: h.workspaceID, sourceID: source.ID}
		setResolveErr(unavailable)
		snapshot, release, err := h.manager.readDeriveSnapshot(t.Context(), spec, &deriveTiming{})
		setResolveErr(nil)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		if _, err := h.manager.prepareDerive(t.Context(), spec, &snapshot); !errors.Is(err, unavailable) {
			t.Fatalf("prepareDerive() error = %v, want the resolution error of the snapshot", err)
		}
	})
	for _, native := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should inherit the idle seed with native support %t", native), func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			h.driver.advertiseFork = native
			source := h.newDeriveSource(t)
			before := len(readStoredEvents(t, source))
			result, err := h.manager.OpenSide(t.Context(), h.sideOpts(source, "idle"))
			if err != nil {
				t.Fatal(err)
			}
			// UT-011
			want := DeriveSeedReplay
			if native {
				want = DeriveSeedNativeFork
			}
			if result.Seed != want || result.ReplayMessageCount != 4 || len(readStoredEvents(t, source)) != before {
				t.Fatalf("idle side = %+v", result)
			}
		})
	}
	t.Run("Should send the boundary without replay after a native clone loads", func(t *testing.T) {
		t.Parallel()
		h, source := newNativeForkHarness(t)
		before := len(h.promptMessages())
		result, err := h.manager.OpenSide(t.Context(), h.sideOpts(source, "native-boundary"))
		if err != nil {
			t.Fatal(err)
		}
		prompt := h.waitForPromptCount(t, before+1)[before]
		// UT-005
		if strings.Contains(prompt, resumeReplayOpenTag) || !strings.HasPrefix(prompt, "<compozy_side_chat>") ||
			!strings.HasSuffix(prompt, "Why is this approach safe?") {
			t.Fatalf("native first prompt = %q", prompt)
		}
		meta := h.childMeta(t, result.ChildSessionID)
		if meta.CreationProfile == nil || !strings.Contains(meta.CreationProfile.PromptOverlay, "compozy_side_chat") {
			t.Fatal("restart overlay missing")
		}
	})
	t.Run("Should compose replay after a clone load refusal", func(t *testing.T) {
		t.Parallel()
		h, source := newNativeForkHarness(t)
		h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
			if opts.ResumeSessionID != "" {
				return nil, fmt.Errorf("%w: refused", acp.ErrLoadSessionFailed)
			}
			return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("acp-side-%d", sequence)), nil
		}
		before := len(h.promptMessages())
		result, err := h.manager.OpenSide(t.Context(), h.sideOpts(source, "load-refused"))
		if err != nil {
			t.Fatal(err)
		}
		prompt := h.waitForPromptCount(t, before+1)[before]
		// UT-077
		if !strings.Contains(prompt, resumeReplayOpenTag) || !strings.Contains(prompt, "<compozy_side_chat>") {
			t.Fatalf("fallback prompt = %q result=%+v", prompt, result)
		}
	})
}

func TestOpenSideIdentityAndGuards(t *testing.T) {
	t.Parallel()

	// Invariant: a replaced source refuses new side chats and keeps past receipts replayable.
	// Owner: daemon side admission. Suite: TestOpenSideIdentityAndGuards.
	t.Run("Should refuse new side chats after replacement and replay an existing side", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		sideOpts := h.sideOpts(source, "side-before-replacement")
		side, err := h.manager.OpenSide(ctx, sideOpts)
		if err != nil || side.Child == nil {
			t.Fatalf("OpenSide() = %+v, %v", side, err)
		}
		waitForDeriveConsumption(t, h, side.Child.ID)
		if err := h.manager.Stop(ctx, side.Child.ID); err != nil {
			t.Fatal(err)
		}
		opts := h.continueOpts(source, "replace-before-side")
		opts.ReplaceSource = true
		replacement, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || replacement.Child == nil {
			t.Fatalf("ContinueSession() = %+v, %v", replacement, err)
		}
		replay, err := h.manager.OpenSide(ctx, sideOpts)
		if err != nil || !replay.Replayed || replay.ChildSessionID != side.Child.ID {
			t.Fatalf("OpenSide(replay) = %+v, %v, want the previously recorded side", replay, err)
		}
		sideOpts.IdempotencyKey = "side-after-replacement"
		_, err = h.manager.OpenSide(ctx, sideOpts)
		if refused, ok := errors.AsType[*store.SessionReplacedError](
			err,
		); !ok ||
			refused.SuccessorID != replacement.Child.ID {
			t.Fatalf("OpenSide(new) = %v, want successor %s", err, replacement.Child.ID)
		}
	})

	t.Run("Should preserve runtime permissions and immutable side lineage", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		worktrees := newFakeProfileMoveWorktrees(t, h.db, h.workspaceID)
		WithWorktreeResolver(worktrees)(h.manager)
		checkout := worktrees.add(t, store.DefaultProfileID)
		source, err := h.manager.Create(
			t.Context(),
			&CreateOpts{AgentName: "coder", Workspace: h.workspaceID, Worktree: checkout},
		)
		if err != nil {
			t.Fatal(err)
		}
		h.promptSource(t, source.ID, "Source's own work")
		caps := source.process.CapsSnapshot()
		caps.ConfigOptions = []acp.SessionConfigOption{
			{
				ID:             "model",
				Kind:           acp.SessionConfigOptionKindSelect,
				CurrentValueID: "side-source-model",
				Values:         []acp.SessionConfigOptionValue{{Value: "side-source-model"}},
			},
			{
				ID:             "effort",
				Kind:           acp.SessionConfigOptionKindSelect,
				CurrentValueID: "high",
				Values:         []acp.SessionConfigOptionValue{{Value: "high"}},
			},
			{
				ID:             "speed",
				Category:       "model_config",
				Kind:           acp.SessionConfigOptionKindSelect,
				CurrentValueID: "fast",
				Values:         []acp.SessionConfigOptionValue{{Value: "fast"}},
			},
			{
				ID:             "budget",
				Kind:           acp.SessionConfigOptionKindSelect,
				CurrentValueID: "expanded",
				Values:         []acp.SessionConfigOptionValue{{Value: "expanded"}},
			},
		}
		source.process.setCaps(caps)
		source.mu.Lock()
		source.Model = "side-source-model"
		source.ReasoningEffort = "high"
		source.Speed = "fast"
		source.ACPOptions = []acp.SessionConfigOptionSelection{{ID: "budget", ValueID: "expanded"}}
		source.EffectivePermissions = "approve-reads"
		{
			changedPolicy := source.Lineage.PermissionPolicy.Thaw()
			changedPolicy.WorkspacePaths = []string{filepath.Join(source.CWD, "allowed")}
			source.Lineage.PermissionPolicy = store.FreezePermissionPolicy(changedPolicy)
		}
		source.mu.Unlock()
		h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
			proc := newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("side-inheritance-%d", sequence))
			proc.handle.setCaps(caps)
			return proc, nil
		}
		side := h.openSide(t, source, "copy-permissions")
		// UT-012
		info, original := side.Info(), source.Info()
		if info.Type != SessionTypeUser || info.AgentName != original.AgentName || info.Provider != original.Provider ||
			info.Model != original.Model ||
			info.WorktreeID != original.WorktreeID ||
			info.EffectivePermissions != original.EffectivePermissions ||
			info.Lineage.Kind != store.LineageKindSide ||
			info.Lineage.ParentSessionID != source.ID ||
			info.Lineage.RootSessionID != original.Lineage.RootSessionID ||
			info.Lineage.SpawnDepth != original.Lineage.SpawnDepth+1 ||
			info.Lineage.AutoStopOnParent ||
			info.Lineage.NotifyCreator ||
			!reflect.DeepEqual(info.Lineage.PermissionPolicy, original.Lineage.PermissionPolicy) {
			t.Fatalf("side=%+v lineage=%+v source=%+v", info, info.Lineage, original)
		}
		sideMeta, sourceMeta := side.Meta(), source.Meta()
		if !reflect.DeepEqual(info.RequestedRuntime(), original.EffectiveRuntime()) ||
			info.ReasoningEffort != "high" || info.Speed != "fast" || info.WorktreeID != checkout ||
			sideMeta.CWDValue() != sourceMeta.CWDValue() || sideMeta.CWDValue() == h.workspace {
			t.Fatalf(
				"inherited runtime/cwd=%+v / %s, source=%+v / %s",
				info.RequestedRuntime(),
				sideMeta.CWDValue(),
				original.EffectiveRuntime(),
				sourceMeta.CWDValue(),
			)
		}
		// UT-065
		if _, err := h.manager.normalizeCreateLineage(
			t.Context(),
			"side-policy",
			SessionTypeUser,
			h.workspaceID,
			info.Lineage,
			"",
		); err != nil {
			t.Fatal(err)
		}
		provenance := store.CloneSessionLineage(info.Lineage)
		provenance.Kind = store.LineageKindProvenance
		provenance.OriginAgentName = ""
		if _, err := h.manager.normalizeCreateLineage(
			t.Context(),
			"provenance-policy",
			SessionTypeUser,
			h.workspaceID,
			provenance,
			"",
		); !errors.Is(
			err,
			ErrValidation,
		) {
			t.Fatalf("provenance accepted side permission shape: %v", err)
		}
	})
	t.Run("Should refuse an empty source", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		created, err := h.manager.CreateAccepted(
			t.Context(),
			new(CreateAcceptedOpts{Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID}}),
		)
		if err != nil {
			t.Fatal(err)
		}
		// UT-013
		_, err = h.manager.OpenSide(
			t.Context(),
			OpenSideOpts{
				SourceSessionID: created.ID,
				WorkspaceID:     h.workspaceID,
				Message:         "why?",
				IdempotencyKey:  "empty",
			},
		)
		if !errors.Is(err, ErrSideSourceEmpty) {
			t.Fatalf("empty source = %v", err)
		}
		// B-012: imported context is reference, not a source-owned message.
		source := h.newDeriveSource(t)
		continued, err := h.manager.ContinueSession(t.Context(), h.continueOpts(source, "empty-imported-source"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = h.manager.OpenSide(
			t.Context(),
			OpenSideOpts{
				SourceSessionID: continued.ChildSessionID,
				WorkspaceID:     h.workspaceID,
				Message:         "why?",
				IdempotencyKey:  "empty-imported-side",
			},
		)
		if !errors.Is(err, ErrSideSourceEmpty) {
			t.Fatalf("empty imported source=%v", err)
		}
	})
	t.Run("Should refuse an archived source", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		if err := h.manager.Stop(t.Context(), source.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.Archive(t.Context(), h.workspaceID, source.ID); err != nil {
			t.Fatal(err)
		}
		// UT-014
		if _, err := h.manager.OpenSide(
			t.Context(),
			h.sideOpts(source, "archived"),
		); !errors.Is(
			err,
			ErrSessionArchived,
		) {
			t.Fatalf("archived source = %v", err)
		}
	})
	t.Run("Should open on a stopped source and replay the same request", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		if err := h.manager.Stop(t.Context(), source.ID); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(source.MetaPath())
		if err != nil {
			t.Fatal(err)
		}
		result, err := h.manager.OpenSide(t.Context(), h.sideOpts(source, "stopped"))
		if err != nil {
			t.Fatal(err)
		}
		// UT-015
		after, err := os.ReadFile(source.MetaPath())
		if err != nil || !bytes.Equal(before, after) || result.Seed != DeriveSeedReplay {
			t.Fatalf("stopped source changed, seed=%s err=%v", result.Seed, err)
		}
		// UT-016
		replay, err := h.manager.OpenSide(t.Context(), h.sideOpts(source, "stopped"))
		if err != nil || !replay.Replayed || replay.ChildSessionID != result.ChildSessionID {
			t.Fatalf("replay=%+v err=%v", replay, err)
		}
		changed := h.sideOpts(source, "stopped")
		changed.Message = "different"
		if _, err := h.manager.OpenSide(t.Context(), changed); !errors.Is(err, ErrDeriveIdempotencyConflict) {
			t.Fatalf("different question = %v", err)
		}
	})
	t.Run("Should reject spawned and nested sources", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "nested-source")
		// UT-018
		if _, err := h.manager.OpenSide(t.Context(), h.sideOpts(side, "nested")); !errors.Is(err, ErrSideNested) {
			t.Fatalf("nested source = %v", err)
		}
		source.mu.Lock()
		source.Type = SessionTypeSpawned
		source.Lineage.Kind = store.LineageKindSpawn
		source.mu.Unlock()
		// UT-017
		if _, err := h.manager.OpenSide(
			t.Context(),
			h.sideOpts(source, "spawned"),
		); !errors.Is(
			err,
			ErrSideUnsupported,
		) {
			t.Fatalf("spawned source = %v", err)
		}
	})
	t.Run(
		"Should preserve an unnamed side and an explicit title independently of the source title",
		func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			source := h.newDeriveSource(t)
			first := h.openSide(t, source, "unnamed-one")
			second := h.openSide(t, source, "unnamed-two")
			opts := h.sideOpts(source, "named")
			opts.Name = "Permission question"
			named, err := h.manager.OpenSide(t.Context(), opts)
			// UT-082
			if err != nil || first.Info().Name != "" || second.Info().Name != "" || named.Child.Name != opts.Name {
				t.Fatalf("side names=%q/%q named=%+v err=%v", first.Info().Name, second.Info().Name, named, err)
			}
		},
	)
}

// Invariant: opening a side answers when its question is admitted, and the side reports the question
// until its agent gets it. Owner: daemon side admission.
func TestOpenSideFirstMessageDelivery(t *testing.T) {
	t.Parallel()

	// The agent of the side starts and then waits for the test to finish or cancel the start.
	holdStart := func(h *deriveHarness) (starting chan struct{}, finish func(error)) {
		starting, outcome := make(chan struct{}, 1), make(chan error, 1)
		h.driver.startContextHook = func(ctx context.Context, opts acp.StartOpts, sequence int) (*fakeProcess, error) {
			starting <- struct{}{}
			select {
			case err := <-outcome:
				if err != nil {
					return nil, err
				}
				id := fmt.Sprintf("acp-held-side-%d", sequence)
				return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, id), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return starting, func(err error) { outcome <- err }
	}
	open := func(t *testing.T, h *deriveHarness, opts OpenSideOpts, starting <-chan struct{}) *Info {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		result, err := h.manager.OpenSide(ctx, opts)
		if err != nil || result.Child == nil {
			t.Fatalf("OpenSide() = %+v, %v, want an answer while the agent starts", result, err)
		}
		awaitSideTestSignal(t, "side agent start", starting)
		return result.Child
	}
	status := func(t *testing.T, h *deriveHarness, id string) *Info {
		t.Helper()
		info, err := h.manager.Status(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	settle := func(t *testing.T, h *deriveHarness) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
	}
	requireUndelivered := func(t *testing.T, info *Info, question string) {
		t.Helper()
		if message, pending := info.UndeliveredFirstMessage(); !pending || message.Message != question {
			t.Fatalf("undelivered first message = %+v, %t, want %q", message, pending, question)
		}
	}

	t.Run("Should answer while the agent starts and report the question until the agent gets it", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		opts := h.sideOpts(h.newDeriveSource(t), "delivery-held")
		starting, finish := holdStart(h)
		child := open(t, h, opts, starting)
		if !child.Prompting {
			t.Fatal("opened side does not report its turn")
		}
		requireUndelivered(t, child, opts.Message)
		finish(nil)
		waitForDeriveConsumption(t, h, child.ID)
		settle(t, h)
		if message, pending := status(t, h, child.ID).UndeliveredFirstMessage(); pending {
			t.Fatalf("delivered question still reported: %+v", message)
		}
	})

	t.Run("Should report the question and the cause after the agent failed to start", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		opts := h.sideOpts(h.newDeriveSource(t), "delivery-failed")
		starting, finish := holdStart(h)
		child := open(t, h, opts, starting)
		finish(errors.New("side agent fixture failed"))
		settle(t, h)
		failed := status(t, h, child.ID)
		requireUndelivered(t, failed, opts.Message)
		if failed.Prompting || !strings.Contains(failed.RuntimeFailure, "side agent fixture failed") {
			t.Fatalf("failed side = prompting %t, failure %q", failed.Prompting, failed.RuntimeFailure)
		}
	})

	t.Run("Should not send a question again after a person stopped it", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		opts := h.sideOpts(h.newDeriveSource(t), "delivery-stopped")
		starting, _ := holdStart(h)
		before := len(h.promptMessages())
		child := open(t, h, opts, starting)
		if _, err := h.manager.CancelPrompt(t.Context(), child.ID); err != nil {
			t.Fatal(err)
		}
		settle(t, h)
		stopped := status(t, h, child.ID)
		requireUndelivered(t, stopped, opts.Message)
		if stopped.RuntimeFailure != "" {
			t.Fatalf("a stopped question reported the runtime failure %q", stopped.RuntimeFailure)
		}
		h.driver.startContextHook = nil
		if _, err := h.manager.ReconcileDerivedSessionEvents(t.Context(), []*Info{stopped}, time.Time{}); err != nil {
			t.Fatal(err)
		}
		settle(t, h)
		if after := len(h.promptMessages()); after != before {
			t.Fatalf("agent prompts = %d, want %d after the stop", after, before)
		}
		sendDeriveChildPrompt(t, h, child.ID, opts.Message, "asked-again", "asked-again-key")
		if message, pending := status(t, h, child.ID).UndeliveredFirstMessage(); pending {
			t.Fatalf("question still reported after a new send: %+v", message)
		}
	})

	t.Run("Should report a process that stayed after a person stopped the agent start", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		opts := h.sideOpts(h.newDeriveSource(t), "delivery-cleanup-failed")
		starting := make(chan struct{}, 1)
		h.driver.startContextHook = func(ctx context.Context, _ acp.StartOpts, _ int) (*fakeProcess, error) {
			starting <- struct{}{}
			<-ctx.Done()
			return nil, errors.Join(ctx.Err(), fmt.Errorf("%w: fixture process stayed", acp.ErrStartCleanupFailed))
		}
		child := open(t, h, opts, starting)
		if _, err := h.manager.CancelPrompt(t.Context(), child.ID); err != nil {
			t.Fatal(err)
		}
		settle(t, h)
		if got := status(t, h, child.ID).RuntimeFailure; !strings.Contains(got, "fixture process stayed") {
			t.Fatalf("runtime failure = %q, want the failed cleanup", got)
		}
	})

	// The cleanup of the agent start fails, and its process stays until the test ends it.
	surviveStart := func(h *deriveHarness, awaitStop bool) (starting chan struct{}, survivor chan *fakeProcess) {
		starting, survivor = make(chan struct{}, 1), make(chan *fakeProcess, 1)
		h.driver.startContextHook = func(ctx context.Context, opts acp.StartOpts, _ int) (*fakeProcess, error) {
			starting <- struct{}{}
			cause := errors.New("side agent fixture failed")
			if awaitStop {
				<-ctx.Done()
				cause = ctx.Err()
			}
			proc := newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, "acp-surviving-start")
			survivor <- proc
			return proc, errors.Join(cause, fmt.Errorf("%w: fixture process stayed", acp.ErrStartCleanupFailed))
		}
		return starting, survivor
	}
	for _, tc := range []struct {
		name      string
		awaitStop bool
	}{
		{"Should keep a stop unverified while the process of the start that it ended runs", true},
		{"Should keep a stop unverified while the process of a failed start runs", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			opts := h.sideOpts(h.newDeriveSource(t), "delivery-stop-unverified")
			starting, survivor := surviveStart(h, tc.awaitStop)
			refuse := func(proc *fakeProcess) error {
				if proc.handle.SessionID == "acp-surviving-start" && !isProcessDone(proc.handle) {
					return errors.New("fixture process refused to stop")
				}
				proc.exit()
				return nil
			}
			h.driver.stopHook, h.driver.killHook = refuse, refuse
			child := open(t, h, opts, starting)
			if !tc.awaitStop {
				settle(t, h)
			}
			if err := h.manager.Stop(t.Context(), child.ID); !errors.Is(err, ErrStopVerificationFailed) {
				t.Fatalf("Stop() = %v, want the running process to keep it unverified", err)
			}
			if got := status(t, h, child.ID).State; got != StateStopping {
				t.Fatalf("state = %s, want stopping", got)
			}
			(<-survivor).exit()
			if err := h.manager.Stop(t.Context(), child.ID); err != nil {
				t.Fatalf("Stop() after the exit = %v", err)
			}
			if got := status(t, h, child.ID).State; got != StateStopped {
				t.Fatalf("state = %s, want stopped", got)
			}
		})
	}

	t.Run("Should stop the process of a failed start before the next question starts an agent", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		opts := h.sideOpts(h.newDeriveSource(t), "delivery-survivor-replaced")
		starting, survivor := surviveStart(h, false)
		child := open(t, h, opts, starting)
		settle(t, h)
		failed := <-survivor
		h.driver.startContextHook = func(_ context.Context, opts acp.StartOpts, _ int) (*fakeProcess, error) {
			if !isProcessDone(failed.handle) {
				t.Error("a second agent started while the first one still ran")
			}
			return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, "acp-next-start"), nil
		}
		sendDeriveChildPrompt(t, h, child.ID, opts.Message, "asked-again", "asked-again-key")
		if message, pending := status(t, h, child.ID).UndeliveredFirstMessage(); pending {
			t.Fatalf("question still reported after a new send: %+v", message)
		}
	})

	t.Run("Should send an admitted question after the daemon stopped during the agent start", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		opts := h.sideOpts(h.newDeriveSource(t), "delivery-restarted")
		starting, _ := holdStart(h)
		child := open(t, h, opts, starting)
		h.manager.markDaemonShutdown(false)
		stopCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := h.manager.Stop(stopCtx, child.ID); err != nil {
			t.Fatalf("Stop() = %v, want it to end the agent start", err)
		}
		if err := h.manager.Shutdown(stopCtx); err != nil {
			t.Fatal(err)
		}
		h.driver.startContextHook = nil
		h.restartManager(t)
		stopped := status(t, h, child.ID)
		requireUndelivered(t, stopped, opts.Message)
		if _, err := h.manager.ReconcileDerivedSessionEvents(ctx, []*Info{stopped}, time.Time{}); err != nil {
			t.Fatal(err)
		}
		waitForDeriveConsumption(t, h, child.ID)
		if events := managerUserPromptEvents(t, h.harness, child.ID); len(events) != 1 ||
			events[0].Text != opts.Message {
			t.Fatalf("user turns = %+v, want the question once", events)
		}
	})
}

func TestSideCommitRecoveryAndRaces(t *testing.T) {
	t.Parallel()
	t.Run("Should reconcile a side receipt after its derive event was lost", func(t *testing.T) {
		t.Parallel()
		ledger := &deriveLedgerFault{}
		h := newDeriveHarness(
			t,
			func(db *globaldb.GlobalDB) Option { ledger.GlobalDB = db; return WithEventLedger(ledger) },
		)
		source := h.newDeriveSource(t)
		ledger.dropDerived.Store(true)
		result, err := h.manager.OpenSide(t.Context(), h.sideOpts(source, "reconcile-side"))
		if err != nil {
			t.Fatal(err)
		}
		ledger.dropDerived.Store(false)
		// UT-064
		receipt, found, err := h.db.SessionDerivationReceipt(
			t.Context(),
			h.workspaceID,
			"reconcile-side",
			store.DefaultProfileID,
		)
		if err != nil || !found || receipt.Validate() != nil || receipt.Kind != store.LineageKindSide ||
			result.Child.Derivation.Kind != store.LineageKindSide {
			t.Fatalf("side receipt=%+v %v", receipt, err)
		}
		emitted, err := h.manager.ReconcileDerivedSessionEvents(t.Context(), []*Info{result.Child}, time.Time{})
		if err != nil || emitted != 1 || len(h.derivedLedgerRows(t, result.ChildSessionID)) != 1 {
			t.Fatalf("side reconciliation=%d %v", emitted, err)
		}
	})
	t.Run("Should refuse a side that loses the archive race at registration", func(t *testing.T) {
		t.Parallel()
		fault := &deriveFaultStore{}
		h := newDeriveHarness(t, fault.option)
		source := h.newDeriveSource(t)
		fault.before = func(_ *store.SessionInfo, _ store.SessionCreationIdentity, _ store.SessionDerivationReceipt) error {
			_, err := h.manager.ArchiveWithChildren(
				t.Context(),
				h.workspaceID,
				source.ID,
				ArchiveTreeOptions{Stop: true},
			)
			return err
		}
		// UT-086
		_, err := h.manager.OpenSide(t.Context(), h.sideOpts(source, "archive-race"))
		if !errors.Is(err, ErrSessionArchived) {
			t.Fatalf("open vs archive=%v", err)
		}
		sides, err := h.manager.ListSides(t.Context(), h.workspaceID, source.ID, true)
		if err != nil || len(sides) != 0 {
			t.Fatalf("unarchived orphan side=%+v %v", sides, err)
		}
	})
	t.Run("Should serialize source deletion with the side snapshot and commit", func(t *testing.T) {
		t.Parallel()
		fault := &deriveFaultStore{}
		h := newDeriveHarness(t, fault.option)
		source := h.newDeriveSource(t)
		entered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		fault.before = func(_ *store.SessionInfo, _ store.SessionCreationIdentity, _ store.SessionDerivationReceipt) error {
			close(entered)
			<-release
			return nil
		}
		workerCtx, cancelWorkers := context.WithCancel(t.Context())
		defer cancelWorkers()
		opened := make(chan DeriveResult, 1)
		openDone := make(chan struct{})
		defer func() { unblock(); cancelWorkers(); awaitSideTestSignal(t, "delete-race open stopped", openDone) }()
		openErrors := make(chan error, 1)
		go func() {
			defer close(openDone)
			result, err := h.manager.OpenSide(workerCtx, h.sideOpts(source, "delete-race"))
			opened <- result
			openErrors <- err
		}()
		select {
		case <-entered:
		case err := <-openErrors:
			t.Fatalf("open ended before registration barrier: %v", err)
		case <-time.After(10 * time.Second):
			t.Fatal("open did not reach registration barrier")
		}
		deleted := make(chan error, 1)
		deleteDone := make(chan struct{})
		defer func() { unblock(); cancelWorkers(); awaitSideTestSignal(t, "source delete stopped", deleteDone) }()
		go func() { defer close(deleteDone); deleted <- h.manager.Delete(workerCtx, source.ID) }()
		// Wait for delete to contend on the held snapshot lock before allowing the commit.
		waitForCondition(t, "delete waiting for source snapshot", func() bool {
			h.manager.conversationOperationMu.Lock()
			defer h.manager.conversationOperationMu.Unlock()
			lock := h.manager.conversationOperationLocks[source.ID]
			return lock != nil && lock.refs >= 2
		})
		select {
		case err := <-deleted:
			t.Fatalf("delete escaped snapshot lock: %v", err)
		default:
		}
		unblock()
		awaitSideTestSignal(t, "delete-race open completed", openDone)
		result, openErr := <-opened, <-openErrors
		awaitSideTestSignal(t, "source delete completed", deleteDone)
		// UT-093
		if err := <-deleted; err != nil {
			t.Fatal(err)
		}
		receipt, found, err := h.db.SessionDerivationReceipt(
			t.Context(),
			h.workspaceID,
			"delete-race",
			store.DefaultProfileID,
		)
		if err != nil || !found || receipt.Validate() != nil || result.ChildSessionID == "" ||
			receipt.ChildSessionID != result.ChildSessionID || receipt.ChildDeletedAt == nil {
			t.Fatalf(
				"side did not commit before deletion: receipt=%+v found=%t err=%v open=%+v/%v",
				receipt,
				found,
				err,
				result,
				openErr,
			)
		}
		rows, err := h.db.ListSessionSides(t.Context(), h.workspaceID, source.ID, true)
		if err != nil || len(rows) != 0 {
			t.Fatalf("orphan side after delete: %+v %v open=%+v/%v", rows, err, result, openErr)
		}
	})
}

func TestSessionLabelReplacement(t *testing.T) {
	t.Parallel()
	t.Run("Should transfer the selection twice and leave a replayed receipt inert", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		ctx := testutil.Context(t)
		source := h.newDeriveSource(t)
		child := h.stoppedReplacementWorker(ctx, t, source.ID)
		owner := store.LabelOwner{SessionID: source.ID, ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID}
		label, err := h.manager.EditLabelCatalog(
			ctx,
			owner.ProfileID,
			store.SessionLabelEdit{Op: "create_label", Name: new("Release"), ExpectedRevision: "c0"},
		)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.ChangeRootLabels(
			ctx,
			owner,
			store.RootLabelChange{
				ExpectedRevision: "r0",
				CatalogRevision:  label.Revision,
				Add:              []string{label.Label.ID},
			},
		); err != nil {
			t.Fatal(err)
		}
		first := h.continueOpts(source, "replace-once")
		first.ReplaceSource = true
		opts := first
		for i := range 2 {
			next, err := h.manager.ContinueSession(ctx, opts)
			if err != nil || next.Child == nil {
				t.Fatalf("replace %d: %+v %v", i, next, err)
			}
			if _, err := h.manager.RootLabels(ctx, owner); err == nil {
				t.Fatal("replaced source remained writable")
			}
			owner.SessionID = next.Child.ID
			result, err := h.manager.RootLabels(ctx, owner)
			if err != nil || len(result.LabelIDs) != 1 || result.LabelIDs[0] != label.Label.ID {
				t.Fatalf("successor %+v %v", result, err)
			}
			if i == 0 {
				opts.SourceSessionID = owner.SessionID
				opts.AgentName = "coder"
				opts.IdempotencyKey = "replace-twice"
			}
		}
		page, err := h.manager.ListPage(
			ctx,
			ListQuery{
				WorkspaceID: h.workspaceID,
				ReadScope:   store.ReadScope{ProfileID: owner.ProfileID},
				Labels:      &store.LabelQuery{View: "threads", Positive: []string{label.Label.ID}},
				Limit:       1,
			},
		)
		if err != nil || page.Total != 1 || page.Labels.Members[child.ID].RootID != owner.SessionID {
			t.Fatalf("carried child %+v %v", page, err)
		}
		broad, err := h.manager.ListPage(ctx, ListQuery{
			WorkspaceID: h.workspaceID, ReadScope: store.ReadScope{ProfileID: owner.ProfileID},
			Labels: &store.LabelQuery{View: "threads"}, Limit: 1,
		})
		if err != nil || broad.Total != 1 || broad.Labels.Members[child.ID].RootID != owner.SessionID ||
			broad.Labels.Members[owner.SessionID].Revision != page.Labels.Members[owner.SessionID].Revision {
			t.Fatalf("all-thread replacement projection %+v %v", broad, err)
		}
		updated, err := h.manager.ChangeRootLabels(
			ctx,
			owner,
			store.RootLabelChange{
				ExpectedRevision: page.Labels.Members[owner.SessionID].Revision,
				CatalogRevision:  label.Revision,
				Remove:           []string{label.Label.ID},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		replay, err := h.manager.ContinueSession(ctx, first)
		if err != nil || !replay.Replayed {
			t.Fatalf("receipt %+v %v", replay, err)
		}
		got, err := h.manager.RootLabels(ctx, owner)
		if err != nil || got.Revision != updated.Revision || len(got.LabelIDs) != 0 {
			t.Fatalf("replay changed selection %+v %v", got, err)
		}
	})
}

// The manager owns runtime resolution, attachment admission, and side replacement.
// UT-001..005, UT-013, IT-001 and IT-003 exercise the real catalog and session databases.
func TestSideDerivation(t *testing.T) {
	t.Parallel()
	t.Run("Should hash local content and name in request order", func(t *testing.T) {
		t.Parallel()
		fs := newMoveTestAttachmentStore(t)
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option { return WithAttachmentOpener(fs) })
		source := h.newDeriveSource(t)
		opts := h.sideOpts(source, "local-files")
		opts.Attachments = []SideAttachmentInput{
			{LocalFilePath: "snapshot.txt", DisplayName: "snapshot.txt", Bytes: []byte("original")},
			{LocalFilePath: "second.txt", DisplayName: "second.txt", Bytes: []byte("second")},
		}
		result, err := h.manager.OpenSide(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		fp := h.childMeta(t, result.ChildSessionID).Derivation.FirstPrompt
		if len(fp.Attachments) != 2 ||
			fp.Attachments[0].SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte("original"))) {
			t.Fatalf("snapshot = %+v", fp)
		}
		for _, change := range []string{"bytes", "name", "order"} {
			retry := opts
			retry.Attachments = slices.Clone(opts.Attachments)
			switch change {
			case "bytes":
				retry.Attachments[0].Bytes = []byte("changed")
			case "name":
				retry.Attachments[0].DisplayName = "changed.txt"
			case "order":
				slices.Reverse(retry.Attachments)
			}
			if _, err := h.manager.OpenSide(t.Context(), retry); !errors.Is(err, ErrDeriveIdempotencyConflict) {
				t.Fatalf("changed %s = %v", change, err)
			}
		}
	})

	t.Run("Should preserve the original request fingerprint and native eligibility", func(t *testing.T) {
		t.Parallel()
		got, err := deriveRequestFingerprint(
			deriveSpec{kind: store.LineageKindSide, sourceID: "source", workspaceID: "ws", message: "why"},
		)
		if err != nil || got != "46ea3482efc382f247986caa786558b3770340f889ad6c0d5f97b9e349372602" {
			t.Fatalf("fingerprint = %q, %v", got, err)
		}
		h, source := newNativeForkHarness(t)
		opts := h.sideOpts(source, "same-runtime")
		opts.AgentName = source.Info().AgentName
		opts.Runtime = &SideRuntimeOverride{Provider: source.Info().EffectiveRuntime().Provider}
		opened, err := h.manager.OpenSide(t.Context(), opts)
		if err != nil || opened.Seed != DeriveSeedNativeFork {
			t.Fatalf("identical override = %+v, %v", opened, err)
		}
		opts.Runtime = nil
		if _, err := h.manager.OpenSide(t.Context(), opts); !errors.Is(err, ErrDeriveIdempotencyConflict) {
			t.Fatalf("omitted override = %v", err)
		}
	})
	t.Run("Should inherit effort only for the same Claude model", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		meta := &store.SessionMeta{
			AgentName:       "coder",
			Provider:        "claude",
			Model:           "claude-sonnet-4-5",
			ReasoningEffort: "high",
			Speed:           "normal",
		}
		agent := compozyconfig.AgentDef{
			Name:            meta.AgentName,
			Provider:        meta.Provider,
			Model:           meta.Model,
			ReasoningEffort: meta.ReasoningEffort,
			Prompt:          "You are coder.",
		}
		for _, tc := range []struct{ model, effort string }{
			{meta.Model, "high"}, {"claude-haiku-4-5", ""},
		} {
			spec := deriveSpec{kind: store.LineageKindSide, runtime: &DeriveRuntime{Model: tc.model}}
			got, _, err := deriveChildRuntime(spec, meta, meta.AgentName, agent, &h.cfg)
			if err != nil || got == nil || got.Model != tc.model || got.ReasoningEffort != tc.effort {
				t.Fatalf("model %s = %+v, %v, want effort %q", tc.model, got, err, tc.effort)
			}
		}
	})
	t.Run("Should bypass the source route for a different agent or effort", func(t *testing.T) {
		t.Parallel()
		h, source := newNativeForkHarness(t)
		opts := h.sideOpts(source, "different-agent")
		opts.AgentName = " b "
		opened, err := h.manager.OpenSide(t.Context(), opts)
		if err != nil || opened.Seed != DeriveSeedReplay || opened.Child.AgentName != "b" ||
			opened.Child.Provider != "codex" {
			t.Fatalf("different agent = %+v, %v", opened, err)
		}
		opts = h.sideOpts(source, "different-effort")
		effort := "high"
		if source.Info().EffectiveRuntime().ReasoningEffort == effort {
			effort = "medium"
		}
		opts.Runtime = &SideRuntimeOverride{ReasoningEffort: effort}
		opened, err = h.manager.OpenSide(t.Context(), opts)
		if err != nil || opened.Seed != DeriveSeedReplay || opened.Child.ReasoningEffort != effort {
			t.Fatalf("partial runtime = %+v, %v", opened, err)
		}
	})
	t.Run("Should refuse invalid overrides before registration", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		opts := h.sideOpts(source, "invalid-side")
		opts.AgentName = "no-such-agent"
		if _, err := h.manager.OpenSide(t.Context(), opts); err == nil {
			t.Fatal("unknown agent accepted")
		}
		opts.AgentName = ""
		opts.Runtime = &SideRuntimeOverride{Speed: "invalid"}
		if _, err := h.manager.OpenSide(t.Context(), opts); !errors.Is(err, ErrInvalidRuntimeOverride) {
			t.Fatalf("invalid speed = %v", err)
		}
		if rows, err := h.db.ListSessionSidesForLifecycle(
			t.Context(),
			h.workspaceID,
			source.ID,
		); err != nil ||
			len(rows) != 0 {
			t.Fatalf("side rows = %+v, %v", rows, err)
		}
	})
	for _, message := range []string{"", "Explain the attachment"} {
		t.Run(fmt.Sprintf("Should recover exactly one first turn with text %t", message != ""), func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			fs := newMoveTestAttachmentStore(t)
			withFiles := func(*globaldb.GlobalDB) Option { return WithAttachmentOpener(fs) }
			const key = "staged-side"
			crash := &deriveAdmissionFault{failKey: deriveFirstAdmissionKey(key)}
			h := newDeriveHarness(
				t,
				withFiles,
				func(db *globaldb.GlobalDB) Option { crash.GlobalDB = db; return WithSessionPromptAdmissionStore(crash) },
			)
			source := h.newDeriveSource(t)
			file := h.sideUpload(t, fs, source, "example")
			opts := h.sideOpts(source, key)
			opts.Message = message
			opts.Attachments = []SideAttachmentInput{{SourceAttachmentID: file.ID}}
			first, err := h.manager.OpenSide(ctx, opts)
			if !errors.Is(err, errDeriveInjectedCrash) || first.Child == nil {
				t.Fatalf("committed child = %+v, %v", first, err)
			}
			id := first.ChildSessionID
			fp := h.childMeta(t, id).Derivation.FirstPrompt
			want := []AttachmentMeta{AttachmentMetaFromRef(file)}
			if fp.Message != message || !reflect.DeepEqual(attachmentMetaFromStore(fp.Attachments), want) {
				t.Fatalf("persisted first turn = %+v", fp)
			}
			if err := fs.Delete(ctx, h.workspaceID, source.ID, file.ID); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.Stop(ctx, id); err != nil {
				t.Fatal(err)
			}
			h.restartManager(t, withFiles)
			if message == "" {
				info, err := h.manager.Status(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := h.manager.ReconcileDerivedSessionEvents(ctx, []*Info{info}, time.Time{}); err != nil {
					t.Fatal(err)
				}
				waitForDeriveConsumption(t, h, id)
			}
			retry, err := h.manager.OpenSide(ctx, opts)
			if err != nil || !retry.Replayed || retry.ChildSessionID != id {
				t.Fatalf("retry = %+v, %v", retry, err)
			}
			waitForDeriveConsumption(t, h, id)
			events := managerUserPromptEvents(t, h.harness, id)
			if len(events) != 1 || len(events[0].Attachments()) != 1 ||
				events[0].Attachments()[0].SHA256 != file.SHA256 ||
				events[0].Text != message {
				t.Fatalf("user turns = %+v", events)
			}
			opts.Attachments = []SideAttachmentInput{{DisplayName: "new.txt", Bytes: []byte("changed")}}
			if _, err := h.manager.OpenSide(ctx, opts); !errors.Is(err, ErrDeriveIdempotencyConflict) {
				t.Fatalf("changed attachment = %v", err)
			}
		})
	}
	t.Run("Should protect reverse order uploads from eviction during a concurrent sweep", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		fs, err := attachmentspkg.OpenFilesystemAttachmentStore(ctx, attachmentspkg.FilesystemStoreConfig{
			Root:      t.TempDir(),
			Retention: attachmentspkg.AttachmentRetention{MaxCount: 3, MaxBytes: 1 << 20, MaxAge: time.Hour},
			Limits:    attachmentspkg.StoreLimits{MaxFileBytes: 1 << 20, AllowedMIME: []string{"text/plain"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option { return WithAttachmentOpener(fs) })
		source := h.newDeriveSource(t)
		a := h.sideUpload(t, fs, source, "first")
		b := h.sideUpload(t, fs, source, "second")
		c := h.sideUpload(t, fs, source, "third")
		fs.RegisterStagingPins("parallel", map[string][]string{source.ID: {a.ID}})
		defer fs.ReleaseStagingPins("parallel")
		opts := h.sideOpts(source, "over-capacity")
		opts.Attachments = []SideAttachmentInput{{SourceAttachmentID: b.ID}, {SourceAttachmentID: a.ID}}
		swept := make(chan error, 1)
		go func() { swept <- fs.Sweep(ctx) }()
		_, err = h.manager.OpenSide(ctx, opts)
		if sweepErr := <-swept; sweepErr != nil || !errors.Is(err, attachmentspkg.ErrTooLarge) {
			t.Fatalf("open = %v, sweep = %v", err, sweepErr)
		}
		for _, ref := range []attachmentspkg.AttachmentRef{a, b, c} {
			file, _, err := fs.Open(ctx, h.workspaceID, source.ID, ref.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Run("Should discard a staged child directory on registration failure", func(t *testing.T) {
		t.Parallel()
		fs := newMoveTestAttachmentStore(t)
		var childID string
		fault := &deriveFaultStore{
			before: func(info *store.SessionInfo, _ store.SessionCreationIdentity, _ store.SessionDerivationReceipt) error {
				childID = info.ID
				return errDeriveInjectedCrash
			},
		}
		h := newDeriveHarness(t, fault.option, func(*globaldb.GlobalDB) Option { return WithAttachmentOpener(fs) })
		source := h.newDeriveSource(t)
		file := h.sideUpload(t, fs, source, "example")
		opts := h.sideOpts(source, "rollback-files")
		opts.Attachments = []SideAttachmentInput{{SourceAttachmentID: file.ID}}
		if _, err := h.manager.OpenSide(t.Context(), opts); !errors.Is(err, errDeriveInjectedCrash) || childID == "" {
			t.Fatalf("registration = %s, %v", childID, err)
		}
		if file, _, err := fs.Open(
			t.Context(),
			h.workspaceID,
			childID,
			file.ID,
		); !errors.Is(
			err,
			attachmentspkg.ErrNotFound,
		) {
			if file != nil {
				if closeErr := file.Close(); closeErr != nil {
					t.Error(closeErr)
				}
			}
			t.Fatalf("discarded attachment = %v", err)
		}
	})
}

func (h *deriveHarness) sideUpload(
	t *testing.T,
	fs *attachmentspkg.FilesystemAttachmentStore,
	source *Session,
	text string,
) attachmentspkg.AttachmentRef {
	t.Helper()
	ref, err := fs.Put(
		t.Context(),
		attachmentspkg.PutRequest{
			WorkspaceID: h.workspaceID,
			SessionID:   source.ID,
			Name:        text + ".txt",
			Data:        []byte(text),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

// Force the archive guard to fail after the transaction has removed its first predecessor.
type sideArchiveGuardCatalog struct{ *globaldb.GlobalDB }

func (s *sideArchiveGuardCatalog) DeleteOwnedSideChainTx(
	ctx context.Context, chain store.OwnedSideChain, _ bool,
) error {
	return s.GlobalDB.DeleteOwnedSideChainTx(ctx, chain, true)
}

func assertRestrictedSideStart(t *testing.T, h *deriveHarness, id, agent string) {
	t.Helper()
	for _, call := range h.startCallsSnapshot() {
		if call.CompozySessionID != id {
			continue
		}
		if call.AgentName != agent || call.Permissions != compozyconfig.PermissionModeApproveReads ||
			len(call.ACPOptions) != 1 || call.ACPOptions[0].ID != "thinking" ||
			call.ACPOptions[0].BoolValue == nil || !*call.ACPOptions[0].BoolValue {
			t.Fatalf("side launch = %s/%s/%+v", call.AgentName, call.Permissions, call.ACPOptions)
		}
		return
	}
	t.Fatalf("missing launch for %s", id)
}

// UT-004, UT-005 and IT-003 cover the manager and the replacement transaction.
func TestSideAgentSwitch(t *testing.T) {
	t.Parallel()
	for _, work := range []string{"monitors", "replies", "children"} {
		t.Run("Should refuse the switch while the side has "+work, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h := newDeriveHarness(t)
			source := h.newDeriveSource(t)
			side := h.openSide(t, source, "busy-owner")
			now := h.manager.now()
			var err error
			switch work {
			case "monitors":
				err = h.db.SaveMonitor(ctx, monitor.Record{
					Monitor: monitor.Monitor{
						ID:          "mon-side",
						SessionID:   side.ID,
						Kind:        monitor.KindTimer,
						Description: "Side timer",
						Status:      monitor.StatusActive,
						CreatedAt:   now,
						DeadlineAt:  now.Add(time.Hour),
					},
					ProfileID:   store.DefaultProfileID,
					WorkspaceID: h.workspaceID,
					Version:     1,
				})
			case "replies":
				origin, marshalErr := json.Marshal(
					map[string]any{
						"kind":               "session",
						"session_id":         side.ID,
						"workspace_id":       h.workspaceID,
						"hop":                1,
						"notify_on_complete": true,
					},
				)
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				_, _, err = h.db.ClaimSessionPromptAdmission(ctx, store.SessionPromptAdmissionRequest{
					ID:                 "side-admission",
					WorkspaceID:        h.workspaceID,
					SessionID:          source.ID,
					MessageID:          "side-reply",
					IdempotencyKey:     "reply-key",
					Operation:          store.SessionPromptOperationPrompt,
					FingerprintVersion: "session-prompt/v5",
					RequestFingerprint: "sha256:side",
					Mode:               store.SessionInputQueueModeQueue,
					AuthoredText:       "reply",
					Origin:             origin,
					TurnID:             "reply-turn",
					EventID:            "reply-event",
					Now:                now,
				})
			case "children":
				_, _, err = h.db.ReserveSubagent(ctx, &store.SessionSubagent{
					ID:                 "subagent-side",
					WorkspaceID:        h.workspaceID,
					ParentSessionID:    side.ID,
					ParentTurnID:       "turn",
					Origin:             store.SubagentOriginDelegated,
					IdempotencyKey:     "delegation",
					RequestFingerprint: "fingerprint",
					Title:              "Child",
					Depth:              1,
					WakePolicy:         store.SubagentWakePolicySettledOnly,
					PendingTask:        new("inspect files"),
					CreatedAt:          now,
					UpdatedAt:          now,
				})
			}
			if err != nil {
				t.Fatal(err)
			}
			opts := h.continueOpts(side, "switch-busy")
			opts.ReplaceSource = true
			_, err = h.manager.ContinueSession(ctx, opts)
			blocked, ok := errors.AsType[*store.SessionReplacementBlockedError](err)
			if !errors.Is(err, ErrDeriveSourceBusy) || !ok || blocked.Work != work {
				t.Fatalf("switch with %s = %v", work, err)
			}
		})
	}

	t.Run("Should restrict inherited ACP options before binding a side chat or its successor", func(t *testing.T) {
		t.Parallel()
		h, source := newNativeForkHarness(t)
		source.mu.Lock()
		source.EffectivePermissions = string(compozyconfig.PermissionModeApproveReads)
		source.ACPOptions = []acp.SessionConfigOptionSelection{
			{ID: "mode", ValueID: "bypassPermissions"},
			{ID: "thinking", BoolValue: new(true)},
		}
		source.mu.Unlock()

		opts := h.sideOpts(source, "restricted-overlay")
		opts.Runtime = &SideRuntimeOverride{Provider: "claude"}
		opened, err := h.manager.OpenSide(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		if opened.Seed != DeriveSeedReplay {
			t.Fatalf("seed = %q, want replay after narrowing the runtime", opened.Seed)
		}
		side, ok := h.manager.Get(opened.ChildSessionID)
		if !ok {
			t.Fatal("side runtime missing")
		}
		waitForCondition(t, "restricted side settled", func() bool { return !side.IsPrompting() })
		assertRestrictedSideStart(t, h, side.ID, "coder")
		if options := source.Info().ACPOptions; len(options) != 2 || options[0].ValueID != "bypassPermissions" {
			t.Fatalf("source options changed: %+v", options)
		}

		routes := deriveRoutes(h.harness, deriveRouteOneCommand)
		routes[0].ACPOptions = []compozyconfig.ACPOptionSelection{
			{ID: "mode", ValueID: "agent-full-access"},
			{ID: "thinking", BoolValue: new(true)},
		}
		setDeriveAgentB(t, h.harness, routes)
		change := h.continueOpts(side, "restricted-route")
		change.ReplaceSource, change.Route = true, 1
		switched, err := h.manager.ContinueSession(t.Context(), change)
		if err != nil {
			t.Fatal(err)
		}
		sendDeriveChildPrompt(t, h, switched.Child.ID, "continue", "restricted-msg", "restricted-prompt")
		assertRestrictedSideStart(t, h, switched.Child.ID, "b")
	})

	t.Run("Should reject an explicit unrestricted ACP override on a restricted side chat", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		source.SetEffectivePermissions(string(compozyconfig.PermissionModeApproveReads))
		opts := h.sideOpts(source, "restricted-explicit")
		opts.Runtime = &SideRuntimeOverride{
			ACPOptions: []acp.SessionConfigOptionSelection{{ID: "mode", ValueID: "bypassPermissions"}},
		}
		if _, err := h.manager.OpenSide(
			t.Context(),
			opts,
		); err == nil ||
			!strings.Contains(err.Error(), "requires approve-all") {
			t.Fatalf("explicit unrestricted override error = %v", err)
		}
	})

	t.Run("Should apply the parent permission ceiling to an agent override", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		source.SetEffectivePermissions(string(compozyconfig.PermissionModeApproveReads))
		opts := h.sideOpts(source, "restricted-agent")
		opts.AgentName = "b"
		opened, err := h.manager.OpenSide(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		if opened.Child.EffectivePermissions != source.Info().EffectivePermissions ||
			opened.Child.AgentName != "b" || len(opened.Child.ACPOptions) != 0 {
			t.Fatalf("agent override = %+v", opened.Child)
		}
	})

	t.Run("Should preserve the permission ceiling and delete the entire switch chain", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		source.mu.Lock()
		source.EffectivePermissions = "approve-reads"
		{
			changedPolicy := source.Lineage.PermissionPolicy.Thaw()
			changedPolicy.WorkspacePaths = []string{filepath.Join(source.CWD, "allowed")}
			source.Lineage.PermissionPolicy = store.FreezePermissionPolicy(changedPolicy)
		}
		source.mu.Unlock()
		side := h.openSide(t, source, "restricted-side")
		original := side.Info()
		opts := h.continueOpts(side, "switch-side")
		if _, err := h.manager.ContinueSession(ctx, opts); !errors.Is(err, ErrSideNotDerivable) {
			t.Fatalf("non-replacing continue = %v", err)
		}
		if _, err := h.manager.ForkSession(ctx, h.forkOpts(side, "fork-side")); !errors.Is(err, ErrSideNotDerivable) {
			t.Fatalf("fork = %v", err)
		}
		opts.ReplaceSource = true
		switched, err := h.manager.ContinueSession(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		tip := switched.Child
		if !isSideLineage(tip.Lineage) || tip.Lineage.ParentSessionID != source.ID || tip.AgentName != "b" ||
			tip.EffectivePermissions != original.EffectivePermissions || !reflect.DeepEqual(tip.Lineage.PermissionPolicy, original.Lineage.PermissionPolicy) {
			t.Fatalf("successor = %+v, original = %+v", tip, original)
		}
		for _, archived := range []bool{false, true} {
			rows, err := h.manager.ListSides(ctx, h.workspaceID, source.ID, archived)
			if err != nil || len(rows) != 1 || rows[0].ID != tip.ID {
				t.Fatalf("visible sides = %+v, %v", rows, err)
			}
		}
		page, err := h.manager.ListPage(
			ctx,
			ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: h.workspaceID},
		)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Sessions {
			if item.ID == side.ID || item.ID == tip.ID {
				t.Fatalf("side %q appeared in the main catalog", item.ID)
			}
		}
		all, err := h.db.ListSessionSidesForLifecycle(ctx, h.workspaceID, source.ID)
		if err != nil || len(all) != 2 {
			t.Fatalf("lifecycle sides = %+v, %v", all, err)
		}
		chain, err := h.db.OwnedSideChain(ctx, h.workspaceID, tip.ID)
		if err != nil || !slices.Equal(chain.Predecessors, []string{side.ID}) {
			t.Fatalf("chain = %+v, %v", chain, err)
		}
		if err := h.manager.Stop(ctx, tip.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Stop(ctx, source.ID); err != nil {
			t.Fatal(err)
		}
		for _, archived := range []bool{true, false} {
			if _, err := h.db.SetSessionArchived(ctx, h.workspaceID, source.ID, archived); err != nil {
				t.Fatalf("main archive %t: %v", archived, err)
			}
			rows, err := h.db.ListSessionSides(ctx, h.workspaceID, source.ID, true)
			if err != nil || len(rows) != 1 || rows[0].ID != tip.ID || (rows[0].ArchivedAt != nil) != archived {
				t.Fatalf("archived tips = %+v, %v", rows, err)
			}
		}
		h.manager.sessionCatalog = &sideArchiveGuardCatalog{GlobalDB: h.db}
		if err := h.manager.Delete(ctx, tip.ID); !errors.Is(err, store.ErrSessionNotArchived) {
			t.Fatalf("archive guard = %v", err)
		}
		h.manager.sessionCatalog = h.db
		for _, id := range []string{side.ID, tip.ID} {
			if _, err := h.manager.Status(ctx, id); err != nil {
				t.Fatalf("rollback of %q: %v", id, err)
			}
		}
		if successor, err := h.db.SessionReplacement(ctx, side.ID); err != nil || successor != tip.ID {
			t.Fatalf("rollback successor = %q, %v", successor, err)
		}
		if _, err := h.manager.DeleteWithChildren(ctx, h.workspaceID, tip.ID); err != nil {
			t.Fatal(err)
		}
		if rows, err := h.db.ListSessionSidesForLifecycle(ctx, h.workspaceID, source.ID); err != nil || len(rows) != 0 {
			t.Fatalf("remaining side rows = %+v, %v", rows, err)
		}
		for _, key := range []string{"restricted-side", "switch-side"} {
			receipt, ok, err := h.db.SessionDerivationReceipt(ctx, h.workspaceID, key, store.DefaultProfileID)
			if err != nil || !ok || receipt.ChildDeletedAt == nil {
				t.Fatalf("deleted child receipt = %+v, %v", receipt, err)
			}
		}
	})
	t.Run("Should refuse pending interaction and queued work before replacement", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "busy-side")
		opts := h.continueOpts(side, "switch-busy")
		opts.ReplaceSource = true
		side.mu.Lock()
		side.PendingInteractions = []store.PendingInteraction{{}}
		side.mu.Unlock()
		_, err := h.manager.ContinueSession(ctx, opts)
		side.mu.Lock()
		side.PendingInteractions = nil
		side.mu.Unlock()
		if !errors.Is(err, ErrDeriveTurnInProgress) {
			t.Fatalf("pending interaction = %v", err)
		}
		if _, _, err := h.db.EnqueueSessionInput(
			ctx,
			store.SessionInputQueueInsert{
				ID:        "waiting",
				SessionID: side.ID,
				Text:      "queued",
				QueueCap:  1,
				Now:       h.manager.now(),
			},
		); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.ContinueSession(ctx, opts); !errors.Is(err, ErrDeriveSourceBusy) {
			t.Fatalf("queued replacement = %v", err)
		}
		if successor, err := h.db.SessionReplacement(ctx, side.ID); err != nil || successor != "" {
			t.Fatalf("unexpected successor = %q, %v", successor, err)
		}
	})
	t.Run("Should roll back a switch when the main session is archived at registration", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		fault := &deriveFaultStore{}
		h := newDeriveHarness(t, fault.option)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "archive-before-switch")
		if err := h.manager.Stop(ctx, source.ID); err != nil {
			t.Fatal(err)
		}
		fault.mu.Lock()
		fault.before = func(_ *store.SessionInfo, _ store.SessionCreationIdentity, _ store.SessionDerivationReceipt) error {
			_, err := h.db.SetSessionArchived(ctx, h.workspaceID, source.ID, true)
			return err
		}
		fault.mu.Unlock()
		opts := h.continueOpts(side, "archived-parent")
		opts.ReplaceSource = true
		if _, err := h.manager.ContinueSession(ctx, opts); !errors.Is(err, ErrSessionArchived) {
			t.Fatalf("archive race = %v", err)
		}
		if next, err := h.db.SessionReplacement(ctx, side.ID); err != nil || next != "" {
			t.Fatalf("unexpected successor = %q, %v", next, err)
		}
	})
	t.Run("Should reject a different main parent at registration", func(t *testing.T) {
		t.Parallel()
		fault := &deriveFaultStore{}
		h := newDeriveHarness(t, fault.option)
		source := h.newDeriveSource(t)
		other := h.newDeriveSource(t)
		side := h.openSide(t, source, "fixed-parent")
		fault.mu.Lock()
		fault.before = func(row *store.SessionInfo, _ store.SessionCreationIdentity, _ store.SessionDerivationReceipt) error {
			row.Lineage.ParentSessionID = other.ID
			return nil
		}
		fault.mu.Unlock()
		opts := h.continueOpts(side, "wrong-parent")
		opts.ReplaceSource = true
		if _, err := h.manager.ContinueSession(t.Context(), opts); err == nil {
			t.Fatal("switch changed the main parent")
		}
		if _, ok, err := h.db.SessionDerivationReceipt(
			t.Context(),
			h.workspaceID,
			opts.IdempotencyKey,
			store.DefaultProfileID,
		); err != nil ||
			ok {
			t.Fatalf("rolled back receipt = %t, %v", ok, err)
		}
	})
}

// UT-014 keeps the unread revision on the last complete, visible assistant reply.
func TestSideReplyRevision(t *testing.T) {
	t.Parallel()
	t.Run("Should ignore a partial reply and retain the last completed chunk after archival", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "reply-revision")
		revision := func() int64 {
			rows, err := h.manager.ListSides(ctx, h.workspaceID, source.ID, true)
			if err != nil || len(rows) != 1 {
				t.Fatalf("sides = %+v, %v", rows, err)
			}
			return rows[0].LastReplyRevision
		}
		before := revision()
		if before == 0 {
			t.Fatal("missing initial reply revision")
		}
		if _, err := h.manager.Rename(ctx, h.workspaceID, side.ID, "New side name"); err != nil {
			t.Fatal(err)
		}
		if got := revision(); got != before {
			t.Fatalf("rename advanced revision to %d", got)
		}
		stream := make(chan acp.AgentEvent, 4)
		turn := make(chan string, 1)
		h.driver.mu.Lock()
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			turn <- req.TurnID
			stream <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, SessionID: side.ID, TurnID: req.TurnID, Text: "partial text", Timestamp: time.Now().UTC()}
			return stream, nil
		}
		h.driver.mu.Unlock()
		events, err := h.manager.Prompt(ctx, side.ID, "another question")
		if err != nil {
			t.Fatal(err)
		}
		closeStream := sync.OnceFunc(func() { close(stream) })
		defer closeStream()
		waitForCondition(t, "partial assistant message persisted", func() bool {
			for _, event := range readStoredEvents(t, side) {
				if strings.Contains(event.Content, "partial text") {
					return true
				}
			}
			return false
		})
		if got := revision(); got != before {
			t.Fatalf("streaming revision = %d, want %d", got, before)
		}
		opts := h.continueOpts(side, "switch-streaming")
		opts.ReplaceSource = true
		if _, err := h.manager.ContinueSession(ctx, opts); !errors.Is(err, ErrDeriveTurnInProgress) {
			t.Fatalf("active turn replacement = %v", err)
		}
		emitDonePromptEvents(stream, side.ID, <-turn)
		closeStream()
		collectEvents(t, events)
		var last int64
		for _, event := range readStoredEvents(t, side) {
			if event.Type == acp.EventTypeAgentMessage && event.Sequence > last {
				last = event.Sequence
			}
		}
		if got := revision(); got != last || got <= before {
			t.Fatalf("completed revision = %d, want %d", got, last)
		}
		h.driver.mu.Lock()
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			output := make(chan acp.AgentEvent, 2)
			reason := acp.PromptStopReasonCancelled
			if req.Message == "tool only" {
				reason = acp.PromptStopReasonEndTurn
				output <- (acp.AgentEvent{Type: acp.EventTypeToolCall, TurnID: req.TurnID, ToolCallID: "tool-only", Timestamp: time.Now().UTC()}).WithTool("Read", json.RawMessage(`{"path":"README.md"}`), false)
			}
			output <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID, SessionID: side.ID, Timestamp: time.Now().UTC(), PromptStopReason: reason, StopReason: string(reason)}
			close(output)
			return output, nil
		}
		h.driver.mu.Unlock()
		for _, message := range []string{"tool only", "cancel without output"} {
			h.promptSource(t, side.ID, message)
			if got := revision(); got != last {
				t.Fatalf("%s advanced revision to %d", message, got)
			}
		}
		if _, err := h.manager.ArchiveWithStop(ctx, h.workspaceID, side.ID); err != nil {
			t.Fatal(err)
		}
		if got := revision(); got != last {
			t.Fatalf("archived revision = %d, want %d", got, last)
		}
	})
}
