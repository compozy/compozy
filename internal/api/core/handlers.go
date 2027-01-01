package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	handlersErrorKey     = "error"
	handlersOperationKey = "operation"
	sessionIDKey         = "session_id"
	agentNameKey         = "agent_name"
)

const defaultPollInterval = 100 * time.Millisecond

const (
	defaultSessionRecapLimit       = 20
	maxSessionRecapLimit           = 100
	pendingTranscriptMarkerLimit   = maxSessionRecapLimit * 5
	recapConsistencyPersistedReads = "persisted_reads"
)

var errCreateAgentRequestInvalid = errors.New("api: invalid create agent request")

// SetHTTPPort overrides the reported HTTP port for daemon status responses.
func (h *BaseHandlers) SetHTTPPort(port int) {
	if h == nil || port <= 0 {
		return
	}
	h.httpPort.Store(int64(port))
}

// CreateSession creates a new runtime session.
func (h *BaseHandlers) CreateSession(c *gin.Context) {
	var req contract.CreateSessionRequest
	if err := decodeStrictJSONBody(c, &req); err != nil {
		h.respondError(
			c,
			http.StatusBadRequest,
			fmt.Errorf("%s: decode create session request: %w", h.transportName(), err),
		)
		return
	}
	if err := h.validateCreateSessionRequest(req); err != nil {
		h.respondError(c, statusForCreateSessionValidationError(err), err)
		return
	}
	if !validHostPlacement(c, &req) || !h.admitMobileCreateSession(c, req) {
		return
	}
	if req.Computer == computers.AutoPlacement {
		h.createAutoSession(c, req)
		return
	}
	if (req.Computer != "" && req.Computer != string(computers.LocalID)) || req.ProjectComputerID != "" ||
		req.PlacementRuntime != nil {
		invalidComputerBody(c)
		return
	}
	if req.Placed != nil && req.NewWorktree != nil && strings.TrimSpace(req.IdempotencyKey) != "" {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), worktree.MoveProjectTimeout)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
	}
	if req.Placed != nil || h.admitLocalSessionCreation(c) {
		h.createLocalSession(c, req, "", false)
	}
}

func (h *BaseHandlers) createLocalSession(
	c *gin.Context,
	req contract.CreateSessionRequest,
	computerID remoteproto.ComputerID,
	replay bool,
) placementAttempt {
	parent, err := h.resolveCreateSessionParent(c, req)
	if err != nil {
		h.respondError(c, StatusForAgentIdentityError(err), err)
		return placementAttempt{}
	}
	if h.SessionAcceptance == nil {
		h.respondError(
			c,
			http.StatusServiceUnavailable,
			errors.New("api: asynchronous session acceptance is unavailable"),
		)
		return placementAttempt{}
	}
	mutationScope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return placementAttempt{}
	}
	// The parent can come from the caller, so a repeat must have the same one.
	req.ParentSessionID = parent.sessionID
	settle, outcome := h.claimSessionCreate(c, mutationScope.ProfileID, req, computerID)
	if settle == nil {
		return placementAttempt{outcome: outcome}
	}
	var info *session.Info
	var folderID string
	defer func() { settle(info, folderID) }()
	if replay {
		// A local replay without a stored session cannot reuse its consumed slot.
		return placementAttempt{outcome: placementStale}
	}
	if req.Placed != nil && h.Computers != nil && !h.Computers.LocalSettings().LocalRunAgents {
		if req.Computer == computers.AutoPlacement {
			return placementAttempt{refusal: hostExecutionOff}
		}
		h.admitLocalSessionCreation(c)
		return placementAttempt{}
	}
	release, ok, refused := h.beginHostSession(c, &req)
	if !ok {
		return placementAttempt{refusal: refused}
	}
	defer release()
	info, folderID = h.acceptLocalSession(c, req, parent, mutationScope)
	if info == nil {
		return placementAttempt{}
	}
	h.respondCreatedSession(c, info, folderID, computerID)
	return placementAttempt{outcome: placementAccepted}
}

