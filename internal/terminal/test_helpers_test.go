package terminal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	terminalpty "github.com/compozy/compozy/internal/terminal/pty"
	"github.com/compozy/compozy/internal/toolruntime"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type fakePTY struct {
	mu      sync.Mutex
	procs   []*fakeProc
	starts  atomic.Int32
	started chan *fakeProc
}

func (p *fakePTY) Start(_ context.Context, spec ProcSpec) (Proc, error) {
	proc := newFakeProc(int(p.starts.Add(1)) + 1000)
	proc.spec = spec
	p.mu.Lock()
	p.procs = append(p.procs, proc)
	p.mu.Unlock()
	if p.started != nil {
		p.started <- proc
	}
	return proc, nil
}

func (p *fakePTY) latest() *fakeProc {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.procs) == 0 {
		return nil
	}
	return p.procs[len(p.procs)-1]
}

type fakeProc struct {
	beforeKill      func()
	beforeHangup    func()
	afterHangup     func(context.Context)
	inputQueued     atomic.Bool
	processActivity terminalpty.ProcessActivity
	reader          *io.PipeReader
	output          *io.PipeWriter
	done            chan struct{}
	completeOnce    sync.Once
	closeOnce       sync.Once
	mu              sync.Mutex
	input           bytes.Buffer
	resizes         []fakeResize
	exit            terminalpty.Exit
	completeErr     error
	spec            ProcSpec
	pid             int
	reads           atomic.Int32
	redactedWrites  atomic.Int32
	echoWrites      atomic.Bool
	echoEnabled     bool
	lineEditing     bool
	foregroundGroup int
	stateErr        error
	visibilitySeen  chan struct{}
	visibilityWait  <-chan struct{}
	writeStarted    chan struct{}
	writeRelease    <-chan struct{}
	writeErr        error
	partialBytes    int
	partialErr      error
	killErr         error
}

type fakeResize struct {
	cols uint16
	rows uint16
}

func newFakeProc(pid int) *fakeProc {
	reader, output := io.Pipe()
	return &fakeProc{reader: reader, output: output, done: make(chan struct{}), pid: pid, echoEnabled: true}
}

func (p *fakeProc) ProcessActivity(context.Context) terminalpty.ProcessActivity {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.processActivity
}

func (p *fakeProc) HangupIfIdle(ctx context.Context, admit terminalpty.HangupAdmission) (bool, error) {
	if p.beforeHangup != nil {
		p.beforeHangup()
	}
	activity := p.ProcessActivity(ctx)
	if !activity.Verified || activity.Subprocess || activity.Foreground || ctx.Err() != nil {
		return false, nil
	}
	sent, err := admit(func() error {
		if p.afterHangup != nil {
			return nil
		}
		return p.Kill(terminalpty.SignalHUP)
	})
	if sent && p.afterHangup != nil {
		p.afterHangup(ctx)
		return false, nil
	}
	return sent, err
}

func (p *fakeProc) PromptInputDrained(context.Context) bool {
	return !p.inputQueued.Load()
}

func (p *fakeProc) Reader() io.Reader { return countingReader{Reader: p.reader, count: &p.reads} }

func (p *fakeProc) Write(input []byte) (int, error) {
	return p.writeInput(input, true)
}

func (p *fakeProc) writeInput(input []byte, allowEcho bool) (int, error) {
	p.mu.Lock()
	started := p.writeStarted
	p.writeStarted = nil
	release := p.writeRelease
	writeErr := p.writeErr
	partialBytes := p.partialBytes
	partialErr := p.partialErr
	p.partialBytes = 0
	p.partialErr = nil
	p.mu.Unlock()
	if started != nil {
		close(started)
	}
	if release != nil {
		<-release
	}
	if writeErr != nil {
		return 0, writeErr
	}
	if partialBytes > 0 {
		partialBytes = min(partialBytes, len(input))
		p.mu.Lock()
		written, bufferErr := p.input.Write(input[:partialBytes])
		p.mu.Unlock()
		return written, errors.Join(partialErr, bufferErr)
	}
	p.mu.Lock()
	written, err := p.input.Write(input)
	p.mu.Unlock()
	if err != nil || !allowEcho || !p.echoWrites.Load() {
		return written, err
	}
	return p.output.Write(input)
}

