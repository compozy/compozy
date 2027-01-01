package worktree

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
)

const testWorktreeProfileID = store.DefaultProfileID

const testNonDefaultWorktreeProfileID = "01ARZ3NDEKTSV4RRFFQ69G5FAV"

type createTestFixture struct {
	service         *Service
	store           *memoryWorktreeStore
	runner          *recordingGitRunner
	workspace       Workspace
	commonDir       string
	adminGitDir     string
	worktreesRoot   string
	listOutput      []byte
	events          *recordingEventSink
	logs            *lockedLogBuffer
	failWorktreeAdd atomic.Bool
	// interruptWorktreeAdd leaves the locked, half-written checkout a killed
	// `git worktree add` leaves behind and reports its deadline.
	interruptWorktreeAdd atomic.Bool
	failCheckoutRemoval  atomic.Bool
}

type queuedReadFailureStore struct {
	*getErrorWorktreeStore
	pathErr error
}

func (s *queuedReadFailureStore) GetByPath(context.Context, string, string) (*Worktree, error) {
	return nil, s.pathErr
}

// stubBootstrapList replaces the Git listing of the copy_list files.
func (f *createTestFixture) stubBootstrapList(output string) {
	previous := f.runner.run
	f.runner.run = func(call gitInvocation) gitResponse {
		if strings.HasPrefix(strings.Join(call.args, " "), "ls-files --others --ignored --exclude-standard -z --") {
			return gitResponse{stdout: []byte(output)}
		}
		return previous(call)
	}
}

// countingWorkspaceResolver counts the reads of all registered workspaces.
type countingWorkspaceResolver struct {
	WorkspaceResolver
	lists atomic.Int64
}

func (r *countingWorkspaceResolver) ListWorktreeWorkspaces(ctx context.Context) ([]Workspace, error) {
	r.lists.Add(1)
	return r.WorkspaceResolver.ListWorktreeWorkspaces(ctx)
}

// lockedLogBuffer collects structured logs written by detached creations.
type lockedLogBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *lockedLogBuffer) Write(value []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(value)
}

func (b *lockedLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

func newCreateTestFixture(t *testing.T, worktreesConfig config.WorktreesConfig) *createTestFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolve test repository: %v", err)
	}
	commonDir := filepath.Join(root, ".git")
	if err := os.MkdirAll(commonDir, 0o700); err != nil {
		t.Fatalf("create Git common directory: %v", err)
	}
	worktreesRoot, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolve test worktree root: %v", err)
	}
	adminGitDir := filepath.Join(commonDir, "worktrees", "created")
	store := newMemoryWorktreeStore()
	workspace := Workspace{ID: "ws-create", Name: "Create Workspace", Root: root}
	fixture := &createTestFixture{
		store: store, workspace: workspace, commonDir: commonDir,
		adminGitDir: adminGitDir, worktreesRoot: worktreesRoot,
		listOutput: worktreeListFixture(root, "main"),
		events:     &recordingEventSink{}, logs: &lockedLogBuffer{},
	}
	runner := &recordingGitRunner{}
	runner.run = func(call gitInvocation) gitResponse {
		command := strings.Join(call.args, " ")
		switch {
		case command == "rev-parse --path-format=absolute --git-common-dir":
			return gitResponse{stdout: []byte(commonDir + "\n")}
		case command == "config --get core.worktree":
			return gitResponse{err: gitExitCodeError(1)}
		case strings.Contains(command, "worktree list --porcelain -z"):
			return gitResponse{stdout: append([]byte(nil), fixture.listOutput...)}
		case strings.HasPrefix(command, "status --porcelain=v2 --branch --untracked-files=all --ignore-submodules=none --ignored=matching "):
			entries, err := ParseWorktreeList(fixture.listOutput)
			if err != nil {
				return gitResponse{err: err}
			}
			for _, entry := range entries {
				if entry.Path == call.dir {
					return gitResponse{
						stdout: []byte("# branch.oid " + entry.HeadSHA + "\x00# branch.head " + entry.Branch + "\x00"),
					}
				}
			}
			return gitResponse{err: errors.New("checkout is not registered")}
		case command == "rev-parse --verify HEAD":
			return gitResponse{stdout: []byte("root-head\n")}
		case strings.HasPrefix(command, "for-each-ref --count=1 --format=%(refname) refs/heads/"):
			return gitResponse{}
		case command == "show-ref --verify --quiet refs/heads/feature/existing":
			return gitResponse{}
		case strings.HasPrefix(command, "show-ref --verify --quiet refs/heads/"):
			return gitResponse{err: errors.New("reference does not exist")}
		case command == "symbolic-ref --quiet refs/remotes/origin/HEAD":
			return gitResponse{err: errors.New("origin HEAD is absent")}
		case command == "symbolic-ref --quiet --short HEAD":
			return gitResponse{stdout: []byte("main\n")}
		case strings.HasPrefix(command, "check-ref-format refs/heads/"):
			return gitResponse{}
		case strings.HasPrefix(command, "branch "):
			return gitResponse{}
		case strings.HasPrefix(command, "rev-parse --verify "):
			return gitResponse{stdout: []byte("created-head\n")}
		case strings.HasPrefix(command, "worktree add "):
			if fixture.failWorktreeAdd.Load() {
				return gitResponse{stderr: []byte("checkout failed"), err: errors.New("exit 1")}
			}
			target := call.args[len(call.args)-2]
			if fixture.interruptWorktreeAdd.Load() {
				if err := writeInterruptedCheckout(target, adminGitDir); err != nil {
					return gitResponse{err: err}
				}
				fixture.listOutput = append(
					fixture.listOutput,
					[]byte("worktree "+target+"\x00locked initializing\x00\x00")...)
				return gitResponse{err: context.DeadlineExceeded}
			}
			if err := os.MkdirAll(target, 0o700); err != nil {
				return gitResponse{err: err}
			}
			if err := os.MkdirAll(adminGitDir, 0o700); err != nil {
				return gitResponse{err: err}
			}
			return gitResponse{}
		case command == "rev-parse --path-format=absolute --git-dir":
			return gitResponse{stdout: []byte(adminGitDir + "\n")}
		case strings.HasPrefix(command, "config branch."):
			return gitResponse{}
		case command == "ls-files --stage -z":
			return gitResponse{}
		case strings.HasPrefix(command, "ls-files --others --ignored --exclude-standard -z --"):
			return gitResponse{stdout: []byte(".env\x00")}
		case strings.HasPrefix(command, "for-each-ref --format=%(refname) %(symref) refs/heads/main "):
			return gitResponse{stdout: []byte("refs/heads/main \n")}
		case strings.HasPrefix(command, "for-each-ref --format=%(refname) %(symref) refs/heads/"):
			return gitResponse{}
		case call.dir == root && strings.HasPrefix(command,
			fixture.pinnedCommand("for-each-ref --format=%(refname) %(objectname) %(symref) refs/heads/")):
			ref := call.args[len(call.args)-1]
			branch := strings.TrimPrefix(ref, "refs/heads/")
			rows, err := fixture.store.List(call.ctx, fixture.workspace.ID)
			for _, row := range rows {
				if row.Branch == branch {
					return gitResponse{stdout: []byte(ref + " " + row.CreatedHead + " \n")}
				}
			}
			return gitResponse{err: err}
		case strings.Contains(command, "worktree remove --force"):
			if fixture.failCheckoutRemoval.Load() {
				return gitResponse{stderr: []byte("permission denied"), err: errors.New("exit 128")}
			}
			if _, err := os.Lstat(filepath.Join(adminGitDir, "locked")); err == nil &&
				!strings.Contains(command, "--force --force") {
				return gitResponse{
					stderr: []byte("fatal: cannot remove a locked working tree, lock reason: initializing"),
					err:    errors.New("exit 128"),
				}
			}
			if err := os.RemoveAll(call.args[len(call.args)-1]); err != nil {
				return gitResponse{err: err}
			}
			if err := os.RemoveAll(adminGitDir); err != nil {
				return gitResponse{err: err}
			}
			return gitResponse{}
		case call.dir == root && strings.HasPrefix(command, fixture.pinnedCommand("update-ref --no-deref -d ")):
			return gitResponse{}
		default:
			return gitResponse{err: errors.New("unexpected Git command: " + command)}
		}
	}
	fixture.runner = runner
	var sequence atomic.Int64
	fixture.service = NewService(
		store,
		runner,
		WithCapabilityGate(readyCapabilityGate()),
		WithWorkspaceResolver(staticWorkspaceResolver{workspaces: map[string]Workspace{workspace.ID: workspace}}),
		WithConfig(worktreesConfig, worktreesRoot),
		WithEvents(fixture.events),
		WithLogger(slog.New(slog.NewJSONHandler(fixture.logs, nil))),
		WithIDGenerator(func(string) (string, error) {
			return "wt-create-" + string(rune('a'+sequence.Add(1)-1)), nil
		}),
		WithClock(func() time.Time { return time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC) }),
	)
	return fixture
}

func (f *createTestFixture) pinnedCommand(command string) string {
	return "--git-dir " + f.commonDir + " " + command
}

func hasBranchDeletion(commands []string) bool {
	return slices.ContainsFunc(commands, func(command string) bool {
		return strings.Contains(command, "update-ref --no-deref -d ") || strings.Contains(command, "update-ref -d ")
	})
}

// writeInterruptedCheckout mirrors what Git leaves after `worktree add` is
// killed mid-checkout: a partial tree and an admin entry locked "initializing".
func writeInterruptedCheckout(target, adminGitDir string) error {
	if err := os.MkdirAll(target, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(target, "partial.txt"), []byte("partial"), 0o600); err != nil {
		return err
	}
	if err := os.MkdirAll(adminGitDir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(target, ".git"), []byte("gitdir: "+adminGitDir+"\n"), 0o600); err != nil {
		return err
	}
	backlink := filepath.Join(target, ".git") + "\n"
	if err := os.WriteFile(filepath.Join(adminGitDir, "gitdir"), []byte(backlink), 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(adminGitDir, "locked"), []byte("initializing"), 0o600)
}

func createAcceptedAndWait(t *testing.T, fixture *createTestFixture, name string) *Worktree {
	t.Helper()
	item, err := fixture.service.CreateAccepted(
		t.Context(), fixture.workspace.ID, CreateOptions{ProfileID: testWorktreeProfileID, Name: name},
	)
	if err != nil {
		t.Fatalf("CreateAccepted() error = %v", err)
	}
	operation := fixture.service.getCreateOperation(fixture.workspace.ID, item.ID)
	if operation == nil {
		t.Fatal("accepted creation operation = nil")
	}
	select {
	case <-operation.done:
	case <-time.After(5 * time.Second):
		t.Fatal("accepted creation did not finish")
	}
	return item
}

// requireFailedCreation asserts the row survived as a failed tombstone with
// its cause and that the failure reached the lifecycle event stream.
func requireFailedCreation(t *testing.T, fixture *createTestFixture, id, wantCause string) *Worktree {
	t.Helper()
	stored, err := fixture.store.Get(t.Context(), fixture.workspace.ID, id)
	if err != nil || stored == nil || stored.State != StateFailed ||
		!strings.Contains(stored.CreateFailure(), wantCause) {
		t.Fatalf("failed creation = %#v, %v, want failed record with cause %q", stored, err, wantCause)
	}
	if got := fixture.events.count(EventCreationFailed); got != 1 {
		t.Fatalf("creation failed events = %d, want one", got)
	}
	var payload creationFailedPayload
	fixture.events.mu.Lock()
	for _, event := range fixture.events.events {
		if event.Name == EventCreationFailed {
			if err := json.Unmarshal(event.Payload, &payload); err != nil {
				t.Errorf("decode creation failed payload: %v", err)
			}
		}
	}
	fixture.events.mu.Unlock()
	if payload.WorktreeID != id || payload.PendingPhase != stored.PendingPhase ||
		payload.PendingPhase == PhaseNone || payload.Error != stored.CreateFailure() {
		t.Fatalf("creation failed payload = %#v, want phase and cause of %#v", payload, stored)
	}
	return stored
}

func worktreeListFixture(root, branch string) []byte {
	return []byte("worktree " + root + "\x00HEAD root-head\x00branch refs/heads/" + branch + "\x00\x00")
}

