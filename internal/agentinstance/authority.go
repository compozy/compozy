package agentinstance

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type Caller struct {
	SessionID, AgentName, ProfileID, InstanceID string
	InstanceDepth                               int
	PermissionPolicy                            store.SessionPermissionPolicy
	Grant                                       string
}

// ProjectionState identifies the durable inputs a session's tool projection reads.
// Policy is the stored ceiling, compared in its serialized form without compiling it.
type ProjectionState struct {
	CallerInstanceID, DirectInstanceID, InstanceID, OccurrenceID, MainSessionID string
	Policy, Grant, LineageKind, SessionType                                     string
	ProfileID, WorkspaceID, AgentName                                           string
	State, PauseReason, PermissionCeiling, CreatorLimits                        string
	Depth, ChecksEnabled                                                        int64
	Archived                                                                    bool
}

type CallerReader interface {
	InstanceCaller(context.Context, string) (Caller, error)
	// OriginatingInstanceID resolves the same lineage as InstanceCaller, without the policy.
	OriginatingInstanceID(context.Context, string) (string, error)
}

type Authority struct {
	Callers CallerReader
	Access  workspaceaccess.Policy
}

// ControlsInReach applies only after workspace authorization. Lower levels retain ownership checks at home.
func ControlsInReach(actor workspaceaccess.ActorRef, workspace, profile string) bool {
	if actor.InstanceControl {
		return true
	}
	if actor.Kind != workspaceaccess.ActorAgentSession || actor.ProfileID == "" ||
		(actor.WorkspaceID == workspace && actor.ProfileID == profile) {
		return false
	}
	return CanLeavePlace(actor)
}

// CanLeavePlace checks the caller's level after the source has authorized reach.
func CanLeavePlace(actor workspaceaccess.ActorRef) bool {
	switch workspaceaccess.Mode(actor.Level) {
	case workspaceaccess.ModeApproveAll, workspaceaccess.ModeApproveReads,
		workspaceaccess.ModeApproveEdits, workspaceaccess.ModeAuto:
		return true
	case workspaceaccess.ModeDenyAll:
		return actor.WorkspaceAccess == workspaceaccess.Unrestricted
	default:
		return false
	}
}

func humanOperator(actor workspaceaccess.ActorRef) bool {
	return actor.Operator && actor.Kind != workspaceaccess.ActorRemoteAgent
}

// PauseReason keeps pauses by a person under operator control.
func PauseReason(actor workspaceaccess.ActorRef) string {
	if humanOperator(actor) {
		return pauseReasonManual
	}
	return pauseReasonAgent
}

// AuthorizeMemory requires a daemon-resolved instance lineage for the named agent.
func (a Authority) AuthorizeMemory(ctx context.Context, sessionID, agentName, profileID string) error {
	if a.Callers == nil || sessionID == "" {
		return ErrForbidden
	}
	caller, err := a.Callers.InstanceCaller(ctx, sessionID)
	if err != nil {
		return err
	}
	if caller.InstanceID == "" || caller.AgentName != agentName || caller.ProfileID != profileID {
		return ErrForbidden
	}
	return nil
}

func (a Authority) Authorize(
	ctx context.Context,
	actor workspaceaccess.ActorRef,
	instance Instance,
	verb string,
) error {
	if humanOperator(actor) {
		return nil
	}
	if actor.SessionID == "" ||
		(actor.Kind != workspaceaccess.ActorAgentSession && actor.Kind != workspaceaccess.ActorRemoteAgent) {
		return ErrForbidden
	}
	if verb == "list" {
		var err error
		actor, err = a.catalogActor(ctx, actor, instance)
		if err != nil {
			return err
		}
	}
	if !actor.InstanceControl || verb == "skill_propose" || verb == "skill_reviews" {
		if actor.Kind != workspaceaccess.ActorAgentSession || a.Callers == nil {
			return ErrForbidden
		}
		caller, err := a.Callers.InstanceCaller(ctx, actor.SessionID)
		if err != nil {
			return err
		}
		if verb == "peers" && caller.InstanceID != "" && caller.ProfileID == instance.ProfileID {
			return nil
		}
		if !caller.owns(instance) {
			return ErrForbidden
		}
	}
	return authorizeInstanceAction(actor, instance, verb)
}

