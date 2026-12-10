package sessionmove

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func (c *Coordinator) Run(ctx context.Context) {
	tick := time.NewTicker(controllerTTL)
	defer tick.Stop()
	retry := time.NewTicker(5 * time.Second)
	defer retry.Stop()
	var subscription computers.Subscription
	defer func() {
		if subscription.Close != nil {
			subscription.Close()
		}
	}()
	source, canSubscribe := c.bridge.(interface {
		Subscribe(context.Context, string) (computers.Subscription, error)
	})
	if canSubscribe {
		if next, err := source.Subscribe(ctx, ""); err == nil {
			subscription = next
		} else {
			c.logger.DebugContext(ctx, "session move could not subscribe to computer updates", "error", err)
		}
	}
	c.recover(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			c.recover(ctx)
		case <-retry.C:
			if canSubscribe && subscription.Events == nil {
				if next, err := source.Subscribe(ctx, ""); err == nil {
					subscription = next
				} else {
					c.logger.DebugContext(ctx, "session move could not subscribe to computer updates", "error", err)
				}
				if subscription.Events != nil {
					c.recover(ctx)
				}
			}
		case <-subscription.Done:
			subscription.Close()
			subscription = computers.Subscription{}
		case event := <-subscription.Events:
			if event.Data.Computer != nil && event.Data.Computer.Status == computers.Connected {
				c.recover(ctx)
			}
		}
	}
}

func (c *Coordinator) recover(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	routes, err := c.routes.ListSessionMoveRoutes(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "list session move routes for recovery", "error", err)
		return
	}
	known := make(map[string]bool, len(routes))
	for _, route := range routes {
		known[route.MoveID] = true
		if _, err := remoteproto.MoveProtocol(route.Protocol); err != nil {
			c.logger.WarnContext(ctx, "recover session move route", "move_id", route.MoveID, "error", err)
			continue
		}
		if !terminalPhase(route.Phase) && route.Phase != moveRefused {
			c.resumeDecision(ctx, route, "")
		}
	}
	for id, entry := range c.listJournals(ctx, false) {
		if known[id] || entry.target.Row.Phase == store.MoveAborted {
			continue
		}
		if entry.source.Row.MoveID == "" && entry.target.Row.SourceComputerID != "" {
			source, err := callPeer[Journal](ctx, c.client, entry.target.Row.SourceComputerID, peerJournal, id, nil)
			if err == nil {
				entry.add(&source)
			}
		}
		if entry.source.Row.DecisionToken == "" {
			continue
		}
		if entry.status(
			store.SessionMoveRoute{},
			&checkpoint{},
			c.peer.Identity().ComputerID,
			c.now(),
		).Controller != "none" {
			continue
		}
		route, err := c.adopt(ctx, &entry.source, false)
		if err == nil {
			c.resumeDecision(ctx, route, entry.source.Row.DecisionToken)
		}
	}
}

func (c *Coordinator) adopt(ctx context.Context, source *Journal, confirmed bool) (store.SessionMoveRoute, error) {
	id := source.Row.MoveID
	unlock, err := c.lockCommand(ctx, moveCommandKey{id: id})
	if err != nil {
		return store.SessionMoveRoute{}, err
	}
	defer unlock()
	route, found, err := c.routes.SessionMoveRoute(ctx, id)
	if found || err != nil {
		return route, err
	}
	route = store.SessionMoveRoute{
		MoveID:             id,
		Protocol:           source.Row.Protocol,
		SourceComputerID:   source.Row.SourceComputerID,
		SourceSessionID:    source.Row.SourceSessionID,
		TargetComputerID:   source.Row.TargetComputerID,
		RequestFingerprint: source.Row.RequestFingerprint,
		Phase:              source.Row.Phase,
		Attempt:            source.Row.Attempt,
		Adopted:            1,
	}
	// An aborted source is open on the controller until its signed abort reaches the target.
	if route.Phase == store.MoveAborted {
		route.Phase = "aborting"
	}
	if err := encodeCheckpoint(
		&route,
		&checkpoint{AdoptedForConfirmation: confirmed, DecisionToken: source.Row.DecisionToken, Facts: source.Facts},
	); err != nil {
		return route, err
	}
	return route, c.routes.InsertSessionMoveRoute(ctx, route)
}

func (c *Coordinator) resumeDecision(probe context.Context, route store.SessionMoveRoute, token string) {
	c.mu.Lock()
	active := c.running[route.MoveID] != nil
	c.mu.Unlock()
	if active {
		return
	}
	point, err := readCheckpoint(route)
	if err != nil {
		c.logger.WarnContext(c.ctx, "read session move checkpoint", "move_id", route.MoveID, "error", err)
		return
	}
	if token == "" {
		token = point.DecisionToken
	}
	if token == "" {
		source, err := c.readSource(probe, route)
		if err != nil {
			return
		}
		if source.Row.DecisionToken == "" {
			if route.Adopted == 0 || point.AdoptedForConfirmation {
				c.startDriver(route)
			}
			return
		}
		token = source.Row.DecisionToken
	}
	c.launch(route.MoveID, func(ctx context.Context) {
		if err := c.recordAndDeliver(ctx, &route, &point, token); err != nil && ctx.Err() == nil {
			c.logger.WarnContext(
				ctx,
				"deliver session move decision",
				"move_id",
				route.MoveID,
				"error",
				Failure(err).Code,
			)
		}
	})
}

