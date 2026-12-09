package session

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/store"
)

const (
	managedInputOwnerGoal               = "goal"
	managedInputReasonGoal              = "goal"
	managedInputReasonRecoveryAmbiguous = "goal_recovery_ambiguous"
	managedInputReasonBudgetFenced      = "goal_budget_fenced"
	managedInputReasonControlFenced     = "goal_control_fenced"
	managedInputPromptKindWork          = "work"
	managedInputPromptKindContinuation  = "continuation"
	managedInputPromptKindCompact       = "compact"
)

type managedInputExecution struct {
	lifecycle  ManagedInputLifecycle
	submission ManagedInputSubmission
}

type managedInputPromptSetup struct {
	lifecycle ManagedInputLifecycle
	owner     ManagedInputOwner
	execution *managedInputExecution
	request   promptRequest
	process   *AgentProcess
	leaseCtx  context.Context
}

type managedInput struct {
	id            string
	sessionID     string
	text          string
	attachments   []AttachmentMeta
	runtime       store.SessionInputRuntime
	taskRunID     string
	runGeneration *int64
	loopRunID     string
	ownerKind     string
	ownerEpoch    *int64
	bindingEpoch  *int64
	promptID      string
	promptKind    string
	promptAttempt int
}

func managedInputFromQueueEntry(entry *store.SessionInputQueueEntry) managedInput {
	return managedInput{
		id:            entry.ID,
		sessionID:     entry.SessionID,
		text:          entry.Text,
		attachments:   attachmentMetaFromStore(entry.Attachments),
		runtime:       entry.Runtime,
		taskRunID:     entry.TaskRunID,
		runGeneration: entry.RunGeneration,
		loopRunID:     entry.LoopRunID,
		ownerKind:     entry.OwnerKind,
		ownerEpoch:    entry.OwnerEpoch,
		bindingEpoch:  entry.BindingEpoch,
		promptID:      entry.PromptID,
		promptKind:    entry.PromptKind,
		promptAttempt: entry.PromptAttempt,
	}
}

func (m *Manager) startManagedInputPrompt(session *Session, entry managedInput) {
	if m == nil || session == nil {
		return
	}
	setup := m.prepareManagedInputPrompt(session, entry)
	if setup == nil {
		return
	}
	defer session.finishPromptSetup()
	promptExecutionCtx, cancelPromptExecution := m.promptExecutionContext(withActivationAdmission(setup.leaseCtx), true)
	// Goal, continuation and compaction turns are session turns too: same span, duration and write totals.
	promptExecutionCtx, turnTrace := startPromptTurnTrace(promptExecutionCtx, session, setup.request)
	var err error
	defer turnTrace.failSetup(session, &err)
	setManagedInputPromptState(session, setup.request)
	session.setCurrentPromptCancel(cancelPromptExecution)
	stateOwned := true
	defer func() {
		if stateOwned {
			cancelPromptExecution()
			clearManagedInputPromptState(session, setup.request.turnID)
		}
	}()
	proc, err := m.ensurePromptRuntime(promptExecutionCtx, session, setup.request.runtime, setup.process)
	if err != nil {
		m.failManagedInputPrompt(setup, err)
		return
	}
	resolvedAttachments, err := m.resolveManagedInputAttachments(promptExecutionCtx, session, setup, proc)
	if err != nil {
		m.failManagedInputPrompt(setup, err)
		return
	}
	message, err := m.preparePromptRequestMessage(promptExecutionCtx, session, &setup.request)
	if err != nil {
		m.failManagedInputPrompt(setup, err)
		return
	}
	dispatchMessage, err := m.promptDispatchMessage(promptExecutionCtx, session, message, setup.request.delivery)
	if err != nil {
		m.failManagedInputPrompt(setup, err)
		return
	}
	turnState := newPromptRequestDispatchState(session, setup.request, message)
	turnState.managed = setup.execution
	turnState.turnTrace = turnTrace
	if err = m.dispatchTurnStart(promptExecutionCtx, turnState); err != nil {
		m.failManagedInputPrompt(setup, err)
		return
	}
	if setup.request.deliveryCtx == nil {
		setup.request.deliveryCtx = setup.leaseCtx
	}
	events, err := m.submitPromptInReservedSlot(
		promptExecutionCtx,
		session,
		proc,
		setup.request,
		message,
		dispatchMessage,
		resolvedAttachments,
		turnState,
		cancelPromptExecution,
	)
	if err != nil {
		m.failManagedInputPrompt(setup, err)
		return
	}
	stateOwned = false
	m.startTrackedPromptTask(func() {
		drainPromptSource(events)
	})
}

