package sessionmove

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

type RouteStore interface {
	InsertSessionMoveRoute(context.Context, store.SessionMoveRoute) error
	SessionMoveRoute(context.Context, string) (store.SessionMoveRoute, bool, error)
	SessionMoveRouteByKey(context.Context, string) (store.SessionMoveRoute, bool, error)
	ListSessionMoveRoutes(context.Context) ([]store.SessionMoveRoute, error)
	UpdateSessionMoveRoute(context.Context, store.SessionMoveRoute) error
}

const controllerTTL = 2 * time.Minute

type Coordinator struct {
	client
	routes   RouteStore
	timeout  time.Duration
	now      func() time.Time
	logger   *slog.Logger
	publish  func(context.Context, string, contract.ComputerMoveProgress)
	ctx      context.Context
	cancel   context.CancelFunc
	commands map[moveCommandKey]*moveCommandLock
	mu       sync.Mutex
	running  map[string]chan struct{}
	wg       sync.WaitGroup
}

func New(
	ctx context.Context,
	peer *Peer,
	bridge Bridge,
	routes RouteStore,
	timeout time.Duration,
	now func() time.Time,
	logger *slog.Logger,
	publish func(context.Context, string, contract.ComputerMoveProgress),
) *Coordinator {
	ctx, cancel := context.WithCancel(ctx)
	return &Coordinator{
		peer:    peer,
		bridge:  bridge,
		routes:  routes,
		timeout: timeout,
		now:     now,
		logger:  logger,
		publish: publish,
		ctx:     ctx,
		cancel:  cancel,
		running: make(map[string]chan struct{}),
	}
}

func (c *Coordinator) Close() {
	c.mu.Lock()
	c.cancel()
	c.mu.Unlock()
	c.wg.Wait()
}

func (c *Coordinator) launch(id string, run func(context.Context)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running[id] != nil || c.ctx.Err() != nil {
		return
	}
	done := make(chan struct{})
	c.running[id] = done
	c.wg.Go(func() {
		defer func() {
			c.mu.Lock()
			delete(c.running, id)
			close(done)
			c.mu.Unlock()
		}()
		run(c.ctx)
	})
}

func (c *Coordinator) envelope() PeerRequest {
	return PeerRequest{Protocol: remoteproto.SessionMoveProtocol, ControllerID: c.peer.Identity().ComputerID}
}

func newMoveID() string { return "mv_" + ulid.Make().String() }

type checkpoint struct {
	AdoptedForConfirmation bool                                `json:"adopted_for_confirmation,omitempty"`
	RequestDigest          string                              `json:"request_digest,omitempty"`
	DecisionToken          string                              `json:"decision_token,omitempty"`
	Facts                  contract.ComputerMoveStatusResponse `json:"facts"`
}

func readCheckpoint(row store.SessionMoveRoute) (checkpoint, error) {
	var result checkpoint
	if row.CheckpointJSON == "" {
		return result, nil
	}
	err := json.Unmarshal([]byte(row.CheckpointJSON), &result)
	return result, err
}

func encodeCheckpoint(row *store.SessionMoveRoute, point *checkpoint) error {
	data, err := json.Marshal(point)
	if err == nil {
		row.CheckpointJSON = string(data)
	}
	return err
}

func (c *Coordinator) save(ctx context.Context, row *store.SessionMoveRoute, point *checkpoint) error {
	if err := encodeCheckpoint(row, point); err != nil {
		return err
	}
	return c.routes.UpdateSessionMoveRoute(ctx, *row)
}

