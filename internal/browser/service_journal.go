package browser

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
)

func (t *liveTab) record(ctx context.Context, a Actor, e JournalEntry) error {
	if e.Kind == "" || t.profile.Ephemeral || t.manager == nil || t.manager.cfg.Journal == nil {
		return nil
	}
	info := t.snapshot()
	if (e.Kind == opNavigate || e.Kind == opOpen) && e.Outcome == journalOK {
		t.mu.Lock()
		t.media.journal.lastURL = journalLocation(info.URL, t.values)
		t.media.journal.recent = false
		t.mu.Unlock()
	}
	return t.recordAt(ctx, a, &info, e)
}

func (t *liveTab) recordAt(ctx context.Context, a Actor, info *TabSnapshot, e JournalEntry) error {
	a.LoopRunID = t.owner.LoopRunID
	return t.manager.recordJournalEntry(ctx, a, info, t.values, e)
}

var errCloseUnrecorded = errors.New("browser tab closed without a journal entry")

func (m *Manager) recordClose(
	ctx context.Context, a Actor, info *TabSnapshot, values *RedactedValues, reason CloseReason,
) error {
	return m.recordCloseCause(ctx, a, info, values, reason, "")
}

func (m *Manager) recordCloseCause(
	ctx context.Context, a Actor, info *TabSnapshot, values *RedactedValues, reason CloseReason, cause string,
) error {
	if info.VaultTainted || info.Control.LoginReqID != "" {
		sanitized := *info
		sanitized.URL, sanitized.Title = "", ""
		info = &sanitized
	}
	entry := journalOperation(opClose, nil)
	entry.Detail = &JournalDetail{Action: string(reason)}
	switch reason {
	case CloseLoopCanceled:
		entry.Summary = "The tab closed because the Loop was canceled."
	case CloseLoopEnded:
		entry.Summary = "The tab closed because the Loop ended."
	case CloseIdle:
		entry.Summary = "The tab closed after the idle timeout."
	case CloseCrashed:
		entry.Outcome = journalFailed
		entry.ErrorCode = browserCloseFailed
		entry.Summary = "The tab closed after a browser failure."
		if cause != "" {
			entry.Summary = "The tab closed after a browser failure: " + cause + "."
		}
	}
	if err := m.recordJournalEntry(ctx, a, info, values, entry); err != nil {
		slog.WarnContext(ctx, "Cannot record the browser tab closure.", fieldTabID, info.TabID, "error", err)
		if reason == CloseByUser || reason == CloseByAgent {
			return errCloseUnrecorded
		}
	}
	return nil
}

func (m *Manager) recordJournalEntry(
	ctx context.Context, a Actor, info *TabSnapshot, values *RedactedValues, e JournalEntry,
) error {
	if e.URL == "" {
		e.URL = info.URL
	}
	e.URL = journalLocation(e.URL, values)
	if !info.VaultTainted && e.URL == journalLocation(info.URL, values) {
		e.TabTitle = capChars(values.Scrub(info.Title), 160)
	}
	e.TabID = info.TabID
	e.ActorKind = a.Kind
	e.ActorLabel = journalActorLabel(a.Kind)
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	if a.Kind == ActorAgent {
		e.SessionID = a.ID
	}
	return m.cfg.Journal.Record(ctx, a, info, values, e)
}

