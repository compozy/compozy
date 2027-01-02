package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/delegation"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/uilocale"
	"github.com/compozy/compozy/internal/worktree"
)

func (n *daemonNativeTools) placeSubagent(
	ctx context.Context,
	scope toolspkg.Scope,
	req *session.SubagentRequest,
) error {
	if req.Computer == string(computers.LocalID) {
		return nil
	}
	auto := req.Computer == "" || req.Computer == computers.AutoPlacement
	if auto {
		enabled, err := n.automaticSubagentPlacement(req.Computer)
		if err != nil || !enabled {
			return err
		}
	}
	parent, err := n.deps.Sessions.Status(ctx, req.Caller.SessionID)
	if err != nil {
		return err
	}
	if parent == nil {
		return session.ErrSubagentParentNotActive
	}
	remote, err := session.InRemoteSubagentTree(ctx, parent, n.deps.Sessions.Status)
	if err != nil {
		return err
	}
	remote = remote || scope.RemoteCaller != nil
	var d computers.PlacementDecision
	if !auto {
		if remote {
			return &delegation.Refusal{Code: "computer_not_transitive"}
		}
		d, err = n.namedSubagentPlacement(ctx, remoteproto.ComputerID(req.Computer))
		if err != nil {
			return err
		}
	}
	lineage := store.NormalizeSessionLineage(parent.ID, parent.Lineage)
	policy := store.DecodeIntent(lineage.PermissionPolicy.Thaw(), lineage.Kind, string(parent.Type))
	local, err := delegation.LocalConstraint(req, d.Chosen.Name, remote, parent.Type == session.SessionTypeTriage,
		policy.ConfinedToPaths(), nil)
	if err != nil {
		return err
	}
	if local.Reason != "" {
		req.Remote = &session.RemoteTarget{Local: local}
		return nil
	}
	reach := n.placementReach(ctx, scope, false)
	if !auto && !reach(d.Chosen.ComputerID) {
		return delegation.NotReady(d.Chosen.Name, "not_permitted")
	}
	profile, err := resolvePromptSkillsProfileName(ctx, n.deps.Profiles, scope.ProfileID)
	if err != nil {
		return err
	}
	req.Remote, err = delegation.NewRemoteTarget(d, profile, "", !auto)
	if err == nil {
		req.Remote.Reach = func(id string) bool { return reach(remoteproto.ComputerID(id)) }
	}
	return err
}

func (n *daemonNativeTools) automaticSubagentPlacement(computer string) (bool, error) {
	var settings config.ComputersConfig
	if service := n.computersService(); service != nil {
		settings = service.LocalSettings()
	}
	if computer == "" {
		return settings.SubagentDistributionEnabled(), nil
	}
	if !settings.LoadBalancing {
		return false, &session.SubagentError{
			Code: "no_eligible_computer", Message: uilocale.Locale("").Text("native_placement_disabled"),
		}
	}
	return true, nil
}

func (n *daemonNativeTools) namedSubagentPlacement(
	ctx context.Context, id remoteproto.ComputerID,
) (computers.PlacementDecision, error) {
	var d computers.PlacementDecision
	service := n.computersService()
	if service == nil {
		return d, delegation.NotReady("", "computer_offline")
	}
	views, err := service.List(ctx)
	if err != nil {
		return d, err
	}
	name, err := namedSubagentComputer(views, id)
	if err != nil {
		return d, err
	}
	d.Reason = delegation.Named
	d.Chosen = computers.PlacementCandidate{ComputerID: id, Name: name}
	return d, nil
}

func namedSubagentComputer(views []computers.View, id remoteproto.ComputerID) (string, error) {
	for i := range views {
		if views[i].ID == id && views[i].Name != "" {
			return views[i].Name, nil
		}
	}
	return "", delegation.NotReady("", "computer_offline")
}

