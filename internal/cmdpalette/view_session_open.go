package cmdpalette

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"uuid"
)

const defaultViewOpenBudget = 5 * time.Second

// OpenSession binds a program session to its owner and extension instance.
func (s *Service) OpenSession(
	ctx context.Context,
	request ViewSessionOpenRequest,
) (ViewSessionOpenResult, error) {
	if err := s.validateViewSessionOpen(ctx, &request); err != nil {
		return ViewSessionOpenResult{}, err
	}
	descriptor, err := s.resolveProgramTarget(ctx, &request)
	if err != nil {
		return ViewSessionOpenResult{}, err
	}
	session := newViewSession(ctx, &request, descriptor)
	token := SessionToken{ViewSession: session.id, StreamToken: session.streamToken}
	if session.isTranscript() {
		token.LiveToken = "vlt_" + uuid.NewV4().String()
		session.liveTokenHash = sha256.Sum256([]byte(token.LiveToken))
		if err := s.reserveLiveView(session); err != nil {
			session.cancel()
			return ViewSessionOpenResult{}, err
		}
	}

	validated, generation, err := s.openInitialViewFrame(ctx, &request, session)
	if err != nil {
		s.discardOpeningLiveView(session)
		return ViewSessionOpenResult{}, err
	}
	firstFrame, err := s.commitViewOpen(session, &validated, generation)
	if err != nil {
		s.discardOpeningLiveView(session)
		return ViewSessionOpenResult{}, s.failViewSessionOpen(ctx, session, "open_interrupted", err)
	}
	s.emitViewSessionEvent(ctx, EventViewSessionOpened, session)
	return ViewSessionOpenResult{ProfileLens: request.ProfileLens, Token: token, FirstFrame: firstFrame}, nil
}

func (s *Service) resolveProgramTarget(
	ctx context.Context, request *ViewSessionOpenRequest,
) (ViewDescriptor, error) {
	if request.Surface == ViewSurfaceTranscript {
		return ViewDescriptor{ID: request.View, Extension: request.Extension}, nil
	}
	client, err := s.resolveAttachedViewClient(ctx, request)
	if err != nil {
		return ViewDescriptor{}, err
	}
	request.Client = client
	request.Owner.Kind = ViewOwnerPaletteClient
	descriptor, err := s.ResolveView(ctx, request.ProfileLens, request.Workspace, request.View)
	if err != nil {
		return ViewDescriptor{}, err
	}
	if !descriptor.Program || descriptor.Extension == "" {
		return ViewDescriptor{}, viewValidationError("view", "view %q is not programmable", descriptor.ID)
	}
	return descriptor, nil
}

func (s *Service) commitViewOpen(session *viewSession, frame *ViewFrame, generation uint64) (ViewFrame, error) {
	s.viewSessionMu.Lock()
	defer s.viewSessionMu.Unlock()
	if session.isTranscript() && s.viewSessions[session.id] != session {
		return ViewFrame{}, ErrViewSessionGone
	}
	if session.isTranscript() {
		if err := applyTranscriptFrameLocked(session, frame); err != nil {
			return ViewFrame{}, err
		}
	}
	session.instanceGeneration = generation
	s.viewSessions[session.id] = session
	s.acceptViewFrameLocked(session, *frame)
	return cloneViewFrame(session.lastFrame), nil
}

