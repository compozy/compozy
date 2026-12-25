package cmdpalette

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/transcriptblock"
)

type viewSession struct {
	id                 string
	streamToken        string
	profileLens        ProfileLens
	workspace          WorkspaceID
	client             ClientID
	view               string
	extension          string
	instanceGeneration uint64
	kind               ViewKind
	cancel             context.CancelFunc
	ctx                context.Context
	resync             bool
	collection         bool
	hiddenTimeout      time.Duration
	hidden             *hiddenViewSession

	panel                 *BoundPanelView
	panelTree             *extensionprotocol.Panel
	lastPanelFrame        time.Time
	panelRevision         string
	panelPreviousRevision string
	releasePanelRevision  func()

	owner            ViewSessionOwner
	liveTokenHash    [32]byte
	footer           string
	providerBlock    *transcriptblock.Block
	blockRedacted    bool
	liveRevisions    map[string]struct{}
	idleTimer        *time.Timer
	idleDeadline     time.Time
	idleTimerVersion uint64
	closeReason      string

	lastFrame           ViewFrame
	currentRevision     string
	frameNumber         uint64
	handlers            map[string]uint64
	coalescibleHandlers map[string]struct{}
	ackedEffects        map[string]struct{}
	subscribers         map[uint64]*viewFrameSubscriber
	nextSubscriber      uint64

	lastSeq                int64
	nextGeneration         uint64
	lastAcceptedGeneration uint64
	rejectedGenerations    map[uint64]struct{}
	coalescible            *viewEventFlight
	actions                map[uint64]viewEventFlight
	hardMisses             int
	resyncGeneration       uint64
}

type viewEventFlight struct {
	seq        int64
	generation uint64
	cancel     context.CancelFunc
}

// SubscribeSessionFrames authorizes one SSE reader and returns a replay-safe frame.
func (s *Service) SubscribeSessionFrames(
	ctx context.Context,
	token SessionToken,
) (ViewFrame, <-chan ViewFrame, func(), error) {
	replay, frames, cancel, _, err := s.subscribeSessionFrames(ctx, &token)
	return replay, frames, cancel, err
}

func (s *Service) SubscribeTranscriptFrames(
	ctx context.Context, token SessionToken,
) (ViewFrame, <-chan ViewFrame, func(), func() string, error) {
	return s.subscribeSessionFrames(ctx, &token)
}

func (s *Service) subscribeSessionFrames(
	ctx context.Context, token *SessionToken,
) (ViewFrame, <-chan ViewFrame, func(), func() string, error) {
	if ctx == nil {
		return ViewFrame{}, nil, nil, nil, errors.New("cmd palette view: context is required")
	}
	if token.Owner.Kind == ViewOwnerTranscriptBlock {
		s.expireLiveView(strings.TrimSpace(token.ViewSession))
	}
	s.viewSessionMu.Lock()
	session, err := s.lookupViewOwnerLocked(token, true)
	if err != nil {
		s.viewSessionMu.Unlock()
		return ViewFrame{}, nil, nil, nil, err
	}
	if invalidStreamProof(session, token) {
		s.viewSessionMu.Unlock()
		return ViewFrame{}, nil, nil, nil, ErrViewSessionForbidden
	}
	if session.idleTimer != nil {
		session.idleTimer.Stop()
		session.idleTimer = nil
	}
	session.nextSubscriber++
	id := session.nextSubscriber
	frames := make(chan ViewFrame, viewSessionFrameBuffer)
	session.subscribers[id] = &viewFrameSubscriber{frames: frames}
	replay := cloneViewFrame(panelReplayFrame(session))
	replay.Resync = session.resync && replay.Payload == nil
	replay = panelClientFrame(session, replay)
	if session.isTranscript() && replay.Patch != nil {
		replay.Patch = nil
		replay.Block = cloneTranscriptBlock(replay.patchedBlock)
	}
	s.viewSessionMu.Unlock()

	cancel := sync.OnceFunc(func() {
		s.viewSessionMu.Lock()
		current := s.viewSessions[session.id]
		if current == session {
			if subscriber, exists := session.subscribers[id]; exists {
				delete(session.subscribers, id)
				close(subscriber.frames)
				s.armViewIdleLocked(session)
			}
		}
		s.viewSessionMu.Unlock()
	})
	reason := func() string {
		s.viewSessionMu.Lock()
		defer s.viewSessionMu.Unlock()
		return session.closeReason
	}
	return replay, frames, cancel, reason, nil
}

