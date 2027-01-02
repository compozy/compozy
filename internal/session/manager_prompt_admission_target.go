package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

type promptAdmissionTarget struct {
	session     *Session
	workspaceID string
	runtime     *RuntimeSelection
	meta        store.SessionMeta
}

func (m *Manager) canonicalizeAdmissionPromptAttachments(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	req *promptRequest,
	admission *store.SessionPromptAdmissionRequest,
) error {
	if admission == nil {
		return errors.New("session: prompt admission request is required")
	}
	if err := m.canonicalizePromptRequestAttachments(ctx, workspaceID, sessionID, req); err != nil {
		return err
	}
	admission.Attachments = storeAttachments(req.attachments)
	return nil
}

func (m *Manager) resolvePromptAdmissionTarget(
	ctx context.Context, req *promptRequest,
) (promptAdmissionTarget, error) {
	if active, ok := m.Get(req.target); ok {
		return m.resolveActivePromptAdmissionTarget(ctx, active, req)
	}
	meta, err := m.readMetaWithContext(ctx, req.target)
	if err != nil {
		return promptAdmissionTarget{}, err
	}
	resolved, err := m.preparePromptReplay(ctx, meta.WorkspaceID, meta.ProfileID, req)
	if err != nil {
		return promptAdmissionTarget{}, err
	}
	if resolved == nil {
		resolved, err = normalizePromptRuntimeSelectionFromMeta(&meta, req.runtime)
		if err != nil {
			return promptAdmissionTarget{}, err
		}
	}
	return promptAdmissionTarget{workspaceID: meta.WorkspaceID, runtime: resolved, meta: meta}, nil
}

func (m *Manager) resolveActivePromptAdmissionTarget(
	ctx context.Context, active *Session, req *promptRequest,
) (promptAdmissionTarget, error) {
	workspaceID, err := sessionPromptWorkspaceID(active)
	if err != nil {
		return promptAdmissionTarget{}, err
	}
	meta := active.Meta()
	resolved, err := m.preparePromptReplay(ctx, workspaceID, meta.ProfileID, req)
	if err == nil && resolved == nil {
		resolved, err = m.prepareNewPromptAdmissionRuntime(ctx, active, req.runtime)
	}
	if err != nil {
		return promptAdmissionTarget{}, err
	}
	return promptAdmissionTarget{session: active, workspaceID: workspaceID, runtime: resolved, meta: meta}, nil
}

func (m *Manager) prepareNewPromptAdmissionRuntime(
	ctx context.Context, active *Session, requested *RuntimeSelection,
) (*RuntimeSelection, error) {
	active.mu.RLock()
	replaced := active.replacedBySessionID != ""
	active.mu.RUnlock()
	if replaced {
		return normalizePromptRuntimeSelection(active, requested)
	}
	return m.preparePromptRuntimeSelection(ctx, active, requested)
}

func (m *Manager) preparePromptReplay(
	ctx context.Context, workspaceID, profileID string, req *promptRequest,
) (*RuntimeSelection, error) {
	lookup, ok := m.promptAdmissionStore.(promptAdmissionLookup)
	if !ok {
		return nil, nil
	}
	admission, found, err := lookup.LookupSessionPromptAdmission(ctx, workspaceID, req.target, req.idempotencyKey)
	if err != nil {
		return nil, fmt.Errorf("session: read prompt receipt for runtime replay: %w", err)
	}
	if !found || admission.Operation != store.SessionPromptOperationPrompt || admission.MessageID != req.messageID {
		return nil, nil
	}
	if err := m.restoreExtensionReservation(ctx, req, &admission, profileID); err != nil {
		return nil, err
	}
	defaults := runtimeSelectionFromStore(admission.Runtime.Value())
	if defaults == nil && admission.State == store.SessionPromptAdmissionCompleted {
		defaults, err = m.readLegacyPromptReplayRuntime(ctx, &admission)
		if err != nil {
			return nil, err
		}
	}
	if defaults == nil || req.runtime == nil {
		return defaults, nil
	}
	return mergePromptReplayRuntime(defaults, req.runtime)
}