func (m *Manager) resolveManagedInputAttachments(
	ctx context.Context,
	session *Session,
	setup *managedInputPromptSetup,
	proc *AgentProcess,
) ([]acp.PromptAttachment, error) {
	return m.resolvePromptAttachments(
		ctx,
		session.WorkspaceID,
		session.ID,
		setup.request.attachments,
		proc.CapsSnapshot(),
	)
}

func (m *Manager) prepareManagedInputPrompt(
	session *Session,
	entry managedInput,
) *managedInputPromptSetup {
	if err := m.ensureDailyBudgetObserverReady(m.fallbackLifecycleContext(), session.ID); err != nil {
		m.sessionLogger(session).Error("session: hold managed input until budget receipts recover", "error", err)
		m.scheduleQueuedInputReselect(session.ID)
		return nil
	}
	lifecycle := m.currentManagedInputLifecycle()
	if lifecycle == nil {
		m.sessionLogger(session).Error(
			"session: managed input lifecycle is unavailable",
			"entry_id", entry.id,
		)
		return nil
	}
	owner, err := managedInputOwnerFromEntry(entry)
	if err != nil {
		m.sessionLogger(session).Error(
			"session: invalid managed input owner",
			"entry_id", entry.id,
			"error", err,
		)
		return nil
	}
	defer m.trackPromptAdmission(session.ID)()
	leaseCtx := m.admitManagedInputLease(session, owner)
	if leaseCtx == nil {
		return nil
	}
	proc, err := session.beginExclusivePromptSetup()
	if err != nil {
		m.releaseManagedInputLease(owner)
		if !errors.Is(err, ErrPromptInProgress) {
			m.sessionLogger(session).Warn("session: reserve managed prompt slot failed", "error", err)
		}
		return nil
	}
	transferred := false
	defer func() {
		if !transferred {
			session.finishPromptSetup()
		}
	}()
	var submission ManagedInputSubmission
	err = m.withDailyBudgetAdmission(leaseCtx, session.ID, func(ctx context.Context) error {
		var beginErr error
		submission, beginErr = lifecycle.BeginSubmission(ctx, ManagedInputClaim{
			Owner:       owner,
			RequestedAt: m.now().UTC(),
		})
		return beginErr
	})
	if err != nil {
		m.handleManagedBudgetAdmissionError(session, err)
		m.handleManagedInputBeginError(leaseCtx, lifecycle, owner, err)
		m.releaseManagedInputLease(owner)
		return nil
	}
	request, ok := m.validatedManagedInputPromptRequest(
		lifecycle,
		owner,
		entry,
		submission,
	)
	if !ok {
		return nil
	}
	transferred = true
	return &managedInputPromptSetup{
		lifecycle: lifecycle,
		owner:     owner,
		execution: &managedInputExecution{
			lifecycle:  lifecycle,
			submission: submission,
		},
		request:  request,
		process:  proc,
		leaseCtx: leaseCtx,
	}
}

func (m *Manager) admitManagedInputLease(session *Session, owner ManagedInputOwner) context.Context {
	leaseCtx, cancelLease := context.WithCancel(m.fallbackLifecycleContext())
	if err := m.registerManagedInputLease(owner, cancelLease); err != nil {
		cancelLease()
		m.sessionLogger(session).Warn("session: register managed input lease failed", "error", err)
		return nil
	}
	if err := m.checkNewWorkAdmission(admission.WithBackgroundWork(leaseCtx)); err != nil {
		retry := leaseCtx.Err() == nil
		m.releaseManagedInputLease(owner)
		if retry {
			m.sessionLogger(session).Warn("session: managed prompt admission deferred", "error", err)
			m.scheduleQueuedInputReselect(session.ID)
		}
		return nil
	}
	return leaseCtx
}

