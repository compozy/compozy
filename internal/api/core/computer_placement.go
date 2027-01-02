package core

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const (
	hostExecutionOff         = "local_execution_disabled"
	hostCPUBusy              = "cpu_busy"
	hostMemoryBusy           = "memory_busy"
	hostOnBattery            = "on_battery"
	hostLowDisk              = "low_disk"
	placementComputerParam   = "computer"
	placementProjectParam    = "project"
	placementMessageParam    = "message"
	hostNotPermitted         = "not_permitted"
	placementLocalPressure   = "local_pressure"
	placementNamed           = "named"
	placementWorkspacesPath  = "/api/workspaces?include_repository=true"
	maxComputerResponseBytes = 4 << 20
)

func (h *BaseHandlers) PreviewComputerPlacement(c *gin.Context) {
	var input contract.ComputerPlacementRequest
	if err := decodeStrictJSONBody(c, &input); err != nil {
		invalidComputerBody(c)
		return
	}
	req := contract.CreateSessionRequest{
		Computer: computers.AutoPlacement, Workspace: input.Workspace, ProjectComputerID: input.ProjectComputerID,
		AgentName: input.AgentName, PlacementRuntime: input.PlacementRuntime, Worktree: input.Worktree,
		NewWorktree: input.NewWorktree, FolderID: input.FolderID, ParentSessionID: input.ParentSessionID,
	}
	if err := h.validateCreateSessionRequest(req); err != nil {
		invalidComputerBody(c)
		return
	}
	if !h.validateAutoSessionCaller(c, &req) {
		return
	}
	inputScope, err := h.resolveProfileMutationSelection(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), computers.PlacementTimeout)
	defer cancel()
	r, err := h.SessionPlacementRequest(ctx, &req, inputScope.ProfileName)
	if err != nil {
		h.computerResult(c, 0, nil, err)
		return
	}
	d, err := h.PlacementService().Preview(ctx, r)
	if err != nil {
		h.computerResult(c, 0, nil, err)
		return
	}
	c.JSON(http.StatusOK, placementPreview(c, d))
}

func (h *BaseHandlers) SessionPlacementRequest(
	ctx context.Context,
	req *contract.CreateSessionRequest,
	profile string,
) (computers.PlacementRequest, error) {
	var r computers.PlacementRequest
	if !h.Computers.LocalSettings().LoadBalancing {
		return r, computers.NoEligibleComputer(map[string]string{computers.AutoPlacement: "load_balancing_disabled"})
	}
	ctx, cancel := context.WithTimeout(ctx, computers.PlacementTimeout)
	defer cancel()
	r.ProbeDeadline, _ = ctx.Deadline()
	r.ProjectComputerID = cmp.Or(req.ProjectComputerID, computers.LocalID)
	r.RepositoryKey, r.WorkspaceID = h.placementProject(ctx, r.ProjectComputerID, req.Workspace)
	if r.RepositoryKey == "" {
		return r, computers.NoEligibleComputer(map[string]string{string(r.ProjectComputerID): hostProjectMissing})
	}
	r.RequestID = rand.Text()
	r.ProfileID = profile
	r.Agent = strings.TrimSpace(req.AgentName)
	r.NewWorktree = req.NewWorktree != nil
	if req.PlacementRuntime != nil {
		r.Provider = strings.TrimSpace(req.PlacementRuntime.Provider)
		r.Model = strings.TrimSpace(req.PlacementRuntime.Model)
	}
	if req.Worktree != "" || req.FolderID != "" || req.ParentSessionID != "" {
		r.StayLocal = computers.LocalResource
	}
	return r, nil
}

func (h *BaseHandlers) PlacementService() computers.PlacementService {
	return computers.PlacementService{
		Candidates: h.placementCandidates,
		Capacity:   h.placementCapacity,
		Acquire:    h.acquirePlacement,
	}
}

func (h *BaseHandlers) placementCandidates(
	ctx context.Context,
	_ computers.PlacementRequest,
) ([]computers.PlacementCandidate, error) {
	settings := h.Computers.LocalSettings()
	views, err := h.Computers.List(ctx)
	if err != nil {
		return nil, err
	}
	local := computers.PlacementCandidate{
		ComputerID: computers.LocalID,
		Name:       cmp.Or(h.Computers.LocalDescriptor().Name, "This computer"),
		Preference: settings.LocalLoadBalancingWeight,
	}
	if !settings.LocalRunAgents {
		local.State = hostExecutionOff
	}
	candidates := []computers.PlacementCandidate{local}
	for i := range views {
		v := &views[i]
		candidate := computers.PlacementCandidate{ComputerID: v.ID, Name: v.Name, Preference: v.Weight}
		switch {
		case !v.Enabled:
			candidate.State = "computer_disabled"
		case v.Weight == 0:
			candidate.State = "manual_only"
		case v.RouteInUse == nil:
			candidate.State = "computer_offline"
		}
		candidates = append(candidates, candidate)
	}
	return candidates, nil
}

