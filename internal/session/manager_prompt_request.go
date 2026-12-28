package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) parsePromptRequest(ctx context.Context, id string, opts PromptOpts) (promptRequest, error) {
	return m.parsePromptRequestWithMessagePolicy(ctx, id, opts, false)
}

func (m *Manager) parsePromptRequestWithMessagePolicy(
	ctx context.Context,
	id string,
	opts PromptOpts,
	allowEmptyMessage bool,
) (promptRequest, error) {
	if ctx == nil {
		return promptRequest{}, errors.New("session: prompt context is required")
	}
	target := strings.TrimSpace(id)
	if target == "" {
		return promptRequest{}, errors.New("session: session id is required")
	}
	if err := m.requireSideParentUnarchived(ctx, target); err != nil {
		return promptRequest{}, err
	}
	message := strings.TrimSpace(opts.Message)
	if opts.Delivery == PromptDeliveryMaintenance {
		message = opts.Message
	}
	if opts.Delivery != PromptDeliveryNormal && opts.Delivery != PromptDeliveryMaintenance {
		return promptRequest{}, fmt.Errorf("session: invalid prompt delivery %q", opts.Delivery)
	}
	if message == "" && !allowEmptyMessage {
		return promptRequest{}, errors.New("session: prompt message is required")
	}
	turnSource := normalizeTurnSource(opts.TurnSource)
	if turnSource == "" {
		return promptRequest{}, fmt.Errorf(
			"session: invalid turn source %q",
			strings.TrimSpace(string(opts.TurnSource)),
		)
	}
	meta, err := normalizePromptMeta(turnSource, opts.PromptMeta, promptSubmissionPathUserFacing)
	if err != nil {
		return promptRequest{}, err
	}
	turnID, err := m.newPromptTurnID()
	if err != nil {
		return promptRequest{}, err
	}
	runID, err := m.newPromptRunID()
	if err != nil {
		return promptRequest{}, err
	}
	return promptRequest{
		delivery:        opts.Delivery,
		turnID:          turnID,
		runID:           runID,
		target:          target,
		message:         message,
		authoredMessage: message,
		turnSource:      turnSource,
		meta:            meta,
		resumeStopped:   true,
		deliveryCtx:     opts.DeliveryContext,
		prepareDelivery: opts.PrepareDelivery,
	}, nil
}

// Only operator prompts can take a session out of Later.
func (m *Manager) lookupOrResumePromptSession(ctx context.Context, target string, operator bool) (*Session, error) {
	session, err := m.lookup(target)
	if err == nil {
		state := session.Info().State
		if run := m.sessionStartRun(session.ID); run != nil {
			if err := waitForSessionStartRun(ctx, run); err != nil {
				return nil, err
			}
			return m.lookupPromptSession(ctx, target)
		}
		if err := session.checkPromptStopActor(ctx); err != nil {
			return nil, err
		}
		if state == StateActive {
			return session, nil
		}
		if state == StateStopping || state == StateStopped {
			waited, waitErr := m.waitForSessionFinalization(ctx, target)
			if waitErr != nil {
				return nil, waitErr
			}
			if waited {
				return m.lookupOrResumePromptSession(ctx, target, operator)
			}
		}
		return nil, fmt.Errorf("%w: %s (%s)", ErrSessionNotActive, target, state)
	}
	if !errors.Is(err, ErrSessionNotFound) {
		return nil, err
	}
	meta, metaErr := m.readMetaWithContext(ctx, target)
	if metaErr != nil {
		if errors.Is(metaErr, ErrSessionNotFound) {
			return nil, err
		}
		return nil, metaErr
	}
	if err := checkPromptStopActor(ctx, State(meta.State), meta.StopActor, meta.PendingStopActor); err != nil {
		return nil, err
	}
	if !canResumeStoredPrompt(&meta) {
		return nil, fmt.Errorf("%w: %s (%s)", ErrSessionNotActive, target, meta.State)
	}
	resume := m.Resume
	if operator {
		resume = m.ResumeForOperator
	}
	resumed, err := resume(ctx, target)
	if err != nil {
		return nil, err
	}
	return m.awaitResumedPromptSession(ctx, target, resumed)
}

// restoreAcceptedPromptSession starts an accepted session after a crash. It never reopens a session that a
// concurrent stop ended.
func (m *Manager) restoreAcceptedPromptSession(ctx context.Context, target string, operator bool) (*Session, error) {
	if operator {
		if err := m.unparkForOperator(ctx, target); err != nil {
			return nil, err
		}
	}
	resumed, err := m.resumeUnlessHeld(ctx, target, resumeAcceptedAndDispatch)
	if err != nil {
		return nil, err
	}
	return m.awaitResumedPromptSession(ctx, target, resumed)
}

func (m *Manager) awaitResumedPromptSession(ctx context.Context, target string, resumed *Session) (*Session, error) {
	if run := m.sessionStartRun(resumed.ID); run != nil {
		if err := waitForSessionStartRun(ctx, run); err != nil {
			return nil, err
		}
	}
	return m.lookupPromptSession(ctx, target)
}

