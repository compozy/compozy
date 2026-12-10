package sessionmove

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

const (
	transferAttempts  = 3
	progressInterval  = 2 * time.Second
	heartbeatInterval = 30 * time.Second
)

func (c *Coordinator) startDriver(route store.SessionMoveRoute) {
	c.launch(route.MoveID, func(ctx context.Context) {
		if err := c.drive(ctx, route); err != nil && ctx.Err() == nil {
			c.logger.WarnContext(ctx, "drive session move", "move_id", route.MoveID, "error", Failure(err).Code)
		}
	})
}

func (c *Coordinator) drive(ctx context.Context, route store.SessionMoveRoute) error {
	point, err := readCheckpoint(route)
	if err != nil {
		return err
	}
	source, err := c.awaitExport(ctx, &route, &point)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return c.finishBeforeCommit(ctx, &route, &point, err)
	}
	if source.Row.DecisionToken != "" {
		return c.recordAndDeliver(ctx, &route, &point, source.Row.DecisionToken)
	}

	forced := false
	for attempt := max(1, source.Row.Attempt); attempt <= transferAttempts; attempt++ {
		receipt, err := c.transfer(ctx, &route, &point, attempt, forced, source.Row.SetupAllowanceMS)
		if err == nil {
			return c.commit(ctx, &route, &point, receipt)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		code := Failure(err).Code
		switch code {
		case "move_bundle_prerequisite_missing":
			if forced || attempt == transferAttempts {
				return c.finishBeforeCommit(ctx, &route, &point, err)
			}
			forced = true
		case movePrepareInterruptedCode:
			if attempt == transferAttempts {
				return c.finishBeforeCommit(ctx, &route, &point, err)
			}
		default:
			return c.finishBeforeCommit(ctx, &route, &point, err)
		}
	}
	return nil
}

func (c *Coordinator) awaitExport(
	ctx context.Context,
	route *store.SessionMoveRoute,
	point *checkpoint,
) (Journal, error) {
	start := time.Now()
	var heartbeat time.Time
	for delay := time.Second; ; delay = min(2*delay, 30*time.Second) {
		source, err := c.readSource(ctx, *route)
		if err == nil {
			if err := c.saveSource(ctx, route, point, &source); err != nil {
				return source, err
			}
			if source.Row.DecisionToken != "" || source.Row.Phase == store.MoveExporting {
				return source, nil
			}
			if source.Row.Phase == store.MovePending {
				start = time.Now()
			}
			if time.Since(heartbeat) >= heartbeatInterval {
				heartbeat = time.Now()
				if err := c.pingSource(ctx, *route, "heartbeat"); err != nil {
					c.logger.DebugContext(ctx, "session move heartbeat failed", "move_id", route.MoveID, "error", err)
				}
			}
		} else if !transient(err) {
			return source, err
		}
		if route.Phase != store.MovePending && time.Since(start) >= c.timeout {
			return source, context.DeadlineExceeded
		}
		if err := pause(ctx, delay); err != nil {
			return source, err
		}
	}
}

func (c *Coordinator) readSource(ctx context.Context, route store.SessionMoveRoute) (Journal, error) {
	readCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	local, err := c.peer.Service.Journal(readCtx, route.MoveID)
	if err == nil && local.Role == store.MoveRoleSource && local.SourceComputerID == route.SourceComputerID {
		return journalView(&local), nil
	}
	return callPeer[Journal](readCtx, c.client, route.SourceComputerID, peerJournal, route.MoveID, nil)
}

func (c *Coordinator) saveSource(
	ctx context.Context,
	route *store.SessionMoveRoute,
	point *checkpoint,
	source *Journal,
) error {
	if source.Row.Phase == route.Phase && source.Row.Attempt == route.Attempt &&
		source.Row.PendingReason == point.Facts.PendingReason &&
		(source.Facts.Writers == nil ||
			point.Facts.Writers != nil && source.Facts.Writers.Revision == point.Facts.Writers.Revision) {
		return nil
	}
	history, profile := point.Facts.PhaseHistory, point.Facts.Target.Profile
	point.Facts = source.Facts
	point.Facts.Target.Profile = profile
	entry := source.Facts.PhaseHistory[0]
	point.Facts.PhaseHistory = history
	appendHistory(&point.Facts, entry)
	route.Phase, route.Attempt = source.Row.Phase, source.Row.Attempt
	return c.save(ctx, route, point)
}

