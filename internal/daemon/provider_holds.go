package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/tools"

	"uuid"
)

const (
	providerGrantWaiting = "waiting"
	providerGrantReady   = "ready"
)

type providerGrantStore interface {
	TakeProviderGrant(context.Context, tools.ApprovalRequest, time.Time) (tools.ApprovalTicket, error)
}

type providerHoldSessions interface {
	SessionWatched(string) bool
	SteerProviderHold(context.Context, string, string, string, string) error
}

type providerHolds struct {
	sessions    providerHoldSessions
	store       providerGrantStore
	coordinator tools.ApprovalCoordinator
	timeout     func() time.Duration
	now         func() time.Time
}

func bindProviderHolds(state *bootState, coordinator tools.ApprovalCoordinator) {
	sessions, ok := state.sessions.(providerHoldSessions)
	grants, available := state.registry.(providerGrantStore)
	if !ok || !available || state.actions == nil || coordinator == nil {
		return
	}
	state.actions.providerHolds.Store(&providerHolds{
		sessions: sessions, store: grants, coordinator: coordinator, now: time.Now,
		timeout: func() time.Duration { return state.currentConfig().Agents.AlwaysOn.HoldTimeout },
	})
}

type providerRequest struct {
	input   acp.ProviderAction
	reason  string
	hold    *acp.ProviderHold
	waiting bool
}

// A child keeps its own session identity. Its owner supplies the policy and pays for reviews.
func actionSession(
	ctx context.Context, status func(context.Context, string) (*session.Info, error), info *session.Info,
) (*session.Info, error) {
	current := info
	seen := map[string]bool{info.ID: true}
	for current.InstanceID == "" {
		if current.Lineage == nil || current.Lineage.ParentSessionID == "" ||
			current.StartedBy.ComputerID != "" || session.IsInternalSpawnRole(current.Lineage.SpawnRole) {
			return info, nil
		}
		parentID := current.Lineage.ParentSessionID
		if seen[parentID] {
			return nil, session.ErrSessionNotActive
		}
		seen[parentID] = true
		parent, err := status(ctx, parentID)
		if err != nil {
			return nil, err
		}
		if parent == nil || parent.ID != parentID || parent.ProfileID != info.ProfileID {
			return nil, session.ErrSessionNotActive
		}
		current = parent
	}
	if current == info {
		return info, nil
	}
	child := *info
	child.InstanceID = current.InstanceID
	return &child, nil
}

func providerHoldUnavailable(h *providerHolds, denied bool, a *acp.ProviderAction) bool {
	return h == nil || denied || a.Level == config.PermissionModeDenyAll || a.Level.Rank() < 0 || !a.HasAllowOnce ||
		len(a.Input) == 0 || strings.TrimSpace(string(a.Input)) == "null" || tools.CannotDeferApproval(a.Input)
}

// prepareProviderHold runs after the hard limits and before the process reads its temporary denial cache.
func (g *daemonActionGate) prepareProviderHold(
	ctx context.Context,
	info *session.Info,
	p *providerRequest,
	denied bool,
	subject string,
) (bool, error) {
	h := g.providerHolds.Load()
	a := p.input
	if providerHoldUnavailable(h, denied, &a) {
		return false, nil
	}
	instanceID := info.InstanceID
	if instanceID == "" {
		return false, nil
	}
	request, err := providerApproval(info, instanceID, a)
	if err != nil {
		return false, nil
	}
	ticket, err := h.store.TakeProviderGrant(ctx, request, h.now())
	if err != nil {
		return false, err
	}
	if ticket.GrantState == "used" {
		return true, nil
	}
	p.waiting = ticket.GrantState == providerGrantWaiting
	p.hold = &acp.ProviderHold{Approved: p.waiting}
	if !p.waiting && h.sessions.SessionWatched(info.ID) {
		p.hold.Delay = 15 * time.Second
	}
	p.hold.Begin = func(ctx context.Context) (func(), error) {
		if !p.waiting {
			request.Target.Payload, err = providerHoldPayload(a, request.ExecutorKey, subject, p.reason)
			if err != nil {
				return nil, err
			}
			request.InvocationID = uuid.NewV4().String()
			request.ExpiresAt = h.now().Add(h.timeout())
			ticket, err = h.coordinator.Begin(tools.WithApprovalProfile(ctx, info.ProfileID), request)
			if err != nil {
				return nil, err
			}
		}
		return func() {
			g.recordActProvider(ctx, a, false, "", ticket.ApprovalID)
			text := "Provider action " + string(
				request.Target.ToolID,
			) + " awaits approval (" + ticket.ApprovalID + "). Continue independent work. Do not repeat this action yet."
			if ticket.GrantState == providerGrantWaiting || ticket.GrantState == providerGrantReady {
				text = "Provider action " + ticket.ApprovalID + " is approved, it runs in the next turn. Continue independent work."
			}
			if err := h.sessions.SteerProviderHold(ctx, info.ID, a.TurnID, ticket.ApprovalID, text); err != nil {
				slog.WarnContext(
					ctx,
					"daemon: could not queue the provider approval notice",
					daemonPayloadApprovalIDKey,
					ticket.ApprovalID,
				)
			}
		}, nil
	}
	return false, nil
}