func (p *fakeProc) InputVisible() (bool, error) {
	p.mu.Lock()
	started := p.visibilitySeen
	p.visibilitySeen = nil
	release := p.visibilityWait
	visible := p.echoEnabled || p.lineEditing
	p.mu.Unlock()
	if started != nil {
		close(started)
	}
	if release != nil {
		<-release
	}
	return visible, nil
}

func (p *fakeProc) InputEchoEnabled() (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.echoEnabled, nil
}

func (p *fakeProc) WriteRedacted(input []byte) (terminalpty.RedactedWriteResult, error) {
	p.mu.Lock()
	visible := p.echoEnabled
	p.mu.Unlock()
	if visible {
		return terminalpty.RedactedWriteResult{}, terminalpty.ErrInputVisible
	}
	p.redactedWrites.Add(1)
	written, err := p.writeInput(input, false)
	return terminalpty.RedactedWriteResult{BytesDelivered: written}, err
}

func (p *fakeProc) TerminalState() (terminalpty.TerminalState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return terminalpty.TerminalState{
		Foreground: p.foregroundGroup > 0, ForegroundGroup: p.foregroundGroup,
		LineModeKnown: true, Canonical: !p.lineEditing, Echo: p.echoEnabled,
	}, p.stateErr
}

func (p *fakeProc) setForeground(group int) {
	p.mu.Lock()
	p.foregroundGroup = group
	p.processActivity.Foreground = group > 0
	p.mu.Unlock()
}

func (p *fakeProc) failTerminalState(err error) {
	p.mu.Lock()
	p.stateErr = err
	p.mu.Unlock()
}

func (p *fakeProc) enableWriteEcho() { p.echoWrites.Store(true) }

func (p *fakeProc) blockWrites(started chan struct{}, release <-chan struct{}, err error) {
	p.mu.Lock()
	p.writeStarted = started
	p.writeRelease = release
	p.writeErr = err
	p.mu.Unlock()
}

func (p *fakeProc) showInputEcho() {
	p.mu.Lock()
	p.echoEnabled = true
	p.mu.Unlock()
}

func (p *fakeProc) failKill(err error) {
	p.mu.Lock()
	p.killErr = err
	p.mu.Unlock()
}

func (p *fakeProc) hideInputEcho() {
	p.mu.Lock()
	p.echoEnabled = false
	p.mu.Unlock()
}

// startLineEditing puts the terminal in the mode of a shell prompt: no echo and no line mode.
func (p *fakeProc) startLineEditing() {
	p.mu.Lock()
	p.echoEnabled, p.lineEditing = false, true
	p.mu.Unlock()
}

func (p *fakeProc) failNextWriteAfter(bytesDelivered int, err error) {
	p.mu.Lock()
	p.partialBytes = bytesDelivered
	p.partialErr = err
	p.mu.Unlock()
}

func (p *fakeProc) blockInputVisibility(started chan struct{}, release <-chan struct{}) {
	p.mu.Lock()
	p.visibilitySeen = started
	p.visibilityWait = release
	p.mu.Unlock()
}

func (p *fakeProc) Resize(cols, rows uint16) error {
	p.mu.Lock()
	p.resizes = append(p.resizes, fakeResize{cols: cols, rows: rows})
	p.mu.Unlock()
	return nil
}

func (p *fakeProc) Wait(ctx context.Context) (terminalpty.Exit, error) {
	select {
	case <-ctx.Done():
		return terminalpty.Exit{}, ctx.Err()
	case <-p.done:
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.exit, p.completeErr
	}
}

func (p *fakeProc) Kill(signal terminalpty.Signal) error {
	p.mu.Lock()
	killErr, before := p.killErr, p.beforeKill
	p.mu.Unlock()
	if before != nil {
		before()
	}
	if killErr != nil {
		return killErr
	}
	signalName := string(signal)
	p.complete(terminalpty.Exit{Cause: "signaled", Signal: &signalName})
	return nil
}