// acceptLocalSession creates the session of a checked request. It responds and returns nil when the
// computer refuses the session.
func (h *BaseHandlers) acceptLocalSession(
	c *gin.Context,
	req contract.CreateSessionRequest,
	parent createSessionParent,
	mutationScope profilepkg.ReadScope,
) (*session.Info, string) {
	if !h.requireCreateSessionFolder(c, mutationScope.ProfileID, req) {
		return nil, ""
	}
	creator, ok := h.requestSessionCreator(c)
	if !ok {
		return nil, ""
	}
	worktreeTarget, err := h.resolveCreateSessionWorktree(c, mutationScope.ProfileID, req)
	if err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return nil, ""
	}

	opts := session.CreateOpts{
		ComputerPlacement: h.createdPlacement(&req, worktreeTarget),
		Scope:             workspacepkg.ScopeKind(req.Scope),
		ProfileID:         mutationScope.ProfileID,
		AgentName:         req.AgentName,
		Name:              req.Name,
		Workspace:         req.Workspace,
		WorkspacePath:     req.WorkspacePath,
		Worktree:          worktreeTarget.ID,
		Type:              session.SessionTypeUser,
	}
	if !h.linkCreateSessionParent(c, &opts, parent, mutationScope, req.LineageKind) {
		return nil, ""
	}
	opts.Creator, opts.Origin = creator, creator.Origin
	info, err := h.SessionAcceptance.CreateAccepted(c.Request.Context(), new(session.CreateAcceptedOpts{Session: opts}))
	if err != nil {
		status := StatusForSessionError(err)
		err = errors.Join(err, h.rollbackMaterializedSessionWorktree(c.Request.Context(), worktreeTarget))
		h.respondError(c, status, err)
		return nil, ""
	}
	return info, h.placeCreatedSession(c.Request.Context(), info, req.FolderID)
}

func (h *BaseHandlers) requestSessionCreator(c *gin.Context) (session.Creator, bool) {
	credentials := agentCallerCredentialsFromRequest(c)
	if !hasAgentCallerIdentityCredentials(credentials) {
		return session.Creator{Origin: requestOperatorOrigin(c)}, true
	}
	caller, ok := h.requireAgentCaller(c, agentActionSessionCreate)
	if !ok {
		return session.Creator{}, false
	}
	creator, err := session.LocalCreator(c.Request.Context(), h.Sessions, caller.Session.ID)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return session.Creator{}, false
	}
	return creator, true
}

func (h *BaseHandlers) resolveCreateSessionWorktree(
	c *gin.Context,
	profileID string,
	req contract.CreateSessionRequest,
) (materializedSessionWorktree, error) {
	if ref := strings.TrimSpace(req.Worktree); ref != "" {
		return materializedSessionWorktree{ID: ref}, nil
	}
	if req.NewWorktree == nil {
		return materializedSessionWorktree{}, nil
	}
	if h.Worktrees == nil {
		return materializedSessionWorktree{}, errors.New("api: worktree creation is unavailable")
	}
	workspaceID, err := h.lookupWorkspaceID(c.Request.Context(), req.Workspace)
	if err != nil {
		return materializedSessionWorktree{}, err
	}
	var target materializedSessionWorktree
	if req.Placed != nil && req.Placed.Reason != placementNamed {
		fetcher, ok := h.Worktrees.(interface {
			PlacementBase(context.Context, string, string) (string, bool, error)
		})
		if !ok {
			return target, errors.New("api: automatic worktree creation is unavailable")
		}
		target.StartingCommit, target.FetchFailed, err = fetcher.PlacementBase(
			c.Request.Context(),
			workspaceID,
			profileID,
		)
		if err != nil {
			return target, err
		}
	}
	item, err := h.Worktrees.CreateReady(c.Request.Context(), workspaceID, worktree.CreateOptions{
		BaseRef:   target.StartingCommit,
		ProfileID: profileID,
		Name:      strings.TrimSpace(req.NewWorktree.Name),
		Origin:    worktree.OriginManual,
	})
	if err != nil {
		return materializedSessionWorktree{}, err
	}
	target.ID, target.WorkspaceID, target.Created = item.ID, workspaceID, true
	return target, nil
}

// GetSession returns one session snapshot.
func (h *BaseHandlers) GetSession(c *gin.Context) {
	c.Request = c.Request.WithContext(h.toolReadContext(c.Request.Context()))
	_, _, info, ok := h.routeScopedSessionInWorkspace(c)
	if !ok {
		return
	}
	includeHealth, err := parseBoolQuery(c, "include_health")
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	payload, err := h.sessionPayloadForCaller(c, info, includeHealth)
	if err != nil {
		h.respondError(c, StatusForHeartbeatError(err), err)
		return
	}

	payload.Diagnostics = MissingWorkspaceDiagnostics(c.GetString("workspace_root_missing"))
	h.withSessionWorkingDir(c.Request.Context(), &payload)
	if err := h.withSessionFolder(c.Request.Context(), &payload); err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	if err := h.withInstanceThreadMain(c.Request.Context(), &payload); err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	if err := h.withSessionMCPSummary(c.Request.Context(), &payload); err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	slimMobileSessionDetail(c.Request.Context(), &payload)
	c.JSON(http.StatusOK, contract.SessionResponse{Session: payload})
}

