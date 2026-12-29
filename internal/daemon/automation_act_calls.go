package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"log/slog"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/tools"
)

const (
	actCallAllowed = "allowed"
	actCallDenied  = "denied"
)

type actCallStore interface {
	ActByTurn(context.Context, string, string) (model.Run, error)
	AppendActCall(context.Context, model.Run, agentinstance.CheckInToolCall) error
}

func automationActCalls(state *bootState) tools.ActCallRecorder {
	sessions, ok := state.sessions.(*session.Manager)
	if !ok {
		return nil
	}
	repo, ok := state.registry.(actCallStore)
	if !ok {
		return nil
	}
	return func(
		ctx context.Context, scope tools.Scope, descriptor tools.Descriptor, input json.RawMessage,
		outcome, reason, approval string,
	) error {
		active, ok := sessions.Get(scope.SessionID)
		if !ok || active.CurrentTurnSource() != session.TurnSourceSynthetic {
			return nil
		}
		identity, err := sessions.ActivePromptRun(ctx, scope.SessionID)
		if errors.Is(err, session.ErrPromptNotActive) {
			return nil
		}
		if err != nil {
			return err
		}
		if scope.RunID != "" && identity.RunID != scope.RunID {
			return nil
		}
		run, err := repo.ActByTurn(ctx, scope.SessionID, identity.TurnID)
		if errors.Is(err, model.ErrRunNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		raw, err := jsonv2.Marshal(run.Metadata["required_reads"])
		if err != nil {
			return err
		}
		var reads []model.RequiredReadSpec
		if err := jsonv2.Unmarshal(raw, &reads); err != nil {
			return err
		}
		call := agentinstance.CheckInToolCall{
			ToolID: string(
				descriptor.ID,
			),
			Backend:        string(descriptor.Backend.Kind),
			MCPServer:      descriptor.Backend.MCPServer,
			Access:         string(tools.AccessOf(descriptor)),
			Outcome:        outcome,
			Decision:       actCallAllowed,
			MatchedReadIDs: tools.MatchRequiredReads(descriptor, input, reads),
		}
		if outcome == "awaiting_approval" {
			call.Decision = daemonHeldState
			call.ApprovalID = approval
			call.MatchedReadIDs = nil
		} else if approval != "" {
			call.Effect = approval
		}
		if outcome == actCallDenied {
			call.Decision, call.DenyReason = actCallDenied, reason
		} else {
			call.ErrorCode = reason
		}
		return repo.AppendActCall(ctx, run, call)
	}
}

// Record the decision only. The provider owns execution and does not report a hosted effect.
func (g *daemonActionGate) recordActProvider(
	ctx context.Context, input acp.ProviderAction, allowed bool, reason, approval string,
) {
	if g.actCalls == nil || input.SessionID == "" || input.TurnID == "" {
		return
	}
	run, err := g.actCalls.ActByTurn(ctx, input.SessionID, input.TurnID)
	if errors.Is(err, model.ErrRunNotFound) {
		return
	}
	if err == nil {
		call := agentinstance.CheckInToolCall{
			ToolID: "acp__" + cmp.Or(input.Kind, "other"), Backend: "acp", Access: "unknown",
			Decision: actCallAllowed, Outcome: "permitted",
		}
		if approval != "" {
			call.Decision, call.Outcome, call.ApprovalID = daemonHeldState, "awaiting_approval", approval
		} else if !allowed {
			call.Decision, call.Outcome, call.DenyReason = actCallDenied, actCallDenied, actiongate.RedactText(reason)
		}
		err = g.actCalls.AppendActCall(ctx, run, call)
	}
	if err != nil {
		slog.WarnContext(
			ctx,
			"Cannot record the provider decision for the Act run",
			"turn_id",
			input.TurnID,
			"error",
			err,
		)
	}
}