func (c *Coordinator) transfer(
	ctx context.Context,
	route *store.SessionMoveRoute,
	point *checkpoint,
	attempt int64,
	forced bool,
	allowanceMS int64,
) (session.MovePreparedReceipt, error) {
	var receipt session.MovePreparedReceipt
	start := time.Now()
	var setupSeen bool
	for delay := time.Second; ; delay = min(2*delay, 30*time.Second) {
		source, err := c.readSource(ctx, *route)
		if err == nil && source.Row.DecisionToken != "" {
			return receipt, session.ErrMoveAborted
		}
		if err == nil && !source.Row.DeadlineAt.IsZero() && !c.now().Before(source.Row.DeadlineAt) {
			return receipt, context.DeadlineExceeded
		}
		if err == nil {
			var manifest session.MoveManifest
			exportCtx, cancel := context.WithTimeout(ctx, c.timeout)
			manifest, err = callPeer[session.MoveManifest](
				exportCtx,
				c.client,
				route.SourceComputerID,
				peerExport,
				route.MoveID,
				ExportRequest{PeerRequest: c.envelope(), Attempt: attempt, SelfContained: forced},
			)
			cancel()
			if err == nil {
				route.Attempt = attempt
				receipt, err = c.prepare(ctx, route, point, &manifest, &setupSeen)
			}
		}
		if err == nil || !transient(err) || Failure(err).Code == "move_prepare_interrupted" {
			return receipt, err
		}
		budget := c.timeout
		if setupSeen {
			budget = 2*c.timeout + time.Duration(allowanceMS)*time.Millisecond
		}
		if time.Since(start) >= budget {
			return receipt, context.DeadlineExceeded
		}
		if err := c.retry(ctx, route, point, err, delay); err != nil {
			return receipt, err
		}
	}
}

type transferProgress struct {
	bytes atomic.Int64
}

type countingReader struct {
	io.ReadCloser
	progress *transferProgress
}

func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.progress.bytes.Add(int64(n))
	return n, err
}

type preparation struct {
	receipt session.MovePreparedReceipt
	err     error
}

func (c *Coordinator) prepare(
	ctx context.Context,
	route *store.SessionMoveRoute,
	point *checkpoint,
	manifest *session.MoveManifest,
	setupSeen *bool,
) (session.MovePreparedReceipt, error) {
	var total int64
	for _, part := range manifest.Parts {
		total += part.Bytes
	}
	progress := contract.ComputerMoveProgress{
		MoveID:     route.MoveID,
		Attempt:    manifest.Attempt,
		Phase:      store.MovePreparing,
		BytesTotal: total,
	}
	if c.publish != nil {
		c.publish(ctx, route.SourceSessionID, progress)
	}
	callCtx, cancel := context.WithTimeout(ctx, 2*c.timeout+time.Duration(manifest.SetupAllowanceMS)*time.Millisecond)
	defer cancel()
	counter := &transferProgress{}
	done := make(chan preparation, 1)
	go func() {
		receipt, err := c.client.prepare(
			callCtx,
			route.SourceComputerID,
			route.TargetComputerID,
			route.MoveID,
			manifest.Attempt,
			counter,
		)
		done <- preparation{receipt, err}
	}()
	tick := time.NewTicker(progressInterval)
	defer tick.Stop()
	heartbeat := time.Now()
	for {
		select {
		case outcome := <-done:
			return outcome.receipt, outcome.err
		case <-callCtx.Done():
			<-done
			return session.MovePreparedReceipt{}, callCtx.Err()
		case <-tick.C:
			progress.BytesDone = min(total, counter.bytes.Load())
			if c.publish != nil {
				c.publish(ctx, route.SourceSessionID, progress)
			}
			probeCtx, stop := context.WithTimeout(callCtx, time.Second)
			source, err := c.readSource(probeCtx, *route)
			stop()
			if err == nil &&
				(source.Row.DecisionToken != "" || !source.Row.DeadlineAt.IsZero() && c.now().After(source.Row.DeadlineAt)) {
				cancel()
				<-done
				return session.MovePreparedReceipt{}, context.DeadlineExceeded
			}
			step := c.readPrepareStep(callCtx, *route)
			if step != "" {
				progress.PrepareStep = step
			}
			if !*setupSeen && (step == "setup_running" || step == "setup_done") {
				if c.pingSource(callCtx, *route, "setup_running") == nil {
					*setupSeen = true
					heartbeat = time.Now()
				}
			} else if time.Since(heartbeat) >= heartbeatInterval {
				if c.pingSource(callCtx, *route, "heartbeat") == nil {
					heartbeat = time.Now()
				}
			}
			point.Facts.Progress = progress
			if err := c.save(ctx, route, point); err != nil {
				cancel()
				<-done
				return session.MovePreparedReceipt{}, err
			}
		}
	}
}

