package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

const outputRequiredValue = "Required"

func providerAuthStatusBundle(record providerAuthStatusRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			sections := []string{renderHumanSection("Provider Auth", providerAuthStatusRows(record))}
			if record.Vertex != nil {
				sections = append(sections, renderHumanSection("Vertex AI", providerVertexStatusRows(record.Vertex)))
			}
			if len(record.Credentials) > 0 {
				sections = append(sections, renderHumanTable(
					"Credentials",
					[]string{
						providerNameValue,
						automationTargetValue,
						authoredContextSourceValue,
						outputRequiredValue,
						authoredContextPresentValue,
					},
					providerCredentialStatusRows(record.Credentials),
				))
			}
			if len(record.SessionEnv) > 0 {
				sections = append(sections, renderHumanTable(
					"Session Environment",
					[]string{automationNameValue, "Target", authoredContextSourceValue, outputRequiredValue, "Present"},
					providerCredentialStatusRows(record.SessionEnv),
				))
			}
			return strings.Join(sections, "\n"), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"provider_auth",
				[]string{
					providerProviderKey,
					providerAuthModeKey,
					providerEnvPolicyKey,
					providerHomePolicyKey,
					providerStateKey,
				},
				[]string{record.Provider, record.AuthMode, record.EnvPolicy, record.HomePolicy, record.State},
			), nil
		},
	}
}

func providerAuthProbeBundle(record contract.ProviderAuthProbeResponse) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			rows := []keyValue{
				{Label: providerProviderValue, Value: stringOrDash(record.Provider)},
				{Label: providerAuthModeValue, Value: stringOrDash(record.AuthStatus.Mode)},
				{Label: "Env Policy", Value: stringOrDash(record.AuthStatus.EnvPolicy)},
				{Label: "Home Policy", Value: stringOrDash(record.AuthStatus.HomePolicy)},
				{Label: providerStateValue, Value: stringOrDash(record.AuthStatus.State)},
				{Label: cliCodeValue, Value: stringOrDash(record.AuthStatus.Code)},
				{Label: providerMessageValue, Value: stringOrDash(record.AuthStatus.Message)},
			}
			if record.Probe != nil {
				rows = append(rows,
					keyValue{Label: "Probe Exit Code", Value: fmt.Sprintf("%d", record.Probe.ExitCode)},
					keyValue{Label: "Probe Stdout", Value: stringOrDash(strings.TrimSpace(record.Probe.Stdout))},
					keyValue{Label: "Probe Stderr", Value: stringOrDash(strings.TrimSpace(record.Probe.Stderr))},
				)
			}
			return renderHumanSection("Provider Auth", rows), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"provider_auth",
				[]string{providerProviderKey, providerAuthModeKey, providerStateKey},
				[]string{record.Provider, record.AuthStatus.Mode, record.AuthStatus.State},
			), nil
		},
	}
}

func providerListBundle(record contract.ProviderListResponse) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			rows := make([][]string, 0, len(record.Providers))
			for _, provider := range record.Providers {
				rows = append(rows, []string{
					stringOrDash(provider.Name),
					stringOrDash(provider.DisplayName),
					strconv.FormatBool(provider.Enabled),
					stringOrDash(provider.AuthStatus.State),
					stringOrDash(provider.AuthStatus.Mode),
				})
			}
			return renderHumanTable(
				"Providers",
				[]string{providerNameValue, "Display Name", "Enabled", providerStateValue, providerAuthModeValue},
				rows,
			), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"providers",
				[]string{marketplaceCategoryCountKey},
				[]string{fmt.Sprintf("%d", len(record.Providers))},
			), nil
		},
	}
}

func providerAuthStatusRows(record providerAuthStatusRecord) []keyValue {
	rows := []keyValue{
		{Label: providerProviderValue, Value: stringOrDash(record.Provider)},
		{Label: "Display Name", Value: stringOrDash(record.DisplayName)},
		{Label: providerAuthModeValue, Value: stringOrDash(record.AuthMode)},
		{Label: "Env Policy", Value: stringOrDash(record.EnvPolicy)},
		{Label: "Home Policy", Value: stringOrDash(record.HomePolicy)},
		{Label: providerStateValue, Value: stringOrDash(record.State)},
		{Label: cliCodeValue, Value: stringOrDash(record.Code)},
		{Label: providerMessageValue, Value: stringOrDash(record.Message)},
		{Label: "Status Command", Value: stringOrDash(record.StatusCommand)},
		{Label: "Login Configured", Value: boolString(record.Login.Configured)},
		{Label: "Login Source", Value: stringOrDash(record.Login.Source)},
		{Label: "Login Executable", Value: stringOrDash(record.Login.Executable)},
		{Label: "Login Presence", Value: stringOrDash(string(record.Login.Presence))},
		{Label: "Recommended Action", Value: stringOrDash(string(record.Login.RecommendedAction))},
	}
	if record.Probe != nil {
		rows = append(rows,
			keyValue{Label: "Probe Exit Code", Value: fmt.Sprintf("%d", record.Probe.ExitCode)},
			keyValue{Label: "Probe Stdout", Value: stringOrDash(strings.TrimSpace(record.Probe.Stdout))},
			keyValue{Label: "Probe Stderr", Value: stringOrDash(strings.TrimSpace(record.Probe.Stderr))},
		)
	}
	if record.ProbeSource != "" {
		rows = append(rows, keyValue{Label: "Probe Source", Value: record.ProbeSource})
	}
	return rows
}

func providerCredentialStatusRows(statuses []providerCredentialStatusItem) [][]string {
	rows := make([][]string, 0, len(statuses))
	for _, status := range statuses {
		rows = append(rows, []string{
			stringOrDash(status.Name),
			stringOrDash(status.TargetEnv),
			stringOrDash(status.Source),
			boolString(status.Required),
			boolString(status.Present),
		})
	}
	return rows
}

func providerVertexStatusRows(vertex *providerVertexStatusRecord) []keyValue {
	rows := []keyValue{
		{Label: automationEnabledValue, Value: boolString(vertex.Enabled)},
		{Label: "Auth", Value: stringOrDash(vertex.Auth)},
		{Label: "Project", Value: stringOrDash(vertex.Project)},
		{Label: "Location", Value: stringOrDash(vertex.Location)},
	}
	if vertex.CredentialsFileRef != "" {
		rows = append(rows, keyValue{Label: "Credentials File Ref", Value: vertex.CredentialsFileRef})
	}
	if vertex.APIKeyRef != "" {
		rows = append(rows, keyValue{Label: "API Key Ref", Value: vertex.APIKeyRef})
	}
	return rows
}

func providerVertexStatusFromConfig(vertex *compozyconfig.ProviderVertexConfig) *providerVertexStatusRecord {
	if vertex == nil || vertex.IsZero() {
		return nil
	}
	auth := strings.TrimSpace(string(vertex.Auth))
	if auth == "" && vertex.EffectiveEnabled() {
		auth = string(vertex.EffectiveAuth())
	}
	return &providerVertexStatusRecord{
		Enabled:            vertex.EffectiveEnabled(),
		Project:            strings.TrimSpace(vertex.Project),
		Location:           strings.TrimSpace(vertex.Location),
		Auth:               auth,
		CredentialsFileRef: strings.TrimSpace(vertex.CredentialsFileRef),
		APIKeyRef:          strings.TrimSpace(vertex.APIKeyRef),
	}
}
