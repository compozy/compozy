package worktree

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

type gitInvocation struct {
	ctx     context.Context
	dir     string
	args    []string
	timeout time.Duration
}

type gitResponse struct {
	stdout []byte
	stderr []byte
	err    error
}

type recordingGitRunner struct {
	mu        sync.Mutex
	responses []gitResponse
	calls     []gitInvocation
	run       func(gitInvocation) gitResponse
}

func (r *recordingGitRunner) Run(ctx context.Context, dir string, args ...string) ([]byte, []byte, error) {
	return r.RunWithTimeout(ctx, dir, 0, args...)
}

// RunWithTimeout records the per-command budget a caller requested.
func (r *recordingGitRunner) RunWithTimeout(
	ctx context.Context,
	dir string,
	timeout time.Duration,
	args ...string,
) ([]byte, []byte, error) {
	return r.RunStreamingWithTimeout(ctx, dir, timeout, nil, args...)
}

func (r *recordingGitRunner) RunStreamingWithTimeout(
	ctx context.Context, dir string, timeout time.Duration, onOutput GitOutputHandler, args ...string,
) ([]byte, []byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	invocation := gitInvocation{ctx: ctx, dir: dir, args: append([]string(nil), args...), timeout: timeout}
	r.calls = append(r.calls, invocation)
	var response gitResponse
	switch {
	case r.run != nil:
		response = r.run(invocation)
	case len(r.responses) > 0:
		response = r.responses[0]
		r.responses = r.responses[1:]
	default:
		response.err = fmt.Errorf("unexpected Git call: %s", strings.Join(args, " "))
	}
	capture := func(stream GitOutputStream, data []byte) []byte {
		if onOutput != nil {
			for chunk := range slices.Chunk(data, maxGitStreamChunkBytes) {
				onOutput(GitOutput{Stream: stream, Chunk: slices.Clone(chunk)})
			}
		}
		return slices.Clone(data[:min(len(data), maxGitOutputBytes)])
	}
	return capture(GitOutputStdout, response.stdout), capture(GitOutputStderr, response.stderr), response.err
}

func (r *recordingGitRunner) RunWithInput(ctx context.Context, dir, _ string, args ...string) ([]byte, []byte, error) {
	return r.Run(ctx, dir, args...)
}

func (r *recordingGitRunner) invocations() []gitInvocation {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := make([]gitInvocation, len(r.calls))
	for index, call := range r.calls {
		result[index] = gitInvocation{dir: call.dir, args: append([]string(nil), call.args...), timeout: call.timeout}
	}
	return result
}

func readyCapabilityGate() *CapabilityGate {
	return &CapabilityGate{cached: true, result: CapabilityDiagnostic{Available: true}}
}

type staticWorkspaceResolver struct {
	workspaces        map[string]Workspace
	profileWorkspaces map[string]map[string]Workspace
}

func (r staticWorkspaceResolver) ResolveWorktreeWorkspace(
	_ context.Context,
	id string,
	profileID string,
) (Workspace, error) {
	workspaces := r.workspaces
	if profile, ok := r.profileWorkspaces[profileID]; ok {
		workspaces = profile
	}
	workspace, ok := workspaces[id]
	if !ok {
		return Workspace{}, ErrNotFound
	}
	return workspace, nil
}

func (r staticWorkspaceResolver) ListWorktreeWorkspaces(_ context.Context) ([]Workspace, error) {
	workspaces := make([]Workspace, 0, len(r.workspaces))
	for _, workspace := range r.workspaces {
		workspaces = append(workspaces, workspace)
	}
	slices.SortFunc(workspaces, func(first, second Workspace) int {
		return strings.Compare(first.ID, second.ID)
	})
	return workspaces, nil
}

type memoryWorktreeStore struct {
	mu            sync.Mutex
	items         map[string]Worktree
	statuses      map[string]Status
	forgeStatuses map[string]ForgeStatus
	exitOps       map[string]ExitOperation
	phaseHistory  []PendingPhase
}

func newMemoryWorktreeStore() *memoryWorktreeStore {
	return &memoryWorktreeStore{
		items: make(map[string]Worktree), statuses: make(map[string]Status),
		forgeStatuses: make(map[string]ForgeStatus), exitOps: make(map[string]ExitOperation),
	}
}

func worktreeStoreKey(workspaceID, id string) string {
	return workspaceID + "\x00" + id
}

