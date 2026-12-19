package browser

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"strings"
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
	if kind == monitor.UntilURLMatch && t.manager != nil && t.manager.cfg.Journal != nil {
		t.manager.mu.Lock()
		ready := t.ready
		t.manager.mu.Unlock()
		t.mu.Lock()
		direct := t.media.navigations == 0
		t.mu.Unlock()
		if ready && direct {
			t.recordInteraction(t.media.life, opNavigate, value)
		}
	}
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
	Record(context.Context, Actor, TabSnapshot, *RedactedValues, JournalEntry) error
	Facets(context.Context, Actor, JournalListRequest) (JournalFacets, error)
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

const (
	journalOK          ActionOutcome = "ok"
	journalFailed      ActionOutcome = "failed"
	journalInterrupted ActionOutcome = "interrupted"
	journalUnrecorded  ActionOutcome = "applied_unrecorded"
)

var actionSummaries = map[string]string{
	actionClick: "Clicked an element.", actionDoubleClick: "Double-clicked an element.",
	actionHover: "Moved the pointer over an element.", actionFill: "Filled a field.",
	actionType: "Entered text.", actionSelect: "Selected an option.", actionDrag: "Dragged an element.",
	actionPress: "Pressed a key.", actionScroll: "Scrolled the page.", actionUpload: "Uploaded a file.",
	actionDialog: "Answered a dialog.",
}

var operationSummaries = map[string]string{
	opOpen:             "Opened a tab.",
	opClose:            "Closed the tab.",
	opNavigate:         "Navigated to a page.",
	opSaveScreenshot:   "Saved a screenshot.",
	"evaluate":         "Ran JavaScript.",
	opControl:          "Changed control of the tab.",
	opRuntime:          "Changed the browser runtime.",
	opRequestLogin:     "Requested sign-in.",
	opAnnotationCommit: "Sent an annotation.",
	opAct:              "Interacted with the page.",
	"snapshot":         "Read the page.",
	"wait":             "Waited for the page.",
	"logs":             "Read the page logs.",
	"get":              "Read the tab state.",
}

