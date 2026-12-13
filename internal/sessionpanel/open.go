package sessionpanel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cmdpalette"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/windowmanager"
)

type PanelOpenRequest struct {
	AttachmentToken string   `json:"attachment_token"`
	HostID          string   `json:"host_id,omitempty"`
	ProtocolVersion int      `json:"protocol_version,omitzero"`
	Capabilities    []string `json:"capabilities,omitempty"`
	Blocks          []string `json:"blocks,omitempty"`
}

type PanelOpenResponse struct {
	ViewSession  string                                  `json:"view_session"`
	StreamToken  string                                  `json:"stream_token"`
	LastEventSeq int64                                   `json:"last_event_seq,omitempty"`
	Revision     string                                  `json:"revision"`
	FirstFrame   cmdpalette.ViewFrame                    `json:"first_frame"`
	Capabilities extensionprotocol.PanelHostCapabilities `json:"capabilities"`
	Missing      []string                                `json:"missing,omitempty"`
}

// OpenOrigin names the host that opens a panel. A local host proves a client attachment in
// AttachmentWorkspace. A controller computer that reaches this daemon through its remote bridge
// has no client here, so RemoteDevice names the authenticated device instead.
type OpenOrigin struct {
	AttachmentWorkspace windowmanager.WorkspaceID
	RemoteDevice        string
}

func (s *Service) Open(
	ctx context.Context,
	scope Scope,
	panel string,
	request PanelOpenRequest,
	origin OpenOrigin,
) (PanelOpenResponse, error) {
	key := panelKey{scope, panel}
	info, item, err := s.resolve(ctx, key)
	if err != nil {
		return PanelOpenResponse{}, err
	}
	if !item.Healthy {
		return PanelOpenResponse{}, unavailable(item.Extension)
	}
	if request.ProtocolVersion != 0 && request.ProtocolVersion != ProtocolVersion {
		return PanelOpenResponse{}, protocolMismatch(request.ProtocolVersion)
	}
	hostID := strings.TrimSpace(request.HostID)
	if len(hostID) > 128 {
		return PanelOpenResponse{}, invalidInput("host_id exceeds 128 bytes")
	}
	host := HostCapabilities(request.Blocks, request.Capabilities)
	annotation := info.Annotation
	bound := &cmdpalette.BoundPanelView{
		Extension: item.Extension, Host: host, HostID: hostID,
		Session: extensionprotocol.PanelSessionContext{
			ID: info.ID, Workspace: scope.Workspace, ProfileID: string(scope.Profile.ID),
			Annotation: extensionprotocol.PanelAnnotation{
				Namespace: annotation.Namespace, Key: annotation.Key,
				Kind: annotation.Kind, Name: annotation.Name, Fold: annotation.Fold,
			},
		},
		Accept: func(previous *extensionprotocol.Panel, frame cmdpalette.ViewFrame) (*extensionprotocol.Panel, error) {
			return s.accept(key, item, previous, frame)
		},
		Retain: func(revision string) func() { return s.retainRevision(key, revision) },
	}
	if !item.Manifest.Program {
		bound.Initial = func(ctx context.Context) (*extensionprotocol.Panel, error) {
			result, err := s.readSource(ctx, scope, item, PanelReadQuery{Limit: 50})
			return result.Tree, err
		}
	}
	open := cmdpalette.ViewSessionOpenRequest{
		ProfileLens: scope.Profile, View: panel, Panel: bound,
		Capabilities: host.Capabilities, HiddenTimeout: cmdpalette.ViewSessionHiddenTimeout,
	}
	if err := origin.bind(&open, scope, request.AttachmentToken); err != nil {
		return PanelOpenResponse{}, openError(item.Extension, err)
	}
	openCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	result, err := s.openView(openCtx, open)
	if err != nil {
		return PanelOpenResponse{}, openError(item.Extension, err)
	}
	if result.PanelHost != nil {
		host = *result.PanelHost
	}
	response := PanelOpenResponse{
		ViewSession:  result.Token.ViewSession,
		StreamToken:  result.Token.StreamToken,
		LastEventSeq: result.LastEventSeq,
		Revision:     result.FirstFrame.Revision,
		FirstFrame:   result.FirstFrame,
		Capabilities: host,
	}
	for _, required := range result.FirstFrame.Payload.Panel.Requires {
		if !slices.Contains(host.Blocks, required) && !slices.Contains(host.Capabilities, required) {
			response.Missing = append(response.Missing, required)
		}
	}
	return response, nil
}

// bind sets the view owner and partition. A remote device opens in the session data workspace. A
// local host proves its attachment in that workspace or in the global desktop.
func (origin OpenOrigin) bind(open *cmdpalette.ViewSessionOpenRequest, scope Scope, attachmentToken string) error {
	dataPartition := windowmanager.WorkspaceID(scope.Workspace)
	if dataPartition == "" {
		dataPartition = windowmanager.UserDesktopWorkspaceID
	}
	open.Workspace = cmdpalette.WorkspaceID(dataPartition)
	if origin.RemoteDevice != "" {
		open.Owner = cmdpalette.RemoteDeviceViewOwner(origin.RemoteDevice)
		return nil
	}
	attachmentWorkspace := origin.AttachmentWorkspace
	if attachmentWorkspace == "" {
		attachmentWorkspace = dataPartition
	}
	if attachmentWorkspace != dataPartition && attachmentWorkspace != windowmanager.GlobalDesktopWorkspaceID {
		return cmdpalette.ErrClientUnauthorized
	}
	open.Workspace = cmdpalette.WorkspaceID(attachmentWorkspace)
	open.AttachmentToken = attachmentToken
	return nil
}

func openError(extension string, err error) error {
	if failure, ok := errors.AsType[*PanelError](err); ok {
		return failure
	}
	switch {
	case errors.Is(err, cmdpalette.ErrClientUnauthorized):
		return panelError(http.StatusUnauthorized, "attachment_token_invalid", "client attachment token is invalid")
	case errors.Is(err, context.DeadlineExceeded):
		return panelError(http.StatusGatewayTimeout, "panel_open_timeout", "panel open exceeded 5 seconds")
	case errors.Is(err, toolspkg.ErrToolUnavailable):
		return unavailable(extension)
	default:
		return invalidInput(err.Error())
	}
}

func (s *Service) accept(
	key panelKey, item Contribution, previous *extensionprotocol.Panel, frame cmdpalette.ViewFrame,
) (*extensionprotocol.Panel, error) {
	var tree *extensionprotocol.Panel
	var err error
	switch {
	case frame.Payload != nil:
		tree = frame.Payload.Panel
	case previous == nil:
		err = fmt.Errorf("frame: incremental updates require a tree")
	case frame.Patch != nil:
		tree, err = cmdpalette.ApplyPanelPatch(previous, *frame.Patch)
	case frame.Collection != nil:
		tree, err = applyCollection(previous, frame.Collection)
	}
	if err != nil {
		return nil, invalidTreeError(err)
	}
	bindings, err := item.validateTree(tree)
	if err != nil {
		return nil, invalidTreeError(err)
	}
	return tree, s.remember(key, frame.Revision, bindings)
}