func authorizeInstanceAction(actor workspaceaccess.ActorRef, instance Instance, verb string) error {
	switch verb {
	case "list", "reports", "skill_propose", "skill_reviews", "occurrence", "pause", "archive",
		"ensure_main", "check", "check_dry_run", "follow_up_write", "operation_resolve", "checks_off",
		"skill_auto_approve_off":
		return nil
	case "checks_on", "peers":
		if actor.InstanceControl {
			return nil
		}
	case "unarchive":
		if instance.State != instanceStatePaused || !OperatorOnlyResume(instance.PauseReason) {
			return nil
		}
	case "resume":
		if !OperatorOnlyResume(instance.PauseReason) {
			return nil
		}
	}
	return ErrForbidden
}

func (c Caller) owns(instance Instance) bool {
	return c.InstanceID != "" && c.InstanceID == instance.ID && c.AgentName == instance.AgentName &&
		c.ProfileID == instance.ProfileID
}

// CatalogFilter resolves the authenticated lineage once for the whole catalog.
func (a Authority) CatalogFilter(
	ctx context.Context, actor workspaceaccess.ActorRef,
) (func(Instance) (bool, error), error) {
	if humanOperator(actor) || (actor.Kind == workspaceaccess.ActorRemoteAgent && actor.InstanceControl) {
		return func(Instance) (bool, error) { return true, nil }, nil
	}
	if actor.Kind != workspaceaccess.ActorAgentSession || actor.SessionID == "" {
		return func(Instance) (bool, error) { return false, nil }, nil
	}
	var caller Caller
	if !actor.InstanceControl && a.Callers != nil {
		var err error
		caller, err = a.Callers.InstanceCaller(ctx, actor.SessionID)
		if err != nil && !errors.Is(err, ErrForbidden) {
			return nil, err
		}
	}
	return func(i Instance) (bool, error) {
		if actor.ProfileID != "" && (actor.WorkspaceID != i.WorkspaceID || actor.ProfileID != i.ProfileID) {
			err := a.Authorize(ctx, actor, i, "list")
			if errors.Is(err, ErrForbidden) {
				return false, nil
			}
			return err == nil, err
		}
		return actor.InstanceControl || (caller.owns(i) && actor.WorkspaceID == i.WorkspaceID), nil
	}, nil
}

func IntersectPermissions(a, b store.SessionPermissionPolicy) store.SessionPermissionPolicy {
	a = store.NormalizeSessionPermissionPolicy(a)
	b = store.NormalizeSessionPermissionPolicy(b)
	mode := store.PermissionList
	if a.MCPServersMode == store.PermissionInherit && b.MCPServersMode == store.PermissionInherit {
		mode = store.PermissionInherit
	}
	toolsMode := store.PermissionList
	if a.ToolsMode == store.PermissionInherit && b.ToolsMode == store.PermissionInherit {
		toolsMode = store.PermissionInherit
	}
	servers := intersectAtoms(a.MCPServers, b.MCPServers)
	if a.MCPServersMode == store.PermissionInherit {
		servers = b.MCPServers
	}
	if b.MCPServersMode == store.PermissionInherit {
		servers = a.MCPServers
	}
	ceiling := a.AncestorMCPCeiling
	if b.AncestorMCPCeiling != nil {
		ceiling = store.IntersectMCPCeiling(ceiling, *b.AncestorMCPCeiling)
	}
	paths, pathsMode := intersectPaths(a, b)
	return store.SessionPermissionPolicy{
		WorkspacePathsMode: pathsMode,
		MCPServersMode:     mode, ToolsMode: toolsMode, AncestorMCPCeiling: ceiling,
		Tools:          intersectTools(a, b),
		Skills:         intersectAtoms(a.Skills, b.Skills),
		MCPServers:     servers,
		WorkspacePaths: paths,
	}
}