// Only known actions cross the journal boundary. Never copy arbitrary input, selectors or page text.
func journalOperation(op string, raw []byte) JournalEntry {
	entry := JournalEntry{Kind: op, Summary: operationSummaries[op], Outcome: journalOK}
	if op != opAct {
		return entry
	}
	var r struct {
		Action string `json:"action"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return entry
	}
	if r.Action == actionResize || r.Action == actionSetAppearance {
		return JournalEntry{}
	}
	if summary, ok := actionSummaries[r.Action]; ok {
		entry.Summary = summary
		entry.Detail = &JournalDetail{Action: r.Action}
	}
	return entry
}

func (t *liveTab) record(ctx context.Context, a Actor, e JournalEntry) error {
	if e.Kind == "" || t.profile.Ephemeral || t.manager == nil || t.manager.cfg.Journal == nil {
		return nil
	}
	a.LoopRunID = t.owner.LoopRunID
	info := t.snapshot()
	if e.URL == "" {
		e.URL = info.URL
	}
	e.URL = journalLocation(e.URL, t.values)
	if !info.VaultTainted && (e.URL == journalLocation(info.URL, t.values)) {
		e.TabTitle = capChars(t.values.Scrub(info.Title), 160)
	}
	e.TabID = t.id
	e.ActorKind = a.Kind
	e.ActorLabel = journalActorLabel(a.Kind)
	e.CreatedAt = time.Now().UTC()
	if a.Kind == ActorAgent {
		e.SessionID = a.ID
	}
	return t.manager.cfg.Journal.Record(ctx, a, info, t.values, e)
}

func (t *liveTab) recordInteraction(ctx context.Context, op, location string) {
	if t.manager == nil || t.manager.cfg.Journal == nil || t.profile.Ephemeral {
		return
	}
	t.control.mu.Lock()
	a := t.control.owner
	t.control.mu.Unlock()
	if a.ID == "" {
		a = t.owner
	}
	entry := journalOperation(op, nil)
	entry.URL = location
	if err := t.record(ctx, a, entry); err != nil {
		slog.WarnContext(ctx, "Cannot record browser input", fieldTabID, t.id)
	}
}

func journalLocation(raw string, values *RedactedValues) string {
	if raw == blankURL {
		return raw
	}
	loc, err := url.Parse(raw)
	if err != nil || (loc.Scheme != schemeHTTP && loc.Scheme != schemeHTTPS) {
		return ""
	}
	loc.User = nil
	loc.RawQuery = ""
	loc.ForceQuery = false
	loc.Fragment = ""
	return capChars(values.Scrub(loc.String()), 2048)
}

func journalActorLabel(kind ActorKind) string {
	switch kind {
	case ActorHuman:
		return "You"
	case ActorAgent:
		return "Agent"
	case ActorApp:
		return "App"
	case ActorExtension:
		return "Extension"
	default:
		return "System"
	}
}

func journalResult(e *JournalEntry, result any, err error) any {
	if err != nil {
		e.Outcome = journalFailed
		e.ErrorCode = "browser_failed"
		if failure, ok := errors.AsType[*Error](err); ok {
			e.ErrorCode = failure.Code
		}
		if errors.Is(err, context.Canceled) || e.ErrorCode == ErrorCodeControlLost {
			e.Outcome = journalInterrupted
		}
		e.Summary = "The operation failed."
		if e.Detail != nil {
			e.Summary = "The " + strings.ReplaceAll(e.Detail.Action, "_", " ") + " action failed."
		}
		if e.Outcome == journalInterrupted {
			e.Summary = "The operation stopped before completion."
		}
		return result
	}
	switch v := result.(type) {
	case SaveScreenshotResult:
		e.ArtifactID = v.ArtifactID
	case NavigateResult:
		e.URL = v.URL
		if v.LoadError != "" || v.HTTPStatus >= 400 {
			e.Outcome = journalFailed
			e.ErrorCode = "browser_load_failed"
			e.Summary = "The page failed to load."
		}
	case ActResult:
		if !v.OK {
			e.Outcome = journalInterrupted
			e.Summary = "The action paused for a dialog."
		}
		v.Outcome = e.Outcome
		v.HumanActionRequired = v.HumanActionRequired || v.DialogPending
		return v
	}
	return result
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
	if _, ok := fields["outcome"]; !ok {
		fields["outcome"] = json.RawMessage(`"applied_unrecorded"`)
	}
	return json.Marshal(fields)
}

func (m *Manager) executeRecorded(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	m.mu.Lock()
	t := m.tabs[id]
	if t != nil && (!t.ready || !t.same(a)) {
		t = nil
	}
	m.mu.Unlock()
	entry := journalOperation(op, raw)
	var popups uint64
	if t != nil {
		t.mu.Lock()
		popups = t.media.popups
		if op == opNavigate {
			t.media.navigations++
		}
		t.mu.Unlock()
	}
	started := time.Now()
	out, err := m.execute(ctx, a, op, id, raw)
	entry.DurationMS = time.Since(started).Milliseconds()
	if t != nil {
		t.mu.Lock()
		if op == opNavigate {
			t.media.navigations--
		}
		if action, ok := out.(ActResult); ok && t.media.popups != popups {
			action.HumanActionRequired = true
			out = action
		}
		t.mu.Unlock()
	}
	if reused, ok := out.(reusedTab); ok {
		return reused.TabSnapshot, err
	}
	if opened, ok := out.(TabSnapshot); ok && op == opOpen && err == nil {
		m.mu.Lock()
		t = m.tabs[opened.TabID]
		m.mu.Unlock()
	}
	if t == nil || errors.Is(err, &Error{Code: ErrorCodePermissionDenied}) ||
		errors.Is(err, &Error{Code: ErrorCodeOperatorOnly}) {
		return out, err
	}
	out = journalResult(&entry, out, err)
	if recordErr := t.record(ctx, a, entry); recordErr != nil {
		slog.WarnContext(ctx, "Cannot record the browser operation", fieldTabID, t.id, "operation", op)
		if err == nil && entry.Outcome == journalOK && !journalRead(op) {
			if action, ok := out.(ActResult); ok {
				action.Outcome = journalUnrecorded
				out = action
			}
			return UnrecordedResult{Result: out, Warning: JournalWarning{
				Code: string(
					journalUnrecorded,
				),
				Message: "The browser applied the action. The journal could not record it. Do not repeat the action.",
			}}, nil
		}
	}
	return out, err
}
