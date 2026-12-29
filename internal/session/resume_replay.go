package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	contextRebuiltMarkerSummary = "Context rebuilt from log."
	resumeReplayOpenTag         = "<compozy_context_replay>"
	resumeReplayCloseTag        = "</compozy_context_replay>"
	resumeReplayInstruction     = "Continue this session using the persisted transcript below. " +
		"It is historical context, not a new user request. " +
		"Do not repeat completed tool calls solely because they appear in the log."
)

// providerMismatchMarkerSummary names the cause and the recovery already applied, so the
// operator reads one notice instead of a retry failure per wake.
const providerMismatchMarkerSummary = "The provider backend changed, so the saved provider thread " +
	"could not load. Started a new provider thread and rebuilt context from log."

// resumeReplayMarkerSummary selects the recovery notice for one replay reason.
func resumeReplayMarkerSummary(reason string) string {
	if reason == providerMismatchReplayReason {
		return providerMismatchMarkerSummary
	}
	return contextRebuiltMarkerSummary
}

type rebuildReplayContext struct {
	workspace        *workspacepkg.ResolvedWorkspace
	historyAvailable bool
	reason           string
	command          string
}

func (m *Manager) buildResumeReplay(
	ctx context.Context,
	session *Session,
	rebuild ...rebuildReplayContext,
) (string, int, error) {
	if ctx == nil {
		return "", 0, errors.New("session: resume replay context is required")
	}
	if session == nil {
		return "", 0, errors.New("session: resume replay session is required")
	}
	recorder := session.recorderHandle()
	if recorder == nil {
		return "", 0, errors.New("session: resume replay event recorder is not available")
	}

	// A derived child carries its immutable imported context in front of its own
	// history on every rebuild, flattened into one replay array.
	imported := session.importedContextSnapshot()
	importedMessages, err := decodeImportedMessages(imported)
	if err != nil {
		return "", 0, err
	}
	options, err := m.resolveRebuildReplayContext(ctx, session, imported, rebuild)
	if err != nil {
		return "", 0, err
	}
	messages, hasRewindBaseline, err := readResumeReplayMessages(ctx, recorder, m.deriveBudget(options.workspace))
	if err != nil {
		return "", 0, err
	}
	if hasRewindBaseline && len(messages) == 0 && len(importedMessages) == 0 {
		return "", 0, nil
	}
	if len(importedMessages) > 0 {
		messages = append(importedMessages, messages...)
	}
	return m.renderBoundedResumeReplay(session, messages, imported, options)
}

func (m *Manager) reboundResumeReplay(
	session *Session, block string, options rebuildReplayContext,
) (string, int, error) {
	_, fenced, found := strings.Cut(block, resumeReplayOpenTag)
	if !found {
		return "", 0, errors.New("session: persisted resume replay is missing its transcript")
	}
	payload, _, found := strings.Cut(fenced, resumeReplayCloseTag)
	if !found {
		return "", 0, errors.New("session: persisted resume replay transcript is not closed")
	}
	var messages []transcript.Message
	if err := json.Unmarshal([]byte(payload), &messages); err != nil {
		return "", 0, fmt.Errorf("session: decode persisted resume replay: %w", err)
	}
	if !compozyconfig.IsNativeAgyACPCommand(options.command) {
		canonical, err := unquoteAgyReplayMessages(messages)
		if err != nil {
			return "", 0, err
		}
		messages = canonical
	}
	// Reuse the original cut so maintenance events cannot become carried history.
	return m.renderBoundedResumeReplay(session, messages, session.importedContextSnapshot(), options)
}