// Older receipts can recover the resolved runtime from their recorded input.
func (m *Manager) readLegacyPromptReplayRuntime(
	ctx context.Context, admission *store.SessionPromptAdmission,
) (*RuntimeSelection, error) {
	events, err := m.Events(ctx, admission.SessionID, store.EventQuery{ID: admission.EventID, Limit: 1})
	if err != nil {
		return nil, fmt.Errorf("session: read recorded input for prompt replay: %w", err)
	}
	if len(events) == 0 {
		return nil, nil
	}
	return recordedPromptRuntime(events[0])
}

func recordedPromptRuntime(input store.SessionEvent) (*RuntimeSelection, error) {
	event, err := transcript.UnmarshalAgentEvent(input.Content)
	if err != nil {
		return nil, fmt.Errorf("session: decode recorded input for prompt replay: %w", err)
	}
	runtime := event.PromptRuntimeSnapshot()
	if runtime == nil {
		return nil, nil
	}
	return &RuntimeSelection{
		Provider: runtime.Provider, Model: runtime.Model, ReasoningEffort: runtime.ReasoningEffort,
		Speed: runtime.Speed, ACPOptions: runtime.ACPOptions,
	}, nil
}

func mergePromptReplayRuntime(defaults, requested *RuntimeSelection) (*RuntimeSelection, error) {
	resolved, err := NormalizeRuntimeSelection(*requested)
	if err != nil {
		return nil, err
	}
	if compozyconfig.CanonicalProviderName(
		resolved.Provider,
	) != compozyconfig.CanonicalProviderName(
		defaults.Provider,
	) {
		return &resolved, nil
	}
	resolved.Provider = defaults.Provider
	resolved.Model = cmp.Or(resolved.Model, defaults.Model)
	resolved.ReasoningEffort = cmp.Or(resolved.ReasoningEffort, defaults.ReasoningEffort)
	resolved.Speed = cmp.Or(requested.Speed, defaults.Speed, resolved.Speed)
	resolved.ACPOptions, err = MergeRuntimeACPOptions(defaults.ACPOptions, resolved.ACPOptions)
	if err != nil {
		return nil, fmt.Errorf("session: merge prompt options for replay: %w", err)
	}
	return &resolved, nil
}

func (m *Manager) queueInstancePrompt(ctx context.Context, req promptRequest) (bool, error) {
	// Background extension notices obey instance holds even without a sending session.
	origin := req.meta.Origin
	if req.meta.Synthetic == nil && !origin.IsSessionMessage() && !origin.IsExtension() {
		return false, nil
	}
	return m.inInstanceLineage(ctx, req.target)
}

func (m *Manager) inInstanceLineage(ctx context.Context, sessionID string) (bool, error) {
	reader, ok := m.promptAdmissionStore.(interface {
		SessionLineageInstanceID(context.Context, string) (string, error)
	})
	if !ok {
		return false, nil
	}
	id, err := reader.SessionLineageInstanceID(ctx, sessionID)
	return id != "", err
}

// Admission has committed. A failed receipt lookup must never turn a queued message into a failed send.
func (m *Manager) instanceQueueReceipt(
	ctx context.Context, target *promptAdmissionTarget, result SendPromptResult,
) SendPromptResult {
	if target.meta.Lineage == nil || target.meta.Lineage.ParentSessionID == "" {
		return result
	}
	meta := m.stoppedReceiptTarget(ctx, target)
	if meta == nil {
		return result
	}
	// A nested instance main also has a parent, but owns its own restart policy.
	if m.sessionCatalog != nil {
		direct, err := m.sessionCatalog.SessionInstanceID(ctx, meta.ID)
		if err != nil {
			m.sessionLogger(nil).WarnContext(ctx, "session: read instance binding for prompt receipt",
				"session_id", meta.ID, "error", err)
		} else if direct != "" {
			return result
		}
	}
	if sessionMetaStopReason(meta) == store.StopShutdown && !m.childShutdownRequiresOperator(ctx, meta) {
		return result
	}
	if m.receiptEntryQueued(ctx, meta.ID, result.QueueEntryID) {
		result.OperatorWaitReason = cmp.Or(string(sessionMetaStopReason(meta)), "unknown")
	}
	return result
}

