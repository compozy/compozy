package components

import (
	"cmp"
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cmdpalette"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcriptblock"
)

var ErrComponentNotLive = errors.New("component_not_live")

type LiveViews interface {
	OpenSession(context.Context, cmdpalette.ViewSessionOpenRequest) (cmdpalette.ViewSessionOpenResult, error)
	SubscribeTranscriptFrames(
		context.Context, cmdpalette.SessionToken,
	) (cmdpalette.ViewFrame, <-chan cmdpalette.ViewFrame, func(), func() string, error)
	AdmitEvent(context.Context, cmdpalette.SessionToken, cmdpalette.ViewEvent) error
	CloseSession(context.Context, cmdpalette.SessionToken, string) error
	TranscriptFrameBlock(cmdpalette.ViewSessionOwner, string, string) (transcriptblock.Block, error)
	CloseTranscriptViews(context.Context, string) error
}

func WithLiveViews(resolve func() LiveViews) Option {
	return func(s *Service) { s.liveViews = resolve }
}

func (s *Service) OpenLive(
	ctx context.Context, info *session.Info, blockID, profileName string,
) (cmdpalette.ViewSessionOpenResult, error) {
	snapshot, err := s.loadActionSnapshot(ctx, info.ID, blockID)
	if err != nil {
		return cmdpalette.ViewSessionOpenResult{}, err
	}
	record := &snapshot.record
	prefix := extensionpkg.QualifiedComponentID(record.Extension, "")
	component, owned := strings.CutPrefix(record.ComponentID, prefix)
	if !record.Live || record.Status != store.ComponentOK || record.Extension == "" || !owned || component == "" ||
		info.ArchivedAt != nil {
		return cmdpalette.ViewSessionOpenResult{}, ErrComponentNotLive
	}
	views, err := s.liveViewService()
	if err != nil {
		return cmdpalette.ViewSessionOpenResult{}, err
	}
	lens := cmdpalette.ScopedProfileLens(
		cmdpalette.ProfileLensID(cmp.Or(info.ProfileID, store.DefaultProfileID)), profileName,
	)
	result, err := views.OpenSession(ctx, cmdpalette.ViewSessionOpenRequest{
		Surface: cmdpalette.ViewSurfaceTranscript, Owner: liveOwner(info.ID, record.BlockID),
		ProfileLens: lens, Workspace: cmdpalette.WorkspaceID(info.WorkspaceID),
		View: component, Extension: record.Extension, Props: record.Props, Footer: snapshot.block.Footer,
	})
	switch {
	case errors.Is(err, tools.ErrToolUnavailable), errors.Is(err, cmdpalette.ErrViewSessionGone),
		errors.Is(err, extensionpkg.ErrExtensionNotFound):
		return cmdpalette.ViewSessionOpenResult{}, extensionpkg.ErrComponentExtensionInactive
	case errors.Is(err, extensionpkg.ErrComponentUnknown), errors.Is(err, extensionpkg.ErrComponentPropsInvalid),
		errors.Is(err, extensionpkg.ErrComponentNoLiveProvider):
		return cmdpalette.ViewSessionOpenResult{}, ErrComponentNotLive
	default:
		return result, err
	}
}

type LiveReference struct {
	SessionID   string
	BlockID     string
	ViewSession string
	LiveToken   string
	StreamToken string
}

func (r LiveReference) token() cmdpalette.SessionToken {
	return cmdpalette.SessionToken{
		ViewSession: r.ViewSession, Owner: liveOwner(r.SessionID, r.BlockID),
		LiveToken: r.LiveToken, StreamToken: r.StreamToken,
	}
}

func liveOwner(sessionID, blockID string) cmdpalette.ViewSessionOwner {
	return cmdpalette.ViewSessionOwner{
		Kind:      cmdpalette.ViewOwnerTranscriptBlock,
		SessionID: sessionID,
		BlockID:   blockID,
	}
}

func (s *Service) SubscribeLive(
	ctx context.Context, ref LiveReference,
) (cmdpalette.ViewFrame, <-chan cmdpalette.ViewFrame, func(), func() string, error) {
	views, err := s.liveViewService()
	if err != nil {
		return cmdpalette.ViewFrame{}, nil, nil, nil, err
	}
	return views.SubscribeTranscriptFrames(ctx, ref.token())
}

func (s *Service) LiveFrame(
	ctx context.Context, info *session.Info, frame cmdpalette.ViewFrame,
) contract.SessionComponentLiveFrame {
	result := contract.SessionComponentLiveFrame{
		ViewSession: frame.ViewSession, Revision: frame.Revision, InReplyTo: frame.InReplyTo,
		Generation: frame.Generation, Block: frame.Block, Patch: frame.Patch, Effects: frame.Effects,
		Handlers: frame.Handlers, AvailableActionIDs: []string{},
	}
	owner, actions := frame.TranscriptActionSource()
	if len(actions) == 0 {
		return result
	}
	ids, err := s.liveFrameActions(ctx, info, owner, actions)
	if err != nil {
		s.logger.WarnContext(ctx, "component live action availability unavailable",
			"session_id", info.ID, "view_session", frame.ViewSession, "revision", frame.Revision, "error", err)
		return result
	}
	result.AvailableActionIDs = ids
	return result
}

func (s *Service) liveFrameActions(
	ctx context.Context, info *session.Info, owner string, actions map[string]transcriptblock.Action,
) ([]string, error) {
	if sessions := s.actionDependencies().Sessions; sessions != nil {
		current, err := sessions.Status(ctx, info.ID)
		if err != nil {
			return nil, err
		}
		if current == nil {
			return nil, session.ErrSessionNotFound
		}
		info = current
	}
	return s.availableActions(ctx, info, owner, actions)
}

func (s *Service) AdmitLiveEvent(ctx context.Context, ref LiveReference, event cmdpalette.ViewEvent) error {
	views, err := s.liveViewService()
	if err != nil {
		return err
	}
	return views.AdmitEvent(ctx, ref.token(), event)
}

func (s *Service) CloseLive(ctx context.Context, ref LiveReference) error {
	views, err := s.liveViewService()
	if err != nil {
		return err
	}
	return views.CloseSession(ctx, ref.token(), "closed")
}

func (s *Service) liveViewService() (LiveViews, error) {
	if s.liveViews != nil {
		if views := s.liveViews(); views != nil {
			return views, nil
		}
	}
	return nil, errors.New("component live runtime unavailable")
}

func (s *Service) liveActionBlock(sessionID string, ref ActionReference) (transcriptblock.Block, error) {
	views, err := s.liveViewService()
	if err != nil {
		return transcriptblock.Block{}, cmdpalette.ErrLiveViewNotFound
	}
	block, err := views.TranscriptFrameBlock(liveOwner(sessionID, ref.BlockID), ref.ViewSession, ref.Revision)
	if errors.Is(err, cmdpalette.ErrViewEventRevisionStale) {
		return transcriptblock.Block{}, ErrActionStale
	}
	return block, err
}
