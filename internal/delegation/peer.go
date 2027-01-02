package delegation

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	proofHeader = "X-Compozy-Delegation-Proof"
	nonceHeader = "X-Compozy-Delegation-Nonce"
	partHeader  = "X-Compozy-Delegation-Part"
	maxControl  = 4 << 20
)

type Verifier interface {
	SignExport(context.Context, remoteproto.ComputerID, string, []byte) (string, remoteproto.DeviceID, error)
	VerifyDelegation(
		context.Context,
		remotehost.Principal,
		string,
		string,
		string,
		[]byte,
	) (remotehost.VerifiedCaller, error)
}
type Peer struct {
	Target *Target
	Host   Verifier
}

var _ http.Handler = (*Peer)(nil)

func (p *Peer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	principal, ok := remotehost.PrincipalFromContext(r.Context())
	if !ok || principal.Browser || r.Method != http.MethodPost || r.Header.Get(proofHeader) == "" {
		respond(w, http.StatusForbidden, &Answer{Refusal: notReady})
		return
	}
	op := strings.TrimPrefix(r.URL.Path, PeerPath)
	var raw []byte
	var err error
	if op == payload {
		raw, err = base64.RawURLEncoding.DecodeString(r.Header.Get(partHeader))
	} else {
		raw, err = io.ReadAll(io.LimitReader(r.Body, maxControl+1))
	}
	if err != nil || len(raw) == 0 || len(raw) > maxControl {
		respond(w, http.StatusBadRequest, &Answer{Refusal: invalidRequest})
		return
	}
	caller, err := p.Host.VerifyDelegation(
		r.Context(),
		principal,
		op,
		r.Header.Get(nonceHeader),
		r.Header.Get(proofHeader),
		raw,
	)
	switch {
	case errors.Is(err, remotehost.ErrCallerStale):
		respond(w, http.StatusConflict, &Answer{Refusal: remotehost.ErrCallerStale.Code})
		return
	case errors.Is(err, remotehost.ErrCallerUnavailable):
		w.Header().Set("Retry-After", "2")
		respond(w, http.StatusServiceUnavailable, &Answer{})
		return
	case err != nil:
		respond(w, http.StatusForbidden, &Answer{Refusal: remotehost.ErrCallerInvalid.Code})
		return
	case caller.Kind != remotehost.CallerComputer || caller.ComputerID == "":
		respond(w, http.StatusForbidden, &Answer{Refusal: notReady})
		return
	}
	var call Call
	if err := json.Unmarshal(raw, &call, json.RejectUnknownMembers(true)); err != nil {
		respond(w, http.StatusBadRequest, &Answer{Refusal: invalidRequest})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), deadline(op, p.Target.Timeout))
	defer cancel()
	answer, err := p.Target.Handle(ctx, caller, op, &call, r.Body)
	if err != nil {
		peerFailure(ctx, w, op, call.ID, err)
		return
	}
	if op == exportOp {
		p.writeExport(ctx, w, caller.ComputerID, r.Header.Get(proofHeader), &answer)
		return
	}
	respond(w, http.StatusOK, &answer)
}
func respond(w http.ResponseWriter, status int, answer *Answer) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.MarshalWrite(w, answer); err != nil {
		return
	}
}

type Links interface {
	Link(context.Context, remoteproto.ComputerID) (computers.Link, error)
}
type Signer interface {
	VerifyExport(context.Context, remoteproto.ComputerID, remoteproto.DeviceID, string, string, []byte) error
	SignDelegation(context.Context, remoteproto.ComputerID, string, string, []byte) (string, error)
}
type Client struct {
	BundleLimit int64
	Links       Links
	Host        Signer
	Timeout     time.Duration
}

