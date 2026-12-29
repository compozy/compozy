package core

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/heartbeat/source"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

type AgentInstanceAPI struct {
	Diagnostics           InstanceDiagnostics
	Operations            OperationStore
	RoutineModel          func(context.Context, agentinstance.Instance) *contract.RoutineModel
	FollowUps             *followups.Service
	WithDailyBudgetUpdate func(context.Context, string, bool, func(context.Context) error) error
	Clock                 func() time.Time
	AfterDisposition      func(agentinstance.Instance)
	AfterMonthlyResume    func(context.Context, string, string) error
	AfterSeen             func(context.Context, agentinstance.Instance, []store.SessionAttentionCommit)
	PickActions           func(context.Context, string) ([]agentinstance.ActionSnapshot, error)
	ProjectReport         func(context.Context, string, *agentinstance.Report) error
	QueueCap              int
	AfterPicks            func(context.Context, string, []agentinstance.Pick) error
	SourceExtensions      source.ExtensionPoller
	Metrics               func(context.Context, string, string) (agentinstance.Metrics, error)
	ReadPeer              func(context.Context, agentinstance.Instance) (contract.AgentInstancePeer, error)
	SkillProposals        *agentinstance.SkillProposalService
	SkillTarget           func(context.Context, agentinstance.Instance) (string, []string, error)
	HeldWakes             func(context.Context, string) (int64, error)
	UnattendedTurnLimit   int64
	WakeState             func(context.Context, string) (heartbeat.InstanceWakeState, error)
	CountActive           func(context.Context, string) (int64, error)
	MaxActiveInstances    int
	FatigueLimit          int
	ReadCatalog           func(context.Context, []string, bool) ([]store.SessionInstanceProjection, error)
	ReadPayload           func(context.Context, agentinstance.Instance) (contract.AgentInstancePayload, error)
	CheckSettings         AgentInstanceCheckSettings
	Checks                AgentInstanceChecker
	Service               *agentinstance.Service
	Store                 agentinstance.InstanceStore
	Reports               agentinstance.ReportStore
	Authority             agentinstance.Authority
	// Profiles labels each instance with its owner's profile_name.
	Profiles ProfileOwnerReader

	// SkillRecoveryRoot locates an instance's skill target root for install recovery and conflict
	// discovery, also for archived instances. It returns "" with no error when the root is absent or
	// out of scope; nil falls back to SkillTarget.
	SkillRecoveryRoot func(context.Context, agentinstance.Instance) (string, error)
}

func (h *BaseHandlers) instanceActor(c *gin.Context) (workspaceaccess.ActorRef, bool) {
	credentials := agentCallerCredentialsFromRequest(c)
	if !hasAgentCallerIdentityCredentials(credentials) {
		return workspaceaccess.ActorRef{Kind: workspaceaccess.ActorHuman, Operator: true}, true
	}
	caller, err := h.resolveAgentCaller(c.Request.Context(), credentials, "agent instances")
	if err != nil {
		h.respondError(c, StatusForAgentIdentityError(err), err)
		return workspaceaccess.ActorRef{}, false
	}
	return workspaceaccess.ActorRef{
		Kind:            workspaceaccess.ActorAgentSession,
		SessionID:       caller.Session.ID,
		ProfileID:       caller.Session.ProfileID,
		Level:           caller.Session.EffectivePermissions,
		WorkspaceAccess: caller.Session.EffectiveWorkspaceAccess,
		InstanceControl: caller.Session.EffectivePermissions == string(compozyconfig.PermissionModeApproveAll),
		WorkspaceID:     caller.Session.WorkspaceID,
		AgentName:       caller.Session.AgentName,
	}, true
}

func (h *BaseHandlers) instanceTarget(c *gin.Context, verb string) (agentinstance.Instance, bool) {
	return h.instanceByID(c, c.Param("id"), verb)
}

