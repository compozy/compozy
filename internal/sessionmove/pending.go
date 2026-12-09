package sessionmove

import (
	"context"
	"errors"
	"strings"

	"github.com/oklog/ulid/v2"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

type ReconfirmRequest struct {
	PeerRequest
	session.MoveWriterConfirmation
}

type DismissRequest struct {
	PeerRequest
	SessionID string `json:"session_id,omitempty"`
}

func (c *Coordinator) Confirm(
	ctx context.Context,
	id string,
	input contract.ConfirmComputerMoveRequest,
) (contract.ComputerMoveStatusResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	var empty contract.ComputerMoveStatusResponse
	if input.WritersRevision < 1 || input.ConfirmedWriters == nil {
		return empty, refusal("invalid_request", "A writer revision and confirmed list are required.")
	}
	route, found, err := c.routes.SessionMoveRoute(ctx, id)
	if err != nil {
		return empty, err
	}
	source := route.SourceComputerID
	if !found {
		combined := c.readJournals(ctx, id, route, false)
		source = combined.source.Row.SourceComputerID
		if source == "" {
			return empty, session.ErrMoveNotFound
		}
	}
	journal, err := callPeer[Journal](ctx, c.client, source, "reconfirm", id, ReconfirmRequest{
		PeerRequest: c.envelope(), MoveWriterConfirmation: session.MoveWriterConfirmation(input),
	})
	if err != nil {
		return empty, err
	}
	if !found {
		route, err = c.adopt(ctx, journal, true)
		if err != nil {
			return empty, err
		}
	}
	c.startDriver(route)
	point, err := readCheckpoint(route)
	if err != nil {
		return empty, err
	}
	return (journals{source: journal}).status(route, point, c.peer.Identity().ComputerID, c.now()), nil
}

func (c *Coordinator) Dismiss(
	ctx context.Context,
	id string,
	input contract.DismissComputerMoveRequest,
) (contract.DismissComputerMoveResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	var empty contract.DismissComputerMoveResponse
	if _, err := ulid.ParseStrict(strings.TrimPrefix(id, "mvr_")); err != nil || !strings.HasPrefix(id, "mvr_") {
		return empty, refusal("move_request_not_found", "This move request doesn't exist.")
	}
	request := DismissRequest{PeerRequest: c.envelope(), SessionID: input.SessionID}
	if input.Computer != "" {
		source, err := c.resolve(ctx, input.Computer)
		if err != nil {
			return empty, err
		}
		return callPeer[contract.DismissComputerMoveResponse](ctx, c.client, source.ComputerID, "dismiss", id, request)
	}
	local := c.peer.Identity().ComputerID
	sources := append([]session.MoveComputer{{ComputerID: local}}, c.computerIDs(ctx, local)...)
	var unavailable error
	for _, source := range sources {
		result, err := callPeer[contract.DismissComputerMoveResponse](
			ctx,
			c.client,
			source.ComputerID,
			"dismiss",
			id,
			request,
		)
		if err == nil || Failure(err).Code == "move_request_closed" {
			return result, err
		}
		if Failure(err).Code != moveRequestNotFoundCode {
			unavailable = err
		}
	}
	if unavailable != nil {
		return empty, unavailable
	}
	return empty, refusal("move_request_not_found", "This move request doesn't exist.")
}

func (c *Coordinator) Propose(
	ctx context.Context,
	sessionID, computer, prompt, reason string,
) (string, *contract.ComputerMoveRequestComputerPayload, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if c.peer.Identity().Plan != "pro" {
		return "", nil, refusal("move_requires_pro", "Continue on another computer is part of Compozy Pro.")
	}
	var target *contract.ComputerMoveRequestComputerPayload
	if computer != "" {
		if computer == localComputer || c.local(computer) {
			return "", nil, refusal("move_same_computer", "The session already runs on this computer.")
		}
		view, err := c.proposalComputer(ctx, computer)
		if err != nil {
			return "", nil, err
		}
		if c.local(string(view.ID)) {
			return "", nil, refusal("move_same_computer", "The session already runs on this computer.")
		}
		computer = string(view.ID)
		target = &contract.ComputerMoveRequestComputerPayload{
			ID:     computer,
			Name:   view.Name,
			Status: string(view.Status),
		}
	}
	request, err := c.peer.Service.Propose(ctx, sessionID, computer, prompt, reason)
	return request.RequestID, target, err
}

func (c *Coordinator) proposalComputer(ctx context.Context, ref string) (computers.View, error) {
	var views []computers.View
	if c.bridge != nil {
		var err error
		views, err = c.bridge.List(ctx)
		if err != nil {
			return computers.View{}, err
		}
	}
	list := func(context.Context) ([]computers.View, error) { return views, nil }
	view, err := computers.ResolveReference(ctx, list, ref)
	if !errors.Is(err, computers.ErrNotFound) {
		return view, err
	}
	if directory, ok := c.bridge.(interface {
		Available(context.Context) ([]remoteproto.AccountComputer, error)
	}); ok {
		linked, err := directory.Available(ctx)
		if err != nil {
			return computers.View{}, err
		}
		for _, computer := range linked {
			views = append(views, computers.View{
				Computer: store.Computer{ID: computer.ID, Name: computer.Name},
				Status:   computers.Offline,
			})
		}
		view, err := computers.ResolveReference(ctx, list, ref)
		if !errors.Is(err, computers.ErrNotFound) {
			return view, err
		}
	}
	failure := refusal("computer_not_found", "This computer doesn't exist.")
	failure.Computers = make([]contract.ComputerMoveRequestComputerPayload, 0, len(views))
	for _, view := range views {
		if !c.local(string(view.ID)) {
			failure.Computers = append(failure.Computers, contract.ComputerMoveRequestComputerPayload{
				ID: string(view.ID), Name: view.Name, Status: string(view.Status),
			})
		}
	}
	return computers.View{}, failure
}
