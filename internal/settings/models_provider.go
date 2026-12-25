package settings

import (
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	authproviders "github.com/compozy/compozy/internal/providers"
)

// ProviderSettings is the editable provider overlay payload.
type ProviderSettings struct {
	SessionEnv        compozyconfig.SessionEnv
	AutoCompactWindow *int
	SteerCapability   compozyconfig.SteerCapability
	Command           string
	// CommandInherited reports the inherited builtin default rather than an authored override.
	CommandInherited bool
	DisplayName      string
	Models           compozyconfig.ProviderModelsConfig
	ModelsSet        bool
	Harness          compozyconfig.ProviderHarness
	RuntimeProvider  string
	Transport        string
	BaseURL          string
	AuthMode         compozyconfig.ProviderAuthMode
	EnvPolicy        compozyconfig.ProviderEnvPolicy
	RuntimeMCP       string
	HomePolicy       compozyconfig.ProviderHomePolicy
	AuthStatusCmd    string
	AuthLoginCmd     string
	AuthLoginCmdSet  bool
	AuthACPMethod    string
	AuthACPMethodSet bool
	CredentialSlots  []compozyconfig.ProviderCredentialSlot
	Vertex           *compozyconfig.ProviderVertexConfig
	VertexSet        bool
}

// ProviderCredentialStatus is a redacted launch credential status.
type ProviderCredentialStatus struct {
	Name      string
	TargetEnv string
	SecretRef string
	Kind      string
	Required  bool
	Present   bool
	Source    string
}

// ProviderAuthStatus is a redacted provider authentication readiness summary.
type ProviderAuthStatus struct {
	Unverified bool
	Mode       compozyconfig.ProviderAuthMode
	EnvPolicy  compozyconfig.ProviderEnvPolicy
	HomePolicy compozyconfig.ProviderHomePolicy
	State      string
	Code       string
	Message    string
	StatusCmd  string
	Login      authproviders.ProviderLoginDescriptor
	// CheckedAt is when the reported live sign-in verdict was observed; zero when none was.
	CheckedAt time.Time
}

// ProviderSecretWrite is one write-only provider secret mutation.
type ProviderSecretWrite struct {
	Name      string
	SecretRef string
	Kind      string
	Value     string
}

// ProviderFallback reports the builtin provider revealed when an overlay is removed.
type ProviderFallback struct {
	Source   SourceRef
	Settings ProviderSettings
}

// ProviderItem is one provider collection row.
type ProviderItem struct {
	SessionEnvStatus []ProviderCredentialStatus
	Name             string
	Settings         ProviderSettings
	Default          bool
	// Enabled is the effective providers.<name>.enabled value (read only on full edits).
	Enabled          bool
	CommandAvailable bool
	Credentials      []ProviderCredentialStatus
	AuthStatus       ProviderAuthStatus
	SourceMetadata   SourceMetadata
	Fallback         *ProviderFallback
}

// HookItem is one config-defined hook collection row.
type HookItem struct {
	Name           string
	Declaration    hookspkg.HookDecl
	SourceMetadata SourceMetadata
}