func deadline(op string, timeout time.Duration) time.Duration {
	switch op {
	case admit:
		return 5 * time.Second
	case prepare:
		return worktree.MoveProjectTimeout
	case payload, exportOp:
		return timeout
	case follow:
		return 30 * time.Second
	default:
		return 6 * time.Second
	}
}
func (c *Client) Send(ctx context.Context, target, op string, call *Call, path string) (Answer, error) {
	ctx, cancel := context.WithTimeout(ctx, deadline(op, c.Timeout))
	defer cancel()
	link, err := c.Links.Link(ctx, remoteproto.ComputerID(target))
	if err != nil {
		return Answer{}, err
	}
	reach, err := link.Reach(ctx)
	if err != nil {
		return Answer{}, err
	}
	raw, err := json.Marshal(call, json.Deterministic(true))
	if err != nil {
		return Answer{}, err
	}
	answer, err := c.send(ctx, link, op, reach.Nonce, raw, path)
	if answer.Refusal != remotehost.ErrCallerStale.Code {
		return answer, err
	}
	reach, err = link.RefreshReach(ctx)
	if err != nil {
		return Answer{}, err
	}
	return c.send(ctx, link, op, reach.Nonce, raw, path)
}

func (c *Client) send(
	ctx context.Context,
	link computers.Link,
	op, nonce string,
	raw []byte,
	path string,
) (Answer, error) {
	proof, err := c.Host.SignDelegation(ctx, link.ID(), op, nonce, raw)
	if err != nil {
		return Answer{}, err
	}
	if nonce == "" || proof == "" {
		return Answer{}, errDenied
	}
	var body io.Reader = bytes.NewReader(raw)
	if op == payload {
		file, err := os.Open(path)
		if err != nil {
			return Answer{}, err
		}
		defer closePeerStream(ctx, file)
		body = file
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, PeerPath+op, body)
	if err != nil {
		return Answer{}, err
	}
	req.Header.Set(proofHeader, proof)
	req.Header.Set(nonceHeader, nonce)
	wait := computers.WaitQuick
	switch op {
	case payload:
		req.Header.Set(partHeader, base64.RawURLEncoding.EncodeToString(raw))
		wait = computers.WaitLong
	case prepare, exportOp:
		wait = computers.WaitLong
	case follow:
		wait = computers.WaitPatient
	}
	resp, err := link.RoundTrip(req, wait)
	if err != nil {
		return Answer{}, err
	}
	defer closePeerStream(ctx, resp.Body)
	if op == exportOp && resp.StatusCode == http.StatusOK {
		return c.readExport(ctx, link, proof, path, resp)
	}
	return readAnswer(resp)
}

// The transport can close a request file before the sender returns.
func closePeerStream(ctx context.Context, stream io.Closer) {
	if err := stream.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		slog.WarnContext(ctx, "Cannot close the delegation stream", "error", err)
	}
}

var errPeerUnavailable = fmt.Errorf("delegation: peer unavailable: %w", computers.ErrRequestFailed)

func readAnswer(resp *http.Response) (Answer, error) {
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxControl+1))
	if err != nil {
		return Answer{}, err
	}
	var answer Answer
	if resp.StatusCode == http.StatusServiceUnavailable {
		if resp.Header.Get("Retry-After") != "" {
			return Answer{}, errors.Join(errPeerUnavailable, remotehost.ErrCallerUnavailable)
		}
		return Answer{}, errPeerUnavailable
	}
	if resp.StatusCode >= 500 || len(data) > maxControl ||
		json.Unmarshal(data, &answer, json.RejectUnknownMembers(true)) != nil {
		return Answer{}, computers.ErrRequestFailed
	}
	if resp.StatusCode == http.StatusNotFound && answer.Refusal == missingRecord {
		return Answer{}, store.ErrDelegationNotFound
	}
	if resp.StatusCode != http.StatusOK && answer.Refusal == "" {
		return Answer{}, computers.ErrRequestFailed
	}
	return answer, nil
}

func peerFailure(ctx context.Context, w http.ResponseWriter, op, id string, err error) {
	answer := refusal(err)
	switch answer.Refusal {
	case missingRecord:
		respond(w, http.StatusNotFound, &answer)
	case "":
		if errors.Is(err, errPeerUnavailable) {
			respond(w, http.StatusServiceUnavailable, &answer)
			return
		}
		slog.WarnContext(
			ctx,
			"Cannot process a delegation",
			"delegation_id",
			id,
			"operation",
			op,
			"error",
			err,
		)
		respond(w, http.StatusServiceUnavailable, &answer)
	default:
		respond(w, http.StatusUnprocessableEntity, &answer)
	}
}