// TMPDIR is process-wide. The child test gets a fresh temporary directory under the link.
func TestCreateWithLinkedTempDir(t *testing.T) {
	parent := t.TempDir()
	alias := filepath.Join(parent, "temp-link")
	if err := os.Symlink(t.TempDir(), alias); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", alias)
	t.Run("Should cancel a recorded checkout under a symlinked temporary directory", func(t *testing.T) {
		f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		row := Worktree{
			ID: "wt-linked", WorkspaceID: f.workspace.ID, Name: "linked", Branch: "linked",
			Path: filepath.Join(f.worktreesRoot, "linked"), GitDir: f.adminGitDir,
			State: StatePending, PendingPhase: PhaseCheckout, CreatedBranch: true, CreatedHead: "created-head",
		}
		if err := f.store.Insert(t.Context(), row); err != nil {
			t.Fatal(err)
		}
		if err := f.service.CancelCreate(t.Context(), row.WorkspaceID, row.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.store.Get(t.Context(), row.WorkspaceID, row.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("canceled reservation: %v", err)
		}
	})
}

// Canonical suite: durable phased creation, rollback, cancellation, bootstrap, and path safety.
func TestServiceCreate(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		result error
		remove bool
	}{
		{"a refusal", gitExitCodeError(128), false},
		{"a failed start", os.ErrNotExist, false},
		{"cancellation before start", gitStartError([]string{"branch", "race", "main"}, context.Canceled), false},
		{"a branch creation failure", gitExitCodeError(1), false},
		{"a timeout", context.DeadlineExceeded, true},
		{"a signal", gitExitCodeError(-1), true},
		{"cancellation", context.Canceled, true},
	} {
		t.Run("Should use the branch command outcome for rollback after "+tc.name, func(t *testing.T) {
			t.Parallel()
			f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
			run := f.runner.run
			f.runner.run = func(call gitInvocation) gitResponse {
				if call.args[0] == "branch" {
					return gitResponse{err: tc.result}
				}
				return run(call)
			}
			_, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
				ProfileID: testWorktreeProfileID, Name: "race", BaseRef: "main",
			})
			calls := invocationCommands(f.runner.invocations())
			if !errors.Is(err, ErrBaseRefNotFound) || hasBranchDeletion(calls) != tc.remove ||
				!containsCommandPrefix(calls, "branch race ") || hasCheckoutRemoval(calls, f.commonDir) {
				t.Fatalf("branch failure=%v commands=%v", err, calls)
			}
		})
	}

	t.Run("Should skip tracking and warn when Git refuses the tracking policy query", func(t *testing.T) {
		t.Parallel()
		f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		const secret = "private-tracking-policy-value"
		t.Cleanup(diagnostics.RegisterRequiredSecret(secret))
		run := f.runner.run
		f.runner.run = func(call gitInvocation) gitResponse {
			if slices.Contains(call.args, "branch.autoSetupMerge") {
				detail := secret + strings.Repeat(" diagnostic", 256)
				return gitResponse{stderr: []byte(detail), err: gitExitCodeError(128)}
			}
			return run(call)
		}
		item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "topic", BaseRef: "origin/topic",
		})
		if err != nil {
			t.Fatal(err)
		}
		calls := invocationCommands(f.runner.invocations())
		if containsCommandPrefix(calls, "branch --set-upstream-to=") {
			t.Fatalf("unexpected tracking command: %v", calls)
		}
		log := f.logs.String()
		if !strings.Contains(log, `"level":"WARN"`) || !strings.Contains(log, `"worktree_id":"`+item.ID+`"`) ||
			strings.Contains(log, secret) || !strings.Contains(log, `"stderr":"[REDACTED]`) ||
			!strings.Contains(log, diagnostics.TruncationSuffix) {
			t.Fatalf("missing bounded and redacted tracking warning: %s", log)
		}
	})

	t.Run("Should keep a failed record with its cause after an accepted creation rolls back", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		fixture.failWorktreeAdd.Store(true)
		events, cancel, err := fixture.service.SubscribeWorktreeCatalogEvents(t.Context())
		if err != nil {
			t.Fatalf("SubscribeWorktreeCatalogEvents() error = %v", err)
		}
		defer cancel()

		item := createAcceptedAndWait(t, fixture, "Async Failure")

		var received []CatalogEvent
		var failed CatalogEvent
		for failed.Kind != CatalogEventFailed {
			select {
			case event := <-events:
				received = append(received, event)
				failed = event
			case <-time.After(time.Second):
				t.Fatalf("catalog events = %#v, want scoped accepted failure", received)
			}
		}
		if failed.WorkspaceID != fixture.workspace.ID || failed.WorktreeID != item.ID ||
			!strings.Contains(failed.Error, "checkout failed") {
			t.Fatalf("catalog failure = %#v, want scoped accepted failure", failed)
		}
		stored := requireFailedCreation(t, fixture, item.ID, "checkout phase failed")
		if !strings.Contains(stored.CreateError, "checkout failed") {
			t.Fatalf("failed record cause = %q, want Git stderr", stored.CreateError)
		}
		commands := invocationCommands(fixture.runner.invocations())
		if !containsCommandPrefix(
			commands,
			fixture.pinnedCommand("update-ref --no-deref -d refs/heads/async-failure created-head"),
		) {
			t.Fatalf("rollback Git calls = %#v, want compare-and-delete", commands)
		}
		if logs := fixture.logs.String(); !strings.Contains(logs, `"level":"WARN"`) ||
			!strings.Contains(logs, "worktree creation failed and was rolled back") ||
			!strings.Contains(logs, `"worktree_id":"`+item.ID+`"`) {
			t.Fatalf("logs = %s, want structured rollback warning", logs)
		}
		if err := fixture.service.Dismiss(t.Context(), fixture.workspace.ID, item.ID); err != nil {
			t.Fatalf("Dismiss(failed creation) error = %v", err)
		}
	})

	t.Run("Should unwind an interrupted locked checkout before deleting its branch", func(t *testing.T) {
		t.Parallel()
		settings := config.DefaultWorktreesConfig()
		settings.CloneCheckouts = false
		settings.CheckoutTimeout = 42 * time.Minute
		fixture := newCreateTestFixture(t, settings)
		fixture.interruptWorktreeAdd.Store(true)

		item := createAcceptedAndWait(t, fixture, "Large Checkout")

		stored := requireFailedCreation(t, fixture, item.ID, "worktrees.checkout_timeout (42m0s)")
		if stored.PendingPhase != PhaseCheckout {
			t.Fatalf("failed phase = %q, want checkout", stored.PendingPhase)
		}
		if _, err := os.Lstat(item.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Lstat(checkout) error = %v, want removed checkout", err)
		}
		if _, err := os.Lstat(fixture.adminGitDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Lstat(admin entry) error = %v, want removed admin entry", err)
		}
		invocations := fixture.runner.invocations()
		addIndex := slices.IndexFunc(invocations, func(call gitInvocation) bool {
			return strings.HasPrefix(strings.Join(call.args, " "), "worktree add ")
		})
		if addIndex < 0 || invocations[addIndex].timeout <= 41*time.Minute ||
			invocations[addIndex].timeout > settings.CheckoutTimeout {
			t.Fatalf("checkout invocation = %#v, want worktrees.checkout_timeout budget", invocations)
		}
		commands := invocationCommands(invocations)
		removeIndex := slices.IndexFunc(commands, func(command string) bool {
			return strings.HasSuffix(command, " worktree remove --force --force "+item.Path)
		})
		branchIndex := slices.Index(
			commands,
			fixture.pinnedCommand("update-ref --no-deref -d refs/heads/large-checkout created-head"),
		)
		if removeIndex < 0 || branchIndex < removeIndex {
			t.Fatalf("rollback Git calls = %#v, want locked checkout removed before branch", commands)
		}
	})

	t.Run("Should keep the branch and report an incomplete rollback", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		fixture.interruptWorktreeAdd.Store(true)
		fixture.failCheckoutRemoval.Store(true)

		item := createAcceptedAndWait(t, fixture, "Stuck Checkout")

		stored := requireFailedCreation(t, fixture, item.ID, "rollback incomplete")
		if !strings.Contains(stored.CreateRollbackError, "permission denied") {
			t.Fatalf("failed record cause = %q, want rollback stderr", stored.CreateError)
		}
		if hasBranchDeletion(invocationCommands(fixture.runner.invocations())) {
			t.Fatal("branch was deleted while its checkout is still registered")
		}
		if _, err := os.Lstat(item.Path); err != nil {
			t.Fatalf("Lstat(leftover checkout) error = %v, want leftover kept for inspection", err)
		}
		if logs := fixture.logs.String(); !strings.Contains(logs, `"level":"ERROR"`) ||
			!strings.Contains(logs, "rollback is incomplete") {
			t.Fatalf("logs = %s, want structured incomplete-rollback error", logs)
		}
	})

	t.Run("Should return and store the requested worktree ID", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())

		item, err := fixture.service.Create(t.Context(), fixture.workspace.ID, CreateOptions{
			ID: "wt-requested", ProfileID: testWorktreeProfileID, Name: "Requested ID",
		})
		if err != nil {
			t.Fatalf("Create(requested ID) error = %v", err)
		}
		if item.ID != "wt-requested" {
			t.Fatalf("Create(requested ID) ID = %q, want wt-requested", item.ID)
		}
		stored, err := fixture.store.Get(t.Context(), fixture.workspace.ID, "wt-requested")
		if err != nil || stored == nil {
			t.Fatalf("store.Get(wt-requested) = %#v, %v, want the created record", stored, err)
		}
	})

	t.Run("Should compare the exact base of a child reserved without a recorded mode", func(t *testing.T) {
		t.Parallel()
		f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		ctx := t.Context()
		opts := CreateOptions{
			ID: "wt-child", ProfileID: testWorktreeProfileID, Name: "Child", Branch: "child",
			ExtensionOwner: "swarm", BaseRef: "first", BaseFromCallerHead: true,
		}
		item, err := f.service.prepareCreate(ctx, f.workspace, opts)
		if err != nil {
			t.Fatal(err)
		}
		item.CreatedBranch, item.CreatedHead = true, opts.BaseRef
		if err := f.store.Insert(ctx, item); err != nil {
			t.Fatal(err)
		}
		opts.BaseRef = "later"
		if _, _, err := f.service.CreateOrAdoptChild(ctx, f.workspace.ID, opts); !errors.Is(err, ErrNameTaken) {
			t.Fatalf("changed caller HEAD on a reservation without a mode = %v", err)
		}
		opts.BaseRef = item.CreatedHead
		got, created, err := f.service.CreateOrAdoptChild(ctx, f.workspace.ID, opts)
		if err != nil || !created || got.CreatedHead != item.CreatedHead || got.BaseRef != item.BaseRef {
			t.Fatalf("retry with the original commit = %#v, %t, %v", got, created, err)
		}
	})

	for _, state := range []State{StatePending, StateFailed} {
		t.Run("Should preserve a "+string(state)+" child across refused and interrupted retries", func(t *testing.T) {
			t.Parallel()
			f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
			ctx := t.Context()
			opts := CreateOptions{
				ID: "wt-child", ProfileID: testWorktreeProfileID, Name: "Child", Branch: "child",
				ExtensionOwner: "swarm", BaseRef: "first",
			}
			item, err := f.service.prepareCreate(ctx, f.workspace, opts)
			if err != nil {
				t.Fatal(err)
			}
			item.State, item.CreatedBranch, item.CreatedHead = state, true, "first"
			item.ChildBaseMode = ChildBaseCallerHead
			if err := f.store.Insert(ctx, item); err != nil {
				t.Fatal(err)
			}
			opts.BaseRef = "later"
			assertPinned := func(want State) {
				t.Helper()
				got, err := f.store.Get(ctx, f.workspace.ID, item.ID)
				if err != nil || got.State != want || got.CreatedHead != "first" || got.BaseRef != "first" ||
					got.ChildBaseMode != ChildBaseCallerHead {
					t.Fatalf("pinned child = %#v, %v", got, err)
				}
			}
			WithHooks(removalHookDispatcher{dispatch: func(request HookRequest) (HookVerdict, error) {
				if request.Event == EventPreCreate {
					assertPinned(state)
					return HookVerdict{Denied: true, HookName: "deny"}, nil
				}
				return HookVerdict{}, nil
			}})(f.service)
			if _, _, err := f.service.CreateOrAdoptChild(ctx, f.workspace.ID, opts); !errors.Is(err, ErrNameTaken) {
				t.Fatalf("different explicit base = %v, want worktree identity refusal before admission", err)
			}
			assertPinned(state)
			opts.BaseFromCallerHead = true
			if _, _, err := f.service.CreateOrAdoptChild(ctx, f.workspace.ID, opts); !errors.Is(err, ErrDeniedByHook) {
				t.Fatalf("denied retry = %v", err)
			}
			assertPinned(state)
			retryCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			WithHooks(removalHookDispatcher{dispatch: func(request HookRequest) (HookVerdict, error) {
				if request.Event == EventPreCreate {
					cancel()
				}
				return HookVerdict{}, nil
			}})(f.service)
			if _, _, err := f.service.CreateOrAdoptChild(
				retryCtx,
				f.workspace.ID,
				opts,
			); !errors.Is(
				err,
				context.Canceled,
			) {
				t.Fatalf("canceled retry = %v", err)
			}
			assertPinned(state)
			WithHooks(nil)(f.service)
			f.failWorktreeAdd.Store(true)
			_, _, checkoutErr := f.service.CreateOrAdoptChild(ctx, f.workspace.ID, opts)
			if checkoutErr == nil || !strings.Contains(checkoutErr.Error(), "checkout failed") {
				t.Fatalf("retry error = %v, want the checkout failure", checkoutErr)
			}
			assertPinned(StateFailed)
			f.failWorktreeAdd.Store(false)
			got, created, err := f.service.CreateOrAdoptChild(ctx, f.workspace.ID, opts)
			if err != nil || !created || !got.CreatedAt.After(item.CreatedAt) {
				t.Fatalf("new attempt = %#v, %t, %v", got, created, err)
			}
			assertPinned(StateReady)
			if !slices.Contains(invocationCommands(f.runner.invocations()), "branch child first --no-track") {
				t.Fatal("retry did not use the original commit")
			}
		})
	}

	for _, tc := range []struct {
		name   string
		state  State
		locked bool
		config gitResponse
	}{
		{"Should preserve a redirected failed checkout", StateFailed, true, gitResponse{stdout: []byte("/another")}},
		{"Should keep a failed checkout for a space path", StateFailed, true, gitResponse{stdout: []byte(" \n")}},
		{"Should keep a pending checkout for an empty setting", StatePending, false, gitResponse{stdout: []byte("\n")}},
		{"Should keep a redirected pending checkout", StatePending, true, gitResponse{stdout: []byte("/another")}},
		{"Should refuse to register a redirected checkout", StatePending, false, gitResponse{stdout: []byte("/another")}},
		{"Should keep a checkout when Git cannot read its config", StatePending, false, gitResponse{err: os.ErrPermission}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
			ctx := t.Context()
			opts := CreateOptions{
				ID: "wt-child", ProfileID: testWorktreeProfileID, Name: "Child", Branch: "child",
				ExtensionOwner: "swarm", BaseRef: "created-head",
			}
			item, err := f.service.prepareCreate(ctx, f.workspace, opts)
			if err != nil {
				t.Fatal(err)
			}
			item.State, item.PendingPhase = tc.state, PhaseCheckout
			item.CreatedBranch, item.CreatedHead = true, opts.BaseRef
			if tc.state == StateFailed {
				item.CreateRollbackError = "incomplete"
			}
			if err := writeInterruptedCheckout(item.Path, f.adminGitDir); err != nil {
				t.Fatal(err)
			}
			if err := f.store.Insert(ctx, item); err != nil {
				t.Fatal(err)
			}
			lock := ""
			if tc.locked {
				lock = "locked initializing\x00"
			}
			f.listOutput = append(f.listOutput, []byte(
				"worktree "+item.Path+"\x00HEAD created-head\x00branch refs/heads/child\x00"+lock+"\x00",
			)...)
			original := f.runner.run
			f.runner.run = func(call gitInvocation) gitResponse {
				if call.dir == item.Path && strings.Join(call.args, " ") == "config --get core.worktree" {
					return tc.config
				}
				return original(call)
			}
			if err := f.service.RecoverCreations(ctx); err != nil {
				t.Fatal(err)
			}
			_, _, retryErr := f.service.CreateOrAdoptChild(ctx, item.WorkspaceID, opts)
			if !errors.Is(retryErr, ErrSafetyCheckFailed) || !errors.Is(retryErr, ErrNotReady) {
				t.Fatalf("retry = %v, want an unverifiable checkout", retryErr)
			}
			if tc.state == StateFailed {
				if err := f.service.RemoveForExtension(ctx, &item, ""); !errors.Is(err, ErrSafetyCheckFailed) {
					t.Fatalf("discard = %v, want a safety refusal", err)
				}
			}
			got, err := f.store.Get(ctx, item.WorkspaceID, item.ID)
			if err != nil || got.State != tc.state || got.CreatedHead != item.CreatedHead ||
				got.CreateRollbackError != item.CreateRollbackError || got.PendingPhase != PhaseCheckout {
				t.Fatalf("reservation after retry = %#v, %v", got, err)
			}
			if body, err := os.ReadFile(
				filepath.Join(item.Path, "partial.txt"),
			); err != nil ||
				string(body) != "partial" {
				t.Fatalf("saved file = %q, %v", body, err)
			}
			if calls := invocationCommands(f.runner.invocations()); containsCommandPrefix(calls, "status ") {
				t.Fatalf("read status from an unverified directory: %v", calls)
			}
		})
	}

	t.Run("Should retry the same child only after its creation rollback completes", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		fixture.interruptWorktreeAdd.Store(true)
		fixture.failCheckoutRemoval.Store(true)
		opts := CreateOptions{
			ID: "wt-child", ProfileID: testWorktreeProfileID, Name: "Child", Branch: "child",
			ExtensionOwner: "swarm", BaseRef: "created-head", BaseFromCallerHead: true,
		}
		ctx := t.Context()
		_, _, checkoutErr := fixture.service.CreateOrAdoptChild(ctx, fixture.workspace.ID, opts)
		if !errors.Is(checkoutErr, context.DeadlineExceeded) ||
			!strings.Contains(checkoutErr.Error(), "worktrees.checkout_timeout") {
			t.Fatalf("creation error = %v, want the checkout deadline and setting", checkoutErr)
		}
		item := requireFailedCreation(t, fixture, opts.ID, "rollback incomplete")
		fixture.listOutput = append(
			worktreeListFixture(fixture.workspace.Root, "main"),
			[]byte(
				"worktree "+item.Path+"\x00HEAD created-head\x00branch refs/heads/child\x00locked initializing\x00\x00",
			)...)
		opts.BaseRef = "later"
		if _, _, err := fixture.service.CreateOrAdoptChild(
			ctx,
			fixture.workspace.ID,
			opts,
		); !errors.Is(
			err,
			ErrNotReady,
		) {
			t.Fatalf("retry during rollback = %v", err)
		}
		requireFailedCreation(t, fixture, opts.ID, "rollback incomplete")
		fixture.interruptWorktreeAdd.Store(false)
		fixture.failCheckoutRemoval.Store(false)
		// The list no longer includes the interrupted checkout after its removal.
		previous := fixture.runner.run
		fixture.runner.run = func(call gitInvocation) gitResponse {
			result := previous(call)
			if strings.Contains(strings.Join(call.args, " "), "worktree remove") && result.err == nil {
				fixture.listOutput = worktreeListFixture(fixture.workspace.Root, "main")
			}
			return result
		}
		retried, created, err := fixture.service.CreateOrAdoptChild(ctx, fixture.workspace.ID, opts)
		if err != nil || !created || retried.BaseRef != item.BaseRef || retried.State != StateReady {
			t.Fatalf("retry = %#v, %t, %v", retried, created, err)
		}
	})

	t.Run("Should record an incomplete synchronous rollback and finish it on recovery", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		fixture.interruptWorktreeAdd.Store(true)
		fixture.failCheckoutRemoval.Store(true)

		_, err := fixture.service.Create(t.Context(), fixture.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Sync Stuck",
		})
		if err == nil || !strings.Contains(err.Error(), "roll back checkout") {
			t.Fatalf("Create(stuck rollback) error = %v, want rollback failure", err)
		}
		stored := requireFailedCreation(t, fixture, "wt-create-a", "rollback incomplete")
		if hasBranchDeletion(invocationCommands(fixture.runner.invocations())) {
			t.Fatal("branch was deleted while its checkout is still registered")
		}

		// The next boot finds the leftover still registered on its branch.
		fixture.failCheckoutRemoval.Store(false)
		fixture.listOutput = append(
			worktreeListFixture(fixture.workspace.Root, "main"),
			[]byte(
				"worktree "+stored.Path+"\x00HEAD created-head\x00branch refs/heads/sync-stuck\x00locked initializing\x00\x00",
			)...)
		if err := fixture.service.RecoverCreations(t.Context()); err != nil {
			t.Fatalf("RecoverCreations() error = %v", err)
		}
		recovered, err := fixture.store.Get(t.Context(), fixture.workspace.ID, stored.ID)
		if err != nil || recovered.State != StateFailed || recovered.CreateRollbackError != "" ||
			!strings.Contains(recovered.CreateFailure(), "worktrees.checkout_timeout") {
			t.Fatalf("recovered = %#v, %v, want failed record with the original cause only", recovered, err)
		}
		if _, statErr := os.Lstat(stored.Path); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("Lstat(leftover) error = %v, want removed on recovery", statErr)
		}
		if !containsCommandPrefix(
			invocationCommands(
				fixture.runner.invocations(),
			),
			fixture.pinnedCommand("update-ref --no-deref -d refs/heads/sync-stuck created-head"),
		) {
			t.Fatal("recovery did not compare-delete the minted branch")
		}
	})

	for _, testCase := range []struct {
		name          string
		entry         string
		leftoverGone  bool
		wantLeftPath  bool
		wantRecovered string
	}{
		{
			name: "a replacement checkout on another branch", entry: "\x00HEAD other-head\x00branch refs/heads/someone-else\x00\x00",
			wantLeftPath: true, wantRecovered: "checked out on another branch",
		},
		{
			name: "a replacement checkout without the add lock", entry: "\x00HEAD created-head\x00branch refs/heads/replaced\x00\x00",
			wantLeftPath: true, wantRecovered: "not attributable",
		},
		{
			name: "a minted branch another checkout holds", leftoverGone: true,
			entry:         "-elsewhere\x00HEAD created-head\x00branch refs/heads/replaced\x00\x00",
			wantRecovered: "checked out elsewhere",
		},
	} {
		t.Run("Should leave "+testCase.name+" alone on recovery", func(t *testing.T) {
			t.Parallel()
			fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
			fixture.interruptWorktreeAdd.Store(true)
			fixture.failCheckoutRemoval.Store(true)
			item := createAcceptedAndWait(t, fixture, "Replaced")
			fixture.failCheckoutRemoval.Store(false)
			if testCase.leftoverGone {
				if err := os.RemoveAll(item.Path); err != nil {
					t.Fatalf("remove leftover: %v", err)
				}
			}
			fixture.listOutput = append(worktreeListFixture(fixture.workspace.Root, "main"),
				[]byte("worktree "+item.Path+testCase.entry)...)
			before := len(fixture.runner.invocations())

			if err := fixture.service.RecoverCreations(t.Context()); err != nil {
				t.Fatalf("RecoverCreations() error = %v", err)
			}
			for _, command := range invocationCommands(fixture.runner.invocations()[before:]) {
				if strings.Contains(command, "worktree remove") || strings.Contains(command, "update-ref ") {
					t.Fatalf("recovery ran %q against state it cannot attribute", command)
				}
			}
			if _, err := os.Lstat(item.Path); testCase.wantLeftPath && err != nil {
				t.Fatalf("Lstat(replacement) error = %v, want untouched", err)
			}
			stored, err := fixture.store.Get(t.Context(), fixture.workspace.ID, item.ID)
			if err != nil || stored.CreateRollbackError == "" {
				t.Fatalf("stored = %#v, %v, want rollback still marked incomplete", stored, err)
			}
			if logs := fixture.logs.String(); !strings.Contains(logs, "rollback is still incomplete") ||
				!strings.Contains(logs, testCase.wantRecovered) {
				t.Fatalf("logs = %s, want recovery warning %q", logs, testCase.wantRecovered)
			}
		})
	}

	for _, tc := range []struct {
		name, destination string
	}{
		{"outside the repository", "outside"},
		{"at the common directory", "."},
		{"at a missing target", "missing"},
	} {
		t.Run("Should refuse an admin root link "+tc.name, func(t *testing.T) {
			t.Parallel()
			f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
			destination := tc.destination
			if destination == "outside" {
				destination = t.TempDir()
			}
			if err := os.Symlink(destination, filepath.Join(f.commonDir, "worktrees")); err != nil {
				t.Fatal(err)
			}
			row := Worktree{
				Path: filepath.Join(f.worktreesRoot, "created"), GitDir: f.adminGitDir, PendingPhase: PhaseCopy,
				Branch: "created", CreatedBranch: true, CreatedHead: "created-head",
			}
			ctx := t.Context()
			if err := f.service.rollbackCreate(
				ctx,
				f.workspace,
				f.commonDir,
				row,
			); !errors.Is(
				err,
				errCheckoutReplaced,
			) {
				t.Fatalf("rollback = %v, want a repository mismatch", err)
			}
			if err := f.service.retryCreationArtifacts(
				ctx,
				f.workspace,
				f.commonDir,
				row,
			); !errors.Is(
				err,
				errCheckoutReplaced,
			) {
				t.Fatalf("recovery = %v, want a repository mismatch", err)
			}
			if calls := f.runner.invocations(); len(calls) != 0 {
				t.Fatalf("unsafe admin root reached Git: %v", calls)
			}
			if err := dropCheckoutAdminEntries(f.commonDir, row.Path); err == nil {
				t.Fatal("cleanup accepted an unsafe admin root")
			}
		})
	}

	t.Run("Should not count an unverifiable admin entry for the checkout as removed", func(t *testing.T) {
		t.Parallel()
		commonDir := t.TempDir()
		checkout := filepath.Join(t.TempDir(), "big-one")
		for _, name := range []string{"big-one2", "unrelated"} {
			if err := os.MkdirAll(filepath.Join(commonDir, "worktrees", name), 0o700); err != nil {
				t.Fatalf("seed admin entry %s: %v", name, err)
			}
		}
		err := dropCheckoutAdminEntries(commonDir, checkout)
		if err == nil || !strings.Contains(err.Error(), "big-one2") {
			t.Fatalf("dropCheckoutAdminEntries() error = %v, want unverifiable big-one2 entry", err)
		}
		if _, statErr := os.Stat(filepath.Join(commonDir, "worktrees", "unrelated")); statErr != nil {
			t.Fatalf("unrelated admin entry was touched: %v", statErr)
		}
	})

	t.Run("Should materialize a per-run worktree with readable names and recorded namespace", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		request := RunWorktreeRequest{ProfileID: testWorktreeProfileID, TaskSlug: "Review Docs", RunID: "run-123"}
		item, err := fixture.service.MaterializeForRun(t.Context(), fixture.workspace.ID, request)
		if err != nil {
			t.Fatalf("MaterializeForRun() error = %v", err)
		}
		wantName := RunWorktreeName(request.TaskSlug, request.RunID)
		if item.Name != wantName || item.Branch != "run/"+wantName || item.Origin != OriginPerRun ||
			item.RunID != request.RunID || item.RunNamespace != "run/" {
			t.Fatalf("MaterializeForRun() = %#v, want readable run identity", item)
		}
	})

	t.Run("Should roll back only the exact per-run materialization", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		request := RunWorktreeRequest{ProfileID: testWorktreeProfileID, TaskSlug: "Review Docs", RunID: "run-rollback"}
		item, err := fixture.service.MaterializeForRun(t.Context(), fixture.workspace.ID, request)
		if err != nil {
			t.Fatalf("MaterializeForRun() error = %v", err)
		}
		if err := fixture.service.RollbackRunMaterialization(
			t.Context(),
			fixture.workspace.ID,
			item.ID,
			"different-run",
		); !errors.Is(err, ErrNotFound) {
			t.Fatalf("RollbackRunMaterialization(different run) error = %v, want ErrNotFound", err)
		}
		if _, err := fixture.store.Get(t.Context(), fixture.workspace.ID, item.ID); err != nil {
			t.Fatalf("Get() after rejected rollback error = %v", err)
		}
		if err := fixture.service.RollbackRunMaterialization(
			t.Context(),
			fixture.workspace.ID,
			item.ID,
			request.RunID,
		); err != nil {
			t.Fatalf("RollbackRunMaterialization() error = %v", err)
		}
		if got, err := fixture.store.Get(
			t.Context(),
			fixture.workspace.ID,
			item.ID,
		); !errors.Is(err, ErrNotFound) ||
			got != nil {
			t.Fatalf("Get() after rollback = %#v, %v, want ErrNotFound", got, err)
		}
		commands := invocationCommands(fixture.runner.invocations())
		if !slices.ContainsFunc(commands, func(command string) bool {
			return strings.HasSuffix(command, " worktree remove --force "+item.Path)
		}) {
			t.Fatalf("rollback Git calls = %#v, want forced checkout removal", commands)
		}
		if !containsCommandPrefix(
			commands,
			fixture.pinnedCommand("update-ref --no-deref -d refs/heads/"+item.Branch+" "+item.CreatedHead),
		) {
			t.Fatalf("rollback Git calls = %#v, want compare-and-delete", commands)
		}
	})

	t.Run("Should create the worktree under the id its caller chose", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		item, err := fixture.service.Create(t.Context(), fixture.workspace.ID, CreateOptions{
			ID: "wt_chosen_by_move", ProfileID: testNonDefaultWorktreeProfileID, Name: "Moved Branch",
		})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		persisted, err := fixture.store.Get(t.Context(), fixture.workspace.ID, "wt_chosen_by_move")
		if item.ID != "wt_chosen_by_move" || err != nil || persisted.State != StateReady {
			t.Fatalf("Create() id = %q, persisted = %#v, %v; want the requested id ready", item.ID, persisted, err)
		}
	})

	t.Run("Should create a branch and persist every phase before completing", func(t *testing.T) {
		t.Parallel()
		settings := config.DefaultWorktreesConfig()
		settings.CloneCheckouts = false
		fixture := newCreateTestFixture(t, settings)
		events := &recordingEventSink{}
		fixture.service.events = events
		item, err := fixture.service.Create(
			t.Context(),
			fixture.workspace.ID,
			CreateOptions{ProfileID: testNonDefaultWorktreeProfileID, Name: "Docs Refresh"},
		)
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if item.ProfileID != testNonDefaultWorktreeProfileID {
			t.Fatalf("created ProfileID = %q, want %q", item.ProfileID, testNonDefaultWorktreeProfileID)
		}
		persisted, err := fixture.store.Get(t.Context(), fixture.workspace.ID, item.ID)
		if err != nil {
			t.Fatalf("Get(non-default owner) error = %v", err)
		}
		if persisted.ProfileID != testNonDefaultWorktreeProfileID {
			t.Fatalf("persisted ProfileID = %q, want %q", persisted.ProfileID, testNonDefaultWorktreeProfileID)
		}
		if item.State != StateReady || !item.CreatedBranch || item.BaseRef != "main" ||
			item.CreatedHead != "created-head" || filepath.Base(item.GitDir) != "created" {
			t.Fatalf("Create() = %#v, want ready runtime-owned worktree", item)
		}
		wantPhases := []PendingPhase{PhaseBranch, PhaseCheckout, PhaseCopy, PhaseSetup}
		if got := fixture.store.phases(); !reflect.DeepEqual(got, wantPhases) {
			t.Fatalf("pending phases = %#v, want %#v", got, wantPhases)
		}
		commands := invocationCommands(fixture.runner.invocations())
		for _, want := range []string{
			"branch docs-refresh main --no-track",
			"worktree add " + item.Path + " docs-refresh",
			"config branch.docs-refresh.gh-merge-base main",
		} {
			if !slices.Contains(commands, want) {
				t.Fatalf("Git calls = %#v, missing %q", commands, want)
			}
		}
		if got := events.count(EventCreated); got != 1 {
			t.Fatalf("created events = %d, want one", got)
		}
	})

	t.Run("Should return a durable pending row before detached materialization completes", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		materializationStarted := make(chan struct{})
		continueMaterialization := make(chan struct{})
		baseRun := fixture.runner.run
		fixture.runner.run = func(call gitInvocation) gitResponse {
			if strings.HasPrefix(strings.Join(call.args, " "), "branch accepted-create ") {
				close(materializationStarted)
				<-continueMaterialization
			}
			return baseRun(call)
		}
		requestContext, cancelRequest := context.WithCancel(t.Context())
		item, err := fixture.service.CreateAccepted(
			requestContext,
			fixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Accepted Create"},
		)
		if err != nil {
			t.Fatalf("CreateAccepted() error = %v", err)
		}
		cancelRequest()
		select {
		case <-materializationStarted:
		case <-time.After(time.Second):
			t.Fatal("detached materialization did not start")
		}
		if item.State != StatePending {
			t.Fatalf("CreateAccepted() state = %q, want pending", item.State)
		}
		persisted, err := fixture.store.Get(t.Context(), fixture.workspace.ID, item.ID)
		if err != nil || persisted.State != StatePending {
			t.Fatalf("pending row = %#v, %v, want durable pending", persisted, err)
		}
		operation := fixture.service.getCreateOperation(fixture.workspace.ID, item.ID)
		if operation == nil {
			t.Fatal("accepted creation operation = nil")
		}
		close(continueMaterialization)
		select {
		case <-operation.done:
		case <-time.After(time.Second):
			t.Fatal("detached materialization did not complete")
		}
		persisted, err = fixture.store.Get(t.Context(), fixture.workspace.ID, item.ID)
		if err != nil || persisted.State != StateReady {
			t.Fatalf("completed row = %#v, %v, want ready after request cancellation", persisted, err)
		}
	})

	t.Run("Should expose pending state while CreateReady waits and return the ready row", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		materializationStarted := make(chan struct{})
		continueMaterialization := make(chan struct{})
		baseRun := fixture.runner.run
		fixture.runner.run = func(call gitInvocation) gitResponse {
			if strings.HasPrefix(strings.Join(call.args, " "), "branch ready-create ") {
				close(materializationStarted)
				<-continueMaterialization
			}
			return baseRun(call)
		}
		result := make(chan *Worktree, 1)
		errResult := make(chan error, 1)
		go func() {
			item, err := fixture.service.CreateReady(
				t.Context(),
				fixture.workspace.ID,
				CreateOptions{ProfileID: testWorktreeProfileID, Name: "Ready Create"},
			)
			result <- item
			errResult <- err
		}()
		select {
		case <-materializationStarted:
		case <-time.After(time.Second):
			t.Fatal("ready materialization did not start")
		}
		rows, err := fixture.store.List(t.Context(), fixture.workspace.ID)
		if err != nil || len(rows) != 1 || rows[0].State != StatePending {
			t.Fatalf("rows while CreateReady waits = %#v, %v, want one pending row", rows, err)
		}
		close(continueMaterialization)
		if err := <-errResult; err != nil {
			t.Fatalf("CreateReady() error = %v", err)
		}
		if item := <-result; item == nil || item.State != StateReady {
			t.Fatalf("CreateReady() = %#v, want ready row", item)
		}
	})

	t.Run("Should apply only positive limits to concurrent checkouts", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			limit int
			want  int64
		}{{-1, 2}, {0, 2}, {1, 1}, {3, 3}} {
			service := NewService(newMemoryWorktreeStore(), &recordingGitRunner{}, WithCheckoutConcurrency(tc.limit))
			if !service.checkoutSlots.TryAcquire(tc.want) || service.checkoutSlots.TryAcquire(1) {
				t.Fatalf("checkout limit %d did not provide exactly %d slots", tc.limit, tc.want)
			}
			service.checkoutSlots.Release(tc.want)
		}
	})

	for _, tc := range []struct {
		name     string
		accepted bool
		child    bool
	}{
		{"Should release the repository while an accepted checkout waits", true, false},
		{"Should release the repository while a synchronous checkout waits", false, false},
		{"Should prevent adoption of a child that awaits checkout admission", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
			f.service.locks = NewRepositoryLocks(0)
			commonDir, err := f.service.commonDir(t.Context(), f.workspace.Root)
			if err != nil {
				t.Fatal(err)
			}
			synctest.Test(t, func(t *testing.T) {
				if !f.service.checkoutSlots.TryAcquire(defaultCheckoutConcurrency) {
					t.Fatal("checkout slots are busy")
				}
				release := sync.OnceFunc(func() { f.service.checkoutSlots.Release(defaultCheckoutConcurrency) })
				defer release()
				opts := CreateOptions{ID: "queued", ProfileID: testWorktreeProfileID, Name: "Waiting"}
				if tc.child {
					opts.Branch, opts.BaseRef, opts.ExtensionOwner = "waiting", "first", "swarm"
				}
				done := make(chan error, 1)
				switch {
				case tc.accepted:
					_, op, err := f.service.startAcceptedCreation(t.Context(), f.workspace.ID, opts)
					if err != nil {
						t.Fatal(err)
					}
					go func() {
						<-op.done
						_, err := op.result()
						done <- err
					}()
				case tc.child:
					go func() {
						_, _, err := f.service.CreateOrAdoptChild(t.Context(), f.workspace.ID, opts)
						done <- err
					}()
				default:
					go func() {
						_, err := f.service.Create(t.Context(), f.workspace.ID, opts)
						done <- err
					}()
				}
				synctest.Wait()
				pending, err := f.store.Get(t.Context(), f.workspace.ID, opts.ID)
				if err != nil || pending == nil || pending.State != StatePending ||
					pending.PendingPhase != PhaseBranch || pending.GitDir != commonDir {
					t.Fatalf("queued creation = %+v, %v", pending, err)
				}
				if tc.child {
					if _, _, err := f.service.CreateOrAdoptChild(
						t.Context(),
						f.workspace.ID,
						opts,
					); !errors.Is(
						err,
						ErrOperationInProgress,
					) {
						t.Fatalf("concurrent adoption error = %v, want a live creation", err)
					}
				}
				unlock, err := f.service.locks.Acquire(t.Context(), f.commonDir)
				if err != nil {
					t.Fatalf("another repository mutation could not start: %v", err)
				}
				defer unlock()
				release()
				synctest.Wait()
				if !f.service.checkoutSlots.TryAcquire(defaultCheckoutConcurrency) {
					t.Fatal("a checkout kept a slot while waiting for the repository")
				}
				f.service.checkoutSlots.Release(defaultCheckoutConcurrency)
				unlock()
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				ready, err := f.store.Get(t.Context(), f.workspace.ID, opts.ID)
				if err != nil || ready == nil || ready.State != StateReady {
					t.Fatalf("resumed creation = %+v, %v", ready, err)
				}
			})
		})
	}

	for _, tc := range []struct {
		name     string
		cancel   bool
		replace  bool
		failPath bool
	}{
		{name: "Should settle a queued read failure after verifying the reservation by path"},
		{name: "Should cancel a queued creation after verifying the reservation by path", cancel: true},
		{name: "Should preserve a replacement found by path after a queued read failure", replace: true},
		{name: "Should leave a queued creation for recovery when both ownership reads fail", failPath: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
			synctest.Test(t, func(t *testing.T) {
				if !f.service.checkoutSlots.TryAcquire(defaultCheckoutConcurrency) {
					t.Fatal("checkout slots are busy")
				}
				release := sync.OnceFunc(func() { f.service.checkoutSlots.Release(defaultCheckoutConcurrency) })
				defer release()
				item, op, err := f.service.startAcceptedCreation(t.Context(), f.workspace.ID,
					CreateOptions{ProfileID: testWorktreeProfileID, Name: "Read"})
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				pending, err := f.store.Get(t.Context(), item.WorkspaceID, item.ID)
				if err != nil {
					t.Fatal(err)
				}
				if tc.replace {
					if err := f.store.DeletePending(t.Context(), item.WorkspaceID, item.ID); err != nil {
						t.Fatal(err)
					}
					pending.CreatedAt = pending.CreatedAt.Add(time.Second)
					if err := f.store.Insert(t.Context(), *pending); err != nil {
						t.Fatal(err)
					}
				}
				readErr := errors.New("cannot read the reservation by ID")
				pathErr := errors.New("cannot read the reservation by path")
				failing := &getErrorWorktreeStore{memoryWorktreeStore: f.store, err: readErr}
				f.service.store = failing
				if tc.failPath {
					f.service.store = &queuedReadFailureStore{getErrorWorktreeStore: failing, pathErr: pathErr}
				}
				if tc.cancel {
					if err := f.service.cancelReadyCreation(t.Context(), item.WorkspaceID, item.ID, op); err != nil {
						t.Fatal(err)
					}
				}
				release()
				<-op.done
				canceled, resultErr := op.result()
				if canceled != tc.cancel || (!tc.cancel && !errors.Is(resultErr, readErr)) {
					t.Fatalf("creation result = %v, %v", canceled, resultErr)
				}
				if !f.service.checkoutSlots.TryAcquire(defaultCheckoutConcurrency) {
					t.Fatal("the failed creation kept a checkout slot")
				}
				f.service.checkoutSlots.Release(defaultCheckoutConcurrency)
				current, err := f.store.Get(t.Context(), item.WorkspaceID, item.ID)
				commands := invocationCommands(f.runner.invocations())
				wantRollback := !tc.failPath && !tc.replace
				if containsCommandPrefix(commands, "worktree add ") ||
					hasBranchDeletion(commands) != wantRollback {
					t.Fatalf("unexpected checkout or rollback commands: %v", commands)
				}
				switch {
				case tc.cancel:
					if !errors.Is(err, ErrNotFound) {
						t.Fatalf("canceled reservation = %+v, %v", current, err)
					}
				case tc.failPath || tc.replace:
					if err != nil || current == nil || *current != *pending ||
						errors.Is(resultErr, errCreationOwnershipLost) != tc.replace ||
						errors.Is(resultErr, pathErr) != tc.failPath {
						t.Fatalf("protected reservation = %+v, %v, result = %v", current, err, resultErr)
					}
				default:
					if err != nil || current == nil || current.State != StateFailed ||
						!strings.Contains(current.CreateError, readErr.Error()) || current.CreateRollbackError != "" {
						t.Fatalf("failed reservation = %+v, %v", current, err)
					}
				}
			})
		})
	}

	t.Run("Should leave a replacement creation untouched after the checkout wait", func(t *testing.T) {
		t.Parallel()
		f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		synctest.Test(t, func(t *testing.T) {
			if !f.service.checkoutSlots.TryAcquire(defaultCheckoutConcurrency) {
				t.Fatal("checkout slots are busy")
			}
			release := sync.OnceFunc(func() { f.service.checkoutSlots.Release(defaultCheckoutConcurrency) })
			defer release()
			item, op, err := f.service.startAcceptedCreation(t.Context(), f.workspace.ID,
				CreateOptions{ProfileID: testWorktreeProfileID, Name: "Replace"})
			if err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if err := f.store.DeletePending(t.Context(), item.WorkspaceID, item.ID); err != nil {
				t.Fatal(err)
			}
			replacement := *item
			replacement.PendingPhase = PhaseBranch
			replacement.CreatedAt = replacement.CreatedAt.Add(time.Second)
			if err := f.store.Insert(t.Context(), replacement); err != nil {
				t.Fatal(err)
			}
			release()
			<-op.done
			if _, err := op.result(); !errors.Is(err, ErrNotPending) {
				t.Fatalf("replacement error = %v", err)
			}
			current, err := f.store.Get(t.Context(), item.WorkspaceID, item.ID)
			if err != nil || current == nil || *current != replacement {
				t.Fatalf("replacement = %+v, %v", current, err)
			}
			commands := invocationCommands(f.runner.invocations())
			if containsCommandPrefix(commands, "worktree add ") || hasBranchDeletion(commands) {
				t.Fatalf("stale operation mutated the replacement: %v", commands)
			}
		})
	})

	t.Run("Should preserve a branch another checkout took before queued cancellation", func(t *testing.T) {
		t.Parallel()
		f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		synctest.Test(t, func(t *testing.T) {
			if !f.service.checkoutSlots.TryAcquire(defaultCheckoutConcurrency) {
				t.Fatal("checkout slots are busy")
			}
			defer f.service.checkoutSlots.Release(defaultCheckoutConcurrency)
			item, err := f.service.CreateAccepted(t.Context(), f.workspace.ID,
				CreateOptions{ProfileID: testWorktreeProfileID, Name: "Held"})
			if err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			f.listOutput = append(
				f.listOutput,
				worktreeListFixture(filepath.Join(f.worktreesRoot, "other"), item.Branch)...)
			if err := f.service.CancelCreate(t.Context(), item.WorkspaceID, item.ID); !errors.Is(err, ErrBranchHeld) {
				t.Fatalf("cancellation error = %v, want a branch conflict", err)
			}
			commands := invocationCommands(f.runner.invocations())
			if hasBranchDeletion(commands) || containsCommandPrefix(commands, "worktree add ") {
				t.Fatalf("cancellation mutated a branch in use: %v", commands)
			}
			current, err := f.store.Get(t.Context(), item.WorkspaceID, item.ID)
			if err != nil || current == nil || current.State != StateFailed || current.CreateRollbackError == "" {
				t.Fatalf("incomplete rollback = %+v, %v", current, err)
			}
		})
	})

	t.Run(
		"Should cancel a queued checkout without removing a checkout and admit the next creation",
		func(t *testing.T) {
			t.Parallel()
			f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
			opts := CreateOptions{ProfileID: testWorktreeProfileID, Name: "Queued"}
			synctest.Test(t, func(t *testing.T) {
				if !f.service.checkoutSlots.TryAcquire(defaultCheckoutConcurrency) {
					t.Fatal("checkout slots are busy")
				}
				defer f.service.checkoutSlots.Release(defaultCheckoutConcurrency)
				item, err := f.service.CreateAccepted(t.Context(), f.workspace.ID, opts)
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if err := f.service.CancelCreate(t.Context(), f.workspace.ID, item.ID); err != nil {
					t.Fatal(err)
				}
				commands := invocationCommands(f.runner.invocations())
				if !slices.Contains(
					commands,
					f.pinnedCommand("update-ref --no-deref -d refs/heads/queued created-head"),
				) ||
					containsCommandPrefix(
						commands,
						"worktree add ",
					) ||
					strings.Contains(strings.Join(commands, "\n"), "worktree remove ") {
					t.Fatalf("queued cancellation changed a checkout or kept its branch: %v", commands)
				}
			})
			item, err := f.service.CreateReady(t.Context(), f.workspace.ID, opts)
			if err != nil || item.State != StateReady {
				t.Fatalf("creation after cancellation = %+v, %v", item, err)
			}
			if !f.service.checkoutSlots.TryAcquire(defaultCheckoutConcurrency) {
				t.Fatal("the completed checkout kept a slot")
			}
			f.service.checkoutSlots.Release(defaultCheckoutConcurrency)
		},
	)

	t.Run("Should preserve a destination that appeared while the checkout waited", func(t *testing.T) {
		t.Parallel()
		f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		synctest.Test(t, func(t *testing.T) {
			if !f.service.checkoutSlots.TryAcquire(defaultCheckoutConcurrency) {
				t.Fatal("checkout slots are busy")
			}
			release := sync.OnceFunc(func() { f.service.checkoutSlots.Release(defaultCheckoutConcurrency) })
			defer release()
			item, op, err := f.service.startAcceptedCreation(t.Context(), f.workspace.ID,
				CreateOptions{ProfileID: testWorktreeProfileID, Name: "Busy"})
			if err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if err := os.Mkdir(item.Path, 0o700); err != nil {
				t.Fatal(err)
			}
			release()
			<-op.done
			if _, err := op.result(); !errors.Is(err, ErrPathExists) {
				t.Fatalf("occupied destination error = %v", err)
			}
			if _, err := os.Stat(item.Path); err != nil {
				t.Fatalf("occupied destination changed: %v", err)
			}
			if containsCommandPrefix(invocationCommands(f.runner.invocations()), "worktree add ") {
				t.Fatal("Git started a checkout at an occupied destination")
			}
		})
	})

	t.Run("Should cancel and roll back CreateReady when its caller stops waiting", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		materializationStarted := make(chan struct{})
		baseRun := fixture.runner.run
		fixture.runner.run = func(call gitInvocation) gitResponse {
			if strings.HasPrefix(strings.Join(call.args, " "), "branch canceled-ready ") {
				close(materializationStarted)
				// Like the real runner, the in-flight Git command dies with the
				// operation context the caller's cancellation reaches.
				<-call.ctx.Done()
				return gitResponse{err: call.ctx.Err()}
			}
			return baseRun(call)
		}
		ctx, cancel := context.WithCancel(t.Context())
		errResult := make(chan error, 1)
		go func() {
			_, err := fixture.service.CreateReady(
				ctx,
				fixture.workspace.ID,
				CreateOptions{ProfileID: testWorktreeProfileID, Name: "Canceled Ready"},
			)
			errResult <- err
		}()
		select {
		case <-materializationStarted:
		case <-time.After(time.Second):
			t.Fatal("cancelable materialization did not start")
		}
		rows, err := fixture.store.List(t.Context(), fixture.workspace.ID)
		if err != nil || len(rows) != 1 {
			t.Fatalf("rows before CreateReady cancellation = %#v, %v", rows, err)
		}
		cancel()
		if err := <-errResult; !errors.Is(err, context.Canceled) {
			t.Fatalf("CreateReady() error = %v, want context.Canceled", err)
		}
		if _, err := fixture.store.Get(
			t.Context(),
			fixture.workspace.ID,
			rows[0].ID,
		); !errors.Is(
			err,
			ErrNotFound,
		) {
			t.Fatalf("Get(canceled CreateReady) error = %v, want ErrNotFound", err)
		}
	})

	t.Run("Should remove a completed CreateReady when cancellation wins delivery", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		events := newBlockingCreatedEventSink()
		fixture.service.events = events
		baseRun := fixture.runner.run
		fixture.runner.run = func(call gitInvocation) gitResponse {
			switch strings.Join(call.args, " ") {
			case "status --porcelain=v2 --branch --untracked-files=all -z":
				return gitResponse{
					stdout: []byte("# branch.oid created-head\x00# branch.head canceled-after-ready\x00"),
				}
			case "diff --numstat -z", "diff --cached --numstat -z", "branch -r --contains HEAD":
				return gitResponse{}
			case "rev-list --count main..HEAD":
				return gitResponse{stdout: []byte("0\n")}
			default:
				return baseRun(call)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		result := make(chan *Worktree, 1)
		errResult := make(chan error, 1)
		go func() {
			item, err := fixture.service.CreateReady(
				ctx,
				fixture.workspace.ID,
				CreateOptions{ProfileID: testWorktreeProfileID, Name: "Canceled After Ready"},
			)
			result <- item
			errResult <- err
		}()

		select {
		case <-events.entered:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for completed creation event")
		}
		rows, err := fixture.store.List(t.Context(), fixture.workspace.ID)
		if err != nil || len(rows) != 1 || rows[0].State != StateReady {
			t.Fatalf("rows before delivery cancellation = %#v, %v, want one ready row", rows, err)
		}
		if err := os.WriteFile(
			filepath.Join(rows[0].Path, ".git"),
			[]byte("gitdir: "+fixture.adminGitDir+"\n"),
			0o600,
		); err != nil {
			t.Fatalf("write worktree pointer: %v", err)
		}
		if err := os.WriteFile(filepath.Join(fixture.adminGitDir, "commondir"), []byte("../..\n"), 0o600); err != nil {
			t.Fatalf("write common pointer: %v", err)
		}
		if err := os.WriteFile(
			filepath.Join(fixture.adminGitDir, "gitdir"),
			[]byte(filepath.Join(rows[0].Path, ".git")+"\n"),
			0o600,
		); err != nil {
			t.Fatalf("write worktree backlink: %v", err)
		}
		cancel()
		close(events.release)
		if item := <-result; item != nil {
			t.Fatalf("CreateReady() item = %#v, want nil after caller cancellation", item)
		}
		createErr := <-errResult
		if !errors.Is(createErr, context.Canceled) {
			t.Fatalf("CreateReady() error = %v, want context.Canceled", createErr)
		}
		stored, err := fixture.store.Get(t.Context(), fixture.workspace.ID, rows[0].ID)
		if err != nil || stored.State != StateRemoved {
			t.Fatalf(
				"worktree after delivery cancellation = %#v, %v (create error %v), want removed tombstone",
				stored,
				err,
				createErr,
			)
		}
	})

	t.Run("Should reuse an existing branch without minting or configuring it", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		item, err := fixture.service.Create(t.Context(), fixture.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Existing", ExistingBranch: "feature/existing",
		})
		if err != nil {
			t.Fatalf("Create(existing branch) error = %v", err)
		}
		if item.CreatedBranch {
			t.Fatal("CreatedBranch = true, want false")
		}
		for _, command := range invocationCommands(fixture.runner.invocations()) {
			if strings.HasPrefix(command, "branch feature/existing ") ||
				strings.HasPrefix(command, "config branch.feature/existing") {
				t.Fatalf("existing branch received a mint/config mutation: %q", command)
			}
		}
	})

	t.Run("Should reject a registered name before invoking Git", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		now := time.Date(2026, 8, 12, 11, 0, 0, 0, time.UTC)
		if err := fixture.store.Insert(t.Context(), Worktree{
			ID: "wt-existing", WorkspaceID: fixture.workspace.ID, Name: "docs-refresh",
			Path: filepath.Join(fixture.worktreesRoot, "existing"), State: StateReady,
			Origin: OriginManual, SetupState: SetupNone, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatalf("seed worktree: %v", err)
		}
		_, err := fixture.service.Create(
			t.Context(),
			fixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Docs Refresh"},
		)
		if !errors.Is(err, ErrNameTaken) {
			t.Fatalf("Create(duplicate) error = %v, want ErrNameTaken", err)
		}
		if calls := fixture.runner.invocations(); len(calls) != 0 {
			t.Fatalf("Git calls = %#v, want none for a registered collision", calls)
		}
	})

	t.Run("Should classify pending-row constraint failures without leaking storage errors", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name string
			err  error
			want error
		}{
			{name: "path", err: errors.New("UNIQUE constraint failed: worktrees.path"), want: ErrPathExists},
			{
				name: "name",
				err:  errors.New("UNIQUE constraint failed: worktrees.workspace_id, worktrees.name"),
				want: ErrNameTaken,
			},
			{name: "other", err: errors.New("database unavailable")},
		}
		for _, testCase := range cases {
			t.Run("Should map "+testCase.name+" insertion failure", func(t *testing.T) {
				t.Parallel()
				fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
				fixture.service.store = &insertErrorWorktreeStore{
					memoryWorktreeStore: fixture.store,
					err:                 testCase.err,
				}
				_, err := fixture.service.Create(
					t.Context(), fixture.workspace.ID,
					CreateOptions{ProfileID: testWorktreeProfileID, Name: "Insert Conflict"},
				)
				if testCase.want != nil {
					if !errors.Is(err, testCase.want) {
						t.Fatalf("Create() error = %v, want %v", err, testCase.want)
					}
					return
				}
				if !errors.Is(err, testCase.err) || !strings.Contains(err.Error(), "insert pending row") {
					t.Fatalf("Create() error = %v, want wrapped storage error", err)
				}
			})
		}
	})

	t.Run("Should let exactly one concurrent creation own a name", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		start := make(chan struct{})
		results := make(chan error, 2)
		var group sync.WaitGroup
		for range 2 {
			group.Go(func() {
				<-start
				_, err := fixture.service.Create(
					t.Context(), fixture.workspace.ID,
					CreateOptions{ProfileID: testWorktreeProfileID, Name: "Concurrent"},
				)
				results <- err
			})
		}
		close(start)
		group.Wait()
		close(results)
		successes, conflicts := 0, 0
		for err := range results {
			switch {
			case err == nil:
				successes++
			case errors.Is(err, ErrNameTaken):
				conflicts++
			default:
				t.Fatalf("Create(concurrent) error = %v", err)
			}
		}
		if successes != 1 || conflicts != 1 {
			t.Fatalf("concurrent results = %d success, %d conflicts, want one each", successes, conflicts)
		}
	})

	t.Run("Should classify branches held by the root or another worktree", func(t *testing.T) {
		t.Parallel()
		rootFixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		if _, err := rootFixture.service.Create(t.Context(), rootFixture.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Root Branch", Branch: "main",
		}); !errors.Is(err, ErrBranchCheckedOutAtRoot) {
			t.Fatalf("Create(root branch) error = %v, want ErrBranchCheckedOutAtRoot", err)
		}

		linkedFixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		linkedFixture.listOutput = append(
			linkedFixture.listOutput,
			[]byte("worktree /linked\x00HEAD held\x00branch refs/heads/feature/held\x00\x00")...,
		)
		if _, err := linkedFixture.service.Create(t.Context(), linkedFixture.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Held Branch", Branch: "feature/held",
		}); !errors.Is(err, ErrBranchHeld) {
			t.Fatalf("Create(held branch) error = %v, want ErrBranchHeld", err)
		}
	})

	t.Run("Should reject missing refs and repositories without commits before mutation", func(t *testing.T) {
		t.Parallel()
		existingFixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		if _, err := existingFixture.service.Create(t.Context(), existingFixture.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Missing Existing", ExistingBranch: "feature/missing",
		}); !errors.Is(err, ErrBaseRefNotFound) {
			t.Fatalf("Create(missing existing branch) error = %v, want ErrBaseRefNotFound", err)
		}

		baseFixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		baseRun := baseFixture.runner.run
		baseFixture.runner.run = func(call gitInvocation) gitResponse {
			if strings.Join(call.args, " ") == "rev-parse --verify missing^{commit}" {
				return gitResponse{stderr: []byte("unknown revision"), err: errors.New("exit 128")}
			}
			return baseRun(call)
		}
		if _, err := baseFixture.service.Create(t.Context(), baseFixture.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Missing Base", BaseRef: "missing",
		}); !errors.Is(err, ErrBaseRefNotFound) {
			t.Fatalf("Create(missing base) error = %v, want ErrBaseRefNotFound", err)
		}
		if item, err := baseFixture.service.CreateAccepted(
			t.Context(),
			baseFixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Missing Accepted Base", BaseRef: "missing"},
		); !errors.Is(err, ErrBaseRefNotFound) || item != nil {
			t.Fatalf("CreateAccepted(missing base) = %#v, %v, want nil ErrBaseRefNotFound", item, err)
		}
		rows, err := baseFixture.store.List(t.Context(), baseFixture.workspace.ID)
		if err != nil || len(rows) != 0 {
			t.Fatalf("List() after rejected acceptance = %#v, %v, want no durable row", rows, err)
		}

		unbornFixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		unbornRun := unbornFixture.runner.run
		unbornFixture.runner.run = func(call gitInvocation) gitResponse {
			if strings.Join(call.args, " ") == "rev-parse --verify HEAD" {
				return gitResponse{stderr: []byte("unknown revision"), err: errors.New("exit 128")}
			}
			return unbornRun(call)
		}
		if _, err := unbornFixture.service.Create(t.Context(), unbornFixture.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Unborn",
		}); !errors.Is(err, ErrRepoHasNoCommits) {
			t.Fatalf("Create(unborn) error = %v, want ErrRepoHasNoCommits", err)
		}
	})

	t.Run("Should unwind a failed checkout and allow an exact retry", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		fixture.failWorktreeAdd.Store(true)
		_, err := fixture.service.Create(t.Context(), fixture.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Retry Me",
		})
		if err == nil || !strings.Contains(err.Error(), "checkout failed") {
			t.Fatalf("Create(failing checkout) error = %v, want checkout failure", err)
		}
		if item, getErr := fixture.store.Get(
			t.Context(),
			fixture.workspace.ID,
			"retry-me",
		); !errors.Is(getErr, ErrNotFound) ||
			item != nil {
			t.Fatalf("failed row = %#v, %v, want deleted", item, getErr)
		}
		commands := invocationCommands(fixture.runner.invocations())
		if !containsCommandPrefix(
			commands,
			fixture.pinnedCommand("update-ref --no-deref -d refs/heads/retry-me created-head"),
		) {
			t.Fatalf("rollback Git calls = %#v, want compare-and-delete", commands)
		}
		fixture.failWorktreeAdd.Store(false)
		if _, retryErr := fixture.service.Create(
			t.Context(),
			fixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Retry Me"},
		); retryErr != nil {
			t.Fatalf("Create(retry) error = %v", retryErr)
		}
	})

	t.Run("Should copy ignored files without overwriting the checkout", func(t *testing.T) {
		t.Parallel()
		worktreesConfig := config.DefaultWorktreesConfig()
		worktreesConfig.CopyList = []string{".env"}
		fixture := newCreateTestFixture(t, worktreesConfig)
		if err := os.WriteFile(filepath.Join(fixture.workspace.Root, ".env"), []byte("source"), 0o600); err != nil {
			t.Fatalf("write bootstrap source: %v", err)
		}
		item, err := fixture.service.Create(
			t.Context(),
			fixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Bootstrap"},
		)
		if err != nil {
			t.Fatalf("Create(bootstrap) error = %v", err)
		}
		contents, err := os.ReadFile(filepath.Join(item.Path, ".env"))
		if err != nil {
			t.Fatalf("read copied bootstrap file: %v", err)
		}
		if string(contents) != "source" {
			t.Fatalf("copied bootstrap contents = %q, want source", contents)
		}
		if err := os.WriteFile(filepath.Join(item.Path, ".env"), []byte("existing"), 0o600); err != nil {
			t.Fatalf("replace target fixture: %v", err)
		}
		if err := fixture.service.copyBootstrapFile(fixture.workspace.Root, item.Path, ".env"); err != nil {
			t.Fatalf("copyBootstrapFile(existing) error = %v", err)
		}
		contents, err = os.ReadFile(filepath.Join(item.Path, ".env"))
		if err != nil || string(contents) != "existing" {
			t.Fatalf("existing bootstrap target = %q, %v, want untouched", contents, err)
		}
	})

	t.Run("Should copy the other files when a listed file has no content", func(t *testing.T) {
		t.Parallel()
		worktreesConfig := config.DefaultWorktreesConfig()
		worktreesConfig.CopyList = []string{"*.env"}
		fixture := newCreateTestFixture(t, worktreesConfig)
		fixture.stubBootstrapList("dangling.env\x00vanished.env\x00kept.env\x00")
		if err := os.Symlink("absent-target", filepath.Join(fixture.workspace.Root, "dangling.env")); err != nil {
			t.Fatalf("create dangling link: %v", err)
		}
		if err := os.WriteFile(filepath.Join(fixture.workspace.Root, "kept.env"), []byte("kept"), 0o600); err != nil {
			t.Fatalf("write bootstrap source: %v", err)
		}
		item, err := fixture.service.Create(
			t.Context(), fixture.workspace.ID, CreateOptions{ProfileID: testWorktreeProfileID, Name: "Missing Source"},
		)
		if err != nil {
			t.Fatalf("Create(missing bootstrap source) error = %v", err)
		}
		contents, err := os.ReadFile(filepath.Join(item.Path, "kept.env"))
		if err != nil || string(contents) != "kept" {
			t.Fatalf("copied file = %q, %v, want the source content", contents, err)
		}
		for _, name := range []string{"dangling.env", "vanished.env"} {
			if _, err := os.Lstat(filepath.Join(item.Path, name)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("Lstat(%s) error = %v, want no destination", name, err)
			}
		}
	})

	t.Run("Should refuse a copy list that Git output cut", func(t *testing.T) {
		t.Parallel()
		worktreesConfig := config.DefaultWorktreesConfig()
		worktreesConfig.CopyList = []string{".env"}
		fixture := newCreateTestFixture(t, worktreesConfig)
		fixture.service.runner = struct{ GitRunner }{fixture.runner}
		fixture.stubBootstrapList(strings.Repeat(".env\x00", maxGitOutputBytes)[:maxGitOutputBytes])
		if err := os.WriteFile(filepath.Join(fixture.workspace.Root, ".env"), []byte("source"), 0o600); err != nil {
			t.Fatalf("write bootstrap source: %v", err)
		}
		_, err := fixture.service.Create(
			t.Context(), fixture.workspace.ID, CreateOptions{ProfileID: testWorktreeProfileID, Name: "Cut List"},
		)
		if err == nil || !strings.Contains(err.Error(), "copy_list") {
			t.Fatalf("Create(cut copy list) error = %v, want a copy_list failure", err)
		}
	})

	t.Run("Should read the registry the same number of times for one file and for many files", func(t *testing.T) {
		t.Parallel()
		registryReads := func(files int) int64 {
			worktreesConfig := config.DefaultWorktreesConfig()
			worktreesConfig.CopyList = []string{"*.env"}
			fixture := newCreateTestFixture(t, worktreesConfig)
			var list strings.Builder
			for index := range files {
				name := strconv.Itoa(index) + ".env"
				list.WriteString(name + "\x00")
				if err := os.WriteFile(filepath.Join(fixture.workspace.Root, name), []byte(name), 0o600); err != nil {
					t.Fatalf("write bootstrap source: %v", err)
				}
			}
			fixture.stubBootstrapList(list.String())
			resolver := &countingWorkspaceResolver{WorkspaceResolver: fixture.service.resolver}
			WithWorkspaceResolver(resolver)(fixture.service)
			item, err := fixture.service.Create(
				t.Context(), fixture.workspace.ID, CreateOptions{ProfileID: testWorktreeProfileID, Name: "Many Files"},
			)
			if err != nil {
				t.Fatalf("Create(%d files) error = %v", files, err)
			}
			copied, err := filepath.Glob(filepath.Join(item.Path, "*.env"))
			if err != nil || len(copied) != files {
				t.Fatalf("copied files = %d, %v, want %d", len(copied), err, files)
			}
			return resolver.lists.Load()
		}
		if one, many := registryReads(1), registryReads(25); one != many {
			t.Fatalf("registry reads = %d for one file and %d for many files, want the same", one, many)
		}
	})

	for _, testCase := range []struct {
		name  string
		clone fileCloner
		want  string
	}{
		{
			name:  "share the blocks of a copied file where the filesystem can do it",
			clone: func(_, destination string) error { return os.WriteFile(destination, []byte("shared"), 0o600) },
			want:  "shared",
		},
		{
			name:  "copy the bytes when the filesystem cannot share blocks",
			clone: func(string, string) error { return errCloneUnsupported },
			want:  "source",
		},
	} {
		t.Run("Should "+testCase.name, func(t *testing.T) {
			t.Parallel()
			fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
			fixture.service.cloneFile = testCase.clone
			targetRoot := t.TempDir()
			if err := os.WriteFile(filepath.Join(fixture.workspace.Root, "tool"), []byte("source"), 0o700); err != nil {
				t.Fatalf("write bootstrap source: %v", err)
			}
			if err := fixture.service.copyBootstrapFile(fixture.workspace.Root, targetRoot, "tool"); err != nil {
				t.Fatalf("copyBootstrapFile() error = %v", err)
			}
			target := filepath.Join(targetRoot, "tool")
			contents, err := os.ReadFile(target)
			if err != nil || string(contents) != testCase.want {
				t.Fatalf("copied content = %q, %v, want %q", contents, err, testCase.want)
			}
			info, err := os.Stat(target)
			if err != nil || info.Mode().Perm() != 0o700 {
				t.Fatalf("copied mode = %v, %v, want the source mode", info, err)
			}
		})
	}

	for _, explicit := range []bool{false, true} {
		t.Run(fmt.Sprintf(
			"Should create a worktree beside registered folders that do not resolve with an explicit path %t", explicit,
		), func(t *testing.T) {
			t.Parallel()
			fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
			loop := filepath.Join(t.TempDir(), "loop")
			if err := os.Symlink(loop, loop); err != nil {
				t.Fatalf("create unreadable folder: %v", err)
			}
			foreign := Workspace{ID: "ws-foreign", Name: "Foreign", Root: filepath.Join(loop, "project")}
			WithWorkspaceResolver(staticWorkspaceResolver{workspaces: map[string]Workspace{
				fixture.workspace.ID: fixture.workspace, foreign.ID: foreign,
			}})(fixture.service)
			now := time.Date(2026, 8, 12, 11, 0, 0, 0, time.UTC)
			if err := fixture.store.Insert(t.Context(), Worktree{
				ID: "wt-foreign", WorkspaceID: foreign.ID, Name: "foreign", Path: filepath.Join(loop, "worktree"),
				State: StateReady, Origin: OriginManual, SetupState: SetupNone, CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				t.Fatalf("seed foreign worktree: %v", err)
			}
			options := CreateOptions{ProfileID: testWorktreeProfileID, Name: "Beside Unreadable"}
			if explicit {
				options.Path = filepath.Join(t.TempDir(), "explicit")
			}
			item, err := fixture.service.Create(t.Context(), fixture.workspace.ID, options)
			if err != nil || item.State != StateReady {
				t.Fatalf("Create(unreadable foreign folder) = %#v, %v, want a ready worktree", item, err)
			}
		})
	}

	t.Run("Should cancel only a pending creation and unwind recorded artifacts", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		events := &recordingEventSink{}
		fixture.service.events = events
		target := filepath.Join(fixture.worktreesRoot, "cancel")
		if err := os.MkdirAll(target, 0o700); err != nil {
			t.Fatalf("create pending target: %v", err)
		}
		now := time.Date(2026, 8, 12, 11, 0, 0, 0, time.UTC)
		pending := Worktree{
			ID: "wt-cancel", WorkspaceID: fixture.workspace.ID, Name: "cancel", Branch: "cancel",
			Path: target, GitDir: fixture.adminGitDir, State: StatePending, PendingPhase: PhaseCheckout,
			Origin: OriginManual, SetupState: SetupNone, CreatedBranch: true, CreatedHead: "created-head",
			CreatedAt: now, UpdatedAt: now,
		}
		if err := fixture.store.Insert(t.Context(), pending); err != nil {
			t.Fatalf("seed pending worktree: %v", err)
		}
		if err := fixture.service.CancelCreate(t.Context(), fixture.workspace.ID, pending.Name); err != nil {
			t.Fatalf("CancelCreate() error = %v", err)
		}
		if _, err := fixture.store.Get(
			t.Context(),
			fixture.workspace.ID,
			pending.ID,
		); !errors.Is(
			err,
			ErrNotFound,
		) {
			t.Fatalf("Get(canceled) error = %v, want ErrNotFound", err)
		}
		if got := events.count(EventCreationCanceled); got != 1 {
			t.Fatalf("creation canceled events = %d, want one", got)
		}
		ready := pending
		ready.ID, ready.Name, ready.Path, ready.State = "wt-ready", "ready", filepath.Join(
			fixture.worktreesRoot,
			"ready",
		), StateReady
		if err := fixture.store.Insert(t.Context(), ready); err != nil {
			t.Fatalf("seed ready worktree: %v", err)
		}
		if err := fixture.service.CancelCreate(
			t.Context(),
			fixture.workspace.ID,
			ready.ID,
		); !errors.Is(
			err,
			ErrNotPending,
		) {
			t.Fatalf("CancelCreate(ready) error = %v, want ErrNotPending", err)
		}
		if err := fixture.service.CancelCreate(
			t.Context(),
			"ws-other",
			ready.ID,
		); !errors.Is(
			err,
			ErrNotFound,
		) {
			t.Fatalf("CancelCreate(cross-workspace) error = %v, want ErrNotFound", err)
		}
	})

	for _, tc := range []struct {
		name         string
		successReads int
	}{
		{name: "on the initial read", successReads: 0},
		{name: "on the locked reread", successReads: 1},
	} {
		t.Run("Should preserve store errors "+tc.name+" during creation cancellation", func(t *testing.T) {
			t.Parallel()
			fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
			now := time.Date(2026, 8, 15, 12, 0, 0, 0, time.UTC)
			pending := Worktree{
				ID: "wt-pending", WorkspaceID: fixture.workspace.ID, Name: "pending", Branch: "pending",
				Path: filepath.Join(fixture.worktreesRoot, "pending"), GitDir: fixture.adminGitDir,
				State: StatePending, PendingPhase: PhaseCheckout, Origin: OriginManual,
				SetupState: SetupNone, CreatedAt: now, UpdatedAt: now,
			}
			if err := fixture.store.Insert(t.Context(), pending); err != nil {
				t.Fatalf("seed pending worktree: %v", err)
			}
			storeErr := errors.New("read unavailable")
			fixture.service.store = &getErrorWorktreeStore{
				memoryWorktreeStore: fixture.store,
				err:                 storeErr,
				successReads:        tc.successReads,
			}

			err := fixture.service.CancelCreate(t.Context(), fixture.workspace.ID, pending.Name)
			if !errors.Is(err, storeErr) || errors.Is(err, ErrNotFound) {
				t.Fatalf("CancelCreate() error = %v, want wrapped store error", err)
			}
		})
	}

	t.Run("Should select a platform shell and preserve the command as one argument", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			platform, configured, shell string
			args                        []string
		}{
			{"windows", "", "powershell.exe", []string{"-NoProfile", "-NonInteractive", "-Command", "tool 'two words'"}},
			{"darwin", "/bin/zsh", "/bin/zsh", []string{"-c", "tool 'two words'"}},
			{"linux", "", "/bin/sh", []string{"-c", "tool 'two words'"}},
		} {
			t.Run("Should preserve the command on "+tc.platform, func(t *testing.T) {
				t.Parallel()
				shell, args := bootstrapShell(tc.platform, tc.configured, "tool 'two words'")
				if shell != tc.shell || !slices.Equal(args, tc.args) {
					t.Fatalf("shell on %s = %q %q", tc.platform, shell, args)
				}
			})
		}
	})
	t.Run(
		"Should allowlist setup environment and report timeout without exposing unrelated values",
		func(t *testing.T) {
			t.Parallel()
			workspace := Workspace{ID: "ws-setup", Root: t.TempDir()}
			item := Worktree{ID: "wt-setup", Path: t.TempDir(), Branch: "feature/setup"}
			got := setupEnvironment([]string{
				"PATH=/bin", "HOME=/operator", "LANG=en_US.UTF-8", "LC_ALL=C", "TMPDIR=/tmp",
				"REQUESTS_CA_BUNDLE=/ca", "NODE_EXTRA_CA_CERTS=/ca", "SSL_CERT_FILE=/ca", "SSL_CERT_DIR=/certs",
				"SHELL=/bad", "GIT_TOKEN=secret", "CLAIM_TOKEN=secret", "UNRELATED=value",
			}, workspace, item, "/bin/sh")
			joined := strings.Join(got, "\n")
			for _, required := range []string{
				"PATH=/bin", "HOME=/operator", "LANG=en_US.UTF-8", "LC_ALL=C", "TMPDIR=/tmp",
				"REQUESTS_CA_BUNDLE=/ca", "NODE_EXTRA_CA_CERTS=/ca", "SSL_CERT_FILE=/ca", "SSL_CERT_DIR=/certs",
				"SHELL=/bin/sh", "COMPOZY_WORKSPACE_ROOT=" + workspace.Root,
				"COMPOZY_WORKTREE_PATH=" + item.Path, "COMPOZY_WORKTREE_ID=wt-setup",
				"COMPOZY_WORKTREE_BRANCH=feature/setup",
			} {
				if !strings.Contains(joined, required) {
					t.Fatalf("setup environment = %#v, missing %q", got, required)
				}
			}
			if strings.Contains(joined, "GIT_TOKEN") || strings.Contains(joined, "CLAIM_TOKEN") ||
				strings.Contains(joined, "UNRELATED") {
				t.Fatalf("setup environment leaked unrelated values: %#v", got)
			}

			worktreesConfig := config.DefaultWorktreesConfig()
			worktreesConfig.SetupCommand = "printf timed-out >&2; sleep 5"
			worktreesConfig.SetupTimeout = 30 * time.Millisecond
			service := NewService(
				newMemoryWorktreeStore(),
				&recordingGitRunner{},
				WithConfig(worktreesConfig, t.TempDir()),
			)
			state, detail := service.runSetup(t.Context(), workspace, item, true)
			if state != SetupFailed || detail == "" || !strings.Contains(detail, context.DeadlineExceeded.Error()) {
				t.Fatalf("runSetup(timeout) = (%q, %q), want readable failed timeout", state, detail)
			}
		},
	)

	t.Run("Should let a setup command clean up when it reaches its limit", func(t *testing.T) {
		t.Parallel()
		item := Worktree{ID: "wt-setup-stop", Path: t.TempDir(), Branch: "feature/setup-stop"}
		settings := config.DefaultWorktreesConfig()
		settings.SetupCommand = "trap 'rm -f setup.lock; exit 1' TERM; : >setup.lock; while :; do sleep 0.1; done"
		settings.SetupTimeout = time.Second
		service := NewService(
			newMemoryWorktreeStore(), &recordingGitRunner{}, WithConfig(settings, t.TempDir()),
		)
		service.getenv = func(string) string { return defaultPOSIXShell }
		state, detail := service.runSetup(
			t.Context(), Workspace{ID: "ws-setup-stop", Root: t.TempDir()}, item, true,
		)
		if state != SetupFailed || !strings.Contains(detail, context.DeadlineExceeded.Error()) {
			t.Fatalf("runSetup(limit) = (%q, %q), want a failed setup that names the deadline", state, detail)
		}
		if _, err := os.Stat(filepath.Join(item.Path, "setup.lock")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(setup lock) error = %v, want the command to remove it", err)
		}
	})

	t.Run("Should reject explicit paths that overlap workspace or live worktree roots", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		if _, err := fixture.service.Create(t.Context(), fixture.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Inside", Path: filepath.Join(fixture.workspace.Root, "nested"),
		}); !errors.Is(err, ErrPathExists) {
			t.Fatalf("Create(overlapping workspace) error = %v, want ErrPathExists", err)
		}
		now := time.Date(2026, 8, 12, 11, 0, 0, 0, time.UTC)
		existingPath := filepath.Join(fixture.worktreesRoot, "existing")
		if err := fixture.store.Insert(t.Context(), Worktree{
			ID: "wt-existing-path", WorkspaceID: fixture.workspace.ID, Name: "existing-path",
			Path: existingPath, State: StateReady, Origin: OriginManual, SetupState: SetupNone,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatalf("seed live path: %v", err)
		}
		if _, err := fixture.service.Create(t.Context(), fixture.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Overlap", Path: filepath.Join(existingPath, "nested"),
		}); !errors.Is(err, ErrPathExists) {
			t.Fatalf("Create(overlapping worktree) error = %v, want ErrPathExists", err)
		}
		if _, err := fixture.service.Create(t.Context(), fixture.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Ancestor", Path: filepath.Dir(existingPath),
		}); !errors.Is(err, ErrPathExists) {
			t.Fatalf("Create(ancestor of worktree) error = %v, want ErrPathExists", err)
		}

		otherWorkspace := Workspace{ID: "ws-other", Name: "Other", Root: t.TempDir()}
		otherPath := filepath.Join(fixture.worktreesRoot, "other-existing")
		if err := fixture.store.Insert(t.Context(), Worktree{
			ID: "wt-other-path", WorkspaceID: otherWorkspace.ID, Name: "other-path",
			Path: otherPath, State: StateReady, Origin: OriginManual, SetupState: SetupNone,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatalf("seed other-workspace path: %v", err)
		}
		fixture.service.resolver = staticWorkspaceResolver{workspaces: map[string]Workspace{
			fixture.workspace.ID: fixture.workspace,
			otherWorkspace.ID:    otherWorkspace,
		}}
		if _, err := fixture.service.Create(t.Context(), fixture.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Cross Workspace", Path: filepath.Join(otherPath, "nested"),
		}); !errors.Is(err, ErrPathExists) {
			t.Fatalf("Create(cross-workspace overlap) error = %v, want ErrPathExists", err)
		}
	})

	t.Run("Should revalidate canonical containment between Git mutations", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		baseRun := fixture.runner.run
		inserted := false
		fixture.runner.run = func(call gitInvocation) gitResponse {
			if !inserted && strings.HasPrefix(strings.Join(call.args, " "), "branch race-revalidation ") {
				inserted = true
				now := time.Date(2026, 8, 12, 11, 0, 0, 0, time.UTC)
				candidate := filepath.Join(fixture.worktreesRoot, "create-workspace", "race-revalidation")
				if err := fixture.store.Insert(t.Context(), Worktree{
					ID: "wt-racing-path", WorkspaceID: fixture.workspace.ID, Name: "racing-path",
					Path: filepath.Dir(candidate), State: StateReady, Origin: OriginManual,
					SetupState: SetupNone, CreatedAt: now, UpdatedAt: now,
				}); err != nil {
					t.Fatalf("seed racing path: %v", err)
				}
			}
			return baseRun(call)
		}
		_, err := fixture.service.Create(
			t.Context(), fixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Race Revalidation"},
		)
		if !errors.Is(err, ErrPathExists) {
			t.Fatalf("Create(racing containment) error = %v, want ErrPathExists", err)
		}
		if containsCommandPrefix(invocationCommands(fixture.runner.invocations()), "worktree add ") {
			t.Fatal("checkout mutation ran after containment changed")
		}
	})

	t.Run("Should preserve derived-path provenance when the configured root symlink changes", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		safeRoot := t.TempDir()
		otherRoot := t.TempDir()
		rootLink := filepath.Join(t.TempDir(), "worktrees-root")
		if err := os.Symlink(safeRoot, rootLink); err != nil {
			t.Fatalf("Symlink(safe root) error = %v", err)
		}
		item := Worktree{
			ID: "wt-derived-provenance", WorkspaceID: fixture.workspace.ID,
			Path: filepath.Join(safeRoot, "workspace", "derived"),
		}
		if err := os.Remove(rootLink); err != nil {
			t.Fatalf("Remove(root symlink) error = %v", err)
		}
		if err := os.Symlink(otherRoot, rootLink); err != nil {
			t.Fatalf("Symlink(replaced root) error = %v", err)
		}
		if err := fixture.service.revalidateMutationPath(
			t.Context(), fixture.workspace, item, rootLink, false,
		); !errors.Is(err, ErrConfigInvalid) {
			t.Fatalf("revalidateMutationPath(derived escape) error = %v, want ErrConfigInvalid", err)
		}
	})

	t.Run("Should reject a bootstrap destination parent symlink that escapes the worktree", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		sourceRoot := t.TempDir()
		targetRoot := t.TempDir()
		outside := t.TempDir()
		if err := os.MkdirAll(filepath.Join(sourceRoot, "nested"), 0o700); err != nil {
			t.Fatalf("MkdirAll(source nested) error = %v", err)
		}
		if err := os.WriteFile(filepath.Join(sourceRoot, "nested", "secret.env"), []byte("safe\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(source) error = %v", err)
		}
		if err := os.Symlink(outside, filepath.Join(targetRoot, "nested")); err != nil {
			t.Fatalf("Symlink(destination escape) error = %v", err)
		}
		if err := fixture.service.copyBootstrapFile(
			sourceRoot, targetRoot, filepath.Join("nested", "secret.env"),
		); !errors.Is(err, ErrConfigInvalid) {
			t.Fatalf("copyBootstrapFile(symlink escape) error = %v, want ErrConfigInvalid", err)
		}
		if _, err := os.Stat(filepath.Join(outside, "secret.env")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("outside destination stat error = %v, want no copied file", err)
		}
	})

	t.Run("Should redact setup and Git diagnostics at the worktree boundary", func(t *testing.T) {
		t.Parallel()
		const secret = "bound-worktree-secret-123456"
		cleanup := diagnostics.RegisterRequiredSecret(secret)
		t.Cleanup(cleanup)
		workspace := Workspace{ID: "ws-redaction", Root: t.TempDir()}
		item := Worktree{ID: "wt-redaction", Path: t.TempDir(), Branch: "feature/redaction"}
		settings := config.DefaultWorktreesConfig()
		settings.SetupCommand = "printf 'token=" + secret + "' >&2; exit 1"
		service := NewService(newMemoryWorktreeStore(), &recordingGitRunner{}, WithConfig(settings, t.TempDir()))
		service.getenv = func(string) string { return "/bin/sh" }
		service.environ = func() []string {
			return []string{"PATH=/bin", "BOUND_SECRET=" + secret, "CLAIM_TOKEN=compozy_claim_" + secret}
		}
		state, detail := service.runSetup(t.Context(), workspace, item, true)
		if state != SetupFailed || strings.Contains(detail, secret) || !strings.Contains(detail, "[REDACTED]") {
			t.Fatalf("runSetup(secret) = (%q, %q), want redacted failure", state, detail)
		}
		for _, entry := range setupEnvironment(service.environ(), workspace, item, "/bin/sh") {
			if strings.Contains(entry, secret) {
				t.Fatalf("setup environment leaked registered secret: %q", entry)
			}
		}
		gitErr := gitCommandError([]string{"status"}, "token="+secret, errors.New("exit 1"))
		if strings.Contains(gitErr.Error(), secret) || !strings.Contains(gitErr.Error(), "[REDACTED]") {
			t.Fatalf("git diagnostic = %q, want redacted", gitErr)
		}
		refusalErr := refusal(ErrDeniedByHook, "token="+secret)
		if strings.Contains(refusalErr.Error(), secret) || !strings.Contains(refusalErr.Error(), "[REDACTED]") {
			t.Fatalf("refusal diagnostic = %q, want redacted", refusalErr)
		}
		requestType := reflect.TypeFor[RunWorktreeRequest]()
		for field := range requestType.Fields() {
			fieldName := strings.ToLower(field.Name)
			if strings.Contains(fieldName, "claim") || strings.Contains(fieldName, "token") ||
				strings.Contains(fieldName, "secret") {
				t.Fatalf("RunWorktreeRequest exposes secret-bearing field %q", field.Name)
			}
		}
	})

	t.Run("Should reject an unwritable placement parent before mutating Git", func(t *testing.T) {
		t.Parallel()
		fixture := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		blockedRoot := filepath.Join(t.TempDir(), "blocked")
		if err := os.WriteFile(blockedRoot, []byte("not a directory"), 0o600); err != nil {
			t.Fatalf("WriteFile(%q) error = %v", blockedRoot, err)
		}
		fixture.service.Reconfigure(config.DefaultWorktreesConfig(), blockedRoot)

		_, err := fixture.service.Create(t.Context(), fixture.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "blocked",
		})
		if !errors.Is(err, ErrConfigInvalid) {
			t.Fatalf("Create() error = %v, want ErrConfigInvalid", err)
		}
		got, getErr := fixture.store.Get(t.Context(), fixture.workspace.ID, "blocked")
		if !errors.Is(getErr, ErrNotFound) || got != nil {
			t.Fatalf("registry row = %#v, want rollback deletion", got)
		}
		for _, call := range fixture.runner.invocations() {
			if len(call.args) > 0 && (call.args[0] == "branch" || call.args[0] == "worktree") {
				t.Fatalf("mutating Git call = %#v, want none", call.args)
			}
		}
	})
}