// Keep generated paths for delegation. Only authored lists constrain the intersection.
func intersectPaths(a, b store.SessionPermissionPolicy) ([]string, store.PermissionIntent) {
	switch {
	case !a.ConfinedToPaths() && !b.ConfinedToPaths():
		return a.WorkspacePaths, store.PermissionInherit
	case !a.ConfinedToPaths():
		return b.WorkspacePaths, store.PermissionList
	case !b.ConfinedToPaths():
		return a.WorkspacePaths, store.PermissionList
	default:
		return intersectAtoms(a.WorkspacePaths, b.WorkspacePaths), store.PermissionList
	}
}

// Inherited external tools are open; stored native tools remain a concrete ceiling.
func intersectTools(a, b store.SessionPermissionPolicy) []string {
	result := intersectAtoms(a.Tools, b.Tools)
	for _, pair := range [][2]store.SessionPermissionPolicy{{a, b}, {b, a}} {
		if pair[0].ToolsMode != store.PermissionInherit {
			continue
		}
		for _, id := range pair[1].Tools {
			if !strings.HasPrefix(id, "compozy__") && !slices.Contains(result, id) {
				result = append(result, id)
			}
		}
	}
	return store.NormalizeSessionPermissionPolicy(store.SessionPermissionPolicy{Tools: result}).Tools
}

func intersectAtoms(a, b []string) []string {
	result := make([]string, 0)
	for _, atom := range a {
		if slices.Contains(b, atom) {
			result = append(result, atom)
		}
	}
	return result
}

const (
	pauseReasonAgent                 = "agent"
	pauseReasonManual                = "manual"
	pauseReasonDefinitionMissing     = "definition_missing"
	pauseReasonDefinitionNotAlwaysOn = "definition_not_always_on"
)

type budgetResumeAppKey struct{}

// WithAppBudgetResume marks application credentials while preserving existing
// lifecycle authority for pauses unrelated to the daily budget.
func WithAppBudgetResume(ctx context.Context) context.Context {
	return context.WithValue(ctx, budgetResumeAppKey{}, true)
}

// HasDailyBudgetResumeAuthority reserves budget resume for an operator without app credentials.
func HasDailyBudgetResumeAuthority(ctx context.Context, operator bool) bool {
	app, ok := ctx.Value(budgetResumeAppKey{}).(bool)
	return operator && (!ok || !app)
}

// OperatorOnlyResume keeps safety and unknown pauses under operator control.
func OperatorOnlyResume(reason string) bool {
	return reason != pauseReasonAgent && reason != pauseReasonDefinitionMissing &&
		reason != pauseReasonDefinitionNotAlwaysOn
}

// Authorize each row before it can affect catalog selection.
func (a Authority) catalogActor(
	ctx context.Context, actor workspaceaccess.ActorRef, instance Instance,
) (workspaceaccess.ActorRef, error) {
	if actor.Kind == workspaceaccess.ActorAgentSession && actor.ProfileID != "" &&
		(actor.WorkspaceID != instance.WorkspaceID || actor.ProfileID != instance.ProfileID) {
		decision, err := workspaceaccess.AuthorizeForCall(ctx, a.Access, &workspaceaccess.Request{
			Actor:    actor,
			Target:   workspaceaccess.ScopeTarget(instance.WorkspaceID, instance.ProfileID),
			ReadOnly: true,
			Seam:     workspaceaccess.SeamCatalog,
		})
		if err != nil {
			return actor, err
		}
		if !decision.Allowed {
			return actor, ErrForbidden
		}
		actor.InstanceControl = ControlsInReach(actor, instance.WorkspaceID, instance.ProfileID)
	}
	return actor, nil
}