func (h *BaseHandlers) placementCapacity(
	ctx context.Context,
	r computers.PlacementRequest,
	c *computers.PlacementCandidate,
) {
	h.readPlacementCapacity(ctx, r, c, false)
}

// SubagentPlacementService excludes remote setup scripts before a grant when the parent lacks Full access.
func (h *BaseHandlers) SubagentPlacementService(fullAccess bool) computers.PlacementService {
	service := h.PlacementService()
	service.Capacity = func(ctx context.Context, r computers.PlacementRequest, c *computers.PlacementCandidate) {
		h.readPlacementCapacity(ctx, r, c, !fullAccess)
	}
	return service
}

func (h *BaseHandlers) readPlacementCapacity(
	ctx context.Context, r computers.PlacementRequest, c *computers.PlacementCandidate, forbidRemoteSetup bool,
) {
	input := contract.HostCapacityRequest{
		RepositoryKey:      r.RepositoryKey,
		Profile:            r.ProfileID,
		AgentName:          r.Agent,
		Provider:           r.Provider,
		Model:              r.Model,
		OptionalSkills:     r.Skills.Optional,
		MCPServers:         r.MCPServers.Required,
		OptionalMCPServers: r.MCPServers.Optional,
	}
	if c.ComputerID == r.ProjectComputerID {
		input.WorkspaceID = r.WorkspaceID
	}
	for _, name := range r.Skills.Required {
		input.Skills = append(input.Skills, contract.HostRequiredSkill{Name: name, InCommit: r.Skills.InCommit[name]})
	}
	var answer contract.HostCapacityResponse
	if c.ComputerID == computers.LocalID {
		answer = h.HostCapacity(ctx, &input)
	} else {
		var identity contract.RuntimeIdentityPayload
		status, err := h.placementRPC(ctx, c.ComputerID, http.MethodGet, "/api/status/identity", nil, &identity)
		if state := computers.ProbeState(status, err); state != "" {
			c.State = state
			return
		}
		if !supportsPlacement(identity.Capabilities, r.Kind) {
			c.State = computers.UpdateRequired
			return
		}
		status, err = h.placementRPC(ctx, c.ComputerID, http.MethodPost, contract.HostCapacityPath, &input, &answer)
		if state := computers.ProbeState(status, err); state != "" {
			c.State = state
			return
		}
		if forbidRemoteSetup && answer.HasSetupCommand {
			c.State = "setup_requires_full_access"
			return
		}
	}
	if input.WorkspaceID != "" && answer.WorkspaceID != input.WorkspaceID {
		c.State = hostProjectMissing
		return
	}
	c.WorkspaceID = answer.WorkspaceID
	c.Occupied, c.Limit = answer.Resources.Agents.Occupied, answer.Resources.Agents.Limit
	c.Load = answer.Resources.CPUUtil
	c.State = computers.CandidateState(answer.State)
	if c.State == "" {
		c.State = computers.NoAnswer
	}
}