type blockingCreatedEventSink struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func newBlockingCreatedEventSink() *blockingCreatedEventSink {
	return &blockingCreatedEventSink{entered: make(chan struct{}), release: make(chan struct{})}
}

func (s *blockingCreatedEventSink) PublishWorktreeEvent(_ context.Context, event LifecycleEvent) error {
	if event.Name == EventCreated {
		s.once.Do(func() { close(s.entered) })
		<-s.release
	}
	return nil
}

type insertErrorWorktreeStore struct {
	*memoryWorktreeStore
	err error
}

func (s *insertErrorWorktreeStore) Insert(context.Context, Worktree) error {
	return s.err
}

func invocationCommands(calls []gitInvocation) []string {
	commands := make([]string, 0, len(calls))
	for _, call := range calls {
		commands = append(commands, strings.Join(call.args, " "))
	}
	return commands
}

func containsCommandPrefix(commands []string, prefix string) bool {
	for _, command := range commands {
		if strings.HasPrefix(command, prefix) {
			return true
		}
	}
	return false
}

func TestCloneCheckoutChoice(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"disabled", "unsupported_platform", "unsupported_filesystem", "donor_unavailable", "sparse_checkout", "object_format", "line_endings"} {
		t.Run("Should preserve plain Git for "+reason, func(t *testing.T) {
			t.Parallel()
			if runtime.GOOS != "darwin" && runtime.GOOS != "linux" && reason != "disabled" &&
				reason != "unsupported_platform" {
				t.Skip("platform always uses Git")
			}
			settings := config.DefaultWorktreesConfig()
			if reason == "disabled" {
				settings.CloneCheckouts = false
			}
			f := newCreateTestFixture(t, settings)
			if err := os.WriteFile(
				filepath.Join(f.commonDir, "HEAD"),
				[]byte("ref: refs/heads/main\n"),
				0o600,
			); err != nil {
				t.Fatal(err)
			}
			previous := f.runner.run
			f.runner.run = func(call gitInvocation) gitResponse {
				command := strings.Join(call.args, " ")
				switch command {
				case "rev-parse --show-toplevel":
					if reason == "donor_unavailable" {
						return gitResponse{err: os.ErrNotExist}
					}
					return gitResponse{stdout: []byte(f.workspace.Root)}
				case "config --bool core.sparseCheckout":
					value := "false"
					if reason == "sparse_checkout" {
						value = "true"
					}
					return gitResponse{stdout: []byte(value)}
				case "rev-parse --show-object-format":
					value := "sha1"
					if reason == "object_format" {
						value = "sha256"
					}
					return gitResponse{stdout: []byte(value)}
				case "config --bool core.autocrlf":
					value := "false"
					if reason == "line_endings" {
						value = "true"
					}
					return gitResponse{stdout: []byte(value)}
				case "config --get core.eol":
					return gitResponse{}
				}
				return previous(call)
			}
			f.service.cloneFile = func(string, string) error {
				if reason == "unsupported_platform" {
					return errCloneUnsupported
				}
				return os.ErrPermission
			}
			donor := f.workspace.Root
			item := Worktree{ID: "wt-choice", Path: filepath.Join(f.worktreesRoot, "choice"), Branch: "choice"}
			choice, err := f.service.chooseClone(t.Context(), f.workspace, f.commonDir, item, donor)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.service.addCheckout(t.Context(), f.workspace, item, choice); err != nil {
				t.Fatal(err)
			}
			commands := invocationCommands(f.runner.invocations())
			addCount := 0
			for _, call := range f.runner.invocations() {
				if len(call.args) >= 2 && call.args[0] == "worktree" && call.args[1] == "add" {
					addCount++
				}
				for _, forbidden := range []string{"read-tree", "reset", "--no-checkout"} {
					if slices.Contains(call.args, forbidden) {
						t.Fatalf("unexpected command: %v", call.args)
					}
				}
			}
			if addCount != 1 {
				t.Fatalf("worktree add count = %d", addCount)
			}
			if !slices.Contains(commands, "worktree add "+item.Path+" choice") {
				t.Fatalf("commands=%v", commands)
			}
			requireCheckoutEvent(t, f.logs, item.ID, "git", reason)
			if containsCommandPrefix(commands, "rev-list ") ||
				containsCommandPrefix(commands, "rev-parse --verify refs/heads/") ||
				containsCommandPrefix(commands, f.pinnedCommand("worktree list")) {
				t.Fatalf("supplied donor started a search: %v", commands)
			}
		})
	}
	for _, tc := range []struct {
		name   string
		reason string
		setup  func(*donorFixture)
	}{
		{"six changed files", "donor_distant", func(d *donorFixture) { d.diffs[donorID(1)] = gitResponse{stdout: []byte(strings.Repeat("b\x00", 6))} }},
		{"five changed files and a failed probe", "unsupported_filesystem", func(d *donorFixture) {
			d.diffs[donorID(1)] = gitResponse{stdout: []byte(strings.Repeat("b\x00", 5))}
			d.failures[d.paths[0]] = syscall.EIO
		}},
		{"an empty list", "donor_unavailable", func(d *donorFixture) { d.list = gitResponse{} }},
		{"a failed list", "donor_unavailable", func(d *donorFixture) { d.list.err = syscall.EIO }},
		{"an incomplete list", "donor_unavailable", func(d *donorFixture) { d.list.stdout = []byte("worktree /truncated") }},
		{"a missing target date", "donor_unavailable", func(d *donorFixture) { d.dates = donorID(1) + " 101\n" }},
		{"a partial diff", "donor_unavailable", func(d *donorFixture) { d.diffs[donorID(1)] = gitResponse{stdout: []byte("bad")} }},
		{"a failed diff", "donor_unavailable", func(d *donorFixture) { d.diffs[donorID(1)] = gitResponse{err: syscall.EIO} }},
		{"a partial tree", "donor_unavailable", func(d *donorFixture) { d.tree.stdout = []byte("bad") }},
	} {
		t.Run("Should use plain Git for "+tc.name, func(t *testing.T) {
			t.Parallel()
			d := newDonorFixture(t, 1)
			tc.setup(d)
			choice := d.choose(t)
			if choice.Reason != tc.reason || (len(d.attempts) == 1) != (tc.reason == "unsupported_filesystem") {
				t.Fatalf("choice=%+v probes=%v", choice, d.attempts)
			}
			if err := d.service.addCheckout(t.Context(), d.workspace, *d.item, choice); err != nil {
				t.Fatal(err)
			}
			var adds []string
			for _, command := range invocationCommands(d.runner.invocations()) {
				if strings.HasPrefix(command, "worktree add ") {
					adds = append(adds, command)
				}
			}
			if !slices.Equal(adds, []string{"worktree add " + d.item.Path + " choice"}) {
				t.Fatalf("adds=%v", adds)
			}
			requireCheckoutEvent(t, d.logs, d.item.ID, "git", tc.reason)
		})
	}
	t.Run("Should reject an expired budget before invoking a runner", func(t *testing.T) {
		t.Parallel()
		f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
		ctx, cancel := context.WithDeadline(t.Context(), time.Unix(1, 0))
		defer cancel()
		_, _, err := f.service.checkoutCommand(ctx, f.workspace.Root, false, "status")
		if !errors.Is(err, context.DeadlineExceeded) || len(f.runner.invocations()) != 0 {
			t.Fatalf("err=%v calls=%v", err, f.runner.invocations())
		}
	})
}

