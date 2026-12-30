package daemon

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type nativeComputerCall struct {
	reply      *outgoingRemoteReply
	held       *heldNativeRun
	source     *nativeComputerForwarder
	scope      toolspkg.Scope
	descriptor toolspkg.Descriptor
	link       computers.Link
	name       string
	reach      remoteproto.AgentReach
	caller     *remoteproto.RemoteCaller
	owner      session.PromptRunIdentity
}

func forwardDenied(id toolspkg.ToolID) error {
	return nativeComputerToolError(
		id,
		toolspkg.ErrorCodeForwardDenied,
		"This session cannot use another computer.",
		http.StatusForbidden,
		nil,
	)
}

func (f *nativeComputerForwarder) PrepareComputer(
	ctx context.Context,
	scope toolspkg.Scope,
	d toolspkg.Descriptor,
	req toolspkg.CallRequest,
) (toolspkg.ComputerCall, error) {
	registry, ok := f.computers.(interface {
		Link(context.Context, remoteproto.ComputerID) (computers.Link, error)
	})
	if !ok {
		return nil, asComputerToolError(d.ID, computers.ErrOffline)
	}
	link, err := registry.Link(ctx, remoteproto.ComputerID(req.ForwardComputer))
	if err != nil {
		return nil, asComputerToolError(d.ID, err)
	}
	view, err := f.computers.Get(ctx, link.ID())
	if err != nil {
		return nil, asComputerToolError(d.ID, err)
	}
	c := &nativeComputerCall{source: f, scope: scope, descriptor: d, link: link, name: view.Name}
	if req.ApprovedDispatch() {
		c.held = heldRunFor(ctx, &req)
	}
	if scope.SessionID == "" {
		if !scope.HumanOperator() {
			return nil, forwardDenied(d.ID)
		}
		return c, nil
	}
	c.reach, err = link.Reach(ctx)
	if err != nil {
		return nil, asComputerToolError(d.ID, err)
	}
	if c.reach.Nonce == "" && !d.ReadOnly {
		return nil, c.updateRequired()
	}
	c.caller, c.owner, err = c.identity(ctx)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (c *nativeComputerCall) updateRequired() error {
	return nativeComputerToolError(
		c.descriptor.ID,
		"computer_update_required",
		fmt.Sprintf("Update %s to receive messages and commands from agents.", c.name),
		http.StatusConflict,
		nil,
	)
}

func (c *nativeComputerCall) identity(
	ctx context.Context,
) (*remoteproto.RemoteCaller, session.PromptRunIdentity, error) {
	f, s := c.source, c.scope
	var zero session.PromptRunIdentity
	denied := forwardDenied(c.descriptor.ID)
	if f.sessions == nil || f.callers == nil || f.signer == nil {
		return nil, zero, denied
	}
	info, err := f.sessions.Status(ctx, s.SessionID)
	if err != nil || info == nil || info.ID != s.SessionID || info.State != session.StateActive ||
		info.EffectivePermissions == "" {
		return nil, zero, denied
	}
	run, ok := c.activeCallerRun(ctx, info)
	if !ok {
		return nil, zero, denied
	}
	instance, err := f.callers.InstanceCaller(ctx, info.ID)
	if err != nil || instance.SessionID != info.ID {
		return nil, zero, denied
	}
	ceiling, err := c.callerCeiling(ctx, info, instance)
	if err != nil {
		return nil, zero, err
	}
	return &remoteproto.RemoteCaller{
		SessionID:   info.ID,
		WorkspaceID: info.WorkspaceID,
		ProfileID:   info.ProfileID,
		AgentName:   info.AgentName,
		Title:       info.Name,
		TurnID:      run.TurnID,
		Ceiling:     ceiling,
	}, run, nil
}

type remoteMessageSource interface {
	RemoteMessageHop(context.Context, string, *toolspkg.CallRequest) (int, bool, error)
}

func (c *nativeComputerCall) Authorize(ctx context.Context, req toolspkg.CallRequest) error {
	if c.caller == nil {
		return nil
	}
	if _, err := terminalApprovalPromptPolicy(req, req.ToolID); err != nil {
		return err
	}
	switch req.ToolID {
	case toolspkg.ToolIDSessionPrompt, toolspkg.ToolIDSessionContinue, toolspkg.ToolIDSessionFork,
		toolspkg.ToolIDSessionCreate, toolspkg.ToolIDSessionSpawn, toolspkg.ToolIDSessionSideOpen,
		toolspkg.ToolIDSessionInputReplace, toolspkg.ToolIDSessionInputPromote,
		toolspkg.ToolIDSessionApprove, toolspkg.ToolIDSessionClarifyAnswer:
		source, ok := c.source.sessions.(remoteMessageSource)
		if !ok {
			return forwardDenied(req.ToolID)
		}
		hop, proved, err := source.RemoteMessageHop(ctx, c.caller.SessionID, &req)
		if err != nil {
			return nativeSessionMessageError(req.ToolID, err)
		}
		c.caller.Hop = hop
		if proved {
			toolspkg.MarkOutsideCallerScope(ctx)
			return nil
		}
	}
	scope := c.scope
	scope.Operator = false
	scope.AgentName = c.caller.AgentName
	return c.source.binder.AuthorizeComputer(ctx, scope, c.descriptor, req, req.ForwardComputer)
}

type sourceLinkKey struct{}

// sourceComputerLink returns the checked tunnel for the first read of a source-owned monitor.
func sourceComputerLink(ctx context.Context) computers.Link {
	link, ok := ctx.Value(sourceLinkKey{}).(computers.Link)
	if !ok {
		return nil
	}
	return link
}

func (c *nativeComputerCall) Recheck(ctx context.Context) (context.Context, error) {
	if c.caller != nil {
		current, owner, err := c.identity(ctx)
		if err != nil {
			return ctx, err
		}
		if owner != c.owner || !sameCaller(c.caller, current) {
			return ctx, forwardDenied(c.descriptor.ID)
		}
	}
	if err := ctx.Err(); err != nil {
		return ctx, err
	}
	if !c.link.Current(ctx) {
		err := nativeComputerToolError(
			c.descriptor.ID,
			"computer_connection_changed",
			fmt.Sprintf(
				"The connection to %q changed before the call was sent. Nothing was sent. Try again.",
				c.name,
			),
			http.StatusConflict,
			nil,
		)
		err.Retryable = true
		return ctx, err
	}
	return context.WithValue(ctx, sourceLinkKey{}, c.link), nil
}

func sameCaller(a, b *remoteproto.RemoteCaller) bool {
	x, y := a.Ceiling, b.Ceiling
	if (x.Tools == nil) != (y.Tools == nil) || (x.Tools != nil && !slices.Equal(*x.Tools, *y.Tools)) {
		return false
	}
	x.Tools, y.Tools = nil, nil
	return x == y && a.SessionID == b.SessionID && a.WorkspaceID == b.WorkspaceID && a.ProfileID == b.ProfileID &&
		a.AgentName == b.AgentName &&
		a.TurnID == b.TurnID
}

func (c *nativeComputerCall) activeCallerRun(
	ctx context.Context,
	info *session.Info,
) (session.PromptRunIdentity, bool) {
	s := c.scope
	if c.held != nil {
		run, err := c.held.identity(info)
		return run, err == nil && run.ProfileID == s.ProfileID && run.WorkspaceID == s.WorkspaceID
	}
	run, err := c.source.sessions.ActivePromptRun(ctx, info.ID)
	if err != nil || run.SessionID != info.ID || run.RunID == "" || run.ProfileID != info.ProfileID ||
		run.WorkspaceID != info.WorkspaceID || (info.RuntimeGeneration != 0 && run.Generation != info.RuntimeGeneration) {
		return session.PromptRunIdentity{}, false
	}
	if (s.RunID != "" && s.RunID != run.RunID) || (s.Generation != 0 && s.Generation != run.Generation) ||
		(s.ProfileID != "" && s.ProfileID != info.ProfileID) {
		return session.PromptRunIdentity{}, false
	}
	return run, true
}

func (c *nativeComputerCall) callerCeiling(
	ctx context.Context, info *session.Info, instance agentinstance.Caller,
) (remoteproto.CallerCeiling, error) {
	policy := instance.PermissionPolicy
	if !policy.ConfinedToPaths() && info.Lineage != nil {
		lineage := store.DecodeIntent(info.Lineage.PermissionPolicy.Thaw(), info.Lineage.Kind, string(info.Type))
		if lineage.ConfinedToPaths() {
			policy = lineage
		}
	}
	if policy.ConfinedToPaths() {
		return remoteproto.CallerCeiling{}, nativeComputerToolError(
			c.descriptor.ID,
			toolspkg.ErrorCodeForwardDenied,
			fmt.Sprintf(
				"This session is limited to the folders %s. Ask its parent or the operator for a session without that limit.",
				strings.Join(policy.WorkspacePaths, ", "),
			),
			http.StatusForbidden,
			nil,
		)
	}
	ceiling := remoteproto.CallerCeiling{
		Level:           info.EffectivePermissions,
		WorkspaceAccess: info.EffectiveWorkspaceAccess,
		Approvals:       remoteproto.CallerApprovalsAny,
		InstanceDepth:   instance.InstanceDepth,
	}
	if instance.InstanceID != "" || info.InstanceID != "" {
		ceiling.Approvals = remoteproto.CallerApprovalsNone
		if info.EffectiveSessionApproval == resourceScopeWorkspaceKind {
			ceiling.Approvals = remoteproto.CallerApprovalsOnce
		}
	}
	tools, err := c.callerTools(ctx, info, policy)
	if err != nil {
		return remoteproto.CallerCeiling{}, err
	}
	if tools != nil && !slices.Contains(*tools, c.descriptor.ID.String()) {
		return remoteproto.CallerCeiling{}, forwardDenied(c.descriptor.ID)
	}
	ceiling.Tools = tools
	return ceiling, nil
}

// callerTools returns nil when no author limits the tools. The instance policy omits a list from the
// agent definition, so the live creator policy supplies it.
func (c *nativeComputerCall) callerTools(
	ctx context.Context, info *session.Info, policy store.SessionPermissionPolicy,
) (*[]string, error) {
	var tools *[]string
	if policy.ToolsMode == store.PermissionList {
		tools = new(slices.Clone(policy.Tools))
	}
	reader, ok := c.source.sessions.(interface {
		CreatorPolicy(context.Context, string) (store.SessionPermissionPolicy, error)
	})
	if !ok {
		return tools, nil
	}
	live, err := reader.CreatorPolicy(session.WithMCPAuthoritySession(ctx, info), info.ID)
	if err != nil {
		return nil, fmt.Errorf("daemon: read the tools of the calling session: %w", err)
	}
	if live.ToolsMode != store.PermissionList {
		return tools, nil
	}
	allowed := append([]string{}, live.Tools...)
	if tools != nil {
		allowed = slices.DeleteFunc(allowed, func(id string) bool { return !slices.Contains(*tools, id) })
	}
	slices.Sort(allowed)
	return &allowed, nil
}
