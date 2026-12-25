package cli

import (
	"fmt"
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
			return providerAuthToon(
				[]string{
					providerProviderKey,
					providerAuthModeKey,
					providerEnvPolicyKey,
					providerHomePolicyKey,
					providerStateKey,
				},
				[]string{record.Provider, record.AuthMode, record.EnvPolicy, record.HomePolicy, record.State},
				record.Unverified,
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
				{Label: providerAuthModeValue, Value: providerAuthValue(record.AuthStatus.Mode)},
				{Label: "Env Policy", Value: providerAuthValue(record.AuthStatus.EnvPolicy)},
				{Label: "Home Policy", Value: providerAuthValue(record.AuthStatus.HomePolicy)},
				{
					Label: providerStateValue,
					Value: providerAuthStateValue(record.AuthStatus.State, record.AuthStatus.Unverified),
				},
				{Label: cliCodeValue, Value: stringOrDash(record.AuthStatus.Code)},
				{Label: providerMessageValue, Value: providerAuthMessage(record.Provider, record.AuthStatus.Message)},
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
			return providerAuthToon(
				[]string{providerProviderKey, providerAuthModeKey, providerStateKey},
				[]string{record.Provider, record.AuthStatus.Mode, record.AuthStatus.State},
				record.AuthStatus.Unverified,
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
					humanBool(provider.Enabled),
					providerAuthStateValue(provider.AuthStatus.State, provider.AuthStatus.Unverified),
					providerAuthValue(provider.AuthStatus.Mode),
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
		{Label: providerAuthModeValue, Value: providerAuthValue(record.AuthMode)},
		{Label: "Env Policy", Value: providerAuthValue(record.EnvPolicy)},
		{Label: "Home Policy", Value: providerAuthValue(record.HomePolicy)},
		{Label: providerStateValue, Value: providerAuthStateValue(record.State, record.Unverified)},
		{Label: cliCodeValue, Value: stringOrDash(record.Code)},
		{Label: providerMessageValue, Value: providerAuthMessage(record.Provider, record.Message)},
		{Label: "Status Command", Value: stringOrDash(record.StatusCommand)},
		{Label: "Login Configured", Value: humanBool(record.Login.Configured)},
		{Label: "Login Source", Value: stringOrDash(record.Login.Source)},
		{Label: "Login Executable", Value: stringOrDash(record.Login.Executable)},
		{Label: "Login Presence", Value: providerAuthValue(string(record.Login.Presence))},
		{Label: "Recommended Action", Value: providerAuthValue(string(record.Login.RecommendedAction))},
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
			providerCredentialSource(status.Source),
			humanBool(status.Required),
			humanBool(status.Present),
		})
	}
	return rows
}

func providerVertexStatusRows(vertex *providerVertexStatusRecord) []keyValue {
	rows := []keyValue{
		{Label: automationEnabledValue, Value: humanBool(vertex.Enabled)},
		{Label: "Auth", Value: stringOrDash(vertex.Auth)},
		{Label: "Project", Value: stringOrDash(vertex.Project)},
		{Label: "Location", Value: stringOrDash(vertex.Location)},
	}
	if vertex.CredentialsFileRef != "" {
		rows = append(rows, keyValue{Label: "Credentials File Ref", Value: vertex.CredentialsFileRef})
	}
	if vertex.ExpressDiscoveryEndpoint != "" {
		rows = append(rows, keyValue{Label: "Express discovery endpoint", Value: vertex.ExpressDiscoveryEndpoint})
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
		Enabled:                  vertex.EffectiveEnabled(),
		Project:                  strings.TrimSpace(vertex.Project),
		Location:                 strings.TrimSpace(vertex.Location),
		Auth:                     auth,
		CredentialsFileRef:       strings.TrimSpace(vertex.CredentialsFileRef),
		APIKeyRef:                strings.TrimSpace(vertex.APIKeyRef),
		ExpressDiscoveryEndpoint: strings.TrimSpace(vertex.ExpressDiscoveryEndpoint),
	}
}

func providerAuthStateValue(state string, unverified bool) string {
	if unverified && state == "authenticated" {
		return humanLabel("Configured, access unverified")
	}
	return providerAuthValue(state)
}

func providerAuthValue(value string) string {
	if usePortuguese() {
		if label, ok := portugueseOutput()["provider_auth."+value]; ok {
			return label
		}
	}
	return stringOrDash(value)
}

func providerCredentialSource(source string) string {
	if usePortuguese() {
		if tail, ok := strings.CutPrefix(source, "profile "); ok {
			if name, found := strings.CutSuffix(tail, " (override)"); found {
				return fmt.Sprintf(humanLabel("profile %s (override)"), name)
			}
		}
	}
	return providerAuthValue(source)
}

// The probe message may contain provider output. Translate only the CompozyOS wording.
func providerAuthMessage(provider, message string) string {
	if !usePortuguese() {
		return stringOrDash(message)
	}
	if translated, ok := portugueseOutput()["provider_message."+message]; ok {
		return translated
	}
	for _, prefix := range []string{
		"Provider ACP probe failed: ",
		"Provider auth probe completed but CompozyOS could not classify the result. Output: ",
	} {
		if detail, ok := strings.CutPrefix(message, prefix); ok {
			return humanLabel(prefix) + detail
		}
	}
	const login = "Sign in locally with compozy provider auth login %s."
	if message == fmt.Sprintf(login, provider) {
		return fmt.Sprintf(humanLabel(login), provider)
	}
	for _, pattern := range []string{
		"Required CompozyOS-managed provider credential %q is unresolved.",
		"Provider ACP auth method %q is not available as an agent method; " +
			"inspect the server version and method selection.",
	} {
		var value string
		if _, err := fmt.Sscanf(message, pattern, &value); err == nil && fmt.Sprintf(pattern, value) == message {
			return fmt.Sprintf(humanLabel(pattern), value)
		}
	}
	return providerNativeCLIMessage(provider, message)
}

func providerNativeCLIMessage(provider, message string) string {
	const missing = "Native CLI %q was not found on PATH; install it or update providers.%s.command."
	if tail, ok := strings.CutPrefix(message, "Native CLI "); ok {
		var command string
		if _, err := fmt.Sscanf(tail, "%q", &command); err == nil &&
			fmt.Sprintf(missing, command, provider) == message {
			return fmt.Sprintf(humanLabel(missing), command, provider)
		}
	}
	if provider == "agy" {
		const override = "The standalone server in providers.agy.%s is missing. Remove that override to use agy acp. " +
			"Then run compozy provider auth login agy."
		for _, field := range []string{configCommandKey, "auth_login_command", "auth_status_command"} {
			if message == fmt.Sprintf(override, field) {
				return fmt.Sprintf(humanLabel(override), field)
			}
		}
	}
	return stringOrDash(message)
}

func providerAuthToon(keys, values []string, unverified bool) string {
	if unverified {
		keys = append(keys, "unverified")
		values = append(values, "true")
	}
	return renderToonObject("provider_auth", keys, values)
}