type cloneCommandRunner struct {
	*RealGitRunner
	before func(context.Context, string, []string) error
}

func (r *cloneCommandRunner) RunWithTimeout(
	ctx context.Context,
	dir string,
	timeout time.Duration,
	args ...string,
) ([]byte, []byte, error) {
	if r.before != nil {
		if err := r.before(ctx, dir, args); err != nil {
			return nil, nil, err
		}
	}
	return r.RealGitRunner.RunWithTimeout(ctx, dir, timeout, args...)
}

func TestCloneCheckoutErrors(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve an existing probe directory", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		item := Worktree{ID: "existing", Path: filepath.Join(root, "checkout")}
		probe := filepath.Join(root, ".compozy-clone-probe-"+item.ID)
		if err := os.Mkdir(probe, 0o700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(probe, "preserved")
		const content = "existing probe content"
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		search := donorSearch{service: &Service{}, item: &item}
		if _, err := search.probeClone(root, 0, false); !errors.Is(err, os.ErrExist) {
			t.Fatalf("probe error = %v, want file exists", err)
		}
		raw, err := os.ReadFile(file)
		if err != nil || string(raw) != content {
			t.Fatalf("probe content = %q, error = %v", raw, err)
		}
	})
	for _, scenario := range []string{"reset", "budget", "killed_budget", "parent", "index_version"} {
		t.Run("Should handle clone "+scenario, func(t *testing.T) {
			t.Parallel()
			if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
				t.Skip("clone path requires Unix")
			}
			f := newMoveFixture(t)
			settings := config.DefaultWorktreesConfig()
			if scenario == "budget" {
				settings.CheckoutTimeout = 2 * time.Second
			}
			if scenario == "killed_budget" {
				settings.CheckoutTimeout = 10 * time.Second
			}
			runner := &cloneCommandRunner{RealGitRunner: f.runner}
			logs := &lockedLogBuffer{}
			service := f.service(runner, settings, WithLogger(slog.New(slog.NewJSONHandler(logs, nil))))
			ctx := t.Context()
			if scenario == "parent" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 2*time.Second)
				defer cancel()
			}
			resetErr := errors.New("reset failure")
			runner.before = func(commandCtx context.Context, dir string, args []string) error {
				if len(args) > 0 && args[0] == "reset" && scenario == "killed_budget" {
					<-commandCtx.Done()
					return errors.New("signal: killed")
				}
				if len(args) > 0 && args[0] == "reset" && scenario == "reset" {
					return resetErr
				}
				if slices.Contains(args, "read-tree") && scenario == "index_version" {
					_, _, err := f.runner.Run(commandCtx, dir, "read-tree", "HEAD")
					if err != nil {
						return err
					}
					path, _, err := f.runner.Run(commandCtx, dir, "rev-parse", "--git-path", "index")
					if err != nil {
						return err
					}
					index := strings.TrimSpace(string(path))
					raw, err := os.ReadFile(index)
					if err != nil {
						return err
					}
					binary.BigEndian.PutUint32(raw[4:], 3)
					sealIndex(raw)
					if err := os.WriteFile(index, raw, 0o600); err != nil {
						return err
					}
					return errCloneTestIndexWritten
				}
				return nil
			}
			// The wrapper changes the version after read-tree, while retaining command success.
			service.cloneFile = func(src, dst string) error {
				if filepath.Base(dst) != "probe" && (scenario == "budget" || scenario == "parent") {
					if deadline, ok := ctx.Deadline(); ok && scenario == "parent" {
						timer := time.NewTimer(time.Until(deadline))
						defer timer.Stop()
						<-timer.C
					} else {
						timer := time.NewTimer(settings.CheckoutTimeout)
						defer timer.Stop()
						<-timer.C
					}
				}
				raw, err := os.ReadFile(src)
				if err != nil {
					return err
				}
				return os.WriteFile(dst, raw, 0o600)
			}
			if scenario == "index_version" {
				service.runner = &cloneVersionRunner{cloneCommandRunner: runner}
			}
			_, err := service.Create(
				ctx,
				f.ws.ID,
				CreateOptions{ProfileID: testWorktreeProfileID, Name: "CloneError", DonorPath: f.target},
			)
			switch scenario {
			case "reset":
				if !errors.Is(err, resetErr) {
					t.Fatalf("error=%v", err)
				}
			case "budget", "killed_budget":
				if err == nil || !strings.Contains(err.Error(), "worktrees.checkout_timeout") {
					t.Fatalf("error=%v", err)
				}
				if scenario == "killed_budget" &&
					(!errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "signal: killed")) {
					t.Fatalf("killed command lost its timeout cause: %v", err)
				}
			case "parent":
				if !errors.Is(err, context.DeadlineExceeded) ||
					strings.Contains(err.Error(), "worktrees.checkout_timeout") {
					t.Fatalf("error=%v", err)
				}
			case "index_version":
				if err != nil || !strings.Contains(logs.String(), `"reason":"index_version"`) {
					t.Fatalf("error=%v logs=%s", err, logs.String())
				}
			}
		})
	}
}

