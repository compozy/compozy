package daemon

import (
	"bytes"
	"context"
	"image/png"

	"github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type browserAttachmentWriter struct{ state *bootState }

var _ browser.SessionAttachmentWriter = browserAttachmentWriter{}

func (s *bootState) configureMedia(cfg *browser.ServiceConfig) {
	cfg.Media = browser.MediaConfig{
		Attachments:     browserAttachmentWriter{s},
		UploadRoots:     s.browserUploadRoots,
		DefaultViewport: s.cfg.Browser.DefaultViewport,
	}
}

func (s *bootState) browserUploadRoots(ctx context.Context, a browser.Actor) ([]string, error) {
	if err := s.authorizeBrowser(ctx, a); err != nil {
		return nil, err
	}
	if a.WorkspaceID == workspaceaccess.UserSelector {
		ws, err := s.workspaceResolver.ResolveUser(ctx, a.ProfileID)
		if err != nil {
			return nil, err
		}
		return append([]string{ws.RootDir}, ws.AdditionalDirs...), nil
	}
	profile, err := s.profiles.ProfileName(ctx, a.ProfileID)
	if err != nil {
		return nil, err
	}
	ws, err := s.workspaceResolver.ResolveForProfile(ctx, a.WorkspaceID, profile)
	if err != nil || ws.ID != a.WorkspaceID {
		return nil, mediaScopeDenied()
	}
	return append([]string{ws.RootDir}, ws.AdditionalDirs...), nil
}

func mediaScopeDenied() error {
	return &browser.Error{
		Code:    browser.ErrorCodePermissionDenied,
		Message: "Select a session in this workspace and profile.",
	}
}

func (w browserAttachmentWriter) StorePNG(
	ctx context.Context,
	profile, workspace, target, name string,
	data []byte,
) (string, error) {
	s := w.state
	if s.sessions == nil || s.sessionAttachments == nil || target == "" || profile == "" || workspace == "" {
		return "", mediaScopeDenied()
	}
	if workspace == workspaceaccess.UserSelector {
		workspace = ""
	}
	info, err := s.sessions.Status(ctx, target)
	if err != nil || info == nil || info.Type == session.SessionTypeTriage || info.ID != target ||
		info.ProfileID != profile ||
		info.WorkspaceID != workspace {
		return "", mediaScopeDenied()
	}
	if _, err = png.DecodeConfig(bytes.NewReader(data)); err != nil {
		return "", err
	}
	ref, err := s.sessionAttachments.Put(
		ctx,
		attachments.PutRequest{WorkspaceID: workspace, SessionID: target, Name: name, Data: data},
	)
	return ref.ID, err
}
