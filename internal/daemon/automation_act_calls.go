package daemon

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"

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
			call.Decision = "held"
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