var errCloneTestIndexWritten = errors.New("test index written")

type cloneVersionRunner struct{ *cloneCommandRunner }

func (r *cloneVersionRunner) RunWithTimeout(
	ctx context.Context,
	dir string,
	timeout time.Duration,
	args ...string,
) ([]byte, []byte, error) {
	out, stderr, err := r.cloneCommandRunner.RunWithTimeout(ctx, dir, timeout, args...)
	if errors.Is(err, errCloneTestIndexWritten) {
		err = nil
	}
	return out, stderr, err
}

type checkoutEvent struct {
	Level    string
	Msg      string
	ID       string `json:"worktree_id"`
	Method   string
	Reason   string
	Donor    string
	Changed  *int   `json:"donor_changed_files"`
	Cloned   *int   `json:"cloned_files"`
	Git      *int   `json:"git_files"`
	Duration *int64 `json:"duration_ms"`
}

func requireCheckoutEvent(t *testing.T, logs *lockedLogBuffer, id, method, reason string) checkoutEvent {
	t.Helper()
	var events []checkoutEvent
	for line := range strings.SplitSeq(strings.TrimSpace(logs.String()), "\n") {
		var event checkoutEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		if event.Msg == "worktree checkout ready" && event.ID == id {
			events = append(events, event)
		}
	}
	if len(events) != 1 {
		t.Fatalf("got %d checkout events for %s: %s", len(events), id, logs.String())
	}
	e := events[0]
	if e.Level != "INFO" || e.Duration == nil || *e.Duration < 0 || e.Method != method || e.Reason != reason {
		t.Fatalf("want method=%s reason=%s: %s", method, reason, logs.String())
	}
	if method == "git" {
		if e.Donor != "" || e.Changed != nil || e.Cloned != nil || e.Git != nil {
			t.Fatalf("unexpected clone details: %s", logs.String())
		}
	} else if e.Cloned == nil || *e.Cloned <= 0 || e.Git == nil || *e.Git < 0 ||
		(e.Donor != "caller" && e.Donor != "nearest") || (e.Changed != nil) != (e.Donor == "nearest") {
		t.Fatalf("invalid clone event: %s", logs.String())
	}
	return e
}

