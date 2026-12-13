package cmdpalette

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/transcriptblock"
)

const (
	liveViewsPerSession      = 16
	liveViewIdle             = 30 * time.Second
	liveTombstoneTTL         = 10 * time.Minute
	liveTombstonesPerSession = 64
	liveIdleReason           = "live_idle"
	liveCircuitReason        = "circuit_broken"
)

var (
	ErrLiveViewNotFound = errors.New("component_live_not_found")
	ErrLiveViewLimit    = errors.New("component_live_limit")
)

type liveViewTombstone struct {
	owner           ViewSessionOwner
	liveTokenHash   [32]byte
	streamTokenHash [32]byte
	closedAt        time.Time
	closeOrder      uint64
}

func (v *viewSession) isTranscript() bool { return v.owner.Kind == ViewOwnerTranscriptBlock }

func (s *Service) reserveLiveView(v *viewSession) error {
	s.viewSessionMu.Lock()
	defer s.viewSessionMu.Unlock()
	if s.liveClosing {
		return ErrViewSessionGone
	}
	count := 0
	for _, current := range s.viewSessions {
		if current.isTranscript() && v.owner.SessionID == current.owner.SessionID {
			count++
		}
	}
	if count >= liveViewsPerSession {
		return ErrLiveViewLimit
	}
	v.liveRevisions = make(map[string]struct{})
	s.viewSessions[v.id] = v
	return nil
}

func (s *Service) discardOpeningLiveView(v *viewSession) {
	if !v.isTranscript() {
		return
	}
	s.viewSessionMu.Lock()
	if s.viewSessions[v.id] == v {
		delete(s.viewSessions, v.id)
	}
	s.viewSessionMu.Unlock()
}

func (s *Service) armViewIdleLocked(v *viewSession) {
	if (v.isTranscript() || v.panel != nil) && len(v.subscribers) == 0 && v.idleTimer == nil {
		v.idleTimerVersion++
		version := v.idleTimerVersion
		v.idleDeadline = s.now().Add(liveViewIdle)
		v.idleTimer = time.AfterFunc(liveViewIdle, func() { s.expireLiveViewTimer(v.id, version) })
	}
}

func (s *Service) expireLiveView(id string) {
	s.expireLiveViewTimer(id, 0)
}

func (s *Service) expireLiveViewTimer(id string, version uint64) {
	s.viewSessionMu.Lock()
	v := s.viewSessions[id]
	if v == nil || v.idleTimer == nil ||
		(version == 0 && s.now().Before(v.idleDeadline)) ||
		(version != 0 && version != v.idleTimerVersion) {
		s.viewSessionMu.Unlock()
		return
	}
	reason := liveIdleReason
	if v.panel != nil {
		reason = "panel_idle"
	}
	s.detachViewSessionLocked(v, reason)
	s.viewSessionMu.Unlock()
	if err := s.finishViewSessionClose(v, reason); err != nil {
		s.logger.Warn("close idle view", "view_session", v.id, "error", err)
	}
}

func (s *Service) rememberLiveCloseLocked(v *viewSession) {
	if !v.isTranscript() || v.providerBlock == nil {
		return
	}
	now := s.now()
	oldestID := ""
	var oldest uint64
	count := 0
	for id, closed := range s.liveTombstones {
		if !now.Before(closed.closedAt.Add(liveTombstoneTTL)) {
			delete(s.liveTombstones, id)
			continue
		}
		if closed.owner.SessionID == v.owner.SessionID {
			count++
			if oldestID == "" || closed.closeOrder < oldest {
				oldestID, oldest = id, closed.closeOrder
			}
		}
	}
	if count >= liveTombstonesPerSession {
		delete(s.liveTombstones, oldestID)
	}
	s.liveCloseOrder++
	s.liveTombstones[v.id] = liveViewTombstone{
		owner: v.owner, liveTokenHash: v.liveTokenHash, streamTokenHash: sha256.Sum256([]byte(v.streamToken)),
		closedAt: now, closeOrder: s.liveCloseOrder,
	}
}