func (h *BaseHandlers) instanceByID(c *gin.Context, id, verb string) (agentinstance.Instance, bool) {
	if h.AgentInstances == nil {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("agent instances unavailable"))
		return agentinstance.Instance{}, false
	}
	actor, ok := h.instanceActor(c)
	if !ok {
		return agentinstance.Instance{}, false
	}
	instance, err := h.AgentInstances.Store.Get(c.Request.Context(), id)
	if err != nil {
		h.instanceError(c, err)
		return agentinstance.Instance{}, false
	}
	scope, err := h.instanceProfileScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return agentinstance.Instance{}, false
	}
	if instance.ProfileID != scope.ProfileID && !scope.AllProfiles {
		h.instanceError(c, agentinstance.ErrNotFound)
		return agentinstance.Instance{}, false
	}
	if !actor.Operator && h.WorkspaceAccess == nil {
		h.instanceError(c, agentinstance.ErrForbidden)
		return agentinstance.Instance{}, false
	}
	if !actor.Operator {
		decision, err := h.WorkspaceAccess.Authorize(
			c.Request.Context(),
			workspaceaccess.Request{
				Actor:  actor,
				Target: workspaceaccess.ScopeTarget(instance.WorkspaceID, instance.ProfileID),
				ReadOnly: verb == "occurrence" || verb == "reports" || verb == "list" || verb == "check_dry_run" ||
					verb == "skill_reviews",
				Seam: workspaceaccess.SeamTool,
			},
		)
		if err != nil || !decision.Allowed {
			h.instanceError(c, agentinstance.ErrForbidden)
			return agentinstance.Instance{}, false
		}
	}
	actor.InstanceControl = agentinstance.ControlsInReach(actor, instance.WorkspaceID, instance.ProfileID)
	if err := h.AgentInstances.Authority.Authorize(c.Request.Context(), actor, instance, verb); err != nil {
		h.instanceError(c, err)
		return agentinstance.Instance{}, false
	}
	return instance, true
}

// instanceProfileScope admits the all-profiles lens only for reads: a write names the owner
// profile, so an aggregate selector cannot reach another profile's instance.
func (h *BaseHandlers) instanceProfileScope(c *gin.Context) (profilepkg.ReadScope, error) {
	switch c.Request.Method {
	case http.MethodGet, http.MethodHead:
		return h.resolveProfileReadScope(c)
	default:
		return h.resolveProfileMutationScope(c)
	}
}

func (h *BaseHandlers) GetAgentInstance(c *gin.Context) {
	instance, ok := h.instanceTarget(c, "list")
	if !ok {
		return
	}
	payload, err := h.AgentInstances.Payload(c.Request.Context(), instance)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.AgentInstanceResponse{Instance: payload})
}

const agentInstancePause string = "pause"

func (h *BaseHandlers) PauseAgentInstance(c *gin.Context) {
	h.mutateAgentInstance(c, agentInstancePause)
}
func (h *BaseHandlers) ResumeAgentInstance(c *gin.Context) { h.mutateAgentInstance(c, "resume") }
func (h *BaseHandlers) EnsureAgentInstanceMain(c *gin.Context) {
	h.mutateAgentInstance(c, "ensure_main")
}
func (h *BaseHandlers) ArchiveAgentInstance(c *gin.Context) {
	h.changeInstanceArchive(c, archiveKey)
}
func (h *BaseHandlers) UnarchiveAgentInstance(c *gin.Context) {
	h.changeInstanceArchive(c, "unarchive")
}
func (h *BaseHandlers) changeInstanceArchive(c *gin.Context, verb string) {
	actor, ok := h.instanceActor(c)
	if !ok || !h.admitInstanceApproval(c, actor, verb) {
		return
	}
	h.mutateAgentInstance(c, verb)
}
func (h *BaseHandlers) mutateAgentInstance(c *gin.Context, verb string) {
	instance, ok := h.instanceTarget(c, verb)
	if !ok {
		return
	}
	var err error
	switch verb {
	case agentInstancePause:
		actor, ok := h.instanceActor(c)
		if !ok {
			return
		}
		instance, err = h.AgentInstances.Service.Pause(
			c.Request.Context(),
			instance.ID,
			agentinstance.PauseReason(actor),
		)
	case "resume", "unarchive":
		actor, ok := h.instanceActor(c)
		if !ok {
			return
		}
		ctx := c.Request.Context()
		if _, app := AppTokenFromContext(ctx); app {
			if instance.PauseReason == "daily_budget" || instance.PauseReason == "daily_budget_recovery" {
				h.instanceError(c, agentinstance.ErrForbidden)
				return
			}
			ctx = agentinstance.WithAppBudgetResume(ctx)
		}
		if verb == "unarchive" {
			instance, err = h.AgentInstances.Service.Unarchive(ctx, instance.ID, actor)
		} else {
			instance, err = h.resumeWithMonthlyBudget(ctx, c, instance, actor)
		}
	case "ensure_main":
		instance, err = h.AgentInstances.Service.EnsureMain(c.Request.Context(), instance.ID)
	case archiveKey:
		err = h.AgentInstances.Service.Archive(c.Request.Context(), instance.ID)
	}
	if err != nil {
		h.instanceError(c, err)
		return
	}
	if verb == archiveKey {
		c.Status(http.StatusNoContent)
		return
	}
	payload, err := h.AgentInstances.Payload(c.Request.Context(), instance)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.AgentInstanceResponse{Instance: payload})
}

