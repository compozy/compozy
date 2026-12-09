package cmdpalette

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"uuid"
)

const defaultViewOpenBudget = 5 * time.Second

// OpenSession creates one client- and extension-instance-bound program session.
func (s *Service) OpenSession(
	ctx context.Context,
	request ViewSessionOpenRequest,
) (ViewSessionOpenResult, error) {
	if err := s.validateViewSessionOpen(ctx, request); err != nil {
		return ViewSessionOpenResult{}, err
	}
	client, err := s.resolveAttachedViewClient(ctx, request)
	if err != nil {
		return ViewSessionOpenResult{}, err
	}
	request.Client = client
	if request.Panel != nil {
		existing, release, err := s.reservePanelOpen(ctx, request)
		if err != nil || release == nil {
			return existing, err
		}
		defer release()
	}
	descriptor, err := s.resolveViewSessionDescriptor(ctx, request)
	if err != nil {
		return ViewSessionOpenResult{}, err
	}
	if !descriptor.Program || descriptor.Extension == "" {
		return ViewSessionOpenResult{}, viewValidationError(
			"view",
			"view %q is not programmable",
			descriptor.ID,
		)
	}

	session := newViewSession(ctx, request, descriptor)
	validated, err := s.openInitialViewFrame(ctx, request, descriptor, session)
	if err != nil {
		return ViewSessionOpenResult{}, err
	}
	s.viewSessionMu.Lock()
	if err := s.acceptBoundPanelFrameLocked(session, validated); err != nil {
		s.viewSessionMu.Unlock()
		return ViewSessionOpenResult{}, s.failViewSessionOpen(ctx, session, "invalid_panel_frame", err)
	}
	s.viewSessions[session.id] = session
	s.acceptViewFrameLocked(session, validated)
	result := viewSessionOpenResult(session, session.lastFrame)
	s.viewSessionMu.Unlock()
	s.emitViewSessionEvent(ctx, EventViewSessionOpened, session)

	return result, nil
}

func (s *Service) resolveViewSessionDescriptor(
	ctx context.Context, request ViewSessionOpenRequest,
) (ViewDescriptor, error) {
	if request.Panel != nil {
		return ViewDescriptor{
			ID:        request.View,
			Extension: request.Panel.Extension,
			Program:   true,
			Kind:      ViewKindPanel,
		}, nil
	}
	return s.ResolveView(ctx, request.ProfileLens, request.Workspace, request.View)
}

func (s *Service) validateViewSessionOpen(ctx context.Context, request ViewSessionOpenRequest) error {
	if ctx == nil {
		return errors.New("cmd palette view: context is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil || s.viewPrograms == nil {
		return errors.New("cmd palette view: program provider is unavailable")
	}
	if request.Workspace == "" {
		return errors.New("cmd palette view: workspace is required")
	}
	if err := request.ProfileLens.Validate(); err != nil {
		return err
	}
	if s.clients == nil || strings.TrimSpace(request.AttachmentToken) == "" {
		return ErrClientUnauthorized
	}
	return nil
}

func newViewSession(
	ctx context.Context,
	request ViewSessionOpenRequest,
	descriptor ViewDescriptor,
) *viewSession {
	sessionCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	return &viewSession{
		id: "vs_" + uuid.NewV4().String(), streamToken: "vst_" + uuid.NewV4().String(),
		profileLens: request.ProfileLens,
		workspace:   request.Workspace, client: request.Client, view: descriptor.ID,
		extension: descriptor.Extension,
		kind:      descriptor.Kind, ctx: sessionCtx, cancel: cancel,
		resync:        slices.Contains(request.Capabilities, ViewCapabilityResync),
		collection:    slices.Contains(request.Capabilities, ViewCapabilityCollection),
		hiddenTimeout: request.HiddenTimeout, panel: request.Panel,
		handlers: make(map[string]uint64), coalescibleHandlers: make(map[string]struct{}),
		ackedEffects:        make(map[string]struct{}),
		subscribers:         make(map[uint64]*viewFrameSubscriber),
		rejectedGenerations: make(map[uint64]struct{}),
		actions:             make(map[uint64]viewEventFlight),
	}
}

func (s *Service) openInitialViewFrame(
	ctx context.Context,
	request ViewSessionOpenRequest,
	descriptor ViewDescriptor,
	session *viewSession,
) (ViewFrame, error) {
	lifetime := session.ctx
	if request.Panel != nil {
		lifetime = ctx
	}
	openCtx, cancel := context.WithTimeout(lifetime, defaultViewOpenBudget)
	defer cancel()
	open := ViewOpenRequest{
		ViewSession:  session.id,
		View:         descriptor.ID,
		ProfileLens:  request.ProfileLens,
		Workspace:    session.providerWorkspace(),
		Client:       request.Client,
		Args:         cloneAnyMap(request.Args),
		Capabilities: slices.Clone(request.Capabilities),
	}
	if request.Panel != nil {
		open.Session, open.Host = &request.Panel.Session, &request.Panel.Host
	}
	frame, generation, err := s.requestInitialViewFrame(openCtx, session, open)
	if err != nil {
		return ViewFrame{}, s.failViewSessionOpen(ctx, session, "open_failed", err)
	}
	session.instanceGeneration = generation
	if request.Panel != nil && ctx.Err() != nil {
		return ViewFrame{}, s.failViewSessionOpen(ctx, session, "open_canceled", ctx.Err())
	}
	validated, err := validateViewFrame(descriptor.Kind, frame)
	if err != nil {
		return ViewFrame{}, s.failViewSessionOpen(ctx, session, "invalid_first_frame", err)
	}
	if validated.ViewSession != session.id || validated.Generation != 0 || validated.InReplyTo != 0 {
		err = errors.New("cmd palette view: first frame must match the session with generation and reply zero")
		return ViewFrame{}, s.failViewSessionOpen(ctx, session, "invalid_first_frame", err)
	}
	if request.Panel != nil && validated.Payload == nil {
		err = viewValidationError("payload.panel", "the initial panel frame requires a full tree")
		return ViewFrame{}, s.failViewSessionOpen(ctx, session, "invalid_first_frame", err)
	}
	if validated.Collection != nil {
		err = viewValidationError("collection", "requires an existing revision")
		return ViewFrame{}, s.failViewSessionOpen(ctx, session, "invalid_first_frame", err)
	}
	return validated, nil
}

func (s *Service) failViewSessionOpen(
	ctx context.Context,
	session *viewSession,
	reason string,
	cause error,
) error {
	session.cancel()
	if session.staticPanel() {
		return cause
	}
	cleanupErr := s.closeViewProgram(
		ctx, session.profileLens, session.providerWorkspace(), session.extension, ViewCloseRequest{
			ViewSession: session.id,
			ProfileLens: session.profileLens,
			Reason:      reason,
		},
	)
	return errors.Join(cause, cleanupErr)
}

func (s *Service) resolveAttachedViewClient(
	ctx context.Context,
	request ViewSessionOpenRequest,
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