func (s *Service) lookupViewOwnerLocked(token *SessionToken, stream bool) (*viewSession, error) {
	id := strings.TrimSpace(token.ViewSession)
	v := s.viewSessions[id]
	if token.Owner.Kind != ViewOwnerTranscriptBlock {
		if v == nil {
			return nil, ErrViewSessionGone
		}
		if v.isTranscript() && token.Extension == "" {
			return nil, ErrViewSessionForbidden
		}
		if v.isTranscript() && v.providerBlock == nil {
			return nil, ErrViewSessionGone
		}
		return v, nil
	}
	if v != nil {
		return authorizeLiveView(v, token, stream)
	}
	closed, found := s.liveTombstones[id]
	if !found || !s.now().Before(closed.closedAt.Add(liveTombstoneTTL)) {
		delete(s.liveTombstones, id)
		return nil, ErrLiveViewNotFound
	}
	if closed.owner != token.Owner {
		return nil, ErrLiveViewNotFound
	}
	if !validLiveToken(token, stream, closed.liveTokenHash, closed.streamTokenHash) {
		return nil, ErrViewSessionForbidden
	}
	return nil, ErrViewSessionGone
}

func authorizeLiveView(v *viewSession, token *SessionToken, stream bool) (*viewSession, error) {
	if v.owner != token.Owner || v.providerBlock == nil {
		return nil, ErrLiveViewNotFound
	}
	if !validLiveToken(token, stream, v.liveTokenHash, sha256.Sum256([]byte(v.streamToken))) {
		return nil, ErrViewSessionForbidden
	}
	return v, nil
}

func validLiveToken(token *SessionToken, stream bool, liveHash, streamHash [32]byte) bool {
	if stream {
		return matchesViewToken(token.StreamToken, streamHash)
	}
	return matchesViewToken(token.LiveToken, liveHash)
}

func matchesViewToken(token string, expected [32]byte) bool {
	actual := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(actual[:], expected[:]) == 1
}

// TranscriptFrameBlock resolves a frame under the same revision fence as handler events.
func (s *Service) TranscriptFrameBlock(
	owner ViewSessionOwner, viewID, revision string,
) (transcriptblock.Block, error) {
	s.expireLiveView(viewID)
	s.viewSessionMu.Lock()
	defer s.viewSessionMu.Unlock()
	v := s.viewSessions[viewID]
	if v == nil || !v.isTranscript() || v.owner != owner || v.providerBlock == nil {
		return transcriptblock.Block{}, ErrLiveViewNotFound
	}
	if v.currentRevision != revision {
		return transcriptblock.Block{}, ErrViewEventRevisionStale
	}
	return *cloneTranscriptBlock(v.lastFrame.transcriptBlock()), nil
}

func (s *Service) CloseTranscriptViews(ctx context.Context, sessionID string) error {
	reason := "session_stopped"
	s.viewSessionMu.Lock()
	if sessionID == "" {
		reason = "shutdown"
		s.liveClosing = true
	}
	closed := s.detachViewSessionsLocked(func(v *viewSession) bool {
		return v.isTranscript() && (sessionID == "" || v.owner.SessionID == sessionID)
	}, reason)
	s.viewSessionMu.Unlock()

	var closeErr error
	for _, v := range closed {
		if v.providerBlock == nil {
			continue
		}
		if sessionID == "" || ctx.Err() != nil {
			s.emitViewSessionEvent(ctx, EventViewSessionClosed, v)
			continue
		}
		closeErr = errors.Join(closeErr, s.finishViewSessionClose(v, reason))
	}
	return closeErr
}

func (s *Service) logTranscriptViewLifecycle(ctx context.Context, event EventName, v *viewSession) {
	attrs := []any{
		"session_id", v.owner.SessionID, "block_id", v.owner.BlockID, "workspace_id", v.workspace,
		"view_session", v.id, "extension", v.extension, "component", v.view,
	}
	switch event {
	case EventViewSessionOpened:
		s.logger.InfoContext(ctx, "component.live_open", attrs...)
	case EventViewSessionClosed:
		s.logger.InfoContext(ctx, "component.live_close", append(attrs, "reason", v.closeReason)...)
	}
}