func canResumeStoredPrompt(meta *store.SessionMeta) bool {
	// An accepted session stays active across a crash before its first provider bind.
	return State(meta.State) == StateStopped || acceptedWithoutProcess(meta)
}

func acceptedWithoutProcess(meta *store.SessionMeta) bool {
	return State(meta.State) == StateActive && isUnboundLogicalResume(meta) && unboundRuntimeWithoutProcess(meta)
}

// An explicit busy mode never reopens a stopped session. It can restore an accepted session after a crash.
func (m *Manager) awaitsRestoreAfterCrash(ctx context.Context, target string) bool {
	if _, err := m.lookup(target); !errors.Is(err, ErrSessionNotFound) {
		return false
	}
	meta, err := m.readMetaWithContext(ctx, target)
	return err == nil && acceptedWithoutProcess(&meta)
}

func (m *Manager) lookupPromptRequestSession(
	ctx context.Context,
	req promptRequest,
) (*Session, error) {
	if _, held := m.restartInputsHeld.Load(req.target); held &&
		(req.meta.Synthetic == nil || req.meta.Synthetic.Kind != restartContinuationKind) {
		return nil, fmt.Errorf("%w: restart recovery in progress", ErrPromptInProgress)
	}
	if req.resumeStopped {
		return m.lookupOrResumePromptSession(ctx, req.target, req.operatorAuthored())
	}
	if m.awaitsRestoreAfterCrash(ctx, req.target) {
		return m.restoreAcceptedPromptSession(ctx, req.target, req.operatorAuthored())
	}
	return m.lookupPromptSession(ctx, req.target)
}

func normalizePromptMeta(
	turnSource TurnSource,
	meta acp.PromptMeta,
	path promptSubmissionPath,
) (acp.PromptMeta, error) {
	normalized := meta.Normalize()
	if normalized.TurnSource == "" {
		normalized.TurnSource = string(turnSource)
	}
	if normalized.TurnSource != string(turnSource) {
		return acp.PromptMeta{}, fmt.Errorf(
			"session: prompt turn source %q does not match metadata turn_source %q",
			turnSource,
			normalized.TurnSource,
		)
	}
	if turnSource == TurnSourceSynthetic {
		if path != promptSubmissionPathSynthetic {
			return acp.PromptMeta{}, errors.New(
				"session: synthetic prompt turns require the dedicated synthetic submission path",
			)
		}
		if normalized.Synthetic == nil {
			return acp.PromptMeta{}, errors.New(
				"session: synthetic prompt turns require synthetic metadata",
			)
		}
	}
	if err := normalized.Validate(); err != nil {
		return acp.PromptMeta{}, err
	}
	return normalized, nil
}

func (m *Manager) newPromptTurnID() (string, error) {
	if m == nil || m.newTurnID == nil {
		return "", errors.New("session: turn id generator is required")
	}
	turnID, err := m.newTurnID()
	if err != nil {
		return "", fmt.Errorf("session: generate prompt turn id: %w", err)
	}
	turnID = strings.TrimSpace(turnID)
	if turnID == "" {
		return "", errors.New("session: turn id generator returned empty id")
	}
	return turnID, nil
}

func (m *Manager) newPromptRunID() (string, error) {
	if m == nil || m.newRunID == nil {
		return "", errors.New("session: run id generator is required")
	}
	runID, err := m.newRunID()
	if err != nil {
		return "", fmt.Errorf("session: generate prompt run id: %w", err)
	}
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return "", errors.New("session: run id generator returned empty id")
	}
	return runID, nil
}

func (m *Manager) lookupPromptSession(ctx context.Context, target string) (*Session, error) {
	session, err := m.lookup(target)
	if err == nil {
		if m.sessionStartRun(session.ID) != nil {
			return nil, fmt.Errorf("%w: %s (%s)", ErrSessionNotActive, target, StateStarting)
		}
		return session, nil
	}
	if !errors.Is(err, ErrSessionNotFound) {
		return nil, err
	}
	meta, metaErr := m.readMetaWithContext(ctx, target)
	switch {
	case metaErr == nil:
		return nil, fmt.Errorf("%w: %s (%s)", ErrSessionNotActive, target, meta.State)
	case errors.Is(metaErr, ErrSessionNotFound):
		return nil, err
	default:
		return nil, metaErr
	}
}

// operatorAuthored reports whether the operator typed this prompt, as opposed
// to an agent message, a daemon wake, or a synthetic continuation.
func (req promptRequest) operatorAuthored() bool {
	return req.humanIngress && !req.meta.Origin.IsSessionMessage() && req.turnSource != TurnSourceSynthetic
}

func (m *Manager) augmentPromptMessage(ctx context.Context, session *Session, message string) (string, error) {
	expanded, err := m.expandPromptSkillInvocations(ctx, session, message)
	if err != nil {
		return "", err
	}
	if m.inputAugmenter == nil {
		return expanded, nil
	}
	augmented, err := m.inputAugmenter(ctx, session, expanded)
	if err != nil {
		return "", fmt.Errorf("session: augment prompt input: %w", err)
	}
	if strings.TrimSpace(augmented) == "" {
		return expanded, nil
	}
	return augmented, nil
}
