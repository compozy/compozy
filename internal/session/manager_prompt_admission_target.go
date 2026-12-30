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
	event, err := transcript.UnmarshalAgentEvent(events[0].Content)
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
	reader, ok := m.promptAdmissionStore.(interface {
		SessionLineageInstanceID(context.Context, string) (string, error)
	})
	if !ok {
		return false, nil
	}
	id, err := reader.SessionLineageInstanceID(ctx, req.target)
	return id != "", err
}

// Read the stop intent after enqueue. A user stop can start while a live target accepts the message.
func (m *Manager) instanceQueueReceipt(
	ctx context.Context, target *promptAdmissionTarget, result SendPromptResult,
) (SendPromptResult, error) {
	meta := &target.meta
	if meta.Lineage == nil || meta.Lineage.ParentSessionID == "" {
		return result, nil
	}
	if active, live := m.Get(meta.ID); live {
		if state := active.currentState(); state != StateStopping && state != StateStopped {
			return result, nil
		}
		current := active.Meta()
		meta = &current
	} else {
		current, err := m.readMetaWithContext(ctx, meta.ID)
		if err != nil {
			return SendPromptResult{}, err
		}
		meta = &current
	}
	if State(meta.State) != StateStopped && State(meta.State) != StateStopping {
		return result, nil
	}
	// A nested instance main also has a parent, but owns its own restart policy.
	if m.sessionCatalog != nil {
		direct, err := m.sessionCatalog.SessionInstanceID(ctx, meta.ID)
		if err != nil || direct != "" {
			return result, err
		}
	}
	if sessionMetaStopReason(meta) == store.StopShutdown && !m.childShutdownRequiresOperator(ctx, meta) {
		return result, nil
	}
	if result.Replayed && m.inputQueueStore != nil {
		// A receipt can outlive its queue entry. Only pending messages need operator action.
		entry, err := m.inputQueueStore.GetSessionInputQueueEntry(ctx, meta.ID, result.QueueEntryID)
		if errors.Is(err, store.ErrSessionInputQueueEntryNotFound) {
			return result, nil
		}
		if err != nil || entry.Status != store.SessionInputQueueStatusQueued {
			return result, err
		}
	}
	result.OperatorWaitReason = cmp.Or(string(sessionMetaStopReason(meta)), "unknown")
	return result, nil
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
