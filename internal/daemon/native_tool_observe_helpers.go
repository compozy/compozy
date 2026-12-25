package daemon

import (
	"context"
	"fmt"

	"slices"
	"strings"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func decodeLogQueryInput(
	req toolspkg.CallRequest,
	scope toolspkg.Scope,
) (logQueryInput, store.EventSummaryQuery, error) {
	var input logQueryInput
	if err := decodeNativeInput(req, &input); err != nil {
		return logQueryInput{}, store.EventSummaryQuery{}, err
	}
	workspaceID := nativeCallerWorkspaceInput(input.WorkspaceID, scope)
	input.WorkspaceID = workspaceID
	query, err := input.eventSummaryQuery(req.ToolID, store.ReadScope{ProfileID: scope.ProfileID})
	if err != nil {
		return logQueryInput{}, store.EventSummaryQuery{}, err
	}
	return input, query, nil
}

func decodeObserveSearchInput(
	req toolspkg.CallRequest,
	scope toolspkg.Scope,
) (observeSearchInput, store.EventSummaryQuery, error) {
	var input observeSearchInput
	if err := decodeNativeInput(req, &input); err != nil {
		return observeSearchInput{}, store.EventSummaryQuery{}, err
	}
	if _, err := requiredNativeString(req.ToolID, "query", input.Query); err != nil {
		return observeSearchInput{}, store.EventSummaryQuery{}, err
	}
	workspaceID := nativeCallerWorkspaceInput(input.WorkspaceID, scope)
	input.WorkspaceID = workspaceID
	query, err := input.eventSummaryQuery(req.ToolID, store.ReadScope{ProfileID: scope.ProfileID})
	if err != nil {
		return observeSearchInput{}, store.EventSummaryQuery{}, err
	}
	return input, query, nil
}

func parseNativeOptionalRFC3339(id toolspkg.ToolID, field string, raw string) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, nil
	}
	timestamp, err := time.Parse(time.RFC3339, trimmed)
	if err != nil {
		return time.Time{}, toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput,
			id,
			fmt.Sprintf("%s must be an RFC3339 timestamp", field),
			fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, err),
			toolspkg.ReasonSchemaInvalid,
		)
	}
	return timestamp, nil
}

func logEventPayloads(events []store.EventSummary) []contract.LogEventPayload {
	payload := make([]contract.LogEventPayload, 0, len(events))
	for index := range events {
		event := &events[index]
		item := core.LogEventPayloadFromSummary(*event)
		item.Summary = actorpkg.RedactClaimTokens(strings.TrimSpace(item.Summary))
		payload = append(payload, item)
	}
	return payload
}

func redactObserveHealthPayload(payload contract.ObserveHealthPayload) contract.ObserveHealthPayload {
	payload.Retention.LastSweepError = actorpkg.RedactClaimTokens(strings.TrimSpace(payload.Retention.LastSweepError))
	for i := range payload.Failures.Recent {
		payload.Failures.Recent[i].Summary = actorpkg.RedactClaimTokens(
			strings.TrimSpace(payload.Failures.Recent[i].Summary),
		)
		payload.Failures.Recent[i].CrashBundlePath = actorpkg.RedactClaimTokens(
			strings.TrimSpace(payload.Failures.Recent[i].CrashBundlePath),
		)
	}
	for i := range payload.AgentProbes {
		payload.AgentProbes[i].Command = actorpkg.RedactClaimTokens(strings.TrimSpace(payload.AgentProbes[i].Command))
		payload.AgentProbes[i].Executable = actorpkg.RedactClaimTokens(
			strings.TrimSpace(payload.AgentProbes[i].Executable),
		)
		payload.AgentProbes[i].Error = actorpkg.RedactClaimTokens(strings.TrimSpace(payload.AgentProbes[i].Error))
	}
	for i := range payload.Activities {
		payload.Activities[i].LastActivityDetail = actorpkg.RedactClaimTokens(
			strings.TrimSpace(payload.Activities[i].LastActivityDetail),
		)
		payload.Activities[i].CurrentTool = actorpkg.RedactClaimTokens(
			strings.TrimSpace(payload.Activities[i].CurrentTool),
		)
		payload.Activities[i].ToolCallID = actorpkg.RedactClaimTokens(
			strings.TrimSpace(payload.Activities[i].ToolCallID),
		)
		payload.Activities[i].StallReason = actorpkg.RedactClaimTokens(
			strings.TrimSpace(payload.Activities[i].StallReason),
		)
	}
	return payload
}

func filterListLogs(
	events []contract.LogEventPayload,
	query string,
) []contract.LogEventPayload {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return events
	}
	filtered := make([]contract.LogEventPayload, 0, len(events))
	for index := range events {
		event := &events[index]
		values := []string{event.ID, event.SessionID, event.Type, event.AgentName, event.Summary}
		if slices.ContainsFunc(values, func(value string) bool {
			return strings.Contains(strings.ToLower(value), needle)
		}) {
			filtered = append(filtered, *event)
		}
	}
	return filtered
}

func limitLogPayloads(
	events []contract.LogEventPayload,
	limit int,
) []contract.LogEventPayload {
	if limit <= 0 || limit >= len(events) {
		return events
	}
	return events[:limit]
}