// CloseSession tears down one session. A repeated close is successful.
func (s *Service) CloseSession(ctx context.Context, token SessionToken, reason string) error {
	if ctx == nil {
		return errors.New("cmd palette view: context is required")
	}
	session, err := s.authorizeViewSession(ctx, &token, false)
	if err != nil {
		if errors.Is(err, ErrViewSessionGone) {
			return nil
		}
		return err
	}
	if reason == "" {
		reason = "palette_dismissed"
		if session.hiddenTimeout > 0 {
			reason = "client_closed"
		}
	}
	err = s.removeViewSession(session.id, session, reason)
	if err != nil && session.isTranscript() {
		s.logger.Warn("close transcript view provider", "view_session", session.id, "error", err)
		return nil
	}
	return err
}

// CloseClientSessions tears down every programmable view owned by a detached client.
func (s *Service) CloseClientSessions(
	ctx context.Context,
	profileLens ProfileLens,
	workspace WorkspaceID,
	client ClientID,
) error {
	if ctx == nil {
		return errors.New("cmd palette view: context is required")
	}
	if err := profileLens.Validate(); err != nil {
		return err
	}
	s.viewSessionMu.Lock()
	closed := s.detachViewSessionsLocked(func(session *viewSession) bool {
		return !session.isTranscript() && session.owner.Kind != ViewOwnerRemoteDevice &&
			(profileLens.IsAggregate() || session.profileLens.ID == profileLens.ID) &&
			session.workspace == workspace && session.client == client
	}, "client_disconnected")
	s.viewSessionMu.Unlock()

	var closeErr error
	for _, session := range closed {
		s.emitViewSessionEvent(ctx, EventViewSessionClosed, session)
		if session.staticPanel() {
			continue
		}
		if err := s.closeViewProgram(
			ctx, session.profileLens, session.providerWorkspace(), session.extension, ViewCloseRequest{
				ViewSession: session.id,
				ProfileLens: session.profileLens,
				Reason:      "client_disconnected",
			},
		); err != nil {
			closeErr = errors.Join(closeErr, fmt.Errorf("close session %q: %w", session.id, err))
		}
	}
	if closeErr != nil {
		return fmt.Errorf("cmd palette view: close detached client sessions: %w", closeErr)
	}
	return nil
}

// InvalidateInstance disposes sessions from every replaced process generation.
func (s *Service) InvalidateInstance(
	ctx context.Context,
	profileLens ProfileLens,
	workspace WorkspaceID,
	extension string,
	generation uint64,
) error {
	if ctx == nil {
		return errors.New("cmd palette view: context is required")
	}
	if err := profileLens.Validate(); err != nil {
		return err
	}
	extension = strings.TrimSpace(extension)
	s.viewSessionMu.Lock()
	invalidated := s.detachViewSessionsLocked(func(session *viewSession) bool {
		if (!profileLens.IsAggregate() && session.profileLens.ID != profileLens.ID) ||
			session.providerWorkspace() != workspace || session.extension != extension {
			return false
		}
		return generation == 0 || session.instanceGeneration != generation
	}, "extension_reloaded")
	s.viewSessionMu.Unlock()
	for _, session := range invalidated {
		s.emitViewSessionEvent(ctx, EventViewSessionClosed, session)
		s.logger.Info(
			"cmd palette view session invalidated",
			"view_session", session.id,
			"extension", session.extension,
		)
	}
	return nil
}