// DeleteSession removes one session from the runtime catalog and persisted history.
func (h *BaseHandlers) DeleteSession(c *gin.Context) {
	_, sessionID, info, ok := h.routeScopedSessionInWorkspace(c)
	if !ok || !h.authorizeSubagentChildMutation(c, info, "subagent.delete") {
		return
	}
	policy := contract.SessionProcessPolicy(c.Query("processes"))
	if !h.prepareProcessPolicy(c, policy) {
		return
	}
	withChildren, err := parseBoolQuery(c, withChildrenQuery)
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	if withChildren {
		h.deleteSessionTree(c, info, policy)
		return
	}
	ctx, cancel := sessionChangeContext(c)
	defer cancel()
	if err := h.Sessions.Delete(ctx, sessionID); err != nil {
		if errors.Is(err, session.ErrDeleteStopAccepted) {
			h.continueProcessCleanup(sessionID, policy, err)
		}
		h.respondError(c, StatusForSessionError(err), err)
		return
	}

	if !h.finishProcessPolicy(c, info, policy) {
		return
	}
	c.Status(http.StatusNoContent)
}

// StopSession stops a running session without deleting persisted history.
func (h *BaseHandlers) StopSession(c *gin.Context) {
	_, _, info, ok := h.routeScopedSessionInWorkspace(c)
	if !ok || !h.authorizeSubagentChildMutation(c, info, "subagent.stop") {
		return
	}
	var req contract.StopSessionRequest
	if err := decodeOptionalJSONBody(c, &req); err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	if req.Wait == nil {
		h.respondError(c, http.StatusBadRequest, errors.New("set wait to true or false"))
		return
	}
	if h.prepareProcessPolicy(c, req.Processes) {
		h.stopSessionWithResult(c, info, req)
	}
}

// ResumeSession attaches a caller to an eligible live session.
func (h *BaseHandlers) ResumeSession(c *gin.Context) {
	h.AttachSession(c)
}

// AttachSession acquires a short-lived attach lease without starting a new runtime authority.
func (h *BaseHandlers) AttachSession(c *gin.Context) {
	attacher, ok := h.Sessions.(SessionAttachManager)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: session attach manager is required"))
		return
	}
	_, sessionID, _, ok := h.routeSessionInWorkspace(c)
	if !ok {
		return
	}
	var req contract.AttachSessionRequest
	if err := decodeOptionalJSONBody(c, &req); err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	maxTTL := time.Duration(contract.SessionAttachMaxTTLSeconds) * time.Second
	if req.TTLSeconds > contract.SessionAttachMaxTTLSeconds {
		h.respondError(c, http.StatusBadRequest, fmt.Errorf("attach ttl must be <= %s", maxTTL))
		return
	}
	ttl := time.Duration(contract.SessionAttachDefaultTTLSeconds) * time.Second
	if req.TTLSeconds > 0 {
		ttl = time.Duration(req.TTLSeconds) * time.Second
	}
	attachedTo := strings.TrimSpace(req.AttachedTo)
	if attachedTo == "" {
		attachedTo = fmt.Sprintf("%s:%d", h.transportName(), h.PID())
	}
	attach, err := attacher.AttachSession(c.Request.Context(), store.SessionAttachRequest{
		SessionID:  sessionID,
		AttachedTo: attachedTo,
		Now:        h.Now(),
		TTL:        ttl,
	})
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}

	info, err := h.Sessions.Status(c.Request.Context(), sessionID)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	payload := sessionPayloadFromInfoAt(info, h.Config.Session.Spawn.MaxChildren, attach.AttachedAt)
	c.JSON(http.StatusOK, contract.SessionAttachResponse{
		Session: payload,
		Attach: contract.SessionAttachPayload{
			SessionID:       attach.SessionID,
			AttachedTo:      attach.AttachedTo,
			AttachExpiresAt: attach.AttachExpiresAt,
			AttachedAt:      attach.AttachedAt,
		},
	})
}

func decodeOptionalJSONBody(c *gin.Context, dest any) error {
	if c.Request.Body == nil {
		return nil
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return fmt.Errorf("read request body: %w", err)
	}
	if strings.TrimSpace(string(body)) == "" {
		return nil
	}
	if err := json.Unmarshal(body, dest); err != nil {
		return fmt.Errorf("decode request body: %w", err)
	}
	return nil
}

// RepairSession inspects and optionally repairs an interrupted persisted session transcript.
func (h *BaseHandlers) RepairSession(c *gin.Context) {
	_, sessionID, _, ok := h.routeSessionInWorkspace(c)
	if !ok {
		return
	}
	dryRun, err := repairBoolQuery(c, "dry_run", "dry-run")
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	force, err := repairBoolQuery(c, "force")
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}

	result, err := h.Sessions.RepairSession(c.Request.Context(), session.RepairOpts{
		SessionID: sessionID,
		DryRun:    dryRun,
		Force:     force,
	})
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}

	c.JSON(http.StatusOK, contract.SessionRepairResponse{Repair: SessionRepairPayloadFromResult(result)})
}