// Dispatch can win the race with the first receipt. Confirm the row even if the sender disconnected.
func (m *Manager) receiptEntryQueued(ctx context.Context, id, entryID string) bool {
	if m.inputQueueStore == nil {
		return false
	}
	entry, err := m.inputQueueStore.GetSessionInputQueueEntry(ctx, id, entryID)
	if err != nil && !errors.Is(err, store.ErrSessionInputQueueEntryNotFound) {
		m.sessionLogger(nil).WarnContext(ctx, "session: retry queued input lookup for prompt receipt",
			"session_id", id, "entry_id", entryID, "error", err)
		retryCtx, cancel := m.lifecycleCleanupContext()
		defer cancel()
		entry, err = m.inputQueueStore.GetSessionInputQueueEntry(retryCtx, id, entryID)
		if err != nil && !errors.Is(err, store.ErrSessionInputQueueEntryNotFound) {
			m.sessionLogger(nil).WarnContext(retryCtx, "session: cannot confirm queued input for prompt receipt",
				"session_id", id, "entry_id", entryID, "error", err)
		}
	}
	return err == nil && entry.Status == store.SessionInputQueueStatusQueued
}

// A user stop can start while a live target accepts the message. Prefer the latest stop intent.
func (m *Manager) stoppedReceiptTarget(ctx context.Context, target *promptAdmissionTarget) *store.SessionMeta {
	id := target.meta.ID
	if active, live := m.Get(id); live {
		if state := active.currentState(); state != StateStopping && state != StateStopped {
			return nil
		}
		meta := active.Meta()
		return &meta
	}
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		m.sessionLogger(nil).WarnContext(ctx, "session: read stop reason for prompt receipt",
			"session_id", id, "error", err)
		meta = target.meta
		if target.session != nil {
			meta = target.session.Meta()
		}
	}
	if State(meta.State) != StateStopped && State(meta.State) != StateStopping {
		return nil
	}
	return &meta
}

func (m *Manager) checkPromptAdmissionGuards(
	ctx context.Context,
	target *promptAdmissionTarget,
	sessionID, sender string,
	found bool,
) error {
	if err := checkPromptStopActor(
		ctx,
		State(target.meta.State),
		target.meta.StopActor,
		target.meta.PendingStopActor,
	); err != nil {
		return err
	}
	if !found && sender != "" {
		if err := m.checkSessionMessageBudget(ctx, sender, sessionID); err != nil {
			return err
		}
	}
	return m.checkPromptAdmissionTarget(ctx, sessionID, target)
}

func (m *Manager) preparePromptAdmissionDelivery(
	ctx context.Context,
	target *promptAdmissionTarget,
	request *promptRequest,
	admission *store.SessionPromptAdmissionRequest,
	found bool,
) error {
	if !found {
		if err := m.canonicalizeAdmissionPromptAttachments(
			ctx,
			target.workspaceID,
			request.target,
			request,
			admission,
		); err != nil {
			return err
		}
	}
	return m.validateRuntimeModelAtAdmission(ctx, target.session, *target.runtime, &target.meta)
}

func (m *Manager) checkPromptAdmissionTarget(ctx context.Context, id string, target *promptAdmissionTarget) error {
	if err := m.checkPromptAdmissionSuperseded(ctx, id); err != nil {
		return err
	}
	if target.session == nil {
		if err := m.rejectDeadSessionAttachment(ctx, id, &target.meta); err != nil {
			return err
		}
	}
	if m.promptAdmissionStore == nil {
		return errPromptAdmissionStoreUnavailable
	}
	return nil
}

func (m *Manager) checkPromptAdmissionSuperseded(ctx context.Context, sessionID string) error {
	if err := m.refuseReplacedSession(ctx, sessionID, false); err != nil {
		return err
	}
	if reader, ok := m.promptAdmissionStore.(interface {
		CheckSessionSuperseded(context.Context, string) error
	}); ok {
		return reader.CheckSessionSuperseded(ctx, sessionID)
	}
	return nil
}
