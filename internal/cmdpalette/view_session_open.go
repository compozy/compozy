package cmdpalette

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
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
	if request.Panel != nil {
		existing, release, err := s.reservePanelOpen(ctx, request)
		if err != nil || release == nil {
			return existing, err
		}
		defer release()
	}
	session := newViewSession(ctx, &request, descriptor)
	var liveToken string
	if session.isTranscript() {
		liveToken = "vlt_" + uuid.NewV4().String()
		session.liveTokenHash = sha256.Sum256([]byte(liveToken))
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
	result, err := s.commitViewOpen(session, &validated, generation)
	if err != nil {
		s.discardOpeningLiveView(session)
		reason := "open_interrupted"
		if session.panel != nil {
			reason = "invalid_panel_frame"
		}
		return ViewSessionOpenResult{}, s.failViewSessionOpen(ctx, session, reason, err)
	}
	s.emitViewSessionEvent(ctx, EventViewSessionOpened, session)
	result.Token.LiveToken = liveToken
	return result, nil
}

func (s *Service) resolveProgramTarget(
	ctx context.Context, request *ViewSessionOpenRequest,
) (ViewDescriptor, error) {
	if request.Surface == ViewSurfaceTranscript {
		return ViewDescriptor{ID: request.View, Extension: request.Extension}, nil
	}
	if request.Owner.Kind != ViewOwnerRemoteDevice {
		client, err := s.resolveAttachedViewClient(ctx, request)
		if err != nil {
			return ViewDescriptor{}, err
		}
		request.Client = client
		request.Owner.Kind = ViewOwnerPaletteClient
	}
	var err error
	var descriptor ViewDescriptor
	if request.Panel != nil {
		descriptor = ViewDescriptor{
			ID: request.View, Extension: request.Panel.Extension, Program: true, Kind: ViewKindPanel,
		}
	} else {
		descriptor, err = s.ResolveView(ctx, request.ProfileLens, request.Workspace, request.View)
		if err != nil {
			return ViewDescriptor{}, err
		}
	}
	if !descriptor.Program || descriptor.Extension == "" {
		return ViewDescriptor{}, viewValidationError("view", "view %q is not programmable", descriptor.ID)
	}
	return descriptor, nil
}

func (s *Service) commitViewOpen(
	session *viewSession, frame *ViewFrame, generation uint64,
) (ViewSessionOpenResult, error) {
	s.viewSessionMu.Lock()
	defer s.viewSessionMu.Unlock()
	if session.isTranscript() && s.viewSessions[session.id] != session {
		return ViewSessionOpenResult{}, ErrViewSessionGone
	}
	if session.isTranscript() {
		if err := applyTranscriptFrameLocked(session, frame); err != nil {
			return ViewSessionOpenResult{}, err
		}
	}
	if err := s.acceptBoundPanelFrameLocked(session, *frame); err != nil {
		return ViewSessionOpenResult{}, err
	}
	session.instanceGeneration = generation
	s.viewSessions[session.id] = session
	s.acceptViewFrameLocked(session, *frame)
	return viewSessionOpenResult(session, session.lastFrame), nil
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
		return validateTranscriptViewOpen(request)
	case "", ViewSurfacePalette:
		if request.Owner.Kind == ViewOwnerRemoteDevice {
			return validateRemoteDeviceViewOpen(request)
		}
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

// validateRemoteDeviceViewOpen admits only session panels for an identified device. A remote
// device has no client on this daemon, so it never receives a client attachment.
func validateRemoteDeviceViewOpen(request *ViewSessionOpenRequest) error {
	owner := request.Owner
	if request.Panel == nil || strings.TrimSpace(owner.DeviceID) == "" || owner.SessionID != "" ||
		owner.BlockID != "" || request.Client != "" || request.ProfileLens.IsAggregate() {
		return ErrViewSessionForbidden
	}
	request.AttachmentToken = ""
	return nil
}

func validateTranscriptViewOpen(request *ViewSessionOpenRequest) error {
	if request.Panel != nil || request.Owner.Kind != ViewOwnerTranscriptBlock || request.Owner.SessionID == "" ||
		request.Owner.BlockID == "" || request.View == "" || request.Extension == "" ||
		request.ProfileLens.IsAggregate() {
		return ErrViewSessionForbidden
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
	ctx context.Context, request *ViewSessionOpenRequest, session *viewSession,
) (ViewFrame, uint64, error) {
	lifetime := session.ctx
	if request.Panel != nil {
		lifetime = ctx
	}
	openCtx, cancel := context.WithTimeout(lifetime, defaultViewOpenBudget)
	defer cancel()
	wire := ViewOpenRequest{
		ViewSession: session.id, View: session.view, ProfileLens: session.profileLens,
		Workspace: session.providerWorkspace(), Client: session.client, Args: cloneAnyMap(request.Args),
		Capabilities: slices.Clone(request.Capabilities),
	}
	if request.Panel != nil {
		wire.Session, wire.Host = &request.Panel.Session, &request.Panel.Host
	}
	if session.isTranscript() {
		wire.Surface, wire.Component, wire.Props = ViewSurfaceTranscript, request.View, request.Props
		wire.BlockID, wire.SessionID = session.owner.BlockID, session.owner.SessionID
	}
	frame, generation, err := s.requestInitialViewFrame(openCtx, session, wire)
	if err != nil {
		return ViewFrame{}, 0, s.failViewSessionOpen(ctx, session, "open_failed", err)
	}
	if request.Panel != nil && ctx.Err() != nil {
		return ViewFrame{}, 0, s.failViewSessionOpen(ctx, session, "open_canceled", ctx.Err())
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
	if session.panel != nil && frame.Payload == nil {
		return viewValidationError("payload.panel", "the initial panel frame requires a full tree")
	}
	if frame.Collection != nil {
		return viewValidationError("collection", "requires an existing revision")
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