type donorFixture struct {
	*createTestFixture
	item        *Worktree
	target      string
	paths       []string
	dates       string
	list, tree  gitResponse
	diffs       map[string]gitResponse
	failures    map[string]error
	attempts    []string
	invalidRoot string
}

func donorID(n int) string { return fmt.Sprintf("%040x", n+1) }

func newDonorFixture(t *testing.T, commits ...int) *donorFixture {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("donor selection requires macOS or Linux")
	}
	f := newCreateTestFixture(t, config.DefaultWorktreesConfig())
	d := &donorFixture{
		createTestFixture: f, target: donorID(0), dates: donorID(0) + " 100\n",
		item:  &Worktree{ID: "wt-choice", Path: filepath.Join(f.worktreesRoot, "choice"), Branch: "choice"},
		tree:  gitResponse{stdout: []byte(strings.Repeat("a\x00", 10))},
		diffs: make(map[string]gitResponse), failures: make(map[string]error),
	}
	for i, n := range commits {
		path := t.TempDir()
		d.paths = append(d.paths, path)
		if err := os.WriteFile(filepath.Join(path, ".git"), []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
		id := donorID(n)
		d.list.stdout = fmt.Appendf(d.list.stdout, "worktree %s\x00HEAD %s\x00detached\x00\x00", path, id)
		if n != 0 && !slices.Contains(commits[:i], n) {
			d.dates += fmt.Sprintf("%s %d\n", id, 100+n)
		}
	}
	previous := f.runner.run
	f.runner.run = func(call gitInvocation) gitResponse {
		command := strings.Join(call.args, " ")
		switch {
		case command == "config --bool core.sparseCheckout" || command == "config --bool core.autocrlf" || command == "config --get core.eol":
			return gitResponse{err: gitExitCodeError(1)}
		case command == "rev-parse --show-object-format":
			return gitResponse{stdout: []byte("sha1\n")}
		case command == "rev-parse --verify refs/heads/choice^{commit}":
			return gitResponse{stdout: []byte(d.target + "\n")}
		case command == f.pinnedCommand("worktree list --porcelain -z"):
			return d.list
		case command == "rev-parse --show-toplevel":
			if call.dir == d.invalidRoot {
				return gitResponse{err: os.ErrPermission}
			}
			return gitResponse{stdout: []byte(call.dir + "\n")}
		case strings.HasPrefix(command, "rev-list --no-walk=unsorted --ignore-missing --no-commit-header --format=%H %ct "+d.target+" "):
			return gitResponse{stdout: []byte(d.dates)}
		case command == "ls-tree -r --name-only -z "+d.target:
			return d.tree
		case strings.HasPrefix(command, "diff-tree -r --no-renames --name-only --no-commit-id -z "+d.target+" "):
			return d.diffs[call.args[len(call.args)-1]]
		default:
			return previous(call)
		}
	}
	f.service.cloneFile = func(src, _ string) error {
		path := filepath.Dir(src)
		d.attempts = append(d.attempts, path)
		return d.failures[path]
	}
	return d
}