func (p *fakeProc) Close() error {
	var closeErr error
	p.closeOnce.Do(func() {
		closeErr = errors.Join(p.reader.Close(), p.output.Close())
	})
	return closeErr
}

func (p *fakeProc) PID() int             { return p.pid }
func (p *fakeProc) ProcessGroupID() int  { return p.pid }
func (p *fakeProc) StartedAt() time.Time { return time.Time{} }

func (p *fakeProc) emit(input []byte) error {
	_, err := p.output.Write(input)
	return err
}

func (p *fakeProc) complete(exit terminalpty.Exit) {
	p.completeWithError(exit, nil)
}

func (p *fakeProc) completeWithError(exit terminalpty.Exit, waitErr error) {
	p.completeOnce.Do(func() {
		p.mu.Lock()
		p.exit = exit
		p.mu.Unlock()
		p.completeErr = errors.Join(waitErr, p.output.Close())
		close(p.done)
	})
}

func (p *fakeProc) inputString() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.input.String()
}

func (p *fakeProc) latestResize() (fakeResize, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.resizes) == 0 {
		return fakeResize{}, false
	}
	return p.resizes[len(p.resizes)-1], true
}

type countingReader struct {
	io.Reader
	count *atomic.Int32
}

func (r countingReader) Read(input []byte) (int, error) {
	r.count.Add(1)
	return r.Reader.Read(input)
}

type staticWorkspaceResolver struct {
	workspace      workspacepkg.ResolvedWorkspace
	profileCalls   atomic.Int32
	lastProfile    string
	lastProfileMux sync.Mutex
}

type fixedWorkspaceResolver struct {
	workspace workspacepkg.ResolvedWorkspace
}

func (r *fixedWorkspaceResolver) Resolve(
	context.Context,
	string,
) (workspacepkg.ResolvedWorkspace, error) {
	return r.workspace, nil
}

func (r *staticWorkspaceResolver) Resolve(_ context.Context, id string) (workspacepkg.ResolvedWorkspace, error) {
	resolved := r.workspace
	if id != "" {
		resolved.ID = id
		if strings.TrimSpace(resolved.WorkspaceID) == "" {
			resolved.WorkspaceID = id
		}
	}
	return resolved, nil
}

func (r *staticWorkspaceResolver) ResolveUser(
	_ context.Context,
	profileID string,
) (workspacepkg.ResolvedWorkspace, error) {
	resolved := r.workspace
	resolved.ID, resolved.WorkspaceID = "", ""
	resolved.Scope = workspacepkg.ScopeUser
	resolved.ProfileID = profileID
	return resolved, nil
}

func (r *staticWorkspaceResolver) ResolveForProfile(
	_ context.Context,
	id string,
	profileName string,
) (workspacepkg.ResolvedWorkspace, error) {
	r.profileCalls.Add(1)
	r.lastProfileMux.Lock()
	r.lastProfile = profileName
	r.lastProfileMux.Unlock()
	resolved := r.workspace
	if id != "" {
		resolved.ID = id
		if strings.TrimSpace(resolved.WorkspaceID) == "" {
			resolved.WorkspaceID = id
		}
	}
	return resolved, nil
}

type profileNameMap map[string]string

func (m profileNameMap) ProfileName(_ context.Context, profileID string) (string, error) {
	name, ok := m[profileID]
	if !ok {
		return "", errors.New("profile name not found")
	}
	return name, nil
}

type fakeProfileGuard struct {
	mu     sync.Mutex
	errors map[string]error
}

func (g *fakeProfileGuard) EnsureAvailableID(_ context.Context, profileID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.errors[profileID]
}

type fakeCheckpoint struct {
	completed atomic.Bool
}

type cleanupProbeProc struct {
	Proc
	killErr      error
	closeErr     error
	waitErr      error
	waitCtx      chan cleanupContextObservation
	waitForBound bool
}

func (p *cleanupProbeProc) Kill(terminalpty.Signal) error { return p.killErr }

func (p *cleanupProbeProc) Close() error { return p.closeErr }