func (s *Service) authorizeViewSession(
	ctx context.Context,
	token *SessionToken,
	extensionOnly bool,
) (*viewSession, error) {
	id := strings.TrimSpace(token.ViewSession)
	if token.Owner.Kind == ViewOwnerTranscriptBlock {
		s.expireLiveView(id)
	}
	s.viewSessionMu.Lock()
	session, err := s.lookupViewOwnerLocked(token, false)
	s.viewSessionMu.Unlock()
	if err != nil {
		return nil, err
	}
	if !extensionOnly && session.isTranscript() && token.Owner.Kind == ViewOwnerTranscriptBlock {
		return session, nil
	}
	if token.Extension != "" {
		if token.Extension != session.extension ||
			(session.panel != nil && ((token.ExtensionProfile != "" && token.ExtensionProfile != session.profileLens.ID) ||
				(token.ExtensionWorkspace != "" && token.ExtensionWorkspace != session.providerWorkspace()))) {
			return nil, ErrViewSessionForbidden
		}
		return session, nil
	}
	if session.owner.Kind == ViewOwnerRemoteDevice || token.Owner.Kind == ViewOwnerRemoteDevice {
		return authorizeRemoteDeviceView(session, token, extensionOnly)
	}
	if extensionOnly || s.clients == nil || strings.TrimSpace(token.AttachmentToken) == "" {
		return nil, ErrViewSessionForbidden
	}
	if err := s.clients.Authorize(
		ctx,
		session.profileLens,
		session.workspace,
		session.client,
		token.AttachmentToken,
	); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrViewSessionForbidden, err)
	}
	s.viewSessionMu.Lock()
	current := s.viewSessions[id]
	s.viewSessionMu.Unlock()
	if current != session {
		return nil, ErrViewSessionGone
	}
	return session, nil
}

// invalidStreamProof reports a stream token that does not match the view. A remote device stream also
// requires the device that opened the view, so a leaked stream URL does not reach it from another caller.
func invalidStreamProof(session *viewSession, token *SessionToken) bool {
	if session.isTranscript() {
		return false
	}
	if token.StreamToken == "" || token.StreamToken != session.streamToken {
		return true
	}
	remote := session.owner.Kind == ViewOwnerRemoteDevice || token.Owner.Kind == ViewOwnerRemoteDevice
	return remote && token.Owner != session.owner
}

// authorizeRemoteDeviceView admits only the remote device that opened the view. A remote device
// proves its identity on every bridged request; it has no client attachment.
func authorizeRemoteDeviceView(session *viewSession, token *SessionToken, extensionOnly bool) (*viewSession, error) {
	if extensionOnly || token.Owner != session.owner {
		return nil, ErrViewSessionForbidden
	}
	return session, nil
}

func (s *Service) removeViewSession(id string, session *viewSession, reason string) error {
	s.viewSessionMu.Lock()
	current := s.viewSessions[id]
	if current != session {
		s.viewSessionMu.Unlock()
		return nil
	}
	s.detachViewSessionLocked(session, reason)
	s.viewSessionMu.Unlock()
	return s.finishViewSessionClose(session, reason)
}

func (s *Service) finishViewSessionClose(session *viewSession, reason string) error {
	s.emitViewSessionEvent(session.ctx, EventViewSessionClosed, session)
	if s.viewPrograms == nil || session.staticPanel() {
		return nil
	}
	if err := s.closeViewProgram(
		session.ctx, session.profileLens, session.providerWorkspace(), session.extension, ViewCloseRequest{
			ViewSession: session.id,
			ProfileLens: session.profileLens,
			Reason:      strings.TrimSpace(reason),
		},
	); err != nil {
		return fmt.Errorf("cmd palette view: close program session: %w", err)
	}
	return nil
}

func (s *Service) detachViewSessionsLocked(match func(*viewSession) bool, reason string) []*viewSession {
	detached := make([]*viewSession, 0)
	for _, session := range s.viewSessions {
		if !match(session) {
			continue
		}
		s.detachViewSessionLocked(session, reason)
		detached = append(detached, session)
	}
	return detached
}

func (s *Service) detachViewSessionLocked(session *viewSession, reason string) {
	delete(s.viewSessions, session.id)
	s.rememberLiveCloseLocked(session)
	session.closeReason = reason
	if session.releasePanelRevision != nil {
		session.releasePanelRevision()
		session.releasePanelRevision = nil
	}
	if session.idleTimer != nil {
		session.idleTimer.Stop()
		session.idleTimer = nil
	}
	session.cancel()
	if session.hidden != nil {
		session.hidden.timer.Stop()
		session.hidden = nil
	}
	if session.coalescible != nil {
		session.coalescible.cancel()
		session.coalescible = nil
	}
	for generation, flight := range session.actions {
		flight.cancel()
		delete(session.actions, generation)
	}
	for id, subscriber := range session.subscribers {
		close(subscriber.frames)
		delete(session.subscribers, id)
	}
}