func (s *Service) validateViewSessionOpen(ctx context.Context, request *ViewSessionOpenRequest) error {
	if ctx == nil {
		return errors.New("cmd palette view: context is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil || s.viewPrograms == nil {
		return errors.New("cmd palette view: program provider is unavailable")
	}
	if request.Workspace == "" && request.Surface != ViewSurfaceTranscript {
		return errors.New("cmd palette view: workspace is required")
	}
	if err := request.ProfileLens.Validate(); err != nil {
		return err
	}
	switch request.Surface {
	case ViewSurfaceTranscript:
		if request.Owner.Kind != ViewOwnerTranscriptBlock || request.Owner.SessionID == "" ||
			request.Owner.BlockID == "" || request.View == "" || request.Extension == "" ||
			request.ProfileLens.IsAggregate() {
			return ErrViewSessionForbidden
		}
		return nil
	case "", ViewSurfacePalette:
		if request.Owner != (ViewSessionOwner{}) && request.Owner != (ViewSessionOwner{Kind: ViewOwnerPaletteClient}) {
			return ErrViewSessionForbidden
		}
	default:
		return viewValidationError("surface", "unknown view session surface %q", request.Surface)
	}
	if s.clients == nil || strings.TrimSpace(request.AttachmentToken) == "" {
		return ErrClientUnauthorized
	}
	return nil
}

func newViewSession(
	ctx context.Context,
	request *ViewSessionOpenRequest,
	descriptor ViewDescriptor,
) *viewSession {
	sessionCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	return &viewSession{
		id: "vs_" + uuid.NewV4().String(), streamToken: "vst_" + uuid.NewV4().String(),
		profileLens: request.ProfileLens,
		workspace:   request.Workspace, client: request.Client, view: descriptor.ID,
		extension: descriptor.Extension, owner: request.Owner, footer: request.Footer,
		kind: descriptor.Kind, ctx: sessionCtx, cancel: cancel,
		handlers: make(map[string]uint64), coalescibleHandlers: make(map[string]struct{}),
		ackedEffects:        make(map[string]struct{}),
		subscribers:         make(map[uint64]chan ViewFrame),
		rejectedGenerations: make(map[uint64]struct{}),
		actions:             make(map[uint64]viewEventFlight),
	}
}

func (s *Service) openInitialViewFrame(
	ctx context.Context, request *ViewSessionOpenRequest, session *viewSession,
) (ViewFrame, uint64, error) {
	openCtx, cancel := context.WithTimeout(session.ctx, defaultViewOpenBudget)
	defer cancel()
	wire := ViewOpenRequest{
		ViewSession: session.id, View: session.view, ProfileLens: session.profileLens,
		Workspace: session.workspace, Client: session.client, Args: cloneAnyMap(request.Args),
	}
	if session.isTranscript() {
		wire.Surface, wire.Component, wire.Props = ViewSurfaceTranscript, request.View, request.Props
		wire.BlockID, wire.SessionID = session.owner.BlockID, session.owner.SessionID
	}
	frame, generation, err := s.viewPrograms.OpenProgram(openCtx, session.extension, wire)
	if err != nil {
		return ViewFrame{}, 0, s.failViewSessionOpen(ctx, session, "open_failed", err)
	}
	validated, err := validateFrameForSession(session, &frame)
	if err == nil {
		err = validateInitialViewFrame(session, &validated)
	}
	if err != nil {
		return ViewFrame{}, 0, s.failViewSessionOpen(ctx, session, "invalid_first_frame", err)
	}
	return validated, generation, nil
}

func validateInitialViewFrame(session *viewSession, frame *ViewFrame) error {
	if frame.ViewSession != session.id || frame.Generation != 0 || frame.InReplyTo != 0 {
		return errors.New("cmd palette view: first frame must match the session with generation and reply zero")
	}
	if session.isTranscript() && frame.Block == nil {
		return errors.New("transcript view: first frame requires a block")
	}
	return nil
}

func (s *Service) failViewSessionOpen(
	ctx context.Context,
	session *viewSession,
	reason string,
	cause error,
) error {
	session.cancel()
	cleanupErr := s.closeViewProgram(
		ctx, session.profileLens, session.workspace, session.extension, ViewCloseRequest{
			ViewSession: session.id,
			ProfileLens: session.profileLens,
			Reason:      reason,
		},
	)
	return errors.Join(cause, cleanupErr)
}

func (s *Service) resolveAttachedViewClient(
	ctx context.Context,
	request *ViewSessionOpenRequest,
) (ClientID, error) {
	if request.Client != "" {
		if err := s.clients.Authorize(
			ctx,
			request.ProfileLens,
			request.Workspace,
			request.Client,
			request.AttachmentToken,
		); err != nil {
			return "", fmt.Errorf("%w: %v", ErrClientUnauthorized, err)
		}
		return request.Client, nil
	}
	clients, err := s.clients.AttachedClients(ctx, request.ProfileLens, request.Workspace)
	if err != nil {
		return "", fmt.Errorf("cmd palette view: list attached clients: %w", err)
	}
	var matched ClientID
	for _, candidate := range clients {
		if err := s.clients.Authorize(
			ctx,
			request.ProfileLens,
			request.Workspace,
			candidate.ID,
			request.AttachmentToken,
		); err != nil {
			continue
		}
		if matched != "" {
			return "", ErrClientUnauthorized
		}
		matched = candidate.ID
	}
	if matched == "" {
		return "", ErrClientUnauthorized
	}
	return matched, nil
}