func (c *Coordinator) Start(
	parent context.Context,
	request contract.StartComputerMoveRequest,
) (contract.StartComputerMoveResponse, error) {
	timeout := c.timeout
	if request.AddProject {
		timeout += worktree.MoveProjectTimeout
	}
	ctx, cancel := context.WithTimeout(c.ctx, timeout)
	defer cancel()
	// Once a request reaches admission it must finish journaling even if its client disconnects.
	if err := parent.Err(); err != nil {
		return contract.StartComputerMoveResponse{}, err
	}
	if request.Target.Computer == "" {
		return contract.StartComputerMoveResponse{}, refusal("invalid_request", "A target computer is required.")
	}
	if request.IdempotencyKey != "" {
		unlock, err := c.lockCommand(ctx, moveCommandKey{start: true, id: request.IdempotencyKey})
		if err != nil {
			return contract.StartComputerMoveResponse{}, err
		}
		defer unlock()
	}
	digest, err := session.MoveContentDigest(request)
	if err != nil {
		return contract.StartComputerMoveResponse{}, err
	}
	row, found, err := c.findStart(ctx, request.IdempotencyKey, digest)
	if err != nil {
		return contract.StartComputerMoveResponse{}, err
	}
	if found {
		reply, accepted, err := c.resumeKnownMove(ctx, &row)
		if accepted || err != nil {
			return reply, err
		}
	}

	id := cmp.Or(row.MoveID, newMoveID())
	flight := c.inspect(ctx, id, request)
	if err := c.addProject(ctx, id, &flight, request); err != nil {
		return contract.StartComputerMoveResponse{}, err
	}
	if !flight.response.Eligible {
		return contract.StartComputerMoveResponse{}, startMoveRefusal(&flight)
	}
	admission, err := makeAdmission(&flight, request)
	if err != nil {
		return contract.StartComputerMoveResponse{}, err
	}
	fingerprint, err := session.MoveContentDigest(admission)
	if err != nil {
		return contract.StartComputerMoveResponse{}, err
	}
	if found && row.RequestFingerprint != fingerprint {
		return contract.StartComputerMoveResponse{}, session.ErrMoveConflict
	}
	point := checkpoint{RequestDigest: digest}
	if !found {
		row, err = c.insertStartRoute(ctx, id, request.IdempotencyKey, fingerprint, &flight, &admission, &point)
		if err != nil {
			return contract.StartComputerMoveResponse{}, err
		}
	}
	return c.admitStartRoute(ctx, &row, &point, flight.source, &admission)
}

func (c *Coordinator) admitStartRoute(
	ctx context.Context, row *store.SessionMoveRoute, point *checkpoint,
	sourceIdentity session.MoveIdentity, admission *session.MoveAdmission,
) (contract.StartComputerMoveResponse, error) {
	source, err := callPeer[Journal](ctx, c.client, row.SourceComputerID, peerAdmit, row.MoveID, AdmitRequest{
		PeerRequest: c.envelope(), Source: sourceIdentity, Admission: *admission,
	})
	if err != nil {
		// A transport failure is ambiguous. Keep the route discoverable for recovery or replay.
		if !transient(err) {
			failure := Failure(err)
			row.Phase, row.LastError = "refused", failure.Code
			point.Facts.Error = &failure.ComputerMoveRefusal
			err = errors.Join(err, c.save(ctx, row, point))
		}
		return contract.StartComputerMoveResponse{}, err
	}
	c.startDriver(*row)
	return accepted(row.MoveID, source.Row.Phase), nil
}

// resumeKnownMove checks the journal before repeating any preflight for a prior admission.
func (c *Coordinator) resumeKnownMove(
	ctx context.Context, row *store.SessionMoveRoute,
) (contract.StartComputerMoveResponse, bool, error) {
	if _, err := remoteproto.MoveProtocol(row.Protocol); err != nil {
		return contract.StartComputerMoveResponse{}, true, err
	}
	if row.Phase == moveRefused {
		point, err := readCheckpoint(*row)
		if err != nil {
			return contract.StartComputerMoveResponse{}, true, err
		}
		failure := point.Facts.Error
		if failure != nil {
			return contract.StartComputerMoveResponse{}, true, &Error{
				Status:              errorStatus(failure.Code),
				ComputerMoveRefusal: *failure,
			}
		}
	}
	if row.Phase != "admitting" {
		return accepted(row.MoveID, row.Phase), true, nil
	}
	// An uncertain reply may have recorded admission. Never rerun preflight against a frozen source.
	source, err := callPeer[Journal](ctx, c.client, row.SourceComputerID, peerJournal, row.MoveID, nil)
	if err == nil {
		if source.Row.RequestFingerprint != row.RequestFingerprint {
			return contract.StartComputerMoveResponse{}, true, session.ErrMoveConflict
		}
		c.startDriver(*row)
		return accepted(row.MoveID, source.Row.Phase), true, nil
	}
	if Failure(err).Code != moveNotFoundCode {
		return contract.StartComputerMoveResponse{}, true, err
	}
	return contract.StartComputerMoveResponse{}, false, nil
}