func (s *memoryWorktreeStore) Insert(_ context.Context, item Worktree) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := worktreeStoreKey(item.WorkspaceID, item.ID)
	if _, exists := s.items[key]; exists {
		return errors.New("unique id")
	}
	for _, existing := range s.items {
		if item.State != StateDismissed && existing.State != StateDismissed &&
			existing.WorkspaceID == item.WorkspaceID && existing.Name == item.Name {
			return errors.New("unique name")
		}
		if existing.Path == item.Path && isLiveWorktreeState(existing.State) {
			return errors.New("unique path")
		}
	}
	s.items[key] = item
	return nil
}

func isLiveWorktreeState(state State) bool {
	return state == StatePending || state == StateReady || state == StateRemoving
}

func (s *memoryWorktreeStore) Get(_ context.Context, workspaceID, ref string) (*Worktree, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if item, ok := s.items[worktreeStoreKey(workspaceID, ref)]; ok {
		cloned := item
		return &cloned, nil
	}
	for _, item := range s.items {
		if item.WorkspaceID == workspaceID && item.Name == ref && item.State != StateDismissed {
			cloned := item
			return &cloned, nil
		}
	}
	return nil, ErrNotFound
}

type getErrorWorktreeStore struct {
	*memoryWorktreeStore
	err          error
	successReads int
	mu           sync.Mutex
}

func (s *getErrorWorktreeStore) Get(ctx context.Context, workspaceID, ref string) (*Worktree, error) {
	s.mu.Lock()
	if s.successReads > 0 {
		s.successReads--
		s.mu.Unlock()
		return s.memoryWorktreeStore.Get(ctx, workspaceID, ref)
	}
	s.mu.Unlock()
	return nil, s.err
}

func (s *memoryWorktreeStore) GetByPath(_ context.Context, workspaceID, path string) (*Worktree, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.items {
		if item.WorkspaceID == workspaceID && item.Path == path && item.State != StateRemoved &&
			item.State != StateDismissed {
			cloned := item
			return &cloned, nil
		}
	}
	return nil, ErrNotFound
}

func (s *memoryWorktreeStore) PathOwnedByAnyWorkspace(_ context.Context, path string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.items {
		if item.Path == path && item.State != StateRemoved && item.State != StateDismissed {
			return true, nil
		}
	}
	return false, nil
}

func (s *memoryWorktreeStore) DeleteRunMaterialization(
	_ context.Context,
	workspaceID string,
	id string,
	runID string,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := worktreeStoreKey(workspaceID, id)
	item, ok := s.items[key]
	if !ok || item.RunID != runID || item.Origin != OriginPerRun ||
		(item.State != StatePending && item.State != StateReady) {
		return ErrNotFound
	}
	delete(s.items, key)
	return nil
}

func (s *memoryWorktreeStore) List(_ context.Context, workspaceID string) ([]Worktree, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]Worktree, 0)
	for _, item := range s.items {
		if item.WorkspaceID == workspaceID && item.State != StateDismissed {
			items = append(items, item)
		}
	}
	slices.SortFunc(items, func(first, second Worktree) int {
		return strings.Compare(first.ID, second.ID)
	})
	return items, nil
}

func (s *memoryWorktreeStore) ListUnremoved(ctx context.Context, workspaceID string) ([]Worktree, error) {
	items, err := s.List(ctx, workspaceID)
	return slices.DeleteFunc(items, func(item Worktree) bool { return item.State == StateRemoved }), err
}

func (s *memoryWorktreeStore) ListRecoverable(context.Context) ([]Worktree, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]Worktree, 0)
	for _, item := range s.items {
		if item.State == StatePending || item.State == StateRemoving || item.State == StateMissing ||
			(item.State == StateFailed && item.CreateRollbackError != "") {
			items = append(items, item)
		}
	}
	slices.SortFunc(items, func(first, second Worktree) int {
		return strings.Compare(first.ID, second.ID)
	})
	return items, nil
}

func (s *memoryWorktreeStore) DeletePending(_ context.Context, workspaceID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := worktreeStoreKey(workspaceID, id)
	item, ok := s.items[key]
	if !ok {
		return ErrNotFound
	}
	if item.State != StatePending {
		return ErrNotPending
	}
	delete(s.items, key)
	return nil
}

func (s *memoryWorktreeStore) UpdatePending(
	_ context.Context,
	workspaceID string,
	id string,
	update PendingUpdate,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := worktreeStoreKey(workspaceID, id)
	item, ok := s.items[key]
	if !ok {
		return ErrNotFound
	}
	if item.State != StatePending {
		return ErrNotPending
	}
	item.PendingPhase = update.Phase
	item.Branch = update.Branch
	item.GitDir = update.GitDir
	item.BaseRef = update.BaseRef
	item.CreatedBranch = update.CreatedBranch
	item.RunNamespace = update.RunNamespace
	item.CreatedHead = update.CreatedHead
	s.items[key] = item
	s.phaseHistory = append(s.phaseHistory, update.Phase)
	return nil
}