func journalLocation(raw string, values *RedactedValues) string {
	if raw == blankURL {
		return raw
	}
	loc, err := url.Parse(raw)
	if err != nil || loc.Hostname() == "" || (loc.Scheme != schemeHTTP && loc.Scheme != schemeHTTPS) {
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

// The event and input paths only enqueue observations. Explicit operations
// still wait for the journal so their caller can receive a write warning.
type journalEvent struct {
	actor Actor
	info  TabSnapshot
	entry JournalEntry
}

// The tab mutex protects burst, navigation and attribution state.
type interactionJournal struct {
	queue                     chan journalEvent
	lastInput, lastNavigation time.Time
	epoch, document           uint64
	recent                    bool
	lastURL                   string
}

const (
	inputIdleGap          = 10 * time.Second
	navigationInputWindow = 2 * time.Second
)

func (t *liveTab) journalInputLocked(epoch uint64) {
	j := &t.media.journal
	if j.queue == nil {
		return
	}
	t.control.mu.Lock()
	a := t.control.owner
	active := epoch == t.control.state.Epoch && !t.control.state.Draining
	t.control.mu.Unlock()
	if !active || a.ID == "" {
		return
	}
	now := time.Now()
	if j.epoch != epoch || j.document != t.media.document || now.Sub(j.lastInput) >= inputIdleGap {
		t.queueInteractionLocked(a, opAct, "", now)
	}
	j.epoch, j.document, j.lastInput, j.recent = epoch, t.media.document, now, true
}

func (t *liveTab) journalNavigation(raw string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	j := &t.media.journal
	if j.queue == nil || t.media.navigations != 0 || t.awaitingFirstCommitLocked() {
		return
	}
	location := journalLocation(raw, t.values)
	if location == "" || location == blankURL || location == j.lastURL {
		return
	}
	now := time.Now()
	a := Actor{Kind: ActorSystem, ID: daemonID, ProfileID: t.owner.ProfileID, WorkspaceID: t.owner.WorkspaceID}
	gap := 30 * time.Second
	if j.recent && now.Sub(j.lastInput) < navigationInputWindow {
		t.control.mu.Lock()
		if j.epoch == t.control.state.Epoch && !t.control.state.Draining && t.control.owner.ID != "" {
			a = t.control.owner
			gap = time.Second
		}
		t.control.mu.Unlock()
	}
	j.recent = false
	if now.Sub(j.lastNavigation) < gap {
		return
	}
	if t.queueInteractionLocked(a, opNavigate, location, now) {
		j.lastURL, j.lastNavigation = location, now
	}
}

func (t *liveTab) queueInteractionLocked(a Actor, op, location string, now time.Time) bool {
	entry := journalOperation(op, nil)
	entry.URL, entry.CreatedAt = location, now.UTC()
	info := TabSnapshot{
		TabID: t.id, BrowserProfile: t.info.BrowserProfile, URL: t.info.URL,
		Title: t.info.Title, VaultTainted: t.info.VaultTainted,
	}
	select {
	case t.media.journal.queue <- journalEvent{actor: a, info: info, entry: entry}:
		return true
	default:
		return false
	}
}

func (t *liveTab) writeInteractions(life context.Context) {
	for life.Err() == nil {
		select {
		case <-life.Done():
			return
		case event := <-t.media.journal.queue:
			ctx, cancel := context.WithTimeout(life, 2*time.Second)
			err := t.recordAt(ctx, event.actor, &event.info, event.entry)
			cancel()
			if err != nil && life.Err() == nil {
				slog.WarnContext(
					life,
					"Cannot record browser input",
					fieldTabID,
					t.id,
					"cause",
					diagnostics.FailureReason(err),
				)
			}
		}
	}
}

type journalTargetKey struct{}

// Only a resolved accessibility node can supply a target. A selector, the
// field value and the input payload never supply its name.
func (t *liveTab) captureJournalTarget(ctx context.Context, node NodeRef) {
	entry, ok := ctx.Value(journalTargetKey{}).(*JournalEntry)
	if !ok || entry == nil || node.BackendNodeID == 0 {
		return
	}
	info := t.snapshot()
	if info.VaultTainted || info.Control.LoginReqID != "" {
		return
	}
	const budget = 150 * time.Millisecond
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < 2*budget {
		return
	}
	probe, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	target, ok := t.accessibleTarget(probe, node)
	if !ok || target.Ignored || target.BackendDOMNodeID != node.BackendNodeID {
		return
	}
	for _, property := range target.Properties {
		if property.Name == "protected" && property.Value.text() == cdpTrue {
			return
		}
	}
	describeJournalTarget(entry, target, t.values)
}

var targetVerbs = map[string]string{
	actionClick: "Clicked", actionDoubleClick: "Double-clicked", actionHover: "Moved the pointer over",
	actionDrag: "Dragged", actionSelect: "Selected an option in", actionPress: "Pressed a key on",
	actionType: "Entered text in", actionFill: "Filled",
}

func describeJournalTarget(entry *JournalEntry, target axRecord, values *RedactedValues) {
	role := target.Role.text()
	switch role {
	case roleButton, roleLink, "checkbox", "radio", "switch", "option", "menuitem", roleTab, "slider",
		"combobox", roleTextbox, "searchbox", "listbox", "spinbutton":
	default:
		return
	}
	verb := targetVerbs[entry.Detail.Action]
	if verb == "" {
		return
	}
	entry.Detail.TargetRole = role
	name := target.Name.text()
	if value := target.Value.text(); value != "" && strings.Contains(name, value) {
		name = ""
	}
	name = internalToken.ReplaceAllString(values.Scrub(name), redacted)
	name = capChars(strings.Join(strings.Fields(name), " "), 80)
	if name != "" {
		entry.Detail.TargetName = name
		role += " “" + name + "”"
	}
	entry.Summary = verb + " the " + role + "."
}
