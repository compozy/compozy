package cmdpalette

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	maxViewActionFlights     = 4
	defaultViewHardAckBudget = 3 * time.Second
	viewSessionCircuitMisses = 3
)

// AdmitEvent applies effect acknowledgements, enforces admission caps, and
// starts the extension handler without tying its lifetime to the HTTP request.
func (s *Service) AdmitEvent(ctx context.Context, token SessionToken, event ViewEvent) error {
	if ctx == nil {
		return errors.New("cmd palette view: context is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	session, err := s.authorizeViewSession(ctx, &token, false)
	if err != nil {
		return err
	}
	event.Handler = strings.TrimSpace(event.Handler)
	if event.Handler == "" || event.Seq <= 0 || strings.TrimSpace(event.Revision) == "" {
		return ErrViewEventInvalid
	}
	if event.ViewSession != "" && event.ViewSession != session.id {
		return ErrViewSessionForbidden
	}

	s.viewSessionMu.Lock()
	control, err := s.checkViewEventLocked(session, event)
	if err != nil {
		s.viewSessionMu.Unlock()
		return err
	}
	if control == "" && !s.handlerAcceptsEventLocked(session, event.Handler) {
		session.lastSeq = event.Seq
		s.viewSessionMu.Unlock()
		return nil
	}
	coalescible := viewEventIsCoalescible(session, &event)
	if session.isTranscript() && len(session.actions) != 0 {
		s.viewSessionMu.Unlock()
		return ErrViewBusy
	}
	s.ackEffectsLocked(session, event.AckEffects)
	if session.staticPanel() {
		session.lastSeq = event.Seq
		s.applyViewControlEventLocked(session, control, event)
		if control == ViewEventResync {
			s.deliverViewFrameLocked(session, session.lastFrame)
		}
		s.viewSessionMu.Unlock()
		return nil
	}
	if !coalescible && len(session.actions) >= maxViewActionFlights {
		s.viewSessionMu.Unlock()
		return ErrViewBusy
	}
	flightCtx := s.startViewEventFlightLocked(session, &event, control, coalescible)
	extension := session.extension
	s.viewSessionMu.Unlock()

	go s.watchViewEventDeadline(flightCtx, session, event.Generation)
	go s.runViewEvent(flightCtx, session, extension, event, coalescible)
	return nil
}

func (s *Service) startViewEventFlightLocked(
	session *viewSession, event *ViewEvent, control string, coalescible bool,
) context.Context {
	session.lastSeq = event.Seq
	session.nextGeneration++
	event.Generation = session.nextGeneration
	s.applyViewControlEventLocked(session, control, *event)
	event.ViewSession = session.id
	if session.panel != nil {
		event.Revision = session.currentRevision
	}
	event.Args = append([]any(nil), event.Args...)
	flightCtx, cancel := context.WithCancel(session.ctx)
	flight := viewEventFlight{seq: event.Seq, generation: event.Generation, cancel: cancel}
	if coalescible {
		if session.coalescible != nil {
			session.coalescible.cancel()
			rejectViewGenerationLocked(session, session.coalescible.generation)
		}
		session.coalescible = &flight
	} else {
		session.actions[event.Generation] = flight
	}
	return flightCtx
}

func (s *Service) checkViewEventLocked(session *viewSession, event ViewEvent) (string, error) {
	if s.viewSessions[session.id] != session {
		return "", ErrViewSessionGone
	}
	if event.Seq <= session.lastSeq {
		return "", ErrViewEventSeqNotIncreasing
	}
	control := session.controlEvent(event.Handler)
	if control == "" && event.Revision != session.clientRevision() {
		return "", ErrViewEventRevisionStale
	}
	if control == ViewEventVisibility && !validViewVisibility(event.Args) {
		return "", ErrViewEventInvalid
	}
	return control, nil
}

func (s *Service) watchViewEventDeadline(
	ctx context.Context,
	session *viewSession,
	generation uint64,
) {
	budget := s.viewAckBudget
	if budget <= 0 {
		budget = defaultViewHardAckBudget
	}
	timer := time.NewTimer(budget)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}
	s.missViewEvent(session, generation)
}

func (s *Service) missViewEvent(session *viewSession, generation uint64) {
	s.viewSessionMu.Lock()
	if s.viewSessions[session.id] != session || !viewGenerationActiveLocked(session, generation) ||
		session.hardMisses >= viewSessionCircuitMisses {
		s.viewSessionMu.Unlock()
		return
	}
	session.hardMisses++
	name := EventViewSessionDegraded
	if session.hardMisses == viewSessionCircuitMisses {
		name = EventViewSessionCircuitBroken
	}
	circuitClosed := session.isTranscript() && name == EventViewSessionCircuitBroken
	if session.isTranscript() {
		flight := session.actions[generation]
		flight.cancel()
		delete(session.actions, generation)
		rejectViewGenerationLocked(session, generation)
		if circuitClosed {
			s.detachViewSessionLocked(session, liveCircuitReason)
		}
	}
	s.viewSessionMu.Unlock()
	s.emitViewSessionEvent(session.ctx, name, session)
	if circuitClosed {
		if err := s.finishViewSessionClose(session, liveCircuitReason); err != nil {
			s.logger.Warn("close unresponsive transcript view", "view_session", session.id, "error", err)
		}
	}
}

func viewGenerationActiveLocked(session *viewSession, generation uint64) bool {
	if session.coalescible != nil && session.coalescible.generation == generation {
		return true
	}
	_, exists := session.actions[generation]
	return exists
}

// ProgramViewWorkspace resolves rate-limit scope for a live view owned by this instance.
func (s *Service) ProgramViewWorkspace(ctx context.Context, token SessionToken) (WorkspaceID, bool) {
	if token.Extension == "" || token.ExtensionProfile == "" {
		return "", false
	}
	session, err := s.authorizeViewSession(ctx, &token, true)
	if err != nil || token.ExtensionProfile != session.profileLens.ID ||
		token.ExtensionWorkspace != "" && token.ExtensionWorkspace != session.providerWorkspace() {
		return "", false
	}
	return session.providerWorkspace(), true
}

// PublishFrame validates extension ownership, causal freshness, revision order,
// and effect acknowledgement before fanning a frame out to session subscribers.
func (s *Service) PublishFrame(ctx context.Context, token SessionToken, frame ViewFrame) error {
	if ctx == nil {
		return errors.New("cmd palette view: context is required")
	}
	session, err := s.authorizeViewSession(ctx, &token, true)
	if err != nil {
		return err
	}
	validated, err := validateFrameForSession(session, &frame)
	if err != nil {
		return err
	}
	if validated.ViewSession != session.id {
		return ErrViewSessionForbidden
	}
	for {
		delay, err := s.tryPublishViewFrame(ctx, session, validated)
		if err != nil || delay == 0 {
			return err
		}
		if err := waitForPanelFrame(ctx, session.ctx, delay); err != nil {
			return err
		}
	}
}

func (s *Service) tryPublishViewFrame(
	ctx context.Context,
	session *viewSession,
	frame ViewFrame,
) (time.Duration, error) {
	s.viewSessionMu.Lock()
	defer s.viewSessionMu.Unlock()
	if s.viewSessions[session.id] != session {
		return 0, ErrViewSessionGone
	}
	if err := ctx.Err(); session.panel != nil && err != nil {
		return 0, err
	}
	if err := validateViewFrameCausalityLocked(session, frame); err != nil {
		return 0, err
	}
	if err := validateViewCollectionRevision(session, frame.Collection); err != nil {
		return 0, err
	}
	if session.resyncGeneration != 0 && frame.Generation >= session.resyncGeneration && frame.Payload == nil {
		return 0, viewValidationError("payload", "the next frame after resync requires a full payload")
	}
	if frame.Patch != nil {
		if strings.TrimSpace(frame.Patch.ViewID) != session.view {
			return 0, fmt.Errorf(
				"cmd palette view: patch view %q does not match session %q",
				frame.Patch.ViewID,
				session.view,
			)
		}
		if frame.Patch.From != session.currentRevision {
			return 0, fmt.Errorf(
				"%w: patch revision %q does not match %q",
				ErrViewRevisionMismatch,
				frame.Patch.From,
				session.currentRevision,
			)
		}
	}
	if delay := session.panelFrameDelayLocked(frame); delay > 0 {
		return delay, nil
	}
	if err := s.acceptBoundPanelFrameLocked(session, frame); err != nil {
		return 0, err
	}
	if session.isTranscript() {
		if err := applyTranscriptFrameLocked(session, &frame); err != nil {
			return 0, err
		}
	}
	s.acceptViewFrameLocked(session, frame)
	return 0, nil
}

// AckEffects fences acknowledged effect ids from every replay path.
func (s *Service) AckEffects(ctx context.Context, token SessionToken, effectIDs []string) error {
	if ctx == nil {
		return errors.New("cmd palette view: context is required")
	}
	session, err := s.authorizeViewSession(ctx, &token, false)
	if err != nil {
		return err
	}
	s.viewSessionMu.Lock()
	defer s.viewSessionMu.Unlock()
	if s.viewSessions[session.id] != session {
		return ErrViewSessionGone
	}
	s.ackEffectsLocked(session, effectIDs)
	return nil
}

func (s *Service) runViewEvent(
	ctx context.Context,
	session *viewSession,
	extension string,
	event ViewEvent,
	coalescible bool,
) {
	frame, err := s.viewPrograms.HandleProgramEvent(
		ctx, session.profileLens, session.providerWorkspace(), extension, event,
	)
	if session.isTranscript() && errors.Is(err, context.DeadlineExceeded) {
		s.missViewEvent(session, event.Generation)
	}
	if err == nil && frame != nil {
		if publishErr := s.PublishFrame(
			context.WithoutCancel(ctx),
			SessionToken{ViewSession: session.id, Extension: extension},
			*frame,
		); publishErr != nil && !errors.Is(publishErr, ErrViewFrameStale) &&
			!errors.Is(publishErr, ErrViewSessionGone) {
			s.logger.Warn(
				"cmd palette view frame rejected",
				"view_session", session.id,
				"extension", extension,
				"error", publishErr,
			)
		}
	} else if err != nil && !errors.Is(err, context.Canceled) {
		s.logger.Warn(
			"cmd palette view event failed",
			"view_session", session.id,
			"extension", extension,
			"error", err,
		)
	}
	s.finishViewEvent(session, event.Generation, coalescible)
}

func (s *Service) finishViewEvent(session *viewSession, generation uint64, coalescible bool) {
	s.viewSessionMu.Lock()
	defer s.viewSessionMu.Unlock()
	if s.viewSessions[session.id] != session {
		return
	}
	if coalescible {
		if session.coalescible != nil && session.coalescible.generation == generation {
			session.coalescible.cancel()
			session.coalescible = nil
		}
		return
	}
	if flight, exists := session.actions[generation]; exists {
		flight.cancel()
		delete(session.actions, generation)
	}
}

const maxRejectedGenerations = 32

func validateViewFrameCausalityLocked(session *viewSession, frame ViewFrame) error {
	if frame.Generation > session.nextGeneration ||
		(frame.Generation == 0 && session.nextGeneration > 0) {
		return ErrViewFrameStale
	}
	if _, rejected := session.rejectedGenerations[frame.Generation]; rejected {
		return ErrViewFrameStale
	}
	if frame.InReplyTo == 0 {
		if session.nextGeneration > 0 && frame.Generation < session.nextGeneration {
			return ErrViewFrameStale
		}
		if session.lastAcceptedGeneration > 0 && frame.Generation < session.lastAcceptedGeneration {
			return ErrViewFrameStale
		}
		return nil
	}
	if session.coalescible != nil &&
		session.coalescible.seq == frame.InReplyTo &&
		session.coalescible.generation == frame.Generation {
		return nil
	}
	if flight, exists := session.actions[frame.Generation]; exists && flight.seq == frame.InReplyTo {
		return nil
	}
	return ErrViewFrameStale
}

func (s *Service) acceptViewFrameLocked(session *viewSession, frame ViewFrame) {
	if frame.InReplyTo > 0 {
		session.hardMisses = 0
	}
	session.frameNumber++
	for _, handler := range frame.Handlers {
		session.handlers[handler] = session.frameNumber
	}
	for handler, lastSeen := range session.handlers {
		if session.frameNumber-lastSeen > 2 {
			delete(session.handlers, handler)
		}
	}
	if err := updateViewEventHandlerRoles(session, &frame); err != nil {
		s.logger.Warn(
			"cmd palette view handler roles could not be decoded",
			"view_session", session.id,
			"error", err,
		)
	}
	frame.Effects = unackedViewEffects(frame.Effects, session.ackedEffects)
	session.currentRevision = frame.Revision
	if frame.Payload != nil && frame.Generation >= session.resyncGeneration {
		session.resyncGeneration = 0
	}
	session.lastAcceptedGeneration = frame.Generation
	pruneRejectedGenerationsLocked(session)
	session.lastFrame = cloneViewFrame(frame)
	s.deliverViewFrameLocked(session, frame)
	s.armViewIdleLocked(session)
}

func (s *Service) handlerAcceptsEventLocked(session *viewSession, handler string) bool {
	lastSeen, exists := session.handlers[handler]
	if !exists {
		s.logger.Warn(
			"cmd palette view event references unknown handler",
			"view_session", session.id,
			"handler", handler,
		)
		return false
	}
	if session.isTranscript() {
		return lastSeen == session.frameNumber
	}
	return session.frameNumber-lastSeen <= 2
}

func (s *Service) ackEffectsLocked(session *viewSession, effectIDs []string) {
	for _, id := range effectIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			session.ackedEffects[id] = struct{}{}
		}
	}
	session.lastFrame.Effects = unackedViewEffects(session.lastFrame.Effects, session.ackedEffects)
}

func unackedViewEffects(effects []Effect, acknowledged map[string]struct{}) []Effect {
	result := make([]Effect, 0, len(effects))
	for _, effect := range effects {
		if _, acked := acknowledged[effect.ID]; !acked {
			result = append(result, effect)
		}
	}
	return result
}

func viewEventIsCoalescible(session *viewSession, event *ViewEvent) bool {
	_, exists := session.coalescibleHandlers[strings.TrimSpace(event.Handler)]
	return exists
}

func rejectViewGenerationLocked(session *viewSession, generation uint64) {
	session.rejectedGenerations[generation] = struct{}{}
	pruneRejectedGenerationsLocked(session)
}

func pruneRejectedGenerationsLocked(session *viewSession) {
	for len(session.rejectedGenerations) > maxRejectedGenerations {
		oldest := ^uint64(0)
		for generation := range session.rejectedGenerations {
			if generation < oldest {
				oldest = generation
			}
		}
		delete(session.rejectedGenerations, oldest)
	}
}