func (c *Coordinator) readPrepareStep(ctx context.Context, route store.SessionMoveRoute) string {
	readCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	target, err := callPeer[Journal](readCtx, c.client, route.TargetComputerID, peerJournal, route.MoveID, nil)
	if err != nil || target.Row.Attempt != route.Attempt {
		return ""
	}
	return target.Row.PrepareStep
}

func (c *Coordinator) pingSource(ctx context.Context, route store.SessionMoveRoute, step string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	_, err := callPeer[struct{}](ctx, c.client, route.SourceComputerID, peerProgress, route.MoveID,
		ProgressRequest{PeerRequest: c.envelope(), Attempt: route.Attempt, Step: step})
	return err
}

func (c *Coordinator) decide(
	ctx context.Context,
	route store.SessionMoveRoute,
	request DecideRequest,
) (DecisionResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	request.PeerRequest = c.envelope()
	return callPeer[DecisionResponse](ctx, c.client, route.SourceComputerID, peerDecide, route.MoveID, request)
}

func (c *Coordinator) commit(
	ctx context.Context,
	route *store.SessionMoveRoute,
	point *checkpoint,
	receipt session.MovePreparedReceipt,
) error {
	started := time.Now()
	for delay := time.Second; ; delay = min(2*delay, 30*time.Second) {
		decision, err := c.decide(ctx, *route, DecideRequest{Decision: decisionCommit, PreparedReceipt: receipt})
		if err == nil {
			claims, hintErr := remoteproto.ReadMoveDecisionHint(decision.Token)
			if hintErr != nil ||
				claims.Decision == "commit" &&
					(claims.Attempt != receipt.Attempt || claims.ManifestDigest != receipt.ManifestDigest) {
				return remoteproto.ErrMoveDecisionInvalid
			}
			return c.recordAndDeliver(ctx, route, point, decision.Token)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if source, readErr := c.readSource(ctx, *route); readErr == nil {
			if source.Row.DecisionToken != "" {
				return c.recordAndDeliver(ctx, route, point, source.Row.DecisionToken)
			}
			if !source.Row.DeadlineAt.IsZero() && c.now().After(source.Row.DeadlineAt) {
				return c.finishBeforeCommit(ctx, route, point, context.DeadlineExceeded)
			}
		}
		if !transient(err) {
			return c.finishBeforeCommit(ctx, route, point, err)
		}
		if time.Since(started) >= c.timeout {
			return c.finishBeforeCommit(ctx, route, point, context.DeadlineExceeded)
		}
		if err := c.retry(ctx, route, point, err, delay); err != nil {
			return err
		}
	}
}

func (c *Coordinator) finishBeforeCommit(
	ctx context.Context,
	route *store.SessionMoveRoute,
	point *checkpoint,
	cause error,
) error {
	source, err := c.readSource(ctx, *route)
	if err == nil && source.Row.DecisionToken != "" {
		return c.recordAndDeliver(ctx, route, point, source.Row.DecisionToken)
	}
	failure := Failure(cause)
	decision, err := c.decide(
		ctx,
		*route,
		DecideRequest{Decision: decisionAbort, ErrorCode: failure.Code, ErrorMessage: failure.Message},
	)
	if err != nil {
		if source, readErr := c.readSource(ctx, *route); readErr == nil && source.Row.DecisionToken != "" {
			return c.recordAndDeliver(ctx, route, point, source.Row.DecisionToken)
		}
		return errors.Join(cause, err)
	}
	return c.recordAndDeliver(ctx, route, point, decision.Token)
}

func (c *Coordinator) retry(
	ctx context.Context,
	route *store.SessionMoveRoute,
	point *checkpoint,
	cause error,
	delay time.Duration,
) error {
	route.Attempts++
	route.LastError = Failure(cause).Code
	route.NextAttemptAt = c.now().Add(delay)
	if err := c.save(ctx, route, point); err != nil {
		return err
	}
	return pause(ctx, delay)
}

func pause(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func transient(err error) bool {
	failure := Failure(err)
	switch failure.Status {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}
