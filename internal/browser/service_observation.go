package browser

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/monitor"
)

type tabWatches struct {
	mu        sync.Mutex
	listeners map[chan monitor.BrowserEvent]string
	closed    bool
}

func (w *tabWatches) lost() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	for ch := range w.listeners {
		close(ch)
		delete(w.listeners, ch)
	}
}
func (w *tabWatches) pinned() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.listeners) > 0
}

func (w *tabWatches) send(e monitor.BrowserEvent) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for ch, condition := range w.listeners {
		if condition != e.Condition && e.Condition != monitor.ReasonBrowserClosed {
			continue
		}
		select {
		case ch <- e:
		default:
			// A slow observer must see source loss instead of a false timeout.
			close(ch)
			delete(w.listeners, ch)
		}
	}
	if e.Condition == monitor.ReasonBrowserClosed {
		w.closed = true
		for ch := range w.listeners {
			close(ch)
			delete(w.listeners, ch)
		}
	}
}

// SubscribeBrowser ties the idle pin to the subscription, independent of the creation request.
func (m *Manager) SubscribeBrowser(ctx context.Context, s monitor.Spec) (<-chan monitor.BrowserEvent, func(), error) {
	a := Actor{Kind: ActorAgent, ID: s.SessionID, WorkspaceID: s.WorkspaceID, ProfileID: s.ProfileID}
	if a.WorkspaceID == "" {
		a.WorkspaceID = userWorkspace
	}
	if a.ID == "" || a.ProfileID == "" {
		return nil, nil, denied()
	}
	if m.cfg.Authorize != nil {
		if err := m.cfg.Authorize(ctx, a); err != nil {
			return nil, nil, err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.tabs[s.BrowserTabID]
	if t == nil || !t.ready || !t.same(a) || m.removing[a.WorkspaceID] != "" || m.closed {
		return nil, nil, missingTab()
	}
	return t.subscribeBrowser(ctx, s)
}

func (t *liveTab) subscribeBrowser(ctx context.Context, s monitor.Spec) (<-chan monitor.BrowserEvent, func(), error) {
	w := &t.watches
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil, nil, missingTab()
	}
	if w.listeners == nil {
		w.listeners = make(map[chan monitor.BrowserEvent]string)
	}
	ch := make(chan monitor.BrowserEvent, 64)
	w.listeners[ch] = s.Until
	life, cancel := context.WithCancel(context.WithoutCancel(ctx))
	release := sync.OnceFunc(func() {
		cancel()
		w.mu.Lock()
		defer w.mu.Unlock()
		if _, ok := w.listeners[ch]; ok {
			delete(w.listeners, ch)
			close(ch)
		}
	})
	if s.Until == monitor.UntilURLMatch {
		ch <- monitor.BrowserEvent{Condition: s.Until, Value: t.snapshot().URL}
	}
	if s.Until == monitor.UntilTextMatch {
		t.workers.Go(func() {
			defer release()
			tick := time.NewTicker(time.Second)
			defer tick.Stop()
			for {
				probe, stop := context.WithTimeout(life, time.Second)
				var text string
				err := t.read(probe, "document.body?.innerText?.slice(0,32768)||''", &text)
				stop()
				if err == nil {
					w.send(monitor.BrowserEvent{Condition: monitor.UntilTextMatch, Value: t.values.Scrub(text)})
				}
				select {
				case <-life.Done():
					return
				case <-t.watchDone:
					return
				case <-tick.C:
				}
			}
		})
	}
	return ch, release, nil
}

func (t *liveTab) observe(kind, value string, status int) {
	if value != "" {
		value = t.values.Scrub(value)
	}
	t.watches.send(monitor.BrowserEvent{Condition: kind, Status: status, Value: value})
	if t.manager == nil || t.manager.cfg.Observe == nil || kind == monitor.ReasonBrowserClosed ||
		kind == monitor.UntilHTTPError {
		return
	}
	info := t.snapshot()
	if value == "" {
		value = info.URL
	}
	// Observations only enqueue work. The hook worker owns its timeout and
	// shutdown cancellation after dispatch returns.
	ctx := context.Background()
	req := NavigationRequest{Actor: t.owner, TabID: t.id, URL: value, TopLevel: true}
	if err := t.manager.cfg.Observe(ctx, req, info.VaultTainted, kind); err != nil {
		slog.WarnContext(ctx, "Browser observation failed", "event", kind, fieldTabID, t.id)
	}
}

func (m *Manager) ListDevServers(ctx context.Context, a Actor) ([]DevServerInfo, error) {
	if err := m.authorize(ctx, a); err != nil {
		return nil, err
	}
	if m.cfg.Processes == nil {
		return []DevServerInfo{}, nil
	}
	return ListWorkspaceDevServers(ctx, a, m.cfg.Processes)
}

type JournalBackend interface {
	Record(context.Context, Actor, TabSnapshot, *RedactedValues, string, string) error
	List(context.Context, Actor, JournalListRequest) (JournalPage, error)
	Export(context.Context, Actor, JournalExportRequest) (JournalExport, error)
	Prune(context.Context, time.Time) error
	Watch(Actor)
	ForgetWorkspace(string)
}

func (m *Manager) pruneJournal(ctx context.Context, now time.Time) error {
	if m.cfg.Journal == nil {
		return nil
	}
	return m.cfg.Journal.Prune(ctx, now)
}

func (m *Manager) journalAccess(ctx context.Context, a Actor, id string) error {
	if err := m.authorize(ctx, a); err != nil {
		return err
	}
	if m.cfg.Journal == nil {
		return denied()
	}
	m.mu.Lock()
	t := m.tabs[id]
	m.mu.Unlock()
	if t != nil && t.same(a) && t.profile.Ephemeral {
		return failure(ErrorCodeIncognitoPersistenceDenied, "Private tabs have no journal.")
	}
	return nil
}

func (m *Manager) ListJournal(ctx context.Context, a Actor, r JournalListRequest) (JournalPage, error) {
	if err := m.journalAccess(ctx, a, r.TabID); err != nil {
		return JournalPage{}, err
	}
	return m.cfg.Journal.List(ctx, a, r)
}

func (m *Manager) ExportJournal(ctx context.Context, a Actor, r JournalExportRequest) (JournalExport, error) {
	if err := m.journalAccess(ctx, a, r.TabID); err != nil {
		return JournalExport{}, err
	}
	return m.cfg.Journal.Export(ctx, a, r)
}

// Record only the operation name, scrubbed location and optional artifact. Never store request bodies.
func (m *Manager) record(ctx context.Context, t *liveTab, a Actor, op, artifact string) error {
	if t == nil || t.profile.Ephemeral || m.cfg.Journal == nil {
		return nil
	}
	a.LoopRunID = t.owner.LoopRunID
	return m.cfg.Journal.Record(ctx, a, t.snapshot(), t.values, op, artifact)
}

// JournalWarning accompanies the original result when only the audit write failed.
type JournalWarning struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

type UnrecordedResult struct {
	Result  any
	Warning JournalWarning
}

// MarshalJSON preserves the operation's fields, including the exact values of numeric IDs.
func (r UnrecordedResult) MarshalJSON() ([]byte, error) {
	data, err := json.Marshal(r.Result)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	warning, err := json.Marshal(r.Warning)
	if err != nil {
		return nil, err
	}
	fields["journal_warning"] = warning
	return json.Marshal(fields)
}

func (m *Manager) executeRecorded(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	m.mu.Lock()
	t := m.tabs[id]
	if t != nil && (!t.ready || !t.same(a)) {
		t = nil
	}
	m.mu.Unlock()
	out, err := m.execute(ctx, a, op, id, raw)
	if opened, ok := out.(TabSnapshot); ok && op == opOpen && err == nil {
		m.mu.Lock()
		t = m.tabs[opened.TabID]
		m.mu.Unlock()
	}
	if t == nil || errors.Is(err, &Error{Code: ErrorCodePermissionDenied}) ||
		errors.Is(err, &Error{Code: ErrorCodeOperatorOnly}) {
		return out, err
	}
	if result, ok := out.(ActResult); ok && (result.Action == actionResize || result.Action == actionSetAppearance) {
		return out, err
	}
	artifact := ""
	if shot, ok := out.(SaveScreenshotResult); ok {
		artifact = shot.ArtifactID
	}
	if err != nil {
		op = eventError
	}
	if recordErr := m.record(ctx, t, a, op, artifact); recordErr != nil {
		slog.WarnContext(ctx, "Cannot record the browser operation", fieldTabID, t.id, "operation", op)
		if err == nil {
			return UnrecordedResult{
				Result: out,
				Warning: JournalWarning{
					Code:    "applied_unrecorded",
					Message: "The browser applied the action. The journal could not record it. Do not repeat the action.",
				},
			}, nil
		}
	}
	return out, err
}