func (p *cleanupProbeProc) Wait(ctx context.Context) (terminalpty.Exit, error) {
	if p.waitForBound {
		<-ctx.Done()
	}
	p.waitCtx <- observeCleanupContext(ctx)
	return terminalpty.Exit{}, errors.Join(p.waitErr, ctx.Err())
}

type cleanupContextObservation struct {
	err         error
	value       any
	hasDeadline bool
}

type cleanupContextKey struct{}

type cancelWhenSubscriberInsertedContext struct {
	context.Context
	session *session
	cause   error
	done    chan struct{}
	once    sync.Once
}

func (c *cancelWhenSubscriberInsertedContext) Err() error {
	c.session.mu.RLock()
	inserted := len(c.session.subscribers) > 0
	c.session.mu.RUnlock()
	if inserted {
		c.once.Do(func() { close(c.done) })
		return c.cause
	}
	return nil
}

func (c *cancelWhenSubscriberInsertedContext) Done() <-chan struct{} { return c.done }

func observeCleanupContext(ctx context.Context) cleanupContextObservation {
	_, hasDeadline := ctx.Deadline()
	return cleanupContextObservation{err: ctx.Err(), value: ctx.Value(cleanupContextKey{}), hasDeadline: hasDeadline}
}

type cleanupProbeCheckpoint struct {
	completeErr error
	completeCtx chan cleanupContextObservation
}

func (*cleanupProbeCheckpoint) Checkpoint(context.Context, toolruntime.ProcessCheckpoint) error {
	return nil
}

func (c *cleanupProbeCheckpoint) Complete(ctx context.Context, _ toolruntime.ProcessCompletion) error {
	c.completeCtx <- observeCleanupContext(ctx)
	return c.completeErr
}

type fakeRecordingJournal struct {
	mu              sync.Mutex
	contents        []byte
	ref             RecordingRef
	called          chan struct{}
	calledOne       sync.Once
	release         <-chan struct{}
	rows            []CommandRow
	inputs          []JournalInput
	artifactHook    func()
	artifactCtx     chan cleanupContextObservation
	artifactRef     SpillRef
	artifactErr     error
	commandIDs      atomic.Uint64
	commandIDHook   func(context.Context, string) (string, error)
	recordHook      func(context.Context, Info, CommandRow) error
	recordingIDs    atomic.Uint64
	recordingIDHook func(context.Context, string) (string, error)
	recordingErr    error
}

type journalContractOnly struct {
	journal Journal
}

type shutdownProbeJournal struct {
	Journal
	called atomic.Bool
	err    error
}

func (j *shutdownProbeJournal) Shutdown(context.Context) error {
	j.called.Store(true)
	return j.err
}

func (j journalContractOnly) Record(ctx context.Context, workspaceID string, row CommandRow) error {
	return j.journal.Record(ctx, workspaceID, row)
}

func (j journalContractOnly) ReserveCommandID(ctx context.Context, workspaceID string) (string, error) {
	return j.journal.ReserveCommandID(ctx, workspaceID)
}

func (j journalContractOnly) ReleaseCommandID(workspaceID, commandID string) {
	j.journal.ReleaseCommandID(workspaceID, commandID)
}

func (j journalContractOnly) ReserveRecordingID(ctx context.Context, workspaceID string) (string, error) {
	return j.journal.ReserveRecordingID(ctx, workspaceID)
}

func (j journalContractOnly) ReleaseRecordingID(workspaceID, recordingID string) {
	j.journal.ReleaseRecordingID(workspaceID, recordingID)
}

func (j journalContractOnly) RecordQueued(ctx context.Context, terminal Info, row CommandRow) error {
	return j.journal.RecordQueued(ctx, terminal, row)
}

func (j journalContractOnly) Query(
	ctx context.Context,
	workspaceID string,
	scope store.ReadScope,
	query Query,
) (*Page, error) {
	return j.journal.Query(ctx, workspaceID, scope, query)
}

func (j journalContractOnly) LinkRecording(
	ctx context.Context,
	workspaceID string,
	terminalID ID,
	recording RecordingRef,
) error {
	return j.journal.LinkRecording(ctx, workspaceID, terminalID, recording)
}

