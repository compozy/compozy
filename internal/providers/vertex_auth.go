package providers

import (
	"context"
	"errors"
	"os"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	diagcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/providerenv"
	"github.com/compozy/compozy/internal/vault"
)

// classifyVertexDeclared evaluates readiness for a provider configured with a Google Vertex AI backend.
// It checks launch CLI availability and either the bound Vertex credential (API key or explicit
// credentials file reference) or local Google Cloud Application Default Credentials (ADC).
func classifyVertexDeclared(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
	env *ProbeEnv,
) (Classification, error) {
	normalized := env.Normalize()
	launchCLI, err := LaunchCommandStatus(ctx, provider, &normalized)
	if err != nil {
		return Classification{}, err
	}
	if launchCLI != nil && strings.TrimSpace(launchCLI.Error) != "" {
		return unknownClassification(errors.New(launchCLI.Error)), nil
	}
	if launchCLI != nil && launchCLI.Command != "" && !launchCLI.Present {
		return missingCLIClassification(normalized.ProviderName, launchCLI), nil
	}

	vertex := provider.Vertex
	if slot, hasSlot := provider.VertexCredentialSlot(); hasSlot {
		status, err := credentialStatus(ctx, slot, &normalized)
		if err != nil {
			return Classification{}, err
		}
		if !status.Present && vault.IsEnvRef(status.SecretRef) {
			if value, ok := lookupEnvValue(
				normalized.CommandEnv,
				slot.TargetEnv,
			); ok &&
				strings.TrimSpace(value) != "" {
				status.Present = true
			}
		}
		if !status.Present {
			return missingCredentialClassification(status), nil
		}
		if vertex.EffectiveAuth() == compozyconfig.ProviderVertexAuthAPIKey {
			return Classification{
				State:   ProviderAuthStateAuthenticated,
				Message: "Vertex AI Express Mode API key is configured.",
			}, nil
		}
		// When credentials_file_ref points to an env var, verify the referenced file exists.
		if vault.IsEnvRef(status.SecretRef) {
			filePath := ""
			if envName, nameErr := vault.EnvNameFromRef(status.SecretRef); nameErr == nil {
				if value, ok := normalized.LookupEnv(envName); ok {
					filePath = strings.TrimSpace(value)
				}
			}
			if filePath == "" {
				if value, ok := lookupEnvValue(normalized.CommandEnv, slot.TargetEnv); ok {
					filePath = strings.TrimSpace(value)
				}
			}
			if filePath != "" {
				info, statErr := os.Stat(filePath)
				if statErr != nil || info.IsDir() {
					return Classification{
						State:   ProviderAuthStateMissingCredential,
						Code:    diagcontract.CodeProviderCredentialUnresolved,
						Message: "Vertex AI credentials file referenced by " + status.SecretRef + " was not found.",
						Kind:    ProviderFailureCredentialUnresolved,
						Action:  ProviderFailureActionBindSecret,
					}, nil
				}
			}
		}
		return Classification{
			State:   ProviderAuthStateAuthenticated,
			Message: "Vertex AI service account credentials reference is configured.",
		}, nil
	}

	// Default ADC mode without credentials_file_ref: check local gcloud ADC file.
	if providerenv.VertexADCFilePresent(normalized.CommandEnv) {
		return Classification{
			State:   ProviderAuthStateAuthenticated,
			Message: "Google Cloud Application Default Credentials are available for Vertex AI.",
		}, nil
	}
	return Classification{
		State: ProviderAuthStateNeedsLogin,
		Code:  diagcontract.CodeProviderNotAuthenticated,
		Message: "Google Cloud Application Default Credentials were not found for Vertex AI; " +
			"run `gcloud auth application-default login` or configure vertex.credentials_file_ref.",
		Kind:   ProviderFailureNotAuthenticated,
		Action: ProviderFailureActionLogin,
	}, nil
}

func vertexFingerprintParts(provider compozyconfig.ProviderConfig) []string {
	if !provider.VertexEnabled() {
		return nil
	}
	vertex := provider.Vertex
	return []string{
		"vertex:enabled",
		strings.TrimSpace(vertex.Project),
		strings.TrimSpace(vertex.Location),
		string(vertex.EffectiveAuth()),
		strings.TrimSpace(vertex.CredentialsFileRef),
		strings.TrimSpace(vertex.APIKeyRef),
	}
}

func lookupEnvValue(env []string, key string) (string, bool) {
	found := ""
	ok := false
	for _, entry := range env {
		name, value, cut := strings.Cut(entry, "=")
		if cut && name == key {
			found = value
			ok = true
		}
	}
	return found, ok
}