func (m *Manager) handleManagedBudgetAdmissionError(session *Session, err error) {
	if blocked, ok := errors.AsType[*store.DailyBudgetTurnBlockedError](err); ok &&
		blocked.PausedInstance != nil && m.instancePaused != nil {
		if effectErr := m.instancePaused(m.fallbackLifecycleContext(), *blocked.PausedInstance); effectErr != nil {
			m.sessionLogger(session).Error("session: apply Goal daily budget pause effects",
				"instance_id", blocked.PausedInstance.InstanceID, "error", effectErr)
		}
	}
	if errors.Is(err, store.ErrDailyBudgetRecoveryPending) {
		m.scheduleQueuedInputReselect(session.ID)
	}
}

func (m *Manager) validatedManagedInputPromptRequest(
	lifecycle ManagedInputLifecycle,
	owner ManagedInputOwner,
	entry managedInput,
	submission ManagedInputSubmission,
) (promptRequest, bool) {
	if err := validateManagedInputSubmission(owner, submission); err != nil {
		m.recordManagedInputAmbiguous(
			lifecycle,
			submission,
			managedInputReasonRecoveryAmbiguous,
			err,
		)
		m.releaseManagedInputLease(owner)
		return promptRequest{}, false
	}
	request, err := managedInputPromptRequest(entry, submission)
	if err != nil {
		m.recordManagedInputAmbiguous(
			lifecycle,
			submission,
			managedInputReasonRecoveryAmbiguous,
			err,
		)
		m.releaseManagedInputLease(owner)
		return promptRequest{}, false
	}
	return request, true
}

func (m *Manager) failManagedInputPrompt(setup *managedInputPromptSetup, err error) {
	m.recordManagedInputAmbiguous(
		setup.lifecycle,
		setup.execution.submission,
		managedInputReasonRecoveryAmbiguous,
		err,
	)
	m.releaseManagedInputLease(setup.owner)
}

func setManagedInputPromptState(session *Session, request promptRequest) {
	session.setCurrentPromptDelivery(request.delivery)
	session.setCurrentTurnID(request.turnID)
	session.setCurrentTurnSource(request.turnSource)
	session.setCurrentPromptMessage(request.authoredMessage)
	session.setCurrentPromptMeta(request.meta)
	session.setCurrentSkillInvocations(nil)
}

func clearManagedInputPromptState(session *Session, turnID string) {
	clearPromptState(session, turnID)
}

func managedInputOwnerFromEntry(entry managedInput) (ManagedInputOwner, error) {
	if entry.runGeneration == nil || entry.ownerEpoch == nil || entry.bindingEpoch == nil ||
		strings.TrimSpace(entry.id) == "" || strings.TrimSpace(entry.sessionID) == "" ||
		entry.ownerKind != managedInputOwnerGoal || strings.TrimSpace(entry.loopRunID) == "" ||
		strings.TrimSpace(entry.taskRunID) == "" || strings.TrimSpace(entry.promptID) == "" ||
		strings.TrimSpace(entry.promptKind) == "" || entry.promptAttempt < 0 {
		return ManagedInputOwner{}, errors.New("session: managed input queue owner is incomplete")
	}
	return ManagedInputOwner{
		QueueEntryID:  entry.id,
		SessionID:     entry.sessionID,
		OwnerKind:     entry.ownerKind,
		LoopRunID:     entry.loopRunID,
		TaskRunID:     entry.taskRunID,
		RunGeneration: *entry.runGeneration,
		PromptAttempt: entry.promptAttempt,
		ControlEpoch:  *entry.ownerEpoch,
		BindingEpoch:  *entry.bindingEpoch,
		PromptID:      entry.promptID,
		PromptKind:    entry.promptKind,
	}, nil
}

func validateManagedInputSubmission(owner ManagedInputOwner, submission ManagedInputSubmission) error {
	if !managedInputOwnersEqual(owner, submission.Owner) ||
		strings.TrimSpace(submission.DispatchToken) == "" || submission.StartedAt.IsZero() ||
		strings.TrimSpace(submission.PromptMeta.PromptID) != owner.PromptID ||
		strings.TrimSpace(submission.PromptMeta.LoopRunID) != owner.LoopRunID ||
		strings.TrimSpace(submission.PromptMeta.Kind) != owner.PromptKind {
		return errors.New("session: managed input submission identity changed")
	}
	_, err := goalPromptMetaFromManagedInput(submission.PromptMeta)
	return err
}