func (j journalContractOnly) PersistRecording(
	ctx context.Context,
	workspaceID string,
	terminalID ID,
	recording RecordingRef,
	contents []byte,
) (RecordingRef, error) {
	return j.journal.PersistRecording(ctx, workspaceID, terminalID, recording, contents)
}

func (j journalContractOnly) WriteArtifact(
	ctx context.Context,
	workspaceID string,
	profileID string,
	commandID string,
	terminalID *ID,
	contents []byte,
	expiresAt time.Time,
) (SpillRef, error) {
	return j.journal.WriteArtifact(ctx, workspaceID, profileID, commandID, terminalID, contents, expiresAt)
}

func (j journalContractOnly) Recording(
	ctx context.Context,
	workspaceID string,
	scope store.ReadScope,
	id string,
) (*RecordingRef, io.ReadCloser, error) {
	return j.journal.Recording(ctx, workspaceID, scope, id)
}

func (j journalContractOnly) Artifact(
	ctx context.Context,
	workspaceID string,
	scope store.ReadScope,
	id string,
) (io.ReadCloser, error) {
	return j.journal.Artifact(ctx, workspaceID, scope, id)
}

func (j journalContractOnly) RemoveWorkspace(ctx context.Context, workspaceID string) error {
	return j.journal.RemoveWorkspace(ctx, workspaceID)
}

func (j journalContractOnly) PrepareWorkspaceRemoval(
	ctx context.Context,
	workspaceID string,
) (workspacepkg.UnregisterPreparation, error) {
	return j.journal.PrepareWorkspaceRemoval(ctx, workspaceID)
}

func (j journalContractOnly) PrepareWorkspaceRemovalAt(
	ctx context.Context,
	workspaceID string,
	rootDir string,
) (workspacepkg.UnregisterPreparation, error) {
	return j.journal.PrepareWorkspaceRemovalAt(ctx, workspaceID, rootDir)
}

func (j journalContractOnly) ConsumeMarkerFacts(ctx context.Context, info Info, facts []MarkerFacts) error {
	return j.journal.ConsumeMarkerFacts(ctx, info, facts)
}

func (j journalContractOnly) RegisterTerminal(
	info Info,
	setBlocked func(bool),
	emit func(Event),
) {
	j.journal.RegisterTerminal(info, setBlocked, emit)
}

func (j journalContractOnly) CloseTerminal(ctx context.Context, info Info) error {
	return j.journal.CloseTerminal(ctx, info)
}

func (j journalContractOnly) ReserveInput(info Info, input JournalInput) (JournalInputReservation, bool) {
	return j.journal.ReserveInput(info, input)
}

func (j journalContractOnly) ObserveOutput(info Info, output []byte) {
	j.journal.ObserveOutput(info, output)
}

func (j journalContractOnly) Shutdown(ctx context.Context) error { return j.journal.Shutdown(ctx) }

func (j *fakeRecordingJournal) Record(_ context.Context, _ string, row CommandRow) error {
	j.mu.Lock()
	j.rows = append(j.rows, row)
	j.mu.Unlock()
	return nil
}

func (j *fakeRecordingJournal) ReserveCommandID(ctx context.Context, workspaceID string) (string, error) {
	if j.commandIDHook != nil {
		return j.commandIDHook(ctx, workspaceID)
	}
	return fmt.Sprintf("cmd-%016x", j.commandIDs.Add(1)), nil
}

func (*fakeRecordingJournal) ReleaseCommandID(string, string) {}

func (j *fakeRecordingJournal) ReserveRecordingID(ctx context.Context, workspaceID string) (string, error) {
	if j.recordingIDHook != nil {
		return j.recordingIDHook(ctx, workspaceID)
	}
	return fmt.Sprintf("rec-%016x", j.recordingIDs.Add(1)), nil
}

func (*fakeRecordingJournal) ReleaseRecordingID(string, string) {}

func (j *fakeRecordingJournal) RecordQueued(ctx context.Context, info Info, row CommandRow) error {
	if j.recordHook != nil {
		if err := j.recordHook(ctx, info, row); err != nil {
			return err
		}
	}
	return j.Record(ctx, info.WS, row)
}