func (c *Coordinator) insertStartRoute(
	ctx context.Context,
	id, key, fingerprint string,
	flight *preflight,
	admission *session.MoveAdmission,
	point *checkpoint,
) (store.SessionMoveRoute, error) {
	row := store.SessionMoveRoute{
		MoveID: id, Protocol: remoteproto.SessionMoveProtocol, Phase: "admitting",
		SourceComputerID: flight.source.ComputerID, SourceSessionID: flight.source.SessionID,
		TargetComputerID: admission.Target.ComputerID, RequestFingerprint: fingerprint,
	}
	if key != "" {
		row.IdempotencyKey = new(key)
	}
	point.Facts = contract.ComputerMoveStatusResponse{
		MoveID: id, Phase: row.Phase, Source: party(flight.source.MoveComputer, flight.source.SessionID),
		Target: party(admission.Target.MoveComputer, ""),
	}
	point.Facts.Target.Profile = flight.target.ProfileName
	if err := encodeCheckpoint(&row, point); err != nil {
		return store.SessionMoveRoute{}, err
	}
	return row, c.routes.InsertSessionMoveRoute(ctx, row)
}

func startMoveRefusal(flight *preflight) error {
	failure := flight.response.Refusal
	if len(flight.response.Targets) == 1 {
		target := &flight.response.Targets[0]
		if failure == nil {
			failure = target.Refusal
		}
		if failure != nil {
			return &Error{
				Status: errorStatus(failure.Code), ComputerMoveRefusal: *failure, Preview: target.ReleasePreview,
			}
		}
	}
	if failure != nil {
		return &Error{Status: errorStatus(failure.Code), ComputerMoveRefusal: *failure}
	}
	return refusal("move_target_not_admitting", "The target computer cannot accept this session move.")
}

func (c *Coordinator) findStart(ctx context.Context, key, digest string) (store.SessionMoveRoute, bool, error) {
	if key == "" {
		return store.SessionMoveRoute{}, false, nil
	}
	row, found, err := c.routes.SessionMoveRouteByKey(ctx, key)
	if !found || err != nil {
		return row, found, err
	}
	point, err := readCheckpoint(row)
	if err == nil && point.RequestDigest != digest {
		err = session.ErrMoveConflict
	}
	return row, found, err
}

func makeAdmission(flight *preflight, request contract.StartComputerMoveRequest) (session.MoveAdmission, error) {
	writers := flight.inspection.Writers
	if err := checkConfirmedMoveWriters(writers, request.ConfirmedWriters); err != nil {
		return session.MoveAdmission{}, err
	}
	var proposalPrompt string
	if card := flight.inspection.Request; card != nil {
		proposalPrompt = card.ContinuationPrompt
	}
	prompt, origin := session.ResolveMoveContinuation(request.Message, proposalPrompt, flight.source.Name)
	target := flight.target
	// Only token-bearing moves need the capability assertion. Omitting it for root-only
	// policies keeps the admission wire shape identical to older builds so a lost-reply
	// retry hashes the same fingerprint on a newer controller and an older source.
	targetAddDirTokensSupported := session.MovePolicyHasAdditionalDirTokens(
		flight.inspection.Session.PermissionPolicy,
	) && flight.addDirTokensSupported
	var release *session.MoveReleaseRetained
	if request.ReleaseRetained != nil {
		release = &session.MoveReleaseRetained{
			WorktreeID: request.ReleaseRetained.WorktreeID, PreviewDigest: request.ReleaseRetained.PreviewDigest,
		}
	}
	return session.MoveAdmission{
		Protocol:                    remoteproto.SessionMoveProtocol,
		ContinuationPrompt:          prompt,
		PromptOrigin:                origin,
		RequestID:                   request.RequestID,
		Target:                      target.Target,
		AddProject:                  request.AddProject,
		ConfirmedWriters:            writers,
		KnownCommits:                target.Prerequisites.KnownCommits,
		TargetBranch:                target.TargetBranch,
		Runtime:                     target.Runtime,
		PolicyDigest:                target.PolicyDigest,
		SetupAllowanceMS:            target.SetupAllowanceMS,
		ReleaseRetained:             release,
		TargetAddDirTokensSupported: targetAddDirTokensSupported,
	}, nil
}

func checkConfirmedMoveWriters(writers []session.MoveWriter, confirmed []string) error {
	if !session.MoveWriterIDsMatch(writers, confirmed) {
		return &session.ErrMoveWritersChanged{Current: writers}
	}
	return nil
}

func accepted(id, phase string) contract.StartComputerMoveResponse {
	return contract.StartComputerMoveResponse{MoveID: id, Phase: phase, StatusURL: "/api/session-moves/" + id}
}

func (c *Coordinator) Peer() *Peer { return c.peer }
