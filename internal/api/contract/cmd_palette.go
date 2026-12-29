package contract

import (
	"encoding/json"
	"time"

	"github.com/compozy/compozy/internal/cmdpalette"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type CmdPaletteCommand struct {
	ID                 cmdpalette.CommandID       `json:"id"`
	Title              string                     `json:"title"`
	Source             string                     `json:"source"`
	Section            string                     `json:"section"`
	Icon               string                     `json:"icon"`
	Keywords           []string                   `json:"keywords,omitempty"`
	Available          bool                       `json:"available"`
	Reason             string                     `json:"reason,omitempty"`
	Bindings           []string                   `json:"bindings"`
	Alias              *string                    `json:"alias"`
	Destructive        bool                       `json:"destructive"`
	Confirmation       *cmdpalette.Confirmation   `json:"confirmation,omitzero"`
	Arguments          []cmdpalette.Argument      `json:"arguments"`
	Action             cmdpalette.Action          `json:"action"`
	Execution          cmdpalette.ExecutionPolicy `json:"execution"`
	When               []cmdpalette.Predicate     `json:"when,omitempty"`
	AvailabilityExempt bool                       `json:"availability_exempt"`
	GlobalShortcut     *cmdpalette.GlobalShortcut `json:"global_shortcut,omitzero"`
}

type CmdPaletteCommandsResponse struct {
	ProfileLens     cmdpalette.ProfileLens    `json:"profile_lens"`
	Commands        []CmdPaletteCommand       `json:"commands"`
	Sources         []cmdpalette.SourceStatus `json:"sources"`
	CatalogRevision string                    `json:"catalog_revision"`
	ContextRevision string                    `json:"context_revision,omitempty"`
}

type CmdPaletteInvokeRequest struct {
	Workspace string         `json:"workspace"`
	Args      map[string]any `json:"args"`
	Client    string         `json:"client,omitempty"`
}

type CmdPaletteInvokeResult struct {
	ProfileLens  cmdpalette.ProfileLens  `json:"profile_lens"`
	Status       cmdpalette.InvokeStatus `json:"status"`
	Result       json.RawMessage         `json:"result,omitempty"`
	ApprovalID   string                  `json:"approval_id,omitempty"`
	InvocationID string                  `json:"invocation_id"`
}

type CmdPaletteClient struct {
	ClientID   cmdpalette.ClientID    `json:"client_id"`
	Kind       string                 `json:"kind"`
	Workspace  cmdpalette.WorkspaceID `json:"workspace"`
	AttachedAt time.Time              `json:"attached_at"`
}

type CmdPaletteCatalogChangedEvent struct {
	ProfileLens     cmdpalette.ProfileLens `json:"profile_lens"`
	Workspace       cmdpalette.WorkspaceID `json:"workspace"`
	CatalogRevision string                 `json:"catalog_revision"`
}

type CmdPaletteUsageRequest struct {
	Workspace string               `json:"workspace"`
	CommandID cmdpalette.CommandID `json:"command_id"`
	Query     string               `json:"query"`
}

type CmdPalettePinResponse struct {
	Pinned bool `json:"pinned"`
}

type CmdPaletteRankSignalsResponse struct {
	ProfileLens cmdpalette.ProfileLens   `json:"profile_lens"`
	Weights     cmdpalette.Weights       `json:"weights"`
	Usage       []cmdpalette.UsageSignal `json:"usage"`
	QueryHits   []cmdpalette.QueryHit    `json:"query_hits"`
	Pins        []cmdpalette.CommandID   `json:"pins"`
	Revision    string                   `json:"revision"`
}

type CmdPalettePersonalizationResponse struct {
	ProfileLens       cmdpalette.ProfileLens `json:"profile_lens"`
	Workspace         cmdpalette.WorkspaceID `json:"workspace"`
	Pins              []cmdpalette.CommandID `json:"pins"`
	Recents           int                    `json:"recents"`
	FrecencyEntries   int                    `json:"frecency_entries"`
	QueryAssociations int                    `json:"query_associations"`
}

type CmdPalettePersonalizationResetResponse struct {
	Status string `json:"status"`
}

type CmdPaletteError struct {
	ApprovalStatus toolspkg.ApprovalOutcome `json:"approval_status,omitempty"`
	DecidedBy      string                   `json:"decided_by,omitempty"`
	Edited         *bool                    `json:"edited,omitempty"`
	Error          string                   `json:"error"`
	Message        string                   `json:"message,omitempty"`
	Reason         string                   `json:"reason,omitempty"`
	Fields         map[string]string        `json:"fields,omitempty"`
	Clients        []cmdpalette.ClientID    `json:"clients,omitempty"`
}

type CmdPaletteViewEnvelope struct {
	ProfileLens cmdpalette.ProfileLens `json:"profile_lens"`
	ViewID      string                 `json:"view_id"`
	Title       string                 `json:"title"`
	Kind        cmdpalette.ViewKind    `json:"kind"`
	Revision    string                 `json:"revision"`
	StreamEpoch string                 `json:"stream_epoch"`
	Payload     cmdpalette.ViewPayload `json:"payload"`
}

type CmdPaletteViewPatch struct {
	Sequence    int64                   `json:"sequence"`
	StreamEpoch string                  `json:"stream_epoch"`
	Patch       *cmdpalette.ViewPatch   `json:"patch,omitzero"`
	Payload     *cmdpalette.ViewPayload `json:"payload,omitzero"`
	Revision    string                  `json:"revision"`
	Reset       bool                    `json:"reset,omitzero"`
}

type CmdPaletteViewSessionOpenRequest struct {
	Workspace    string         `json:"workspace"`
	Args         map[string]any `json:"args,omitempty"`
	Capabilities []string       `json:"capabilities,omitempty"`
}

type CmdPaletteViewSessionOpenResponse struct {
	ProfileLens cmdpalette.ProfileLens `json:"profile_lens"`
	ViewSession string                 `json:"view_session"`
	StreamToken string                 `json:"stream_token"`
	FirstFrame  cmdpalette.ViewFrame   `json:"first_frame"`
}

type CmdPaletteViewSessionEventRequest struct {
	Handler      string                   `json:"handler"`
	Args         []any                    `json:"args,omitempty"`
	Revision     string                   `json:"revision"`
	Seq          int64                    `json:"seq"`
	AckEffects   []string                 `json:"ack_effects,omitempty"`
	EffectResult *cmdpalette.EffectResult `json:"effect_result,omitzero"`
}

type CmdPaletteViewSessionAccepted struct {
	Accepted bool `json:"accepted"`
}

type CmdPaletteViewSessionClosed struct {
	Closed bool `json:"closed"`
}

type ViewFrame = cmdpalette.ViewFrame

type ResolveToolApprovalRequest struct {
	Edits    map[string]json.RawMessage `json:"edits,omitempty"`
	Note     string                     `json:"note,omitempty"`
	Decision toolspkg.ApprovalOutcome   `json:"decision"`
}

type ToolApprovalListResponse struct {
	Approvals []ToolApprovalStatusResponse `json:"approvals"`
}

type ToolApprovalStatusResponse struct {
	WorkspaceID     string                           `json:"workspace_id,omitempty"`
	AgentName       string                           `json:"agent_name,omitempty"`
	ApprovalID      string                           `json:"approval_id,omitempty"`
	InstanceID      string                           `json:"instance_id,omitempty"`
	SessionID       string                           `json:"session_id,omitempty"`
	Origin          toolspkg.ApprovalOrigin          `json:"origin,omitempty"`
	ToolID          toolspkg.ToolID                  `json:"tool_id,omitempty"`
	Title           string                           `json:"title,omitempty"`
	Reason          string                           `json:"reason,omitempty"`
	Input           json.RawMessage                  `json:"input,omitempty"`
	Editable        []toolspkg.EditableField         `json:"editable,omitempty"`
	RequestedAt     *time.Time                       `json:"requested_at,omitempty"`
	ResolvedAt      *time.Time                       `json:"resolved_at,omitempty"`
	DecidedBy       string                           `json:"decided_by,omitempty"`
	Note            string                           `json:"note,omitempty"`
	Edited          *bool                            `json:"edited,omitempty"`
	GrantState      string                           `json:"grant_state,omitempty"`
	GrantExpiresAt  *time.Time                       `json:"grant_expires_at,omitempty"`
	ApprovalStatus  toolspkg.ApprovalOutcome         `json:"approval_status"`
	ExecutionStatus toolspkg.ApprovalExecutionStatus `json:"execution_status,omitempty"`
	Result          json.RawMessage                  `json:"result,omitempty"`
	Error           json.RawMessage                  `json:"error,omitempty"`
	ExpiresAt       *time.Time                       `json:"expires_at,omitempty"`
}

func CmdPaletteCommandsFromDomain(catalog cmdpalette.Catalog) CmdPaletteCommandsResponse {
	commands := make([]CmdPaletteCommand, 0, len(catalog.Commands))
	for _, command := range catalog.Commands {
		commands = append(commands, CmdPaletteCommand{
			ID: command.ID, Title: command.Title, Source: command.Source.ID(), Section: command.Section,
			Icon: command.Icon, Keywords: append([]string(nil), command.Keywords...),
			Available: command.Available, Reason: command.UnavailableReason,
			Bindings: append([]string{}, command.Bindings...), Alias: cloneContractString(command.Alias),
			Destructive: command.Destructive, Confirmation: cloneConfirmation(command.Confirmation),
			Arguments: append([]cmdpalette.Argument{}, command.Arguments...), Action: command.Action,
			Execution: command.Policy, When: append([]cmdpalette.Predicate(nil), command.When...),
			AvailabilityExempt: command.AvailabilityExempt,
			GlobalShortcut:     cloneGlobalShortcut(command.GlobalShortcut),
		})
	}
	return CmdPaletteCommandsResponse{
		ProfileLens: catalog.ProfileLens,
		Commands:    commands, Sources: append([]cmdpalette.SourceStatus{}, catalog.Sources...),
		CatalogRevision: catalog.Revision, ContextRevision: catalog.ContextRevision,
	}
}

func cloneGlobalShortcut(value *cmdpalette.GlobalShortcut) *cmdpalette.GlobalShortcut {
	if value == nil {
		return nil
	}
	return new(*value)
}

func CmdPaletteClientsFromDomain(clients []cmdpalette.Client) []CmdPaletteClient {
	result := make([]CmdPaletteClient, 0, len(clients))
	for _, client := range clients {
		result = append(result, CmdPaletteClient{
			ClientID: client.ID, Kind: client.Kind, Workspace: client.WorkspaceID, AttachedAt: client.AttachedAt,
		})
	}
	return result
}

func CmdPaletteRankSignalsFromDomain(snapshot cmdpalette.Snapshot) CmdPaletteRankSignalsResponse {
	pins := make([]cmdpalette.CommandID, 0, len(snapshot.Pins))
	for _, pin := range snapshot.Pins {
		pins = append(pins, pin.CommandID)
	}
	weights := snapshot.Weights
	weights.GroupOrder = append([]string{}, snapshot.Weights.GroupOrder...)
	return CmdPaletteRankSignalsResponse{
		ProfileLens: snapshot.ProfileLens,
		Weights:     weights, Usage: append([]cmdpalette.UsageSignal{}, snapshot.Usage...),
		QueryHits: append([]cmdpalette.QueryHit{}, snapshot.QueryHits...),
		Pins:      pins, Revision: snapshot.Revision,
	}
}

func CmdPalettePersonalizationFromDomain(
	summary cmdpalette.PersonalizationSummary,
) CmdPalettePersonalizationResponse {
	return CmdPalettePersonalizationResponse{
		ProfileLens: summary.ProfileLens,
		Workspace:   summary.Workspace, Pins: append([]cmdpalette.CommandID{}, summary.Pins...),
		Recents: summary.Recents, FrecencyEntries: summary.FrecencyEntries,
		QueryAssociations: summary.QueryAssociations,
	}
}

func CmdPaletteInvokeFromDomain(result cmdpalette.InvokeResult) CmdPaletteInvokeResult {
	return CmdPaletteInvokeResult{
		ProfileLens: result.ProfileLens,
		Status:      result.Status, Result: append(json.RawMessage(nil), result.Result...),
		ApprovalID: result.ApprovalID, InvocationID: result.InvocationID,
	}
}

func CmdPaletteViewFromDomain(snapshot cmdpalette.ViewSnapshot) CmdPaletteViewEnvelope {
	return CmdPaletteViewEnvelope{
		ProfileLens: snapshot.ProfileLens,
		ViewID:      snapshot.Descriptor.ID, Title: snapshot.Descriptor.Title,
		Kind: snapshot.Descriptor.Kind, Revision: snapshot.Revision,
		StreamEpoch: snapshot.StreamEpoch, Payload: snapshot.Payload,
	}
}

func ToolApprovalStatusFromDomain(status *toolspkg.ApprovalStatus) ToolApprovalStatusResponse {
	response := ToolApprovalStatusResponse{
		ApprovalStatus: status.ApprovalStatus, ExecutionStatus: status.ExecutionStatus,
		Result: append(json.RawMessage(nil), status.Result...), Error: append(json.RawMessage(nil), status.Error...),
	}
	if status.Origin.Held() {
		// Only expose display fields. The executor payload can contain internal bindings.
		var display struct {
			AgentName string `json:"agent_name"`
			Title     string `json:"title"`
			Reason    string `json:"reason"`
		}
		if json.Unmarshal(status.Target.Payload, &display) == nil {
			response.AgentName, response.Title, response.Reason = display.AgentName, display.Title, display.Reason
		}
		if response.Title == "" {
			response.Title = string(status.Target.ToolID)
		}
		response.ApprovalID, response.InstanceID, response.SessionID = status.ApprovalID, status.InstanceID, status.SessionID
		response.Origin, response.ToolID = status.Origin, status.Target.ToolID
		response.WorkspaceID = status.WorkspaceID
		response.Input, response.Editable = status.Args, status.EditableInput
		response.RequestedAt, response.ResolvedAt = &status.RequestedAt, status.ResolvedAt
		response.DecidedBy, response.Note = status.DecidedBy, status.DecisionNote
		response.GrantState, response.GrantExpiresAt = status.GrantState, status.GrantExpiresAt
		response.Edited = new(len(status.OriginalArgs) > 0)
	}
	if status.ApprovalStatus == toolspkg.ApprovalPending ||
		(status.Origin.Held() && status.ApprovalStatus == toolspkg.ApprovalTimedOut) {
		expiresAt := status.ExpiresAt
		response.ExpiresAt = &expiresAt
	}
	return response
}

func cloneContractString(value *string) *string {
	if value == nil {
		return nil
	}
	return new(*value)
}

func cloneConfirmation(value *cmdpalette.Confirmation) *cmdpalette.Confirmation {
	if value == nil {
		return nil
	}
	return new(*value)
}