func (h *BaseHandlers) acquirePlacement(
	ctx context.Context,
	r computers.PlacementRequest,
	c computers.PlacementCandidate,
) (computers.Reservation, computers.CandidateState) {
	if c.ComputerID == computers.LocalID {
		ledger, ok := h.Sessions.(hostSlotLedger)
		if !ok {
			return computers.Reservation{}, computers.NoAnswer
		}
		if !h.localHostSettings().LocalRunAgents {
			return computers.Reservation{}, hostExecutionOff
		}
		grant, err := ledger.ReserveSlot(
			session.SlotRequest{Owner: string(computers.LocalID), RequestID: r.RequestID},
			h.HostLimits().Effective,
		)
		if errors.Is(err, session.ErrAutomaticLimit) {
			return computers.Reservation{}, computers.AutomaticLimitReached
		}
		if err != nil {
			return computers.Reservation{}, computers.NoAnswer
		}
		return computers.Reservation{ID: grant.ID, ExpiresAt: grant.ExpiresAt, Release: func() {
			err := ledger.ReleaseSlot(string(computers.LocalID), grant.ID)
			if err != nil && !errors.Is(err, session.ErrSlotReservation) {
				slog.Warn("release local slot", "error", err)
			}
		}}, ""
	}
	var out struct {
		contract.HostReservationResponse
		contract.HostReservationConflict
	}
	status, err := h.placementRPC(
		ctx,
		c.ComputerID,
		http.MethodPost,
		contract.HostReservationsPath,
		contract.HostReservationRequest{RequestID: r.RequestID},
		&out,
	)
	if status == http.StatusConflict && out.State != "" {
		return computers.Reservation{}, computers.CandidateState(out.State)
	}
	if out.ReservationID == "" {
		return computers.Reservation{}, computers.NoAnswer
	}
	grant := computers.Reservation{ID: out.ReservationID, ExpiresAt: out.ExpiresAt, Release: func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), computers.ReservationTimeout)
		defer cancel()
		status, err := h.placementRPC(
			cleanup,
			c.ComputerID,
			http.MethodDelete,
			contract.HostReservationsPath+"/"+url.PathEscape(out.ReservationID),
			nil,
			nil,
		)
		if err != nil || status != http.StatusNoContent && status != http.StatusForbidden {
			slog.Warn("release remote slot", "computer", c.ComputerID, "status", status, "error", err)
		}
	}}
	if status != http.StatusCreated || err != nil {
		return grant, computers.NoAnswer
	}
	return grant, ""
}

func (h *BaseHandlers) placementRPC(
	ctx context.Context,
	id remoteproto.ComputerID,
	method, path string,
	in, out any,
) (int, error) {
	var body io.Reader = http.NoBody
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, path, body)
	if err != nil {
		return 0, err
	}
	if in != nil {
		request.Header.Set("Content-Type", gin.MIMEJSON)
	}
	response, err := h.Computers.RoundTrip(ctx, id, request)
	if err != nil {
		return 0, err
	}
	defer func() {
		drainErr := drainPlacementBody(response.Body)
		recordPlacementCloseError(drainErr, response.Body.Close())
	}()
	if out != nil {
		err = json.UnmarshalRead(http.MaxBytesReader(nil, response.Body, maxComputerResponseBytes), out)
	}
	return response.StatusCode, err
}

func drainPlacementBody(body io.Reader) error {
	_, err := io.Copy(io.Discard, io.LimitReader(body, maxComputerResponseBytes))
	return err
}

func recordPlacementCloseError(drainErr, closeErr error) {
	if err := errors.Join(drainErr, closeErr); err != nil {
		slog.Debug("close placement response", "error", err)
	}
}

func (h *BaseHandlers) placementProject(ctx context.Context, host remoteproto.ComputerID, ref string) (string, string) {
	if host == computers.LocalID {
		workspace, err := h.Workspaces.Get(ctx, ref)
		if err != nil {
			return "", ""
		}
		return h.workspaceRepositoryKey(ctx, workspace), workspace.ID
	}
	var catalog contract.WorkspacesResponse
	if status, err := h.placementRPC(
		ctx,
		host,
		http.MethodGet,
		placementWorkspacesPath,
		nil,
		&catalog,
	); err != nil ||
		status != http.StatusOK {
		return "", ""
	}
	for i := range catalog.Workspaces {
		workspace := &catalog.Workspaces[i]
		if workspace.ID == ref || workspace.Name == ref {
			return workspace.RepositoryKey, workspace.ID
		}
	}
	return "", ""
}

func (h *BaseHandlers) localWorkspaceForPlacement(ctx context.Context, project, id string) string {
	if id != "" {
		ws, err := h.Workspaces.Get(ctx, id)
		if err != nil || ws.ID != id || h.workspaceRepositoryKey(ctx, ws) != project {
			return ""
		}
		return id
	}
	workspaces, err := h.Workspaces.List(ctx)
	if err != nil {
		return ""
	}
	slices.SortFunc(workspaces, func(a, b workspacepkg.Workspace) int { return cmp.Compare(a.ID, b.ID) })
	for _, workspace := range workspaces {
		if h.workspaceRepositoryKey(ctx, workspace) == project {
			return workspace.ID
		}
	}
	return ""
}

func (h *BaseHandlers) workspaceRepositoryKey(ctx context.Context, workspace workspacepkg.Workspace) string {
	if workspace.ArchivedAt != nil || workspace.RootMissing {
		return ""
	}
	reader, ok := h.Worktrees.(interface {
		RepositoryKey(context.Context, string) (string, error)
	})
	if !ok {
		return ""
	}
	key, err := reader.RepositoryKey(ctx, workspace.RootDir)
	if err != nil {
		return ""
	}
	return key
}
