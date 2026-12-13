package sessionmove

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
)

type Bridge interface {
	List(context.Context) ([]computers.View, error)
	RoundTrip(context.Context, remoteproto.ComputerID, *http.Request) (*http.Response, error)
}

type client struct {
	peer   *Peer
	bridge Bridge
}

func (c client) local(computer string) bool {
	return computer != "" && c.peer.Identity().ComputerID == computer
}

func callPeer[T any](ctx context.Context, c client, computer, operation, id string, input any) (T, error) {
	var result T
	if c.local(computer) && operation != "identity" {
		data, err := json.Marshal(input)
		if err != nil {
			return result, err
		}
		value, err := c.peer.Dispatch(ctx, operation, id, session.MoveGrant{Local: true}, bytes.NewReader(data))
		if err != nil {
			return result, Failure(err)
		}
		result, ok := value.(T)
		if !ok {
			return result, errors.New("unexpected in-process move response")
		}
		return result, nil
	}
	method, route := http.MethodGet, peerMovePath(id, operation)
	var body io.Reader
	if operation == "identity" {
		route = "/api/status/identity"
	}
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return result, err
		}
		method, body = http.MethodPost, bytes.NewReader(data)
	}
	resp, err := c.request(ctx, computer, method, route, "application/json", body)
	if err != nil {
		return result, err
	}
	defer resp.Body.Close()
	err = decodeResponse(resp, &result)
	return result, err
}

func decodeResponse(resp *http.Response, output any) error {
	if output == nil {
		return nil
	}
	return json.UnmarshalRead(io.LimitReader(resp.Body, 16<<20), output)
}

func (c client) request(
	ctx context.Context,
	computer, method, path, contentType string,
	body io.Reader,
) (*http.Response, error) {
	if c.bridge == nil {
		return nil, refusal(moveTargetUnavailableCode, "The computer is disconnected.")
	}
	req, err := http.NewRequestWithContext(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set(ProtocolHeader, remoteproto.SessionMoveProtocol)
	req.Header.Set(ControllerHeader, c.peer.Identity().ComputerID)
	resp, err := c.bridge.RoundTrip(ctx, remoteproto.ComputerID(computer), req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &Error{Status: http.StatusBadGateway,
			Code: moveTargetUnavailableCode, Message: "The computer is disconnected.", Computer: computer,
		}
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close()
	var reply ErrorResponse
	if err := json.UnmarshalRead(io.LimitReader(resp.Body, manifestLimit), &reply); err != nil {
		reply = ErrorResponse{}
	}
	failure := &Error{
		Status:  resp.StatusCode,
		Preview: reply.Preview,
		ComputerMoveRefusal: contract.ComputerMoveRefusal{
			WritersRevision: reply.WritersRevision,
			Status:          reply.Status,
			SupersededBy:    reply.SupersededBy,
			Code:            reply.Code,
			Message:         reply.Error,
			Writers:         reply.Writers,
			Computer:        reply.Computer,
			Scope:           reply.Scope,
		},
	}
	normalizePeerRefusal(failure)
	if failure.Code == "remote_scope_denied" {
		failure.Code, failure.Computer, failure.Scope = "move_scope_missing", computer, reply.Details["scope"]
	}
	if failure.Code == "" {
		failure.Code, failure.Message = moveTargetUnavailableCode, "The computer returned an unexpected response."
	}
	return nil, failure
}

// Older peers sometimes sent a lower-case rendering of the code. Preserve any
// diagnostic or specific recovery guidance from a newer peer.
func normalizePeerRefusal(failure *Error) {
	if failure.Code != "move_policy_unsupported" && moveSourceMessage(failure.Code) == "" {
		return
	}
	if failure.Message == "" || failure.Message == failure.Code ||
		failure.Message == strings.ReplaceAll(strings.TrimPrefix(failure.Code, "move_"), "_", " ") {
		failure.Message = moveMessage(failure.Code, failure)
	}
}

type ErrorResponse struct {
	Preview         *contract.ReleaseCheckoutPreview     `json:"preview,omitempty"`
	Error           string                               `json:"error"`
	Code            string                               `json:"code"`
	Computer        string                               `json:"computer,omitempty"`
	Scope           string                               `json:"scope,omitempty"`
	Writers         []contract.ComputerMoveWriterPayload `json:"writers,omitempty"`
	WritersRevision int64                                `json:"writers_revision,omitzero"`
	Status          string                               `json:"status,omitempty"`
	SupersededBy    string                               `json:"superseded_by,omitempty"`
	Details         map[string]string                    `json:"details,omitempty"`
}

func (c client) prepare(
	ctx context.Context,
	source, target, id string,
	attempt int64,
	progress *transferProgress,
) (session.MovePreparedReceipt, error) {
	var receipt session.MovePreparedReceipt
	body, contentType, err := c.payload(ctx, source, id, attempt)
	if err != nil {
		return receipt, err
	}
	defer body.Close()
	input := &countingReader{ReadCloser: body, progress: progress}
	if c.local(target) {
		return c.peer.Prepare(ctx, id, c.peer.Identity().ComputerID, contentType, input, session.MoveGrant{Local: true})
	}
	resp, err := c.request(ctx, target, http.MethodPost, peerMovePath(id, peerPrepare), contentType, input)
	if err != nil {
		return receipt, err
	}
	defer resp.Body.Close()
	err = decodeResponse(resp, &receipt)
	return receipt, err
}

func (c client) payload(ctx context.Context, computer, id string, attempt int64) (io.ReadCloser, string, error) {
	if !c.local(computer) {
		resp, err := c.request(
			ctx,
			computer,
			http.MethodGet,
			peerMovePath(id, peerPayload)+"?attempt="+strconv.FormatInt(attempt, 10),
			"",
			nil,
		)
		if err != nil {
			return nil, "", err
		}
		return resp.Body, resp.Header.Get("Content-Type"), nil
	}
	manifest, paths, err := c.peer.Service.Payload(ctx, id, attempt)
	if err != nil {
		return nil, "", err
	}
	reader, writer := io.Pipe()
	boundary := multipart.NewWriter(io.Discard).Boundary()
	done := make(chan struct{})
	go func() {
		defer close(done)
		writer.CloseWithError(writePayload(writer, boundary, &manifest, paths))
	}()
	return &payloadReader{PipeReader: reader, done: done}, "multipart/mixed; boundary=" + boundary, nil
}

type payloadReader struct {
	*io.PipeReader
	done <-chan struct{}
}

func (r *payloadReader) Close() error {
	err := r.PipeReader.Close()
	<-r.done
	return err
}