func (d *donorFixture) choose(t *testing.T) cloneChoice {
	t.Helper()
	choice, err := d.service.chooseClone(t.Context(), d.workspace, d.commonDir, *d.item, "")
	if err != nil {
		t.Fatal(err)
	}
	if choice.Reason == "" && (choice.Source != "nearest" || choice.Target != d.target) {
		t.Fatalf("choice = %+v", choice)
	}
	return choice
}

func TestDonorRanking(t *testing.T) {
	t.Parallel()
	t.Run("Should keep eligible checkouts in Git order within each group", func(t *testing.T) {
		t.Parallel()
		id := donorID(1)
		list := []GitWorktree{
			{Path: "bare", HeadSHA: id, Bare: true},
			{Path: "stale", HeadSHA: id, Prunable: true},
			{Path: "partial", HeadSHA: id, Locked: true, LockReason: "initializing"},
			{Path: "keep", HeadSHA: id, Locked: true, LockReason: "editing"},
			{Path: "destination", HeadSHA: id},
			{Path: "missing"},
			{Path: "unborn", HeadSHA: strings.Repeat("0", 40)},
			{Path: "other", HeadSHA: id},
		}
		groups := groupDonors(list, "destination")
		if len(groups) != 1 || groups[0].Commit != id ||
			!slices.Equal(groups[0].Entries, []donorEntry{{"keep", 3}, {"other", 7}}) {
			t.Fatalf("groups = %+v", groups)
		}
	})
	t.Run("Should compare only the eight closest dates and break date ties by list order", func(t *testing.T) {
		t.Parallel()
		d := newDonorFixture(t, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1)
		d.dates = strings.Replace(d.dates, donorID(9)+" 109", donorID(9)+" 92", 1)
		choice := d.choose(t)
		if choice.Donor != d.paths[1] || choice.Changed != 0 {
			t.Fatalf("choice=%+v", choice)
		}
		var compared []string
		var trees, dates int
		for _, call := range d.runner.invocations() {
			switch call.args[0] {
			case "diff-tree":
				compared = append(compared, call.args[len(call.args)-1])
			case "ls-tree":
				trees++
			case "rev-list":
				dates++
			}
		}
		want := []string{donorID(1), donorID(2), donorID(3), donorID(4), donorID(5), donorID(6), donorID(7), donorID(9)}
		if trees != 1 || dates != 1 || !slices.Equal(compared, want) {
			t.Fatalf("compared=%v trees=%d dates=%d", compared, trees, dates)
		}
	})
	t.Run("Should interleave tied commits in Git order and skip a missing date", func(t *testing.T) {
		t.Parallel()
		d := newDonorFixture(t, 3, 2, 1, 2)
		d.dates = strings.Replace(d.dates, donorID(3)+" 103\n", "", 1)
		d.failures[d.paths[1]], d.failures[d.paths[2]] = syscall.EIO, syscall.EIO
		choice := d.choose(t)
		if !slices.Equal(d.attempts, d.paths[1:]) || choice.Donor != d.paths[3] || choice.Changed != 0 {
			t.Fatalf("choice=%+v attempts=%v", choice, d.attempts)
		}
		for _, call := range d.runner.invocations() {
			if call.args[0] == "diff-tree" && slices.Contains(call.args, donorID(3)) {
				t.Fatal("compared commit without a date")
			}
		}
	})
	t.Run("Should find the exact checkout past the Git output limit", func(t *testing.T) {
		t.Parallel()
		d := newDonorFixture(t, 0)
		record := "worktree " + strings.Repeat("x", 1024) + "\x00prunable\x00\x00"
		d.list.stdout = append([]byte(strings.Repeat(record, 1024)), d.list.stdout...)
		if choice := d.choose(t); choice.Donor != d.paths[0] {
			t.Fatalf("choice=%+v", choice)
		}
	})
	t.Run("Should stream the full tree and diff past a NUL at the output limit", func(t *testing.T) {
		t.Parallel()
		d := newDonorFixture(t, 1, 2)
		path := strings.Repeat("a", 1023) + "\x00"
		d.tree.stdout = []byte(strings.Repeat(path, 2400))
		d.diffs[donorID(1)] = gitResponse{stdout: []byte(strings.Repeat(path, 1150))}
		d.diffs[donorID(2)] = gitResponse{stdout: []byte(strings.Repeat(path, 1100))}
		limited, _, err := d.runner.Run(t.Context(), d.workspace.Root, "ls-tree", "-r", "--name-only", "-z", d.target)
		if err != nil || len(limited) != maxGitOutputBytes || limited[len(limited)-1] != 0 {
			t.Fatalf("Run size=%d err=%v", len(limited), err)
		}
		if choice := d.choose(t); choice.Donor != d.paths[1] || choice.Changed != 1100 {
			t.Fatalf("choice=%+v", choice)
		}
	})
}

