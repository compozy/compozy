package daemon

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type remoteReplyManager interface {
	BeginRemoteReply(context.Context, remoteproto.ReplyRoute, string, string, string, int) (string, error)
	BindRemoteReply(context.Context, string, string, string) error
	FailRemoteReply(context.Context, string, int) error
	LostRemoteReply()
}

var _ remoteReplyManager = (*session.Manager)(nil)

type outgoingRemoteReply struct {
	manager   remoteReplyManager
	sentAs    remoteproto.ReplyIdentity
	id        string
	sessionID string
	hop       int
	uncertain bool
}

func (c *nativeComputerCall) beginReply(ctx context.Context, req *toolspkg.CallRequest) error {
	if req.ToolID != toolspkg.ToolIDSessionPrompt || c.caller == nil {
		return nil
	}
	var input struct {
		Agent            string `json:"agent"`
		SessionID        string `json:"session_id"`
		MessageID        string `json:"message_id"`
		NotifyOnComplete bool   `json:"notify_on_complete"`
		Workspace        string `json:"workspace"`
		Profile          string `json:"profile"`
	}
	if err := json.Unmarshal(req.Input, &input); err != nil {
		return err
	}
	if !input.NotifyOnComplete {
		return nil
	}
	manager, ok := c.source.sessions.(remoteReplyManager)
	if !ok || c.reach.Nonce == "" {
		return forwardDenied(req.ToolID)
	}
	kind, err := c.source.signer.AgentCallKind(ctx)
	if err != nil {
		return asComputerToolError(req.ToolID, err)
	}
	route := remoteproto.ReplyRoute{Computer: c.link.ID(), SentAs: remoteproto.ReplyIdentity(kind)}
	sessionID := strings.TrimSpace(input.SessionID)
	address := "session:" + sessionID
	if name := strings.TrimSpace(input.Agent); name != "" {
		profile, err := c.replyProfile(ctx, req, strings.TrimSpace(input.Profile))
		if err != nil {
			return err
		}
		address = "agent:" + profile + "/" + url.PathEscape(
			strings.TrimSpace(input.Workspace),
		) + "/" + url.PathEscape(
			name,
		)
	}
	hop := c.caller.Hop + 1
	id, err := manager.BeginRemoteReply(
		ctx,
		route,
		c.caller.SessionID,
		address,
		strings.TrimSpace(input.MessageID),
		hop,
	)
	if err != nil {
		return err
	}
	c.caller.ReplyRequestID = id
	c.reply = &outgoingRemoteReply{
		manager:   manager,
		sentAs:    route.SentAs,
		id:        id,
		sessionID: sessionID,
		hop:       hop,
	}
	return nil
}

// Pin a named profile to the same ID in the collector key and in the signed input.
func (c *nativeComputerCall) replyProfile(
	ctx context.Context,
	req *toolspkg.CallRequest,
	selector string,
) (string, error) {
	if selector == "" {
		return store.DefaultProfileID, nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "/api/profiles", http.NoBody)
	if err != nil {
		return "", err
	}
	response, err := c.link.RoundTrip(request, computers.WaitQuick)
	if err != nil {
		return "", asComputerToolError(req.ToolID, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", decodeForwardedToolError(req.ToolID, response.StatusCode, response.Body)
	}
	var profiles []contract.Profile
	if err := json.UnmarshalRead(io.LimitReader(response.Body, 1<<20), &profiles); err != nil {
		return "", err
	}
	for _, profile := range profiles {
		if profile.ID == "" || (profile.Name != selector && profile.ID != selector) {
			continue
		}
		var fields map[string]jsontext.Value
		if err := json.Unmarshal(req.Input, &fields); err != nil {
			return "", err
		}
		fields["profile"], err = json.Marshal(profile.ID)
		if err != nil {
			return "", err
		}
		req.Input, err = json.Marshal(fields, json.Deterministic(true))
		return profile.ID, err
	}
	return "", nativeInputError(req.ToolID, errors.New("active profile not found"))
}

// A timeout or a transport failure can occur after admission. Only Find can resolve that case.
func remoteReplyRefused(status int, err error) bool {
	if failure, ok := errors.AsType[*remotehost.Failure](
		err,
	); ok &&
		failure.Code == remotehost.ErrCallerUnavailable.Code {
		return true
	}
	return status >= http.StatusBadRequest && status < http.StatusInternalServerError &&
		status != http.StatusRequestTimeout
}

func (r *outgoingRemoteReply) finish(ctx context.Context, result toolspkg.ToolResult, callErr error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if callErr != nil {
		if !r.uncertain {
			return r.manager.FailRemoteReply(ctx, r.id, r.hop)
		}
		r.manager.LostRemoteReply()
		return nil
	}
	var response struct {
		Prompt contract.SendPromptResultPayload `json:"prompt"`
	}
	if err := json.Unmarshal(result.Structured, &response); err == nil && response.Prompt.ReplyWatch != nil {
		sessionID := response.Prompt.TargetSessionID
		if sessionID == "" {
			sessionID = r.sessionID
		}
		if watchID := response.Prompt.ReplyWatch.ID; watchID != "" && sessionID != "" {
			if err := r.manager.BindRemoteReply(ctx, r.id, watchID, sessionID); err == nil {
				return nil
			}
		}
	}
	// The prompt was accepted. A missing receipt or a local write failure must never cause a resend.
	r.manager.LostRemoteReply()
	return nil
}
