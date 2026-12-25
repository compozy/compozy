package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const (
	mcpAuthExpiresValue = "Expires"
	mcpAuthExpiresAtKey = "expires_at"
)

func mcpAuthStatusBundle(status SettingsMCPAuthStatusRecord) outputBundle {
	return outputBundle{
		jsonValue: status,
		json: func(cmd *cobra.Command) error {
			return writeJSONWithoutWorkspaceResolution(cmd, status)
		},
		human: func() (string, error) {
			return renderHumanSection("MCP Auth", mcpAuthStatusRows(status)), nil
		},
		toon: func() (string, error) {
			fields, values := mcpAuthStatusFields(status)
			return renderToonObject("mcp_auth", fields, values), nil
		},
	}
}

func mcpAuthStatusListBundle(statuses []SettingsMCPAuthStatusRecord) outputBundle {
	if statuses == nil {
		statuses = []SettingsMCPAuthStatusRecord{}
	}
	bundle := listBundle(
		statuses,
		statuses,
		"MCP Auth",
		[]string{"Server", mcpScopeValue, automationStatusValue, "Client", mcpAuthExpiresValue, "Diagnostic"},
		"mcp_auth",
		[]string{
			"server", mcpScopeKey, automationStatusKey, "client", mcpAuthExpiresAtKey, "diagnostic", "inherited",
		},
		func(item SettingsMCPAuthStatusRecord) []string {
			return []string{
				stringOrDash(item.ServerName),
				stringOrDash(mcpAuthScopeLabel(item)),
				stringOrDash(humanState("mcp_auth.", item.Status)),
				stringOrDash(item.ClientID),
				stringOrDash(humanTimePtr(item.ExpiresAt)),
				stringOrDash(mcpAuthDiagnostic(item.Diagnostic)),
			}
		},
		func(item SettingsMCPAuthStatusRecord) []string {
			return []string{
				item.ServerName,
				item.Scope,
				item.Status,
				item.ClientID,
				timePtrString(item.ExpiresAt),
				item.Diagnostic,
				boolString(item.Inherited),
			}
		},
	)
	bundle.json = func(cmd *cobra.Command) error {
		return writeJSONWithoutWorkspaceResolution(cmd, statuses)
	}
	return bundle
}

func mcpAuthStatusRows(status SettingsMCPAuthStatusRecord) []keyValue {
	return []keyValue{
		{Label: "Server", Value: stringOrDash(status.ServerName)},
		{Label: mcpScopeValue, Value: stringOrDash(mcpAuthScopeLabel(status))},
		{Label: configWorkspaceValue, Value: stringOrDash(status.WorkspaceID)},
		{Label: automationStatusValue, Value: stringOrDash(humanState("mcp_auth.", status.Status))},
		{Label: "Remote URL", Value: stringOrDash(status.RemoteURL)},
		{Label: "Auth Type", Value: stringOrDash(status.AuthType)},
		{Label: "Client ID", Value: stringOrDash(status.ClientID)},
		{Label: "Scopes", Value: stringOrDash(strings.Join(status.Scopes, ", "))},
		{Label: mcpAuthExpiresValue, Value: stringOrDash(humanTimePtr(status.ExpiresAt))},
		{Label: "Token Present", Value: humanBool(status.TokenPresent)},
		{Label: "Refreshable", Value: humanBool(status.Refreshable)},
		{Label: "Inherited", Value: humanBool(status.Inherited)},
		{Label: "Diagnostic", Value: stringOrDash(mcpAuthDiagnostic(status.Diagnostic))},
		{
			Label: "Last Refresh Failure",
			Value: stringOrDash(OutputHuman.mcpAuthRefreshFailureText(status.LastRefreshFailure)),
		},
	}
}

// mcpAuthRefreshFailureText renders the redacted status and code of the latest failed renewal.
func (format OutputFormat) mcpAuthRefreshFailureText(failure *contract.SettingsMCPAuthRefreshFailurePayload) string {
	if failure == nil {
		return ""
	}
	text := firstNonEmpty(failure.OAuthError, failure.Class)
	if failure.HTTPStatus != 0 {
		text = "HTTP " + strconv.Itoa(failure.HTTPStatus) + " " + text
	}
	if failure.GrantRejected {
		text += format.label(", sign-in ended by the provider")
	}
	occurred := failure.OccurredAt.UTC()
	if format == OutputHuman {
		return fmt.Sprintf(humanLabel("%s at %s"), text, humanTimestamp(occurred))
	}
	return text + " at " + occurred.Format(time.RFC3339)
}

// mcpAuthScopeLabel marks records that belong to the broader scope declaring the server.
func mcpAuthScopeLabel(status SettingsMCPAuthStatusRecord) string {
	scope := mcpScopeLabel(strings.TrimSpace(status.Scope))
	if status.Inherited && scope != "" {
		return scope + humanLabel(" (inherited)")
	}
	return scope
}

func mcpAuthStatusFields(status SettingsMCPAuthStatusRecord) ([]string, []string) {
	fields := []string{
		"server",
		mcpScopeKey,
		mcpWorkspaceIDKey,
		automationStatusKey,
		"remote_url",
		"auth_type",
		"client_id",
		"scopes",
		mcpAuthExpiresAtKey,
		"token_present",
		"refreshable",
		"diagnostic",
		"inherited",
		"last_refresh_failure",
	}
	values := []string{
		status.ServerName,
		status.Scope,
		status.WorkspaceID,
		status.Status,
		status.RemoteURL,
		status.AuthType,
		status.ClientID,
		strings.Join(status.Scopes, "|"),
		timePtrString(status.ExpiresAt),
		boolString(status.TokenPresent),
		boolString(status.Refreshable),
		status.Diagnostic,
		boolString(status.Inherited),
		OutputToon.mcpAuthRefreshFailureText(status.LastRefreshFailure),
	}
	return fields, values
}

func timePtrString(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func boolString(value bool) string {
	return strconv.FormatBool(value)
}

func mcpAuthDiagnostic(message string) string {
	if !usePortuguese() {
		return message
	}
	if translated, ok := portugueseOutput()["mcp_diagnostic."+message]; ok {
		return translated
	}
	for _, pattern := range []string{
		"the provider ended this sign-in (%s); sign in again",
		"renewal failed (%s); retrying",
		"local logout completed; remote revocation failed: %s",
	} {
		before, after, _ := strings.Cut(pattern, "%s")
		tail, ok := strings.CutPrefix(message, before)
		if code, found := strings.CutSuffix(tail, after); ok && found {
			return fmt.Sprintf(humanLabel(pattern), code)
		}
	}
	return message
}