func TestDonorRetry(t *testing.T) {
	t.Parallel()
	for _, failure := range []string{"probe", "repository", "EXDEV", "ENOTSUP"} {
		t.Run("Should try the next exact checkout after "+failure, func(t *testing.T) {
			t.Parallel()
			d := newDonorFixture(t, 0, 0, 0, 1)
			want := d.paths[1]
			attempts := d.paths[:2]
			switch failure {
			case "probe":
				d.failures[d.paths[0]] = syscall.EIO
			case "repository":
				d.invalidRoot = d.paths[0]
				attempts = d.paths[1:2]
			default:
				d.failures[d.paths[0]] = syscall.EXDEV
				if failure == "ENOTSUP" {
					d.failures[d.paths[0]] = syscall.ENOTSUP
				}
				// A link to the null device supplies a different st_dev without a second writable volume.
				source := filepath.Join(d.paths[2], ".git")
				if err := os.Remove(source); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(os.DevNull, source); err != nil {
					t.Fatal(err)
				}
				want = d.paths[2]
				attempts = []string{d.paths[0], want}
			}
			choice := d.choose(t)
			if choice.Donor != want || !slices.Equal(d.attempts, attempts) {
				t.Fatalf("choice=%+v attempts=%v", choice, d.attempts)
			}
			commands := invocationCommands(d.runner.invocations())
			for _, prefix := range []string{"ls-tree ", "diff-tree ", "rev-list "} {
				if containsCommandPrefix(commands, prefix) {
					t.Fatal(commands)
				}
			}
		})
	}
	t.Run("Should reject a distant commit after closer probes fail", func(t *testing.T) {
		t.Parallel()
		d := newDonorFixture(t, 0, 1, 2)
		d.diffs[donorID(1)] = gitResponse{stdout: []byte("one\x00")}
		d.diffs[donorID(2)] = gitResponse{stdout: []byte(strings.Repeat("a\x00", 9))}
		d.failures[d.paths[0]], d.failures[d.paths[1]] = syscall.EIO, syscall.EIO
		if choice := d.choose(t); choice.Reason != "donor_distant" || !slices.Equal(d.attempts, d.paths[:2]) {
			t.Fatalf("choice=%+v attempts=%v", choice, d.attempts)
		}
	})
}

func TestDonorSelectionContext(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"cancellation", "a new destination", "an unreadable rollback list"} {
		t.Run("Should protect the destination and branch on "+scenario, func(t *testing.T) {
			t.Parallel()
			d := newDonorFixture(t, 0)
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				previous := d.runner.run
				release := make(chan struct{})
				stop := sync.OnceFunc(func() { close(release) })
				defer stop()
				inSearch := false
				d.runner.run = func(call gitInvocation) gitResponse {
					if strings.Join(call.args, " ") == "rev-parse --verify refs/heads/choice^{commit}" {
						inSearch = true
						<-release
					} else if inSearch && scenario == "an unreadable rollback list" && slices.Contains(call.args, "list") {
						return gitResponse{err: syscall.EIO}
					}
					return previous(call)
				}
				done := make(chan error, 1)
				go func() {
					_, err := d.service.Create(
						ctx,
						d.workspace.ID,
						CreateOptions{ID: d.item.ID, ProfileID: testWorktreeProfileID, Name: "choice", BaseRef: "main"},
					)
					done <- err
				}()
				synctest.Wait()
				row, err := d.store.Get(t.Context(), d.workspace.ID, d.item.ID)
				if !inSearch || err != nil || row.PendingPhase != PhaseBranch || row.State != StatePending {
					t.Fatalf("during search: row=%+v err=%v", row, err)
				}
				want := context.Canceled
				if scenario == "a new destination" {
					if err := os.Mkdir(row.Path, 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(row.Path, "keep"), []byte("safe"), 0o600); err != nil {
						t.Fatal(err)
					}
					want = ErrPathExists
				} else {
					cancel()
				}
				stop()
				if err := <-done; !errors.Is(err, want) {
					t.Fatalf("got %v want %v", err, want)
				}
				commands := invocationCommands(d.runner.invocations())
				kept := scenario == "an unreadable rollback list"
				if hasBranchDeletion(commands) == kept || containsCommandPrefix(commands, "worktree add ") ||
					strings.Contains(strings.Join(commands, "\n"), "worktree remove ") {
					t.Fatal(commands)
				}
				current, err := d.store.Get(t.Context(), d.workspace.ID, d.item.ID)
				if kept {
					if err != nil || current.State != StateFailed || current.CreateRollbackError == "" {
						t.Fatalf("row=%+v err=%v", current, err)
					}
				} else if !errors.Is(err, ErrNotFound) {
					t.Fatalf("row=%+v err=%v", current, err)
				}
				if scenario == "a new destination" {
					data, err := os.ReadFile(filepath.Join(row.Path, "keep"))
					if err != nil || string(data) != "safe" {
						t.Fatalf("destination=%q err=%v", data, err)
					}
				}
			})
		})
	}
	for _, slow := range []string{"list", "successful probe"} {
		t.Run("Should preserve the full checkout budget after a late "+slow, func(t *testing.T) {
			t.Parallel()
			d := newDonorFixture(t, 0)
			synctest.Test(t, func(t *testing.T) {
				previous := d.runner.run
				d.runner.run = func(call gitInvocation) gitResponse {
					if slices.Contains(call.args, "list") && slow == "list" {
						<-call.ctx.Done()
					}
					return previous(call)
				}
				if slow == "successful probe" {
					d.service.cloneFile = func(string, string) error {
						<-time.After(6 * time.Second)
						return nil
					}
				}
				start := time.Now()
				choice := d.choose(t)
				if time.Since(start) < 5*time.Second || time.Since(start) > 6*time.Second ||
					choice.Reason != "donor_unavailable" {
					t.Fatalf("elapsed=%v choice=%+v", time.Since(start), choice)
				}
				if err := d.service.addCheckout(t.Context(), d.workspace, *d.item, choice); err != nil {
					t.Fatal(err)
				}
				calls := d.runner.invocations()
				last := calls[len(calls)-1]
				if !slices.Equal(last.args, []string{"worktree", "add", d.item.Path, "choice"}) ||
					last.timeout != d.service.checkoutTimeout(d.workspace) {
					t.Fatalf("last call=%+v", last)
				}
				requireCheckoutEvent(t, d.logs, d.item.ID, "git", "donor_unavailable")
			})
		})
	}
}