func (h *BaseHandlers) ListAgentInstanceReports(c *gin.Context) {
	instance, ok := h.instanceTarget(c, "reports")
	if !ok {
		return
	}
	limit := 50
	if raw := c.Query("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			h.respondError(c, 422, errors.New("limit must be from 1 to 100"))
			return
		}
		limit = value
	}
	state := c.Query("state")
	switch state {
	case "", "pending", "reserved", "delivered", "indeterminate":
	default:
		h.respondError(c, 422, errors.New("invalid report state"))
		return
	}
	query := agentinstance.ReportQuery{InstanceID: instance.ID, Limit: limit, State: state}
	if cursor := c.Query("cursor"); cursor != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			h.respondError(c, 422, errors.New("invalid report cursor"))
			return
		}
		parts := strings.Split(string(decoded), "\n")
		if len(parts) != 4 || parts[0] != instance.ID || parts[3] != state {
			h.respondError(c, 422, errors.New("invalid report cursor"))
			return
		}
		at, err := time.Parse(time.RFC3339Nano, parts[1])
		if err != nil {
			h.respondError(c, 422, errors.New("invalid report cursor"))
			return
		}
		query.AfterCreatedAt = at
		query.AfterID = parts[2]
	}
	result, err := h.AgentInstances.ReportsPage(c.Request.Context(), query)
	if err != nil {
		h.instanceError(c, err)
		return
	}

	c.JSON(http.StatusOK, result)
}

func (api *AgentInstanceAPI) Payload(
	ctx context.Context,
	i agentinstance.Instance,
) (contract.AgentInstancePayload, error) {
	// The owner label is best-effort: a failed profile lookup must not turn a committed
	// mutation, or an otherwise complete read, into an error. The row keeps its profile_id.
	owners, err := profileOwnerIdentities(ctx, api.Profiles)
	if err != nil {
		owners = nil
	}
	return api.payloadWithOwners(ctx, i, owners, nil)
}

// payloadWithOwners hydrates one instance with owner labels a page loads once.
func (api *AgentInstanceAPI) payloadWithOwners(
	ctx context.Context,
	i agentinstance.Instance,
	owners map[string]profileOwnerIdentity,
	globals map[string]agentinstance.MonthlyBudgetStatus,
) (contract.AgentInstancePayload, error) {
	var payload contract.AgentInstancePayload
	if api.ReadPayload == nil {
		payload = fallbackAgentInstancePayload(i)
	} else {
		var err error
		payload, err = api.ReadPayload(ctx, i)
		if err != nil {
			return payload, err
		}
	}
	payload.ProfileName = owners[i.ProfileID].Name
	if err := api.populateMonthlyBudget(ctx, i, &payload, globals); err != nil {
		return payload, err
	}
	if err := api.populateDailyBudget(ctx, i, &payload); err != nil {
		return payload, err
	}
	if reader, ok := api.Checks.(interface {
		SourceStatuses(context.Context, string) ([]heartbeat.HeartbeatSourceStatus, error)
	}); ok && payload.Sources == nil {
		var err error
		payload.Sources, err = reader.SourceStatuses(ctx, i.ID)
		if err != nil {
			payload.Sources = []heartbeat.HeartbeatSourceStatus{}
		}
	}
	payload.FatigueLimit = api.FatigueLimit
	payload.UnattendedTurnLimit = api.UnattendedTurnLimit
	if api.HeldWakes != nil {
		var err error
		payload.HeldWakes, err = api.HeldWakes(ctx, i.ID)
		if err != nil {
			return payload, err
		}
	}
	if api.WakeState != nil {
		state, err := api.WakeState(ctx, i.ID)
		if err != nil {
			return payload, err
		}
		payload.LastWakeAt, payload.NextWakeAt = state.LastWakeAt, state.NextWakeAt
		payload.QuietStreak, payload.FailureStreak = state.QuietStreak, state.FailureStreak
		payload.UnattendedTurns = state.UnattendedTurns
		populateNextCheckWake(i, &payload, state.NextWakeAt, state.LastReason)
		if heartbeat.IsTriageDiagnostic(state.LatestTriageReason) {
			provider := payload.Provider
			if resolver, ok := api.Checks.(interface {
				TriageProvider(context.Context, string) string
			}); ok {
				if resolved := resolver.TriageProvider(ctx, i.ID); resolved != "" {
					provider = resolved
				}
			}
			payload.TriageRemediation = &contract.TriageRemediation{
				Code:               state.LatestTriageReason,
				CurrentProvider:    provider,
				SuggestedProviders: []string{"claude", "codex", "opencode"},
			}
		}
	}
	return payload, nil
}