func providerApproval(
	info *session.Info,
	instanceID string,
	input acp.ProviderAction,
) (tools.ApprovalRequest, error) {
	tool := "acp__" + cmp.Or(input.Kind, "other")
	// The provider can reuse input for different tools. The scope includes the provider and the actual paths.
	identity, err := json.Marshal(map[string]any{
		"provider":           info.Provider,
		"kind":               input.Kind,
		daemonPayloadNameKey: cmp.Or(input.ToolName, input.Title),
		"workspace":          info.WorkspaceID,
		daemonPayloadCwdKey:  input.Cwd,
		"locations":          input.Locations,
		"input":              input.Input,
	})
	if err != nil {
		return tools.ApprovalRequest{}, err
	}
	digest, err := tools.HeldInputDigest(identity)
	if err != nil {
		return tools.ApprovalRequest{}, err
	}
	return tools.ApprovalRequest{
		Origin:        tools.ApprovalOriginProviderRequest,
		ProfileID:     info.ProfileID,
		WorkspaceID:   info.WorkspaceID,
		SessionID:     info.ID,
		InstanceID:    instanceID,
		RequestDigest: digest,
		ExecutorKey:   tool,
		Args:          input.Input,
		Target: tools.ApprovalTarget{
			Kind:   tools.ApprovalTargetProviderAction,
			ToolID: tools.ToolID(tool),
		},
	}, nil
}

func providerHoldPayload(input acp.ProviderAction, tool, subject, reason string) (json.RawMessage, error) {
	paths := make([]string, 0, len(input.Locations))
	unavailable := false
	for _, location := range input.Locations {
		path := location.Path
		if !filepath.IsAbs(path) && len(input.Roots) > 0 {
			path = filepath.Join(input.Roots[0], path)
		}
		if !filepath.IsAbs(path) || actiongate.RedactText(path) != path {
			unavailable = true
			break
		}
		paths = append(paths, path)
	}
	return json.Marshal(map[string]any{
		"kind":              input.Kind,
		"inspection":        input.Inspection,
		"escalated":         input.Escalated,
		"contained_edit":    input.ContainedEdit,
		"paths":             paths,
		"paths_unavailable": unavailable,
		"turn_id":           input.TurnID,
		"call_id":           actiongate.RedactText(input.CallID),
		daemonPayloadCwdKey: actiongate.RedactText(input.Cwd),
		"tool_name": actiongate.RedactText(
			cmp.Or(input.ToolName, tool),
		),
		daemonPayloadTitleKey: actiongate.RedactText(cmp.Or(input.Title, tool)),
		"reason":              actiongate.RedactText(reason),
		"subject":             actiongate.RedactText(subject),
	})
}

// Keep the original input for grant matching, decision digests and review. Only the classifier unwraps MCP arguments.
func providerGateCall(input acp.ProviderAction) (actiongate.Call, json.RawMessage) {
	call := actiongate.Call{
		Tool: "acp__" + cmp.Or(input.Kind, "other"), Kind: input.Kind, Input: input.Input,
		Inspection: input.Inspection, ContainedEdit: input.ContainedEdit, Cwd: input.Cwd, Roots: input.Roots,
	}
	name := strings.TrimSpace(input.ToolName)
	var args json.RawMessage
	if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
		if server, tool, ok := strings.Cut(rest, "__"); ok {
			name = providerMCPName(server, tool)
		}
		// A direct tool can itself take server and tool arguments.
		if remote, arguments, wrapped := providerMCPEnvelope(input); wrapped && remote == name {
			args = arguments
		}
	} else if !strings.HasPrefix(name, "ext__") {
		remote, arguments, wrapped := providerMCPEnvelope(input)
		if !wrapped {
			return call, nil
		}
		name, args = remote, arguments
	}
	if !actiongate.ValidSubject(name) {
		name = "acp__unknown_remote"
		call.Destructive = true
	}
	call.Tool, call.RemoteTool, call.ReadOnly = name, true, input.Kind == "read"
	call.Kind, call.Inspection, call.ContainedEdit = "", false, false
	return call, args
}

func providerMCPEnvelope(input acp.ProviderAction) (string, json.RawMessage, bool) {
	var envelope struct {
		Server      string           `json:"server"`
		Tool        string           `json:"tool"`
		ServerName  string           `json:"ServerName"`
		ToolName    string           `json:"ToolName"`
		Arguments   json.RawMessage  `json:"arguments"`
		Command     *json.RawMessage `json:"command"`
		Cmd         *json.RawMessage `json:"cmd"`
		CommandLine *json.RawMessage `json:"CommandLine"`
	}
	if input.Kind != actionKindExecute || json.Unmarshal(input.Input, &envelope) != nil ||
		envelope.Command != nil || envelope.Cmd != nil || envelope.CommandLine != nil {
		return "", nil, false
	}
	server, tool := envelope.Server, envelope.Tool
	if server == "" && tool == "" {
		server, tool = envelope.ServerName, envelope.ToolName
	}
	if server == "" || tool == "" {
		return "", nil, false
	}
	if envelope.Arguments == nil {
		envelope.Arguments = json.RawMessage("{}")
	}
	return providerMCPName(server, tool), envelope.Arguments, true
}

func providerMCPName(server, tool string) string {
	if id, err := tools.Canonicalize(server, tool); err == nil {
		return id.String()
	}
	return ""
}