func (j *fakeRecordingJournal) Query(context.Context, string, store.ReadScope, Query) (*Page, error) {
	return &Page{Entries: []CommandRow{}}, nil
}

func (j *fakeRecordingJournal) LinkRecording(context.Context, string, ID, RecordingRef) error {
	return nil
}

func (j *fakeRecordingJournal) Recording(
	context.Context,
	string,
	store.ReadScope,
	string,
) (*RecordingRef, io.ReadCloser, error) {
	return nil, nil, errors.New("recording not found")
}

func (j *fakeRecordingJournal) Artifact(context.Context, string, store.ReadScope, string) (io.ReadCloser, error) {
	return nil, errors.New("artifact not found")
}

func (*fakeRecordingJournal) RemoveWorkspace(context.Context, string) error { return nil }

func (*fakeRecordingJournal) PrepareWorkspaceRemoval(
	context.Context,
	string,
) (workspacepkg.UnregisterPreparation, error) {
	return emptyWorkspaceRemovalPreparation{}, nil
}

func (*fakeRecordingJournal) PrepareWorkspaceRemovalAt(
	context.Context,
	string,
	string,
) (workspacepkg.UnregisterPreparation, error) {
	return emptyWorkspaceRemovalPreparation{}, nil
}

func (*fakeRecordingJournal) ConsumeMarkerFacts(context.Context, Info, []MarkerFacts) error {
	return nil
}

func (*fakeRecordingJournal) RegisterTerminal(Info, func(bool), func(Event)) {}

func (*fakeRecordingJournal) CloseTerminal(context.Context, Info) error { return nil }

func (j *fakeRecordingJournal) ReserveInput(Info, JournalInput) (JournalInputReservation, bool) {
	return &fakeJournalInputReservation{journal: j}, true
}

func (*fakeRecordingJournal) ObserveOutput(Info, []byte) {}

func (*fakeRecordingJournal) Shutdown(context.Context) error { return nil }

func (j *fakeRecordingJournal) WriteArtifact(
	ctx context.Context,
	_ string,
	_ string,
	_ string,
	_ *ID,
	_ []byte,
	_ time.Time,
) (SpillRef, error) {
	j.mu.Lock()
	hook := j.artifactHook
	observed := j.artifactCtx
	ref := j.artifactRef
	err := j.artifactErr
	j.mu.Unlock()
	if hook != nil {
		hook()
	}
	if observed != nil {
		observed <- observeCleanupContext(ctx)
	}
	return ref, err
}

type emptyWorkspaceRemovalPreparation struct{}

func (emptyWorkspaceRemovalPreparation) BeforeDelete(context.Context) error { return nil }
func (emptyWorkspaceRemovalPreparation) Commit(context.Context) error       { return nil }
func (emptyWorkspaceRemovalPreparation) Rollback(context.Context) error     { return nil }

type fakeJournalInputReservation struct {
	journal *fakeRecordingJournal
}

func (r *fakeJournalInputReservation) Commit(_ Actor, input JournalInput) {
	r.journal.mu.Lock()
	r.journal.inputs = append(r.journal.inputs, input)
	r.journal.mu.Unlock()
}

func (*fakeJournalInputReservation) Release() {}

func (j *fakeRecordingJournal) PersistRecording(
	_ context.Context,
	_ string,
	_ ID,
	ref RecordingRef,
	contents []byte,
) (RecordingRef, error) {
	if j.called != nil {
		j.calledOne.Do(func() { close(j.called) })
	}
	if j.release != nil {
		<-j.release
	}
	j.mu.Lock()
	persistErr := j.recordingErr
	j.mu.Unlock()
	if persistErr != nil {
		return RecordingRef{}, persistErr
	}
	digest := sha256.Sum256(contents)
	ref.Digest = hex.EncodeToString(digest[:])
	ref.Path = "/recordings/" + ref.Digest + ".cast"
	ref.Bytes = int64(len(contents))
	j.mu.Lock()
	j.contents = append([]byte(nil), contents...)
	j.ref = ref
	j.mu.Unlock()
	return ref, nil
}

