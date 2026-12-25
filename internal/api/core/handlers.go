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

	profilepkg "github.com/compozy/compozy/internal/profile"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
	"github.com/gin-gonic/gin"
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
	if !h.admitMobileCreateSession(c, req) {
		return
	}
	selected, ok := h.placeSessionCreation(c, &req)
	if ok {
		h.createLocalSession(c, req, selected)
	}
}

func (h *BaseHandlers) createLocalSession(
	c *gin.Context,
	req contract.CreateSessionRequest,
	computerID remoteproto.ComputerID,
) {
	parentSessionID, err := h.resolveCreateSessionParent(c, req)
	if err != nil {
		h.respondError(c, StatusForAgentIdentityError(err), err)
		return
	}
	if h.SessionAcceptance == nil {
		h.respondError(
			c,
			http.StatusServiceUnavailable,
			errors.New("api: asynchronous session acceptance is unavailable"),
		)
		return
	}
	mutationScope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	// The parent can come from the caller, so a repeat must have the same one.
	req.ParentSessionID = parentSessionID
	settle, claimed := h.claimSessionCreate(c, mutationScope.ProfileID, req, computerID)
	if !claimed {
		return
	}
	var info *session.Info
	var folderID string
	defer func() { settle(info, folderID) }()
	info, folderID = h.acceptLocalSession(c, req, mutationScope)
	if info != nil {
		h.respondCreatedSession(c, info, folderID, computerID)
	}
}

// acceptLocalSession creates the session of a checked request. It responds and returns nil when the
// computer refuses the session.
func (h *BaseHandlers) acceptLocalSession(
	c *gin.Context,
	req contract.CreateSessionRequest,
	mutationScope profilepkg.ReadScope,
) (*session.Info, string) {
	if !h.requireCreateSessionFolder(c, mutationScope.ProfileID, req) {
		return nil, ""
	}
	worktreeTarget, err := h.resolveCreateSessionWorktree(c, mutationScope.ProfileID, req)
	if err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return nil, ""
	}

	opts := session.CreateOpts{
		Scope:         workspacepkg.ScopeKind(req.Scope),
		ProfileID:     mutationScope.ProfileID,
		AgentName:     req.AgentName,
		Name:          req.Name,
		Workspace:     req.Workspace,
		WorkspacePath: req.WorkspacePath,
		Worktree:      worktreeTarget.ID,
		Type:          session.SessionTypeUser,
	}
	if req.ParentSessionID != "" {
		lineage, ok := h.createSessionLineage(c, req.ParentSessionID, mutationScope, req.LineageKind)
		if !ok {
			return nil, ""
		}
		opts.Lineage = lineage
	}
	origin, ok := h.createSessionOrigin(c)
	if !ok {
		return nil, ""
	}
	opts.Origin = origin
	info, err := h.SessionAcceptance.CreateAccepted(c.Request.Context(), new(session.CreateAcceptedOpts{Session: opts}))
	if err != nil {
		status := StatusForSessionError(err)
		err = errors.Join(err, h.rollbackMaterializedSessionWorktree(c.Request.Context(), worktreeTarget))
		h.respondError(c, status, err)
		return nil, ""
	}
	return info, h.placeCreatedSession(c.Request.Context(), info, req.FolderID)
}

// createSessionLineage checks the parent is readable in the mutation profile and links the child to it.
func (h *BaseHandlers) createSessionLineage(
	c *gin.Context,
	parentSessionID string,
	mutationScope profilepkg.ReadScope,
	lineageKind string,
) (*store.SessionLineage, bool) {
	parent, err := h.Sessions.Status(c.Request.Context(), parentSessionID)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return nil, false
	}
	if !h.requireSessionInProfile(c, parent, mutationScope) {
		return nil, false
	}
	return &store.SessionLineage{
		ParentSessionID: parentSessionID,
		Kind:            createSessionLineageKind(lineageKind),
	}, true
}

// createSessionOrigin is the operator origin, or the creating agent session's effective grant.
func (h *BaseHandlers) createSessionOrigin(c *gin.Context) (workspaceaccess.Origin, bool) {
	credentials := agentCallerCredentialsFromRequest(c)
	if !hasAgentCallerIdentityCredentials(credentials) {
		return requestOperatorOrigin(c), true
	}
	caller, err := h.resolveAgentCaller(c.Request.Context(), credentials, agentActionSessionCreate)
	if err != nil {
		h.respondError(c, StatusForAgentIdentityError(err), err)
		return workspaceaccess.Origin{}, false
	}
	creator, err := h.Sessions.Status(c.Request.Context(), caller.Session.ID)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return workspaceaccess.Origin{}, false
	}
	return workspaceaccess.Origin{
		Kind:    workspaceaccess.ActorAgentSession,
		ID:      creator.ID,
		Ceiling: creator.EffectiveWorkspaceAccess,
	}, true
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
	item, err := h.Worktrees.CreateReady(c.Request.Context(), workspaceID, worktree.CreateOptions{
		ProfileID: profileID,
		Name:      strings.TrimSpace(req.NewWorktree.Name),
		Origin:    worktree.OriginManual,
	})
	if err != nil {
		return materializedSessionWorktree{}, err
	}
	return materializedSessionWorktree{ID: item.ID, WorkspaceID: workspaceID, Created: true}, nil
}

// resolveCreateSessionParent picks the provenance parent for one create request:
// an explicit parent wins; otherwise a validated agent caller links its own session.
func (h *BaseHandlers) resolveCreateSessionParent(
	c *gin.Context,
	req contract.CreateSessionRequest,
) (string, error) {
	if explicit := strings.TrimSpace(req.ParentSessionID); explicit != "" {
		return explicit, nil
	}
	credentials := agentCallerCredentialsFromRequest(c)
	if !hasAgentCallerIdentityCredentials(credentials) {
		return "", nil
	}
	caller, err := h.resolveAgentCaller(c.Request.Context(), credentials, agentActionSessionCreate)
	if err != nil {
		return "", fmt.Errorf("api: resolve create session caller identity: %w", err)
	}
	return caller.Session.ID, nil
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
	payload, err := h.sessionPayloadWithOptionalHealth(c.Request.Context(), info, includeHealth)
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
	if err := h.Sessions.Delete(c.Request.Context(), sessionID); err != nil {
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
	_, sessionID, info, ok := h.routeScopedSessionInWorkspace(c)
	if !ok || !h.authorizeSubagentChildMutation(c, info, "subagent.stop") {
		return
	}
	var req contract.StopSessionRequest
	if err := decodeOptionalJSONBody(c, &req); err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	if !h.prepareProcessPolicy(c, req.Processes) {
		return
	}
	if req.Wait != nil {
		h.stopSessionWithResult(c, info, *req.Wait, req.Processes)
		return
	}
	c.Header(
		"Warning",
		`299 compozy "Bodyless stop is deprecated; send {wait:false} or {wait:true}; removed in v0.5.0"`,
	)
	ctx := c.Request.Context()
	if req.Processes == contract.SessionProcessesTerminate {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
	}
	if err := h.Sessions.Stop(ctx, sessionID); err != nil {
		h.continueProcessCleanup(sessionID, req.Processes, err)
		h.respondError(c, StatusForSessionError(err), err)
		return
	}

	if !h.finishProcessPolicy(c, info, req.Processes) {
		return
	}
	c.Status(http.StatusNoContent)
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
	payload := sessionPayloadFromInfoAt(info, attach.AttachedAt)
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
