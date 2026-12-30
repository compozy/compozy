package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
)

type reviewHistory interface {
	Events(context.Context, string, store.EventQuery) ([]store.SessionEvent, error)
}

type reviewActWords interface {
	ActOwnerWords(context.Context, string, string) ([]string, time.Time, error)
}

func (r *actionReviewer) Prepare(ctx context.Context, req actiongate.ReviewRequest) (actiongate.ReviewRequest, error) {
	sessions, ok := r.state.sessions.(*session.Manager)
	if !ok {
		return req, errors.New("daemon: review sessions are unavailable")
	}
	active, ok := sessions.Get(req.SessionID)
	if !ok {
		return req, session.ErrPromptNotActive
	}
	info, err := actionSession(ctx, sessions.Status, active.Info())
	if err != nil {
		return req, err
	}
	turnID := active.CurrentTurnID()
	if turnID == "" || req.TurnID != "" && req.TurnID != turnID ||
		req.InstanceID != "" && req.InstanceID != info.InstanceID {
		return req, session.ErrActiveTurnMismatch
	}
	req.InstanceID, req.TurnID = info.InstanceID, turnID
	req.OperatorTurn = active.CurrentOperatorInstruction() != ""
	setReviewAgentRole(&req, info)
	words, seq, err := reviewSessionWords(ctx, sessions, req.SessionID, turnID)
	if err != nil {
		return req, err
	}
	if seq > 0 {
		r.model.OperatorMessage(req.SessionID, seq)
	}
	if req.InstanceID != "" && len(words) == 0 {
		words, err = rotationWords(ctx, sessions, info)
		if err != nil {
			return req, err
		}
	}
	if active.CurrentTurnSource() == session.TurnSourceSynthetic {
		if manager, ok := r.state.automation.(reviewActWords); ok {
			instructions, at, err := manager.ActOwnerWords(ctx, req.SessionID, turnID)
			if err != nil {
				return req, err
			}
			for _, text := range instructions {
				words = append(words, actiongate.OwnerWords{Text: text, At: at, Current: true})
			}
		}
	}
	req.OwnerWords = actiongate.BoundOwnerWords(words)
	req.TargetSource = reviewTargetSource(ctx, sessions, r.state.toolRegistry, info, req)
	if active.CurrentTurnID() != turnID {
		return req, session.ErrActiveTurnMismatch
	}
	return req, nil
}

func setReviewAgentRole(req *actiongate.ReviewRequest, info *session.Info) {
	req.AgentRole = info.AgentName
	if info.Lineage != nil && info.Lineage.SpawnRole != "" {
		req.AgentRole = info.Lineage.SpawnRole
	}
}

// The recorder omits authored_text when the operator input and event text match.
func reviewSessionWords(
	ctx context.Context,
	reader reviewHistory,
	id, turnID string,
) ([]actiongate.OwnerWords, int64, error) {
	query := store.EventQuery{Type: acp.EventTypeUserMessage, TopLevelOnly: true, Limit: 32}
	var words []actiongate.OwnerWords
	var latest int64
	for len(words) < 20 {
		events, err := reader.Events(ctx, id, query)
		if err != nil {
			return nil, 0, err
		}
		for i := len(events) - 1; i >= 0 && len(words) < 20; i-- {
			event := &events[i]
			var payload struct {
				Text      string                   `json:"text"`
				Authored  string                   `json:"authored_text"`
				Origin    *acp.PromptOriginMeta    `json:"origin"`
				Synthetic *acp.PromptSyntheticMeta `json:"synthetic"`
			}
			if err := json.Unmarshal([]byte(event.Content), &payload); err != nil {
				return nil, 0, err
			}
			if payload.Synthetic != nil ||
				payload.Origin != nil && payload.Origin.Kind != acp.PromptOriginKindOperator {
				continue
			}
			if payload.Authored != "" {
				payload.Text = payload.Authored
			}
			latest = max(latest, event.Sequence)
			if strings.TrimSpace(payload.Text) == "" {
				continue
			}
			words = append(
				words,
				actiongate.OwnerWords{
					At:      event.Timestamp,
					Text:    payload.Text,
					Current: event.TurnID == turnID && turnID != "",
				},
			)
		}
		if len(events) < query.Limit {
			break
		}
		query.BeforeSequence = events[0].Sequence
	}
	slices.Reverse(words)
	return words, latest, nil
}

