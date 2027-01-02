package instancemove

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/url"

	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	ProtocolHeader = "X-Compozy-Agent-Move-Protocol"
	opAdmit        = "admit"
	opPayload      = "payload"
	opDecide       = "decide"
	opAbort        = "abort"
	opInspect      = "inspect"
)

var PeerOperations = []string{opAdmit, Prepare, opPayload, opDecide, Activate, opInspect, opAbort, Complete}

type Bridge interface {
	RoundTrip(context.Context, remoteproto.ComputerID, *http.Request) (*http.Response, error)
}

type Client struct{ Bridge Bridge }

func (c Client) Capabilities(ctx context.Context, id string) ([]string, error) {
	var result struct {
		Capabilities []string `json:"capabilities"`
	}
	err := c.request(ctx, id, "/api/status/identity", "", nil, &result)
	if errors.Is(err, ErrMissing) {
		return nil, refuse(Unsupported)
	}
	return result.Capabilities, err
}

func (c Client) Send(ctx context.Context, id, op string, m *Message, payload []byte) (Reply, error) {
	content := "application/octet-stream"
	if op != opPayload {
		raw, err := json.Marshal(m)
		if err != nil {
			return Reply{}, err
		}
		if len(raw) > ManifestLimit {
			return Reply{}, refuse(Blocked)
		}
		payload = raw
		content = "application/json"
	}
	var reply Reply
	err := c.request(ctx, id, PeerPath+url.PathEscape(m.MoveID)+"/"+op, content, payload, &reply)
	return reply, err
}

func (c Client) request(ctx context.Context, id, path, content string, data []byte, out any) error {
	method := http.MethodGet
	if data != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set(ProtocolHeader, remoteproto.AgentInstanceMoveProtocol)
	if content != "" {
		req.Header.Set("Content-Type", content)
	}
	resp, err := c.Bridge.RoundTrip(ctx, remoteproto.ComputerID(id), req)
	if err != nil {
		return refuse(Unavailable)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ErrMissing
	}
	body := io.LimitReader(resp.Body, ManifestLimit)
	if resp.StatusCode != http.StatusOK {
		var failure struct {
			Code string `json:"code"`
		}
		if err := json.UnmarshalRead(body, &failure); err != nil {
			return refuse(Unavailable)
		}
		switch failure.Code {
		case Blocked, InProgress, Lost, Invalid, Unsupported, "move_project_not_found", "move_profile_unavailable",
			requiresPro, invalidSourceKey, alreadyCommitted:
			return refuse(failure.Code)
		case "remote_scope_denied":
			return refuse("move_scope_missing")
		}
		return refuse(Unavailable)
	}
	return json.UnmarshalRead(body, out)
}