func (api *AgentInstanceAPI) populateDailyBudget(
	ctx context.Context, i agentinstance.Instance, payload *contract.AgentInstancePayload,
) error {
	if budget, ok := api.Store.(AgentInstanceDailyBudgetStore); ok && i.ArchivedAt == nil {
		at := time.Now()
		if api.Clock != nil {
			at = api.Clock()
		}
		limits, err := budget.DailyBudgetLimits(ctx, i.ID)
		if err != nil {
			return err
		}
		if limits.Tokens != nil || limits.USD != nil {
			payload.DailyBudget = &contract.AgentInstanceDailyBudgetLimits{
				Tokens: limits.Tokens, USD: limits.USD,
			}
			usage, usageErr := budget.ReadDailyBudgetUsage(ctx, i.ID, at)
			if usageErr != nil && !errors.Is(usageErr, agentinstance.ErrDailyBudgetUsageUnavailable) {
				return usageErr
			}
			if usageErr == nil {
				payload.DailyBudgetUsage = &contract.AgentInstanceDailyBudgetUsage{
					Day: store.LocalDay(at), Tokens: usage.Tokens,
					KnownUSD: decimalBudgetUSD(usage.USD), HasUnpricedUsage: usage.HasUnpricedUsage,
				}
			}
		}
	}
	return nil
}

func populateNextCheckWake(
	i agentinstance.Instance, payload *contract.AgentInstancePayload, nextWakeAt, lastReason string,
) {
	if i.ChecksEnabled && i.State == queryFilterActiveValue && i.ArchivedAt == nil {
		checkAt, err := time.Parse(time.RFC3339Nano, nextWakeAt)
		if err == nil {
			current := payload.NextWake
			var monitorAt time.Time
			if current != nil {
				parsed, parseErr := time.Parse(time.RFC3339Nano, current.At)
				if parseErr == nil {
					monitorAt = parsed
				}
			}
			if current == nil || monitorAt.IsZero() || checkAt.Before(monitorAt) {
				payload.NextWake = &contract.AgentInstanceNextWake{Kind: "check", At: nextWakeAt}
				if lastReason == heartbeat.ReasonTriageConfigUnavailable {
					payload.NextWake.Description = "Last check rejected the heartbeat runtime configuration. " +
						"Correct it or run agent_instance_check to retry manually."
				}
			}
		}
	}
}

func fallbackAgentInstancePayload(i agentinstance.Instance) contract.AgentInstancePayload {
	payload := AgentInstancePayload(i)
	fallback := compozyconfig.AgentDef{Name: i.AgentName, Kind: compozyconfig.AgentKindAlwaysOn}
	payload.ResolvedAppearance = fallback.AppearanceOrDefault()
	return payload
}

func AgentInstancePayload(i agentinstance.Instance) contract.AgentInstancePayload {
	return contract.AgentInstancePayload{
		Label: i.AgentName, Activity: "unknown", Scope: i.WorkspaceID,
		ChecksEnabled:     i.ChecksEnabled,
		SkillAutoApprove:  i.SkillAutoApprove,
		AutoMemoryEnabled: i.AutoMemoryEnabled,
		FollowUpsEnabled:  i.FollowUpsEnabled,
		ID:                i.ID,
		ProfileID:         i.ProfileID,
		AgentName:         i.AgentName,
		WorkspaceID:       i.WorkspaceID,
		State:             i.State,
		PauseReason:       i.PauseReason,
		MainSessionID:     i.MainSessionID,
		CreatedAt:         i.CreatedAt,
		UpdatedAt:         i.UpdatedAt,
	}
}

// ListResponse starts a page with the active count of the profiles it reads. The cap
// applies per profile, so the aggregate reports the sum across every owner.
func (api *AgentInstanceAPI) ListResponse(
	ctx context.Context,
	profileIDs ...string,
) (contract.AgentInstanceListResponse, error) {
	result := contract.AgentInstanceListResponse{
		Instances:          []contract.AgentInstancePayload{},
		MaxActiveInstances: api.MaxActiveInstances,
	}
	if api.CountActive == nil {
		return result, nil
	}
	for _, profileID := range profileIDs {
		count, err := api.CountActive(ctx, profileID)
		if err != nil {
			return result, err
		}
		result.ActiveCount += count
	}
	return result, nil
}

func (h *BaseHandlers) admitInstanceApproval(c *gin.Context, actor workspaceaccess.ActorRef, operation string) bool {
	if actor.Operator {
		return true
	}
	info, err := h.Sessions.Status(c.Request.Context(), actor.SessionID)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return false
	}
	if info != nil && info.EffectivePermissions == string(compozyconfig.PermissionModeApproveAll) {
		return true
	}
	c.JSON(http.StatusForbidden, contract.ErrorPayload{
		Code:  "tool_approval_required",
		Error: "operator approval required; use compozy__agent_instance_" + operation,
	})
	return false
}