func (n *daemonNativeTools) sessionHistoryPayload(
	ctx context.Context,
	history []store.TurnHistory,
	info *session.Info,
) []any {
	payload := make([]any, 0, len(history))
	for _, turn := range history {
		events := make([]any, 0, len(turn.Events))
		for _, event := range core.EnrichDisplayEventPage(ctx, n.deps.Sessions, info.ID, turn.Events) {
			events = append(events, core.SessionEventPayloadFromEvent(event, info))
		}
		payload = append(payload, map[string]any{
			"turn_id":            turn.TurnID,
			nativeToolsEventsKey: events,
		})
	}
	return payload
}

func actorContextFromScope(scope toolspkg.Scope) (actorpkg.Context, error) {
	var actor actorpkg.Context
	var err error
	sessionID := strings.TrimSpace(scope.SessionID)
	switch {
	case sessionID == "":
		actor, err = actorpkg.DeriveDaemonContext("native-tools", "tool.registry")
	case strings.TrimSpace(scope.WorkspaceID) == "" && strings.TrimSpace(scope.ProfileID) != "":
		// A session without a workspace belongs to the User scope of its profile.
		actor, err = actorpkg.DeriveUserSessionContextForOrigin(
			sessionID,
			scope.ProfileID,
			actorpkg.OriginKindAgentSession,
			sessionID,
		)
	default:
		actor, err = actorpkg.DeriveAgentSessionContext(sessionID, scope.WorkspaceID)
	}
	if err != nil {
		return actorpkg.Context{}, err
	}
	return bindNativeActorProfile(actor, scope)
}

func bindNativeActorProfile(
	actor actorpkg.Context,
	scope toolspkg.Scope,
) (actorpkg.Context, error) {
	profileID := strings.TrimSpace(scope.ProfileID)
	if profileID == "" {
		if actor.Actor.Kind.Normalize() == actorpkg.KindAgentSession {
			return actorpkg.Context{}, fmt.Errorf("daemon: agent actor profile is required")
		}
		return actor, nil
	}
	actor.ReadScope = store.ReadScope{ProfileID: profileID}
	if scope.AllProfiles {
		actor.ReadScope = store.ReadScope{AllProfiles: true}
	}
	if err := actor.Validate(); err != nil {
		return actorpkg.Context{}, err
	}
	return actor, nil
}

func searchSkills(skillList []*skills.Skill, query string) []*skills.Skill {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return skillList
	}
	filtered := make([]*skills.Skill, 0, len(skillList))
	for _, skill := range skillList {
		if skill == nil {
			continue
		}
		values := []string{
			skill.Meta.Name,
			skill.Meta.Description,
			skill.Meta.Version,
			skills.SkillSourceName(skill.Source),
			skill.InstalledFrom,
		}
		if slices.ContainsFunc(values, func(value string) bool {
			return strings.Contains(strings.ToLower(value), needle)
		}) {
			filtered = append(filtered, skill)
		}
	}
	return filtered
}

func limitSkills(skillList []*skills.Skill, limit int) []*skills.Skill {
	if limit <= 0 || limit >= len(skillList) {
		return skillList
	}
	return skillList[:limit]
}

type logQueryInput struct {
	WorkspaceID   string `json:"workspace"`
	SessionID     string `json:"session_id,omitempty"`
	AgentName     string `json:"agent_name,omitempty"`
	Type          string `json:"type,omitempty"`
	RunID         string `json:"run,omitempty"`
	ActorKind     string `json:"actor_kind,omitempty"`
	ActorID       string `json:"actor_id,omitempty"`
	Provider      string `json:"provider,omitempty"`
	Outcome       string `json:"outcome,omitempty"`
	Component     string `json:"component,omitempty"`
	ErrorOnly     bool   `json:"error_only,omitzero"`
	AfterSequence int64  `json:"after_seq,omitzero"`
	Since         string `json:"since,omitempty"`
	Limit         int    `json:"limit,omitzero"`
}

func (i logQueryInput) eventSummaryQuery(
	id toolspkg.ToolID,
	readScope store.ReadScope,
) (store.EventSummaryQuery, error) {
	since, err := parseNativeOptionalRFC3339(id, "since", i.Since)
	if err != nil {
		return store.EventSummaryQuery{}, err
	}
	query := store.EventSummaryQuery{
		ReadScope:     readScope,
		WorkspaceID:   strings.TrimSpace(i.WorkspaceID),
		SessionID:     strings.TrimSpace(i.SessionID),
		AgentName:     strings.TrimSpace(i.AgentName),
		Type:          strings.TrimSpace(i.Type),
		RunID:         strings.TrimSpace(i.RunID),
		ActorKind:     strings.TrimSpace(i.ActorKind),
		ActorID:       strings.TrimSpace(i.ActorID),
		Provider:      strings.TrimSpace(i.Provider),
		Outcome:       strings.TrimSpace(i.Outcome),
		Component:     strings.TrimSpace(i.Component),
		ErrorOnly:     i.ErrorOnly,
		AfterSequence: i.AfterSequence,
		Since:         since,
		Limit:         i.Limit,
	}
	if err := query.Validate(); err != nil {
		return store.EventSummaryQuery{}, toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput,
			id,
			"logs query is invalid",
			fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, err),
			toolspkg.ReasonSchemaInvalid,
		)
	}
	return query, nil
}

type observeSearchInput struct {
	Query string `json:"query"`
	logQueryInput
}