func (s *memoryWorktreeStore) CompleteCreate(
	_ context.Context,
	workspaceID string,
	id string,
	setupState SetupState,
	setupError string,
	updatedAt time.Time,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := worktreeStoreKey(workspaceID, id)
	item, ok := s.items[key]
	if !ok {
		return ErrNotFound
	}
	if item.State != StatePending {
		return ErrNotPending
	}
	item.State = StateReady
	item.PendingPhase = PhaseNone
	item.SetupState = setupState
	item.SetupError = setupError
	item.UpdatedAt = updatedAt
	s.items[key] = item
	return nil
}

func (s *memoryWorktreeStore) CompareAndSwapState(
	_ context.Context,
	workspaceID string,
	id string,
	expected State,
	next State,
	updatedAt time.Time,
) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := worktreeStoreKey(workspaceID, id)
	item, ok := s.items[key]
	if !ok || item.State != expected {
		return false, nil
	}
	if next == StateRemoving {
		for _, operation := range s.exitOps {
			if operation.WorktreeID == id && operation.State == "running" {
				return false, nil
			}
		}
	}
	item.State, item.UpdatedAt = next, updatedAt
	item.RemovalKeepsBranch = item.RemovalKeepsBranch && next == StateRemoving
	item.RemovalNeedsConfirmation = item.RemovalNeedsConfirmation && next == StateRemoving
	s.items[key] = item
	return true, nil
}

func (s *memoryWorktreeStore) FenceRemoval(
	ctx context.Context,
	workspaceID string,
	id string,
	keepBranch bool,
	updatedAt time.Time,
) (bool, error) {
	return s.fenceRemoval(ctx, workspaceID, id, keepBranch, false, updatedAt)
}

func (s *memoryWorktreeStore) FenceSubmoduleRemoval(
	ctx context.Context, workspaceID, id string, updatedAt time.Time,
) (bool, error) {
	return s.fenceRemoval(ctx, workspaceID, id, true, true, updatedAt)
}

func (s *memoryWorktreeStore) fenceRemoval(
	ctx context.Context, workspaceID, id string, keepBranch, confirm bool, updatedAt time.Time,
) (bool, error) {
	swapped, err := s.CompareAndSwapState(ctx, workspaceID, id, StateReady, StateRemoving, updatedAt)
	if err != nil || !swapped {
		return swapped, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := worktreeStoreKey(workspaceID, id)
	item := s.items[key]
	item.RemovalKeepsBranch = keepBranch
	item.RemovalNeedsConfirmation = confirm
	s.items[key] = item
	return true, nil
}

func (s *memoryWorktreeStore) FailCreate(
	_ context.Context,
	workspaceID string,
	id string,
	createError string,
	rollbackError string,
	updatedAt time.Time,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := worktreeStoreKey(workspaceID, id)
	item, ok := s.items[key]
	if !ok {
		return ErrNotFound
	}
	if item.State != StatePending {
		return ErrNotPending
	}
	item.State = StateFailed
	item.CreateError = createError
	item.CreateRollbackError = rollbackError
	item.UpdatedAt = updatedAt
	s.items[key] = item
	return nil
}

func (s *memoryWorktreeStore) RestartChildCreation(
	ctx context.Context, previous Worktree, restartedAt time.Time,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := worktreeStoreKey(previous.WorkspaceID, previous.ID)
	item, ok := s.items[key]
	if !ok || item.State != previous.State || (item.State != StateFailed && item.State != StatePending) ||
		item.CreateRollbackError != "" || !item.CreatedAt.Equal(previous.CreatedAt) ||
		item.ProfileID != previous.ProfileID || item.ExtensionOwner != previous.ExtensionOwner ||
		item.Origin != OriginManual || !item.CreatedBranch || item.BaseRef != previous.BaseRef ||
		item.ChildBaseMode != previous.ChildBaseMode || item.CreatedHead != previous.CreatedHead || item.Path != previous.Path ||
		item.Name != previous.Name || item.Branch != previous.Branch {
		return ErrNotReady
	}
	s.items[key] = restartedChild(item, restartedAt)
	return nil
}

func (s *memoryWorktreeStore) CompleteFailedCreateRollback(
	_ context.Context,
	workspaceID string,
	id string,
	updatedAt time.Time,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := worktreeStoreKey(workspaceID, id)
	item, ok := s.items[key]
	if !ok || item.State != StateFailed {
		return ErrNotFound
	}
	item.CreateRollbackError = ""
	item.UpdatedAt = updatedAt
	s.items[key] = item
	return nil
}

func (s *memoryWorktreeStore) SetState(
	ctx context.Context,
	workspaceID string,
	id string,
	state State,
	updatedAt time.Time,
) error {
	// Like the SQLite store, a canceled caller context fails the write.
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := worktreeStoreKey(workspaceID, id)
	item, ok := s.items[key]
	if !ok {
		return ErrNotFound
	}
	item.State, item.UpdatedAt = state, updatedAt
	item.RemovalKeepsBranch = item.RemovalKeepsBranch && state == StateRemoving
	item.RemovalNeedsConfirmation = item.RemovalNeedsConfirmation && state == StateRemoving
	s.items[key] = item
	return nil
}

func (s *memoryWorktreeStore) SaveStatus(_ context.Context, workspaceID, id string, status Status) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[worktreeStoreKey(workspaceID, id)]; !ok {
		return ErrNotFound
	}
	s.statuses[worktreeStoreKey(workspaceID, id)] = status
	return nil
}

