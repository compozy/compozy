package daemon

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
)

type remoteReplyClient struct {
	registry *computers.Registry
	host     *remotehost.Host
}

func (r *remoteReplyClient) ReplyComputerName(ctx context.Context, id remoteproto.ComputerID) string {
	view, err := r.registry.Get(ctx, id)
	if err != nil {
		return ""
	}
	return view.Name
}

func (r *remoteReplyClient) ReplyLinkLive(ctx context.Context, id remoteproto.ComputerID) bool {
	view, err := r.registry.Get(ctx, id)
	return err == nil && view.Status == computers.Connected
}

func (r *remoteReplyClient) WatchReplyLinks(ctx context.Context, refresh func()) {
	for ctx.Err() == nil {
		sub, err := r.registry.Subscribe(ctx, "")
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
				continue
			}
		}
		refresh()
		r.listen(ctx, sub, refresh)
		sub.Close()
	}
}

func (r *remoteReplyClient) listen(ctx context.Context, sub computers.Subscription, refresh func()) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-sub.Done:
			return
		case ev, ok := <-sub.Events:
			if !ok {
				return
			}
			if ev.Data.Computer != nil && ev.Data.Computer.Status == computers.Connected {
				refresh()
			}
		}
	}
}

func (r *remoteReplyClient) Poll(
	ctx context.Context,
	route remoteproto.ReplyRoute,
	cursors []remoteproto.ReplyCursor,
) (remoteproto.ReplyPage, error) {
	var result remoteproto.ReplyPage
	err := r.call(ctx, route, remoteproto.ReplyPollToolID, contract.RemoteReplyPollPath, func(nonce string) any {
		return contract.RemoteReplyPollInput{Nonce: nonce, Cursors: cursors}
	}, &result)
	return result, err
}

func (r *remoteReplyClient) Find(
	ctx context.Context,
	route remoteproto.ReplyRoute,
	id string,
) (remoteproto.FoundWatch, error) {
	var result remoteproto.FoundWatch
	err := r.call(ctx, route, remoteproto.ReplyFindToolID, contract.RemoteReplyFindPath, func(nonce string) any {
		return contract.RemoteReplyFindInput{Nonce: nonce, RequestID: id}
	}, &result)
	return result, err
}

func (r *remoteReplyClient) Ack(ctx context.Context, route remoteproto.ReplyRoute, id string, revision int64) error {
	return r.call(ctx, route, remoteproto.ReplyAckToolID, contract.RemoteReplyAckPath, func(nonce string) any {
		return contract.RemoteReplyAckInput{Nonce: nonce, WatchID: id, Revision: revision}
	}, nil)
}

func (r *remoteReplyClient) call(
	ctx context.Context,
	route remoteproto.ReplyRoute,
	tool, path string,
	input func(string) any,
	output any,
) error {
	timeout, wait := 2*time.Minute, computers.WaitPatient
	if tool == remoteproto.ReplyPollToolID {
		timeout, wait = 40*time.Second, computers.WaitLong
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	link, err := r.registry.Link(ctx, route.Computer)
	if err != nil {
		return err
	}
	for attempt := 0; ; attempt++ {
		readReach := link.Reach
		if attempt > 0 {
			readReach = link.RefreshReach
		}
		reach, err := readReach(ctx)
		if err != nil {
			return err
		}
		if reach.Protocol != remoteproto.AgentReachProtocol || reach.Nonce == "" {
			return remotehost.ErrCallerUnavailable
		}
		raw, err := json.Marshal(input(reach.Nonce))
		if err != nil {
			return err
		}
		proof, err := r.host.SignReplyRequest(
			ctx,
			route.Computer,
			remotehost.CallerRequest{ToolID: tool, Input: raw},
			remotehost.CallerKind(route.SentAs),
		)
		if err != nil {
			return err
		}
		body, err := json.Marshal(struct {
			Request jsontext.Value `json:"request"`
			Proof   string         `json:"computer_proof,omitempty"`
		}{raw, proof})
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		err = sendReplyRequest(link, req, wait, output)
		if !errors.Is(err, remotehost.ErrCallerStale) || attempt == 1 {
			return err
		}
	}
}

func sendReplyRequest(link computers.Link, req *http.Request, wait computers.WaitClass, output any) error {
	resp, err := link.RoundTrip(req, wait)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent && output == nil {
		return nil
	}
	if resp.StatusCode != http.StatusOK || output == nil {
		var failure contract.ErrorPayload
		if json.UnmarshalRead(io.LimitReader(resp.Body, 4096), &failure) == nil &&
			failure.Code == remotehost.ErrCallerStale.Code {
			return remotehost.ErrCallerStale
		}
		return fmt.Errorf("remote reply request failed with HTTP status %d", resp.StatusCode)
	}
	return json.UnmarshalRead(io.LimitReader(resp.Body, 12<<20), output)
}