func (c *Coordinator) Cancel(ctx context.Context, id string) (contract.ComputerMoveStatusResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	route, found, err := c.routes.SessionMoveRoute(ctx, id)
	if err != nil {
		return contract.ComputerMoveStatusResponse{}, err
	}
	if !found {
		combined := c.readJournals(ctx, id, route, false)
		if combined.source.Row.MoveID == "" {
			return contract.ComputerMoveStatusResponse{}, session.ErrMoveNotFound
		}
		route, err = c.adopt(ctx, &combined.source, false)
		if err != nil {
			return contract.ComputerMoveStatusResponse{}, err
		}
	}
	point, err := readCheckpoint(route)
	if err != nil {
		return contract.ComputerMoveStatusResponse{}, err
	}
	if route.Phase == store.MoveMoved || route.Phase == store.MoveCommitted {
		c.resumeDecision(ctx, route, "")
		return contract.ComputerMoveStatusResponse{}, session.ErrMoveCommitted
	}
	if route.Phase == store.MoveAborted {
		return c.Status(ctx, id, false)
	}
	decision, err := c.decide(ctx, route, DecideRequest{Decision: decisionAbort})
	if err != nil {
		if Failure(err).Code == "move_committed" {
			c.resumeDecision(ctx, route, "")
		}
		return contract.ComputerMoveStatusResponse{}, err
	}
	c.resumeDecision(ctx, route, decision.Token)
	// Give a reachable target the abort in this turn. A disconnected target is retried by recovery.
	if _, err := c.deliver(ctx, route, decision.Token, false); err != nil {
		c.logger.DebugContext(ctx, "session move abort delivery deferred", "move_id", route.MoveID, "error", err)
	}
	source, err := c.readSource(ctx, route)
	if err != nil {
		point.Facts.MoveID, point.Facts.Phase = id, store.MoveAborted
		return point.Facts, nil
	}
	return (&journals{source: source}).status(route, &point, c.peer.Identity().ComputerID, c.now()), nil
}

func (c *Coordinator) recordAndDeliver(
	ctx context.Context,
	route *store.SessionMoveRoute,
	point *checkpoint,
	token string,
) error {
	if _, err := remoteproto.MoveProtocol(route.Protocol); err != nil {
		return err
	}
	decision, err := remoteproto.ReadMoveDecisionHint(token)
	if err != nil {
		return err
	}
	if decision.MoveID != route.MoveID || string(decision.Source.ComputerID) != route.SourceComputerID ||
		string(
			decision.Target.ComputerID,
		) != route.TargetComputerID || decision.AccountID != c.peer.Identity().AccountID {
		return remoteproto.ErrMoveDecisionInvalid
	}
	commit := decision.Decision == decisionCommit
	point.DecisionToken = token
	route.Phase, route.Attempt = "aborting", decision.Attempt
	if commit {
		route.Phase = store.MoveCommitted
	}
	point.Facts.MoveID = route.MoveID
	point.Facts.Phase, point.Facts.Attempt = route.Phase, route.Attempt
	appendHistory(&point.Facts, contract.ComputerMovePhaseEntry{
		Phase: route.Phase, Attempt: route.Attempt, At: time.Unix(decision.IssuedAt, 0).UTC(),
	})
	route.NextAttemptAt = time.Time{}
	if err := c.save(ctx, route, point); err != nil {
		return err
	}
	for delay := time.Second; ; delay = min(2*delay, 30*time.Second) {
		receipt, err := c.deliver(ctx, *route, token, commit)
		if err == nil {
			if commit {
				route.Phase = store.MoveMoved
				point.Facts.Target.SessionID = receipt.SessionID
			} else {
				route.Phase = store.MoveAborted
			}
			point.Facts.Phase = route.Phase
			if source, err := c.readSource(ctx, *route); err == nil {
				point.Facts = (&journals{source: source}).status(*route, point, c.peer.Identity().ComputerID, c.now())
			}
			route.NextAttemptAt, route.LastError = time.Time{}, ""
			return c.save(ctx, route, point)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !transient(err) {
			return err
		}
		if commit && receipt.SessionID != "" {
			point.Facts.Target.SessionID = receipt.SessionID
		}
		if err := c.retry(ctx, route, point, err, delay); err != nil {
			return err
		}
	}
}

func (c *Coordinator) deliver(
	ctx context.Context,
	route store.SessionMoveRoute,
	token string,
	commit bool,
) (session.MoveActivationReceipt, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	envelope := c.envelope()
	if envelope.ControllerID == "" {
		if row, err := c.peer.Service.Journal(ctx, route.MoveID); err == nil && row.Role == store.MoveRoleSource {
			envelope.ControllerID = row.SourceComputerID
		}
	}
	in := DecisionDelivery{PeerRequest: envelope, Token: token}
	if !commit {
		decision, err := remoteproto.ReadMoveDecisionHint(token)
		if err != nil || decision.Attempt == 0 {
			return session.MoveActivationReceipt{}, err
		}
		_, err = callPeer[struct{}](ctx, c.client, route.TargetComputerID, decisionAbort, route.MoveID, in)
		return session.MoveActivationReceipt{}, err
	}
	receipt, err := callPeer[session.MoveActivationReceipt](
		ctx,
		c.client,
		route.TargetComputerID,
		peerActivate,
		route.MoveID,
		in,
	)
	if err != nil {
		return receipt, err
	}
	_, err = callPeer[struct{}](ctx, c.client, route.SourceComputerID, peerComplete, route.MoveID,
		CompleteRequest{PeerRequest: c.envelope(), MoveActivationReceipt: receipt})
	return receipt, err
}