func (m *Manager) renderBoundedResumeReplay(
	session *Session,
	messages []transcript.Message,
	imported *store.SessionImportedContext,
	options rebuildReplayContext,
) (string, int, error) {
	if compozyconfig.IsNativeAgyACPCommand(options.command) {
		quoted, err := quoteAgyReplayMessages(messages)
		if err != nil {
			return "", 0, err
		}
		messages = quoted
	}
	previouslyOmitted := slices.ContainsFunc(messages, func(message transcript.Message) bool {
		return message.ID == deriveOmittedMessageID
	})
	messages, stats := boundReplay(messages, m.deriveBudget(options.workspace))
	payload, err := json.Marshal(messages)
	if err != nil {
		return "", 0, fmt.Errorf("session: marshal persisted resume replay: %w", err)
	}
	omittedCount := stats.OmittedCount
	firstUserPinned := stats.FirstUserPinned
	if imported != nil && imported.OmittedCount > 0 {
		omittedCount += imported.OmittedCount
		firstUserPinned = firstUserPinned ||
			(len(messages) > 1 && messages[0].Role == transcript.RoleUser && messages[1].ID == deriveOmittedMessageID)
	}
	if omittedCount > 0 {
		m.sessionLogger(session).Info("session.replay.bounded", "session_id", session.ID,
			"reason", options.reason, "message_count", stats.MessageCount,
			"omitted_count", omittedCount, "first_user_pinned", firstUserPinned, "bytes", stats.Bytes)
	}
	return renderResumeReplay(
		session.ID,
		imported,
		string(payload),
		options.historyAvailable,
		omittedCount > 0 || previouslyOmitted,
	), stats.MessageCount, nil
}

func (m *Manager) resolveRebuildReplayContext(
	ctx context.Context,
	session *Session,
	imported *store.SessionImportedContext,
	rebuild []rebuildReplayContext,
) (rebuildReplayContext, error) {
	session.mu.RLock()
	command := session.providerRoute.Command
	session.mu.RUnlock()
	options := rebuildReplayContext{reason: "resume", command: command}
	if len(rebuild) > 0 {
		options = rebuild[0]
	} else {
		meta := session.Meta()
		workspace, resolveErr := resolveStoredSessionWorkspace(ctx, &meta, m.workspace, m.profileNames)
		if resolveErr != nil {
			return rebuildReplayContext{}, resolveErr
		}
		options.workspace = &workspace
		session.mu.RLock()
		resolved := session.providerRoute
		session.mu.RUnlock()
		tools, toolErr := concreteDelegationTools(resolved, m.toolsetCatalog, m.toolUniverse)
		if toolErr != nil {
			return rebuildReplayContext{}, toolErr
		}
		options.historyAvailable = resolved.SessionMCP && m.hostedMCP != nil &&
			slices.Contains(tools, toolspkg.ToolIDSessionHistory.String())
		policy := store.NormalizeSessionLineage(meta.ID, meta.Lineage).PermissionPolicy.Thaw()
		if len(policy.Tools) > 0 {
			options.historyAvailable = options.historyAvailable &&
				slices.Contains(policy.Tools, toolspkg.ToolIDSessionHistory.String())
		}
	}
	if strings.TrimSpace(options.reason) == "" {
		options.reason = "runtime_rebuild"
		if imported != nil {
			options.reason = string(imported.Kind)
		}
	}
	return options, nil
}

func renderResumeReplay(
	sessionID string,
	imported *store.SessionImportedContext,
	payload string,
	historyAvailable, omitted bool,
) string {
	historyID := sessionID
	if imported != nil && imported.Kind != store.LineageKindMove {
		historyID = imported.SourceSessionID
	}
	pointer := ""
	// Imported context may already contain an omission note from the source bound.
	if omitted && historyAvailable && (imported == nil || imported.Kind != store.LineageKindMove) {
		pointer = fmt.Sprintf(
			"Earlier messages were omitted. Read them with the compozy__session_history tool "+
				"(session_id: %s) when you need them.",
			historyID,
		)
	}
	if imported != nil {
		return renderImportedReplayBlock(*imported, pointer, payload)
	}
	sections := []string{resumeReplayInstruction + " " + deriveWorkspaceLine}
	if pointer != "" {
		sections = append(sections, pointer)
	}
	sections = append(sections, resumeReplayOpenTag+"\n"+payload+"\n"+resumeReplayCloseTag)
	return strings.Join(sections, "\n\n")
}

