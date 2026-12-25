package providers

import (
	"context"
	"errors"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	diagcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/providerenv"
	"github.com/compozy/compozy/internal/providerexec"
	"github.com/compozy/compozy/internal/subprocess"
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

	if providerexec.StrategyFor(provider).Kind == providerexec.StrategyNativeCLIBridge {
		nativeCLI, err := NativeCLIStatus(ctx, provider, &normalized)
		if err != nil {
			return Classification{}, err
		}
		if nativeCLI != nil && nativeCLI.Error != "" {
			return unknownClassification(errors.New(nativeCLI.Error)), nil
		}
		if nativeCLI != nil && !nativeCLI.Present {
			return missingCLIClassification(normalized.ProviderName, nativeCLI), nil
		}
	}
	ordinary := provider
	ordinary.Vertex = nil
	statuses, err := CredentialStatuses(ctx, ordinary, &normalized)
	if err != nil {
		return Classification{}, err
	}
	if missing, ok := firstMissingRequiredCredential(statuses); ok {
		return missingCredentialClassification(missing), nil
	}

	if slot, bound := provider.VertexCredentialSlot(); bound {
		return classifyVertexBinding(ctx, provider.Vertex, slot, &normalized)
	}
	return classifyVertexADC(ctx, provider, &normalized)
}

func classifyVertexBinding(
	ctx context.Context, vertex *compozyconfig.ProviderVertexConfig,
	slot compozyconfig.ProviderCredentialSlot, normalized *ProbeEnv,
) (Classification, error) {
	status, err := credentialStatus(ctx, slot, normalized)
	if err != nil {
		return Classification{}, err
	}
	if !status.Present && vault.IsEnvRef(status.SecretRef) {
		if value, ok := subprocess.LookupEnv(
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
			State:      ProviderAuthStateAuthenticated,
			Unverified: true,
			Message:    "Vertex AI Express Mode API key is configured.",
		}, nil
	}
	return classifyVertexFile(ctx, status, slot.TargetEnv, normalized)
}

func classifyVertexFile(
	ctx context.Context, status CredentialStatus, targetEnv string, normalized *ProbeEnv,
) (Classification, error) {
	// Validate resolved file values when available; Vault metadata reads remain secret-free.
	filePath := ""
	if envName, nameErr := vault.EnvNameFromRef(status.SecretRef); nameErr == nil {
		if value, ok := normalized.LookupEnv(envName); ok {
			filePath = strings.TrimSpace(value)
		}
	}
	if filePath == "" {
		if value, ok := subprocess.LookupEnv(normalized.CommandEnv, targetEnv); ok {
			filePath = strings.TrimSpace(value)
		}
	}
	if filePath != "" {
		if !providerenv.ReadableVertexFile(ctx, filePath, normalized.CommandDir) {
			if err := ctx.Err(); err != nil {
				return Classification{}, err
			}
			return Classification{
				State:   ProviderAuthStateMissingCredential,
				Code:    diagcontract.CodeProviderCredentialUnresolved,
				Message: "Vertex AI credentials file referenced by " + status.SecretRef + " was not found.",
				Kind:    ProviderFailureCredentialUnresolved,
				Action:  ProviderFailureActionBindSecret,
			}, nil
		}
	}
	return Classification{
		State:      ProviderAuthStateAuthenticated,
		Unverified: true,
		Message:    "Vertex AI service account credentials reference is configured.",
	}, nil
}

func classifyVertexADC(
	ctx context.Context, provider compozyconfig.ProviderConfig, normalized *ProbeEnv,
) (Classification, error) {
	if !normalized.VertexEnvPrepared {
		declarations := provider.VertexADCDeclarations()
		if len(declarations) > 0 {
			statuses, err := SessionEnvStatuses(ctx, declarations, normalized)
			if err != nil {
				return Classification{}, err
			}
			if missing, ok := firstMissingRequiredCredential(statuses); ok {
				return missingCredentialClassification(missing), nil
			}
			values := make(map[string]string, len(declarations))
			for _, status := range statuses {
				if !status.Present {
					continue
				}
				if vault.IsSecretRef(status.SecretRef) {
					// Standalone probes have metadata access only. Never probe a different account as a substitute.
					return Classification{State: ProviderAuthStateAuthenticated, Unverified: true,
						Message: "Vertex AI credential directory reference is configured."}, nil
				}
				source, err := vault.EnvNameFromRef(status.SecretRef)
				if err != nil {
					return Classification{}, err
				}
				value, found := normalized.LookupEnv(source)
				if !found || strings.TrimSpace(value) == "" {
					return missingCredentialClassification(status), nil
				}
				values[status.TargetEnv] = value
			}
			normalized.CommandEnv = providerenv.ProjectVertexADCSelectors(normalized.CommandEnv, declarations, values)
		}
	}
	// Default ADC mode without credentials_file_ref: check local gcloud ADC file.
	adcEnv := providerenv.ApplyVertexADCEnv(ctx,
		provider,
		normalized.CommandEnv,
		normalized.CommandEnv,
		normalized.CommandDir,
	)
	present := providerenv.VertexADCFilePresent(ctx, adcEnv)
	if err := ctx.Err(); err != nil {
		return Classification{}, err
	}
	if present {
		return Classification{
			State:      ProviderAuthStateAuthenticated,
			Unverified: true,
			Message:    "Google Cloud Application Default Credentials are available for Vertex AI.",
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
	return provider.Vertex.IdentityParts()
}