func (j *fakeRecordingJournal) snapshot() (RecordingRef, []byte) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.ref, append([]byte(nil), j.contents...)
}

func (*fakeCheckpoint) Checkpoint(context.Context, toolruntime.ProcessCheckpoint) error { return nil }

func (c *fakeCheckpoint) Complete(context.Context, toolruntime.ProcessCompletion) error {
	c.completed.Store(true)
	return nil
}

func newTestManager(
	t *testing.T,
	settings Settings,
	options ...Option,
) (*Service, *fakePTY, string) {
	t.Helper()
	root := t.TempDir()
	starter := &fakePTY{started: make(chan *fakeProc, 64)}
	resolver := &staticWorkspaceResolver{workspace: workspacepkg.ResolvedWorkspace{
		ID: "workspace-a", RootDir: root, WorkspaceID: "workspace-a",
	}}
	base := []Option{
		WithPTY(starter),
		WithJournal(journalContractOnly{journal: &fakeRecordingJournal{}}),
		WithWorkspaceResolver(resolver),
		WithSettingsProvider(func(context.Context, string, string) (Settings, error) { return settings, nil }),
	}
	base = append(base, options...)
	manager, err := NewManager(base...)
	if err != nil {
		t.Fatalf("NewManager() error = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := manager.Shutdown(ctx); err != nil {
			t.Errorf("Shutdown() cleanup error = %v", err)
		}
	})
	return manager, starter, root
}

func withShortInputRequestTTL() Option {
	return func(service *Service) error {
		service.inputRequestTTL = 100 * time.Millisecond
		return nil
	}
}

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock() *testClock {
	return &testClock{now: time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) advance(step time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(step)
	c.mu.Unlock()
}

func testAgentActor() Actor {
	return Actor{
		Kind: ActorKindAgent, ID: "agent", ProfileID: "profile-a",
		SessionID: "session-child", RunID: "run-a", Generation: 1,
	}
}

// openAgentShell opens the shell of a subagent whose run is still open.
func openAgentShell(t *testing.T, manager *Service, starter *fakePTY) (*session, *fakeProc) {
	t.Helper()
	handle, err := manager.Open(t.Context(), OpenRequest{
		WS: "workspace-a", Shell: "sh", Actor: testAgentActor(),
		Capabilities: Capabilities{Interactive: true}, Cols: 80, Rows: 24,
	})
	if err != nil {
		t.Fatalf("Open(agent) error = %v", err)
	}
	return handle.(*session), starter.latest()
}

func withTestSessionHome(home string, err error) Option {
	return WithSessionHomeResolver(func(context.Context, string, string, string) (string, error) {
		return home, err
	})
}

// emitPrompt prints text and waits until the emulator shows it on the cursor line.
func emitPrompt(t *testing.T, target *session, proc *fakeProc, text, line string) {
	t.Helper()
	target.mu.RLock()
	before := target.outputs
	target.mu.RUnlock()
	if err := proc.emit([]byte(text)); err != nil {
		t.Fatalf("emit(%q) error = %v", text, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		snapshot, err := target.vt.CursorLine(t.Context())
		if err != nil {
			t.Fatalf("CursorLine() error = %v", err)
		}
		target.mu.RLock()
		printed := target.outputs > before
		target.mu.RUnlock()
		if printed && !snapshot.Busy && snapshot.Content == line {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("cursor line = %q, want %q", snapshot.Content, line)
		}
		time.Sleep(time.Millisecond)
	}
}

func openTestTerminal(t *testing.T, manager *Service, workspaceID, profileID string) Handle {
	t.Helper()
	handle, err := manager.Open(t.Context(), OpenRequest{
		WS: workspaceID, Shell: "sh", Actor: Actor{Kind: ActorKindHuman, ID: "operator", ProfileID: profileID},
		Capabilities: Capabilities{Interactive: true}, Cols: 80, Rows: 24,
	})
	if err != nil {
		t.Fatalf("Open(%s,%s) error = %v", workspaceID, profileID, err)
	}
	return handle
}