func (s *memoryWorktreeStore) GetStatus(_ context.Context, workspaceID, id string) (*Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	status, ok := s.statuses[worktreeStoreKey(workspaceID, id)]
	if !ok {
		return nil, nil
	}
	cloned := status
	return &cloned, nil
}

func (s *memoryWorktreeStore) ListStatuses(
	_ context.Context,
	workspaceID string,
	includeRemoved bool,
) (map[string]Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	statuses := make(map[string]Status)
	for key, item := range s.items {
		status, ok := s.statuses[key]
		if ok && item.WorkspaceID == workspaceID && (includeRemoved || item.State != StateRemoved) {
			statuses[item.ID] = status
		}
	}
	return statuses, nil
}

func (s *memoryWorktreeStore) SaveForgeStatus(_ context.Context, workspaceID, id string, status ForgeStatus) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[worktreeStoreKey(workspaceID, id)]; !ok {
		return ErrNotFound
	}
	s.forgeStatuses[worktreeStoreKey(workspaceID, id)] = status
	return nil
}

func (s *memoryWorktreeStore) GetForgeStatus(_ context.Context, workspaceID, id string) (*ForgeStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	status, ok := s.forgeStatuses[worktreeStoreKey(workspaceID, id)]
	if !ok {
		return nil, nil
	}
	cloned := status
	return &cloned, nil
}

func (s *memoryWorktreeStore) InsertExitOperation(_ context.Context, operation ExitOperation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[worktreeStoreKey(operation.WorkspaceID, operation.WorktreeID)]
	if !ok {
		return ErrNotFound
	}
	if item.State != StateReady {
		return ErrNotReady
	}
	for _, existing := range s.exitOps {
		if existing.WorktreeID == operation.WorktreeID && existing.State == "running" {
			return ErrOperationInProgress
		}
	}
	s.exitOps[operation.ID] = operation
	return nil
}

func (s *memoryWorktreeStore) ListRunningExitOperations(context.Context) ([]ExitOperation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	operations := make([]ExitOperation, 0)
	for _, operation := range s.exitOps {
		if operation.State == "running" {
			operations = append(operations, operation)
		}
	}
	slices.SortFunc(operations, func(first, second ExitOperation) int {
		if order := first.StartedAt.Compare(second.StartedAt); order != 0 {
			return order
		}
		return strings.Compare(first.ID, second.ID)
	})
	return operations, nil
}

func (s *memoryWorktreeStore) FinishExitOperation(
	_ context.Context,
	workspaceID string,
	worktreeID string,
	opID string,
	state string,
	finishedAt time.Time,
) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	operation, ok := s.exitOps[opID]
	if !ok || operation.WorkspaceID != workspaceID || operation.WorktreeID != worktreeID ||
		operation.State != "running" {
		return false, nil
	}
	operation.State, operation.FinishedAt = state, &finishedAt
	s.exitOps[opID] = operation
	return true, nil
}

func (s *memoryWorktreeStore) FailRunningExitOperations(_ context.Context, finishedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, operation := range s.exitOps {
		if operation.State == "running" {
			operation.State, operation.FinishedAt = "failed", &finishedAt
			s.exitOps[id] = operation
		}
	}
	return nil
}

func (s *memoryWorktreeStore) phases() []PendingPhase {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]PendingPhase(nil), s.phaseHistory...)
}

var _ Store = (*memoryWorktreeStore)(nil)

func (s *memoryWorktreeStore) RemoveMissing(ctx context.Context, workspaceID, id string, at time.Time) (bool, error) {
	return s.CompareAndSwapState(ctx, workspaceID, id, StateMissing, StateDismissed, at)
}