func rotationWords(
	ctx context.Context,
	sessions *session.Manager,
	info *session.Info,
) ([]actiongate.OwnerWords, error) {
	seen := map[string]bool{}
	for !seen[info.ID] {
		seen[info.ID] = true
		events, err := sessions.Events(
			ctx,
			info.ID,
			store.EventQuery{ID: "report:rotation:" + info.ID, Type: transcript.ReportEventType, Limit: 1},
		)
		if err != nil || len(events) == 0 {
			return nil, err
		}
		var report session.InstanceReportEvent
		if err := json.Unmarshal([]byte(events[0].Content), &report); err != nil {
			return nil, err
		}
		if report.InstanceID != info.InstanceID || report.Kind != "rotated" {
			return nil, nil
		}
		var payload struct {
			ID string `json:"session_id"`
		}
		if err := json.Unmarshal(report.Payload, &payload); err != nil {
			return nil, err
		}
		prior, err := sessions.Status(ctx, payload.ID)
		if err != nil {
			return nil, err
		}
		if prior.InstanceID != info.InstanceID || prior.ProfileID != info.ProfileID ||
			prior.WorkspaceID != info.WorkspaceID {
			return nil, nil
		}
		words, _, err := reviewSessionWords(ctx, sessions, prior.ID, "")
		if err != nil {
			return nil, err
		}
		if len(words) > 0 {
			words[len(words)-1].Current = true
			return words, nil
		}
		info = prior
	}
	return nil, nil
}

func reviewTargetSource(
	ctx context.Context,
	reader reviewHistory,
	registry tools.Registry,
	info *session.Info,
	req actiongate.ReviewRequest,
) string {
	target := strings.TrimSpace(req.Action.Target)
	if target == "" {
		return daemonUnknownValue
	}
	text := make([]string, len(req.OwnerWords))
	for i := range req.OwnerWords {
		text[i] = req.OwnerWords[i].Text
	}
	if actiongate.TargetFromOwner(target, text) {
		return "owner_words"
	}
	if registry == nil {
		return daemonUnknownValue
	}
	scope := tools.Scope{
		SessionID:   info.ID,
		AgentName:   info.AgentName,
		ProfileID:   info.ProfileID,
		WorkspaceID: info.WorkspaceID,
	}
	events, err := reader.Events(
		ctx,
		info.ID,
		store.EventQuery{Type: acp.EventTypeToolResult, TopLevelOnly: true, Limit: 64},
	)
	if err != nil {
		return daemonUnknownValue
	}
	for _, entry := range slices.Backward(events) {
		var event struct {
			ID     string                 `json:"canonical_tool_id"`
			Result *transcript.ToolResult `json:"tool_result"`
			Failed bool                   `json:"tool_error"`
		}
		if json.Unmarshal([]byte(entry.Content), &event) != nil || event.ID == "" || event.Result == nil ||
			event.Failed ||
			event.Result.Error != "" {
			continue
		}
		if !actiongate.TargetFromOwner(
			target,
			[]string{event.Result.Content, event.Result.Stdout, string(event.Result.RawOutput)},
		) {
			continue
		}
		view, err := registry.Get(ctx, scope, tools.ToolID(event.ID))
		if err == nil && tools.AccessOf(view.Descriptor) == tools.AccessRead {
			return "read_result:" + event.ID
		}
	}
	return daemonUnknownValue
}