func remoteSubagentError(err error) (string, string) {
	if failure, ok := errors.AsType[*computers.Failure](err); ok {
		return failure.Code, failure.Message
	}
	if errors.Is(err, session.ErrPriorCodeNotReturned) {
		if detail, ok := errors.AsType[*session.SubagentError](err); ok {
			return detail.Code, detail.Message
		}
		return "prior_code_not_returned",
			"The prior subagent has no returned commits. Return its code first, or set base_ref."
	}
	if detail, ok := errors.AsType[*worktree.ErrCodeTooLarge](err); ok {
		return "code_too_large", delegation.CodeTooLargeMessage(detail)
	}
	r, ok := errors.AsType[*delegation.Refusal](err)
	if !ok {
		return "", ""
	}
	switch r.Code {
	case "computer_requires_worktree":
		return r.Code, `A subagent on another computer needs its own worktree. Set isolation to "worktree".`
	case "computer_not_transitive":
		return r.Code, "A subagent on another computer can delegate only on that computer."
	case "computer_update_required":
		return r.Code, fmt.Sprintf("Update CompozyOS on %s to run subagents there.", r.Computer)
	default:
		return "computer_not_ready", fmt.Sprintf(
			"%s cannot run this subagent: %s. Nothing was started.",
			cmp.Or(r.Computer, "The selected computer"), cmp.Or(r.State, r.Code),
		)
	}
}

func (n *daemonNativeTools) distributionCapabilities(
	ctx context.Context,
	scope toolspkg.Scope,
	c *session.SubagentCapabilities,
) {
	c.Computers = []session.SubagentCapacity{}
	service := n.computersService()
	c.DistributionEnabled = service != nil && service.LocalSettings().SubagentDistributionEnabled()
	if !c.DistributionEnabled || n.deps.Placement == nil || scope.RemoteCaller != nil {
		return
	}
	parent, err := n.deps.Sessions.Status(ctx, c.ParentSessionID)
	if err != nil || parent == nil {
		return
	}
	profile, err := resolvePromptSkillsProfileName(ctx, n.deps.Profiles, scope.ProfileID)
	if err != nil {
		return
	}
	h := n.deps.Placement()
	if h == nil {
		return
	}
	key := n.distributionRepository(ctx, parent)
	if key == "" {
		return
	}
	r := computers.PlacementRequest{
		Kind: store.SubagentSpawnRole, WorkspaceID: parent.WorkspaceID, ProjectComputerID: computers.LocalID,
		ProfileID: profile, RepositoryKey: key, NewWorktree: true, Reach: n.placementReach(ctx, scope, false),
		Agent: c.Inherited.Agent, Provider: c.Inherited.Provider, Model: c.Inherited.Model,
	}
	d, err := h.SubagentPlacementService(c.PermissionMode == config.PermissionModeApproveAll).Preview(ctx, r)
	if err != nil {
		return
	}
	for _, candidate := range d.Candidates {
		if candidate.ComputerID == computers.LocalID {
			continue
		}
		switch candidate.State {
		case computers.Selected, computers.Available, computers.AutomaticLimitReached:
			c.Computers = append(
				c.Computers,
				session.SubagentCapacity{Name: candidate.Name, FreeSlots: max(0, candidate.Limit-candidate.Occupied)},
			)
		}
	}
}

func (n *daemonNativeTools) distributionRepository(ctx context.Context, parent *session.Info) string {
	trees, ok := n.deps.Worktrees.(*worktree.Service)
	if !ok {
		return ""
	}
	ws, err := trees.DelegationWorkspace(ctx, parent.WorkspaceID, parent.ProfileID)
	if err != nil {
		return ""
	}
	req := &session.SubagentRequest{Isolation: session.SubagentIsolationWorktree}
	lineage := store.NormalizeSessionLineage(parent.ID, parent.Lineage)
	policy := store.DecodeIntent(lineage.PermissionPolicy.Thaw(), lineage.Kind, string(parent.Type))
	remote, err := session.InRemoteSubagentTree(ctx, parent, n.deps.Sessions.Status)
	if err != nil {
		return ""
	}
	local, err := delegation.LocalConstraint(req, "", remote,
		parent.Type == session.SessionTypeTriage, len(ws.AdditionalDirs) > 0 || policy.ConfinedToPaths(), nil)
	if err != nil || local.Reason != "" {
		return ""
	}
	in, err := trees.ResolvePackInput(
		ctx,
		parent.WorkspaceID,
		parent.ProfileID,
		parent.WorktreeID,
		parent.Workspace,
		"HEAD",
	)
	if err != nil {
		return ""
	}
	_, err = trees.InspectSubagentSource(ctx, in.CheckoutRoot, in.Commit)
	if err != nil {
		return ""
	}
	key, err := trees.RepositoryKey(ctx, in.CheckoutRoot)
	if err != nil {
		return ""
	}
	return key
}