func managedInputPromptRequest(
	entry managedInput,
	submission ManagedInputSubmission,
) (promptRequest, error) {
	goalMeta, err := goalPromptMetaFromManagedInput(submission.PromptMeta)
	if err != nil {
		return promptRequest{}, err
	}
	return promptRequest{
		delivery:        submission.Delivery,
		turnID:          submission.PromptMeta.PromptID,
		runID:           entry.taskRunID,
		target:          entry.sessionID,
		message:         entry.text,
		authoredMessage: entry.text,
		attachments:     cloneAttachmentMeta(entry.attachments),
		turnSource:      TurnSourceSynthetic,
		runtime:         runtimeSelectionFromStore(entry.runtime),
		meta: acp.PromptMeta{
			TurnSource: string(TurnSourceSynthetic),
			Synthetic: &acp.PromptSyntheticMeta{
				TaskRunID:  entry.taskRunID,
				WorkflowID: entry.loopRunID,
				Reason:     managedInputReasonGoal,
				Goal:       goalMeta,
			},
		},
	}, nil
}

func (m *Manager) handleManagedInputBeginError(
	ctx context.Context,
	lifecycle ManagedInputLifecycle,
	owner ManagedInputOwner,
	cause error,
) {
	effectErr, ok := errors.AsType[*ManagedInputEffectError](cause)
	if !ok || effectErr.Finalized {
		return
	}
	switch effectErr.Certainty {
	case EffectKnownFalse:
		if err := lifecycle.RecordRejected(ctx, ManagedInputRejection{
			Owner:            owner,
			ReasonCode:       effectErr.ReasonCode,
			EffectKnownFalse: true,
		}); err != nil {
			m.logManagedInputError("session: record managed input rejection failed", err, owner)
			return
		}
	case EffectUnknown:
		m.recordManagedInputAmbiguous(lifecycle, ManagedInputSubmission{Owner: owner}, effectErr.ReasonCode, cause)
	}
}

func (m *Manager) recordManagedDriverAttached(
	ctx context.Context,
	execution *managedInputExecution,
	driverTurnID string,
) error {
	if execution == nil || execution.lifecycle == nil {
		return errors.New("session: managed input execution is unavailable")
	}
	if strings.TrimSpace(driverTurnID) != execution.submission.Owner.PromptID {
		return errors.New("session: managed input driver turn identity changed")
	}
	return execution.lifecycle.RecordDriverAttached(ctx, ManagedInputReceipt{
		Owner:         execution.submission.Owner,
		DispatchToken: execution.submission.DispatchToken,
		DriverTurnID:  driverTurnID,
	})
}

func (m *Manager) recordManagedInputAmbiguous(
	lifecycle ManagedInputLifecycle,
	submission ManagedInputSubmission,
	reasonCode string,
	cause error,
) {
	if lifecycle == nil {
		return
	}
	if session, ok := m.Get(submission.Owner.SessionID); ok {
		session.goalStopMu.Lock()
		defer session.goalStopMu.Unlock()
	}
	reason := strings.TrimSpace(reasonCode)
	if reason == "" || reason == managedInputReasonBudgetFenced || reason == managedInputReasonControlFenced {
		reason = managedInputReasonRecoveryAmbiguous
	}
	cleanupCtx, cancel := m.lifecycleCleanupContext()
	defer cancel()
	if err := lifecycle.RecordAmbiguous(cleanupCtx, ManagedInputReceipt{
		Owner:         submission.Owner,
		DispatchToken: submission.DispatchToken,
		DriverTurnID:  submission.Owner.PromptID,
		ReasonCode:    reason,
	}); err != nil {
		m.logManagedInputError(
			"session: record managed input ambiguity failed",
			errors.Join(cause, err),
			submission.Owner,
		)
	}
}

func (m *Manager) logManagedInputError(msg string, err error, owner ManagedInputOwner) {
	logger := slog.Default()
	if m != nil && m.logger != nil {
		logger = m.logger
	}
	logger.Error(
		msg,
		"error", err,
		promptEvidenceQueueEntryIDKey, owner.QueueEntryID,
		"prompt_id", owner.PromptID,
	)
}
