package delegation

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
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
	Linked func(context.Context, remoteproto.ComputerID) error
	Target *Target
	Host   Verifier
}

var _ http.Handler = (*Peer)(nil)

func (p *Peer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	principal, ok := remotehost.PrincipalFromContext(r.Context())
	if !ok || principal.Browser || r.Method != http.MethodPost || r.Header.Get(proofHeader) == "" {
		respond(w, http.StatusForbidden, &Answer{Refusal: "computer_not_ready"})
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
		respond(w, http.StatusBadRequest, &Answer{Refusal: errInvalid.Error()})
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
	if errors.Is(err, remotehost.ErrCallerStale) {
		respond(w, http.StatusConflict, &Answer{Refusal: remotehost.ErrCallerStale.Code})
		return
	}
	if err != nil || caller.Kind != remotehost.CallerComputer || caller.ComputerID == "" {
		respond(w, http.StatusForbidden, &Answer{Refusal: remotehost.ErrCallerInvalid.Code})
		return
	}
	if p.Linked == nil {
		respond(w, http.StatusForbidden, &Answer{Refusal: "computer_not_ready"})
		return
	}
	if err := p.Linked(r.Context(), caller.ComputerID); err != nil {
		if errors.Is(err, computers.ErrNotFound) {
			respond(w, http.StatusForbidden, &Answer{Refusal: "computer_not_ready"})
		} else {
			respond(w, http.StatusServiceUnavailable, &Answer{})
		}
		return
	}
	var call Call
	if err := json.Unmarshal(raw, &call, json.RejectUnknownMembers(true)); err != nil {
		respond(w, http.StatusBadRequest, &Answer{Refusal: errInvalid.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), deadline(op, p.Target.Timeout))
	defer cancel()
	answer, err := p.Target.Handle(ctx, caller, op, &call, r.Body)
	if err != nil {
		if errors.Is(err, store.ErrDelegationNotFound) {
			respond(w, http.StatusNotFound, &Answer{Refusal: err.Error()})
			return
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
			errors.Is(err, store.ErrDelegationConflict) {
			respond(w, http.StatusServiceUnavailable, &Answer{})
			return
		}
		respond(w, http.StatusUnprocessableEntity, &Answer{Refusal: err.Error()})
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
	SignDelegation(context.Context, remoteproto.ComputerID, string, string, []byte) (string, error)
}
type Client struct {
	Links   Links
	Host    Signer
	Timeout time.Duration
}

func deadline(op string, timeout time.Duration) time.Duration {
	switch op {
	case admit:
		return 5 * time.Second
	case prepare:
		return worktree.MoveProjectTimeout
	case payload:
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
		defer func() { _ = file.Close() }()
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
	case prepare:
		wait = computers.WaitLong
	case follow:
		wait = computers.WaitPatient
	}
	resp, err := link.RoundTrip(req, wait)
	if err != nil {
		return Answer{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxControl+1))
	if err != nil {
		return Answer{}, err
	}
	var answer Answer
	if resp.StatusCode >= 500 || len(data) > maxControl ||
		json.Unmarshal(data, &answer, json.RejectUnknownMembers(true)) != nil {
		return Answer{}, computers.ErrRequestFailed
	}
	if resp.StatusCode == http.StatusNotFound && answer.Refusal == store.ErrDelegationNotFound.Error() {
		return Answer{}, store.ErrDelegationNotFound
	}
	if resp.StatusCode != http.StatusOK && answer.Refusal == "" {
		return Answer{}, computers.ErrRequestFailed
	}
	return answer, nil
}