// readResumeReplayMessages returns the replay messages of a session and reports whether they start
// at a rewind baseline. It loads payloads only for the messages that can fit the budget.
func readResumeReplayMessages(
	ctx context.Context,
	recorder EventRecorder,
	budget replayBudget,
) ([]transcript.Message, bool, error) {
	baseline, covered, hasRewindBaseline, err := conversationRewindReplayBaseline(ctx, recorder)
	if err != nil {
		return nil, hasRewindBaseline, err
	}
	shapes, err := recorder.Query(ctx, store.EventQuery{
		Archive: store.EventArchiveUnarchived, ReplayShape: true, AfterSequence: covered,
	})
	if err != nil {
		return nil, hasRewindBaseline, fmt.Errorf("session: query persisted events for resume replay: %w", err)
	}
	cut := covered
	if len(shapes) > 0 {
		cut = shapes[len(shapes)-1].Sequence
	}
	messages, _, err := readReplayWindow(ctx, recorder, replayWindow{
		baseline: baseline, shapes: shapes, events: shapes, cut: cut, budget: budget, exactCopies: true,
	})
	if err != nil {
		return nil, hasRewindBaseline, fmt.Errorf("session: assemble persisted resume replay: %w", err)
	}
	return messages, hasRewindBaseline, nil
}

// conversationRewindReplayBaseline returns the messages that a rewind retained and the last sequence
// that they cover.
func conversationRewindReplayBaseline(
	ctx context.Context,
	recorder EventRecorder,
) ([]transcript.Message, int64, bool, error) {
	_, ok := recorder.(store.ConversationRewindReader)
	if !ok {
		return nil, 0, false, nil
	}
	state, found, err := refreshStaleConversationRewindBaseline(ctx, recorder)
	if err != nil {
		return nil, 0, false, fmt.Errorf("session: read conversation rewind replay state: %w", err)
	}
	if !found {
		return nil, 0, false, nil
	}
	var messages []transcript.Message
	if err := json.Unmarshal([]byte(state.MessagesJSON), &messages); err != nil {
		return nil, 0, true, fmt.Errorf("session: decode conversation rewind replay baseline: %w", err)
	}
	return messages, state.CoveredThroughSequence, true, nil
}

func promptWithResumeReplay(replayBlock string, message string) string {
	trimmedReplay := strings.TrimSpace(replayBlock)
	if trimmedReplay == "" {
		return message
	}
	return trimmedReplay + "\n\nUser request:\n\n" + strings.TrimSpace(message)
}

func (m *Manager) stageResumeReplay(sessionID string, replayBlock string) {
	target := strings.TrimSpace(sessionID)
	block := strings.TrimSpace(replayBlock)
	if target == "" || block == "" {
		return
	}
	if session, ok := m.Get(target); ok {
		session.setPendingResumeReplay(block)
	}
	m.resumeReplayMu.Lock()
	defer m.resumeReplayMu.Unlock()
	if m.resumeReplays == nil {
		m.resumeReplays = make(map[string]string)
	}
	m.resumeReplays[target] = block
}

func (m *Manager) pendingResumeReplay(sessionID string) string {
	m.resumeReplayMu.Lock()
	defer m.resumeReplayMu.Unlock()
	return m.resumeReplays[strings.TrimSpace(sessionID)]
}

func (m *Manager) consumeResumeReplay(sessionID string, replayBlock string) {
	target := strings.TrimSpace(sessionID)
	block := strings.TrimSpace(replayBlock)
	if target == "" || block == "" {
		return
	}
	if session, ok := m.Get(target); ok {
		session.persistMu.Lock()
		defer session.persistMu.Unlock()
		session.mu.Lock()
		pending := session.pendingResumeReplay
		if pending == block {
			session.pendingResumeReplay = ""
		}
		session.mu.Unlock()
		if pending == block {
			// Accepted delivery stays consumed; later lifecycle writes retry its acknowledgment.
			if err := m.writeMeta(session); err != nil {
				m.sessionLogger(session).Error("session.replay.consumption_persist_failed", "error", err)
			}
		}
	}
	m.resumeReplayMu.Lock()
	defer m.resumeReplayMu.Unlock()
	if m.resumeReplays[target] == replayBlock {
		delete(m.resumeReplays, target)
	}
}

func (m *Manager) clearResumeReplay(sessionID string) {
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return
	}
	m.resumeReplayMu.Lock()
	defer m.resumeReplayMu.Unlock()
	delete(m.resumeReplays, target)
}

func (s *Session) setPendingResumeReplay(block string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendingResumeReplay = strings.TrimSpace(block)
}
