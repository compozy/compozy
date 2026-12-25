package config

import (
	"fmt"
	"net/url"
	"strings"
)

// ProviderVertexAuth identifies how a Vertex-backed native CLI provider authenticates to Google Cloud.
type ProviderVertexAuth string

const (
	// ProviderVertexAuthADC authenticates via Google Cloud Application Default Credentials
	// (local gcloud ADC or an explicit GOOGLE_APPLICATION_CREDENTIALS service account file).
	ProviderVertexAuthADC ProviderVertexAuth = "adc"
	// ProviderVertexAuthAPIKey authenticates via a Vertex AI Express Mode API key (Gemini only).
	ProviderVertexAuthAPIKey ProviderVertexAuth = "api_key"
)

const (
	vertexADCSlot       = "vertex_credentials_file"
	vertexADCTarget     = "GOOGLE_APPLICATION_CREDENTIALS"
	vertexExpressSlot   = "vertex_api_key"
	vertexExpressTarget = "GOOGLE_API_KEY"
)

// ProviderVertexConfig configures Google Vertex AI as the backend for a native
// Claude Code (runtime_provider="claude") or Gemini CLI (runtime_provider="gemini") provider.
type ProviderVertexConfig struct {
	Enabled                  *bool              `toml:"enabled,omitempty"`
	Project                  string             `toml:"project,omitempty"`
	Location                 string             `toml:"location,omitempty"`
	Auth                     ProviderVertexAuth `toml:"auth,omitempty"`
	CredentialsFileRef       string             `toml:"credentials_file_ref,omitempty"`
	APIKeyRef                string             `toml:"api_key_ref,omitempty"`
	ExpressDiscoveryEndpoint string             `toml:"express_discovery_endpoint,omitempty"`
}

type providerVertexOverlay struct {
	Enabled                  *bool               `toml:"enabled"`
	Project                  *string             `toml:"project"`
	Location                 *string             `toml:"location"`
	Auth                     *ProviderVertexAuth `toml:"auth"`
	CredentialsFileRef       *string             `toml:"credentials_file_ref"`
	APIKeyRef                *string             `toml:"api_key_ref"`
	ExpressDiscoveryEndpoint *string             `toml:"express_discovery_endpoint"`
}

// Validate reports whether the Vertex authentication method is supported.
func (a ProviderVertexAuth) Validate(path string) error {
	switch a {
	case "", ProviderVertexAuthADC, ProviderVertexAuthAPIKey:
		return nil
	default:
		return fmt.Errorf("%s must be one of adc or api_key", path)
	}
}

// IsZero reports whether no Vertex configuration fields are set.
func (c *ProviderVertexConfig) IsZero() bool {
	if c == nil {
		return true
	}
	return c.Enabled == nil &&
		strings.TrimSpace(c.Project) == "" &&
		strings.TrimSpace(c.Location) == "" &&
		c.Auth == "" &&
		strings.TrimSpace(c.CredentialsFileRef) == "" &&
		strings.TrimSpace(c.APIKeyRef) == "" && strings.TrimSpace(c.ExpressDiscoveryEndpoint) == ""
}

// EffectiveEnabled reports whether the Vertex AI backend is active for this provider.
// When enabled is omitted, any configured Vertex field activates it; explicit false disables it.
func (c *ProviderVertexConfig) EffectiveEnabled() bool {
	if c == nil {
		return false
	}
	if c.Enabled != nil {
		return *c.Enabled
	}
	return !c.IsZero()
}

// EffectiveAuth returns the resolved Vertex authentication strategy.
// Omitted auth defaults to api_key when api_key_ref is set alone, otherwise adc.
func (c *ProviderVertexConfig) EffectiveAuth() ProviderVertexAuth {
	if c == nil {
		return ProviderVertexAuthADC
	}
	if c.Auth != "" {
		return c.Auth
	}
	if strings.TrimSpace(c.APIKeyRef) != "" && strings.TrimSpace(c.CredentialsFileRef) == "" {
		return ProviderVertexAuthAPIKey
	}
	return ProviderVertexAuthADC
}

// Clone returns a deep copy of the Vertex configuration, or nil when receiver is nil.
func (c *ProviderVertexConfig) Clone() *ProviderVertexConfig {
	if c == nil {
		return nil
	}
	cloned := *c
	cloned.Enabled = cloneBoolRef(c.Enabled)
	return &cloned
}

// VertexEnabled reports whether the provider routes requests through Google Vertex AI.
func (p ProviderConfig) VertexEnabled() bool {
	return p.Vertex != nil && p.Vertex.EffectiveEnabled()
}

// VertexRuntimeFamily returns the supported canonical native CLI family ("claude" or "gemini")
// when Vertex AI is enabled on the provider, or empty string otherwise.
func (p ProviderConfig) VertexRuntimeFamily(providerName string) string {
	if !p.VertexEnabled() {
		return ""
	}
	family := CanonicalProviderName(p.RuntimeProviderName(providerName))
	switch family {
	case providerClaudeKey, providerGeminiKey:
		return family
	default:
		return ""
	}
}

// VertexCredentialSlot returns the launch-time secret binding implied by the Vertex config, if any.
// For auth="api_key", this binds GOOGLE_API_KEY (required).
// For auth="adc" with credentials_file_ref, this binds GOOGLE_APPLICATION_CREDENTIALS (required).
func (p ProviderConfig) VertexCredentialSlot() (ProviderCredentialSlot, bool) {
	if !p.VertexEnabled() {
		return ProviderCredentialSlot{}, false
	}
	return p.Vertex.CredentialSlot()
}

// CredentialSlot returns the secret binding implied by the Vertex config, if any.
func (c *ProviderVertexConfig) CredentialSlot() (ProviderCredentialSlot, bool) {
	if c == nil || !c.EffectiveEnabled() {
		return ProviderCredentialSlot{}, false
	}
	switch c.EffectiveAuth() {
	case ProviderVertexAuthAPIKey:
		ref := strings.TrimSpace(c.APIKeyRef)
		if ref == "" {
			return ProviderCredentialSlot{}, false
		}
		return ProviderCredentialSlot{
			Name:      vertexExpressSlot,
			TargetEnv: vertexExpressTarget,
			SecretRef: ref,
			Kind:      providerAPIKeyCredential,
			Required:  true,
		}, true
	case ProviderVertexAuthADC:
		ref := strings.TrimSpace(c.CredentialsFileRef)
		if ref == "" {
			return ProviderCredentialSlot{}, false
		}
		return ProviderCredentialSlot{
			Name:      vertexADCSlot,
			TargetEnv: vertexADCTarget,
			SecretRef: ref,
			Kind:      "credentials_file",
			Required:  true,
		}, true
	default:
		return ProviderCredentialSlot{}, false
	}
}

func mergeProviderVertex(base *ProviderVertexConfig, override *ProviderVertexConfig) *ProviderVertexConfig {
	if override == nil {
		return base.Clone()
	}
	merged := base.Clone()
	if merged == nil {
		merged = &ProviderVertexConfig{}
	}
	if override.Enabled != nil {
		merged.Enabled = new(*override.Enabled)
	}
	if strings.TrimSpace(override.Project) != "" {
		merged.Project = strings.TrimSpace(override.Project)
	}
	if strings.TrimSpace(override.Location) != "" {
		merged.Location = strings.TrimSpace(override.Location)
	}
	if override.Auth != "" {
		merged.Auth = override.Auth
	}
	if strings.TrimSpace(override.CredentialsFileRef) != "" {
		merged.CredentialsFileRef = strings.TrimSpace(override.CredentialsFileRef)
	}
	if strings.TrimSpace(override.APIKeyRef) != "" {
		merged.APIKeyRef = strings.TrimSpace(override.APIKeyRef)
	}
	if endpoint := strings.TrimSpace(override.ExpressDiscoveryEndpoint); endpoint != "" {
		merged.ExpressDiscoveryEndpoint = endpoint
	}
	return merged
}

func (o *providerVertexOverlay) Apply(dst **ProviderVertexConfig) {
	if o == nil {
		return
	}
	if *dst == nil {
		*dst = &ProviderVertexConfig{}
	}
	target := *dst
	if o.Enabled != nil {
		target.Enabled = new(*o.Enabled)
	}
	if o.Project != nil {
		target.Project = strings.TrimSpace(*o.Project)
	}
	if o.Location != nil {
		target.Location = strings.TrimSpace(*o.Location)
	}
	if o.Auth != nil {
		target.Auth = *o.Auth
	}
	if o.CredentialsFileRef != nil {
		target.CredentialsFileRef = strings.TrimSpace(*o.CredentialsFileRef)
	}
	if o.APIKeyRef != nil {
		target.APIKeyRef = strings.TrimSpace(*o.APIKeyRef)
	}
	if o.ExpressDiscoveryEndpoint != nil {
		target.ExpressDiscoveryEndpoint = strings.TrimSpace(*o.ExpressDiscoveryEndpoint)
	}
}

func validateProviderVertex(name string, provider ProviderConfig) error {
	vertex := provider.Vertex
	if vertex == nil || vertex.IsZero() {
		return nil
	}
	basePath := fmt.Sprintf("providers.%s.vertex", name)
	if err := vertex.Auth.Validate(basePath + ".auth"); err != nil {
		return err
	}
	if err := validateVertexIdentifier(vertex.Project, basePath+".project"); err != nil {
		return err
	}
	if err := validateVertexIdentifier(vertex.Location, basePath+".location"); err != nil {
		return err
	}
	if ref := strings.TrimSpace(vertex.CredentialsFileRef); ref != "" && !validProviderSecretRef(ref) {
		return fmt.Errorf("%s.credentials_file_ref must be env:VAR or vault:providers/<provider>/<slot>", basePath)
	}
	if ref := strings.TrimSpace(vertex.APIKeyRef); ref != "" && !validProviderSecretRef(ref) {
		return fmt.Errorf("%s.api_key_ref must be env:VAR or vault:providers/<provider>/<slot>", basePath)
	}
	if _, err := vertex.ApprovedExpressEndpoint(); err != nil {
		return fmt.Errorf("%s.express_discovery_endpoint: %w", basePath, err)
	}
	if !vertex.EffectiveEnabled() {
		return nil
	}
	if provider.EffectiveHarness() != ProviderHarnessACP {
		return fmt.Errorf("%s requires harness = %q", basePath, ProviderHarnessACP)
	}
	if provider.EffectiveAuthMode() == ProviderAuthModeNone {
		return fmt.Errorf("%s cannot be enabled when auth_mode is none", basePath)
	}
	if err := validateVertexBindings(name, provider); err != nil {
		return err
	}
	family := CanonicalProviderName(provider.RuntimeProviderName(name))
	if family != providerClaudeKey && family != providerGeminiKey {
		return fmt.Errorf("%s is supported only for claude and gemini providers", basePath)
	}
	return validateVertexAuthentication(vertex, family, basePath)
}

func validateVertexAuthentication(vertex *ProviderVertexConfig, family, basePath string) error {
	switch vertex.EffectiveAuth() {
	case ProviderVertexAuthADC:
		if strings.TrimSpace(vertex.APIKeyRef) != "" {
			return fmt.Errorf("%s.api_key_ref cannot be set when vertex auth is %q", basePath, ProviderVertexAuthADC)
		}
		if strings.TrimSpace(vertex.Project) == "" {
			return fmt.Errorf("%s.project is required when vertex auth is %q", basePath, ProviderVertexAuthADC)
		}
		if strings.TrimSpace(vertex.Location) == "" {
			return fmt.Errorf("%s.location is required when vertex auth is %q", basePath, ProviderVertexAuthADC)
		}
	case ProviderVertexAuthAPIKey:
		if family == providerClaudeKey {
			return fmt.Errorf(
				"%s.auth = %q is supported only for gemini providers; claude on Vertex AI requires auth = %q",
				basePath,
				ProviderVertexAuthAPIKey,
				ProviderVertexAuthADC,
			)
		}
		if strings.TrimSpace(vertex.CredentialsFileRef) != "" {
			return fmt.Errorf(
				"%s.credentials_file_ref cannot be set when vertex auth is %q",
				basePath,
				ProviderVertexAuthAPIKey,
			)
		}
		if strings.TrimSpace(vertex.APIKeyRef) == "" {
			return fmt.Errorf("%s.api_key_ref is required when vertex auth is %q", basePath, ProviderVertexAuthAPIKey)
		}
	}
	return nil
}

func validateVertexIdentifier(value string, path string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	for _, r := range trimmed {
		if r <= 0x20 || r == 0x7f {
			return fmt.Errorf("%s must not contain whitespace or control characters", path)
		}
	}
	return nil
}

// EffectiveLaunchCredentialSlots returns all declared launch bindings in stable order.
func (p ProviderConfig) EffectiveLaunchCredentialSlots() []ProviderCredentialSlot {
	slots := p.EffectiveCredentialSlots()
	if slot, ok := p.VertexCredentialSlot(); ok {
		slots = append(slots, slot)
	}
	return slots
}

// IdentityParts returns the ordered non-secret identity of an active Vertex route.
func (c *ProviderVertexConfig) IdentityParts() []string {
	if !c.EffectiveEnabled() {
		return nil
	}
	return []string{
		"vertex:enabled",
		strings.TrimSpace(c.Project),
		strings.TrimSpace(c.Location),
		string(c.EffectiveAuth()),
		strings.TrimSpace(c.CredentialsFileRef),
		strings.TrimSpace(c.APIKeyRef),
	}
}

// VertexADCSelector reports directories that affect implicit ADC lookup in the child.
func VertexADCSelector(key string) bool {
	switch strings.ToUpper(key) {
	case "CLOUDSDK_CONFIG", "XDG_CONFIG_HOME", "HOME", "APPDATA":
		return true
	}
	return false
}

// VertexADCDeclarations limits account selection to declared directories for local ADC.
func (p ProviderConfig) VertexADCDeclarations() SessionEnv {
	if !p.VertexEnabled() || p.Vertex.EffectiveAuth() != ProviderVertexAuthADC ||
		strings.TrimSpace(p.Vertex.CredentialsFileRef) != "" || p.EffectiveHomePolicy() == ProviderHomePolicyIsolated {
		return nil
	}
	var selectors SessionEnv
	for name, binding := range p.SessionEnv {
		if !VertexADCSelector(name) {
			continue
		}
		if selectors == nil {
			selectors = make(SessionEnv)
		}
		selectors[name] = binding
	}
	return selectors
}

func validateVertexBindings(name string, provider ProviderConfig) error {
	if !provider.VertexEnabled() {
		return nil
	}
	if err := provider.ValidateVertexCommand(name, provider.Command); err != nil {
		return err
	}
	if err := provider.ValidateVertexCommand(name, provider.Models.Discovery.Command); err != nil {
		return fmt.Errorf("vertex discovery: %w", err)
	}

	for key := range provider.SessionEnv {
		if vertexReservedEnvironment(key) {
			return fmt.Errorf("providers.%s.session_env.%s conflicts with Vertex routing", name, key)
		}
	}
	vertexSlot, hasVertexSlot := provider.VertexCredentialSlot()
	for _, slot := range provider.EffectiveCredentialSlots() {
		if vertexReservedEnvironment(slot.TargetEnv) ||
			(hasVertexSlot && strings.TrimSpace(slot.Name) == vertexSlot.Name) {
			return fmt.Errorf("providers.%s.credential_slots conflicts with Vertex binding %q", name, slot.Name)
		}
	}
	return nil
}

func vertexReservedEnvironment(key string) bool {
	switch strings.ToUpper(strings.TrimSpace(key)) {
	case "GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_API_KEY", "GEMINI_API_KEY", "ANTHROPIC_API_KEY",
		"GOOGLE_GENAI_USE_VERTEXAI", "CLAUDE_CODE_USE_VERTEX", "GOOGLE_CLOUD_PROJECT", "GOOGLE_CLOUD_LOCATION",
		"ANTHROPIC_VERTEX_PROJECT_ID", "CLOUD_ML_REGION", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_FOUNDRY":
		return true
	}
	return false
}

// ApprovedExpressEndpoint returns the same URL representation used by an outgoing HTTP request.
func (c *ProviderVertexConfig) ApprovedExpressEndpoint() (string, error) {
	if c == nil {
		return "", nil
	}
	raw := strings.TrimSpace(c.ExpressDiscoveryEndpoint)
	if raw == "" {
		return "", nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != urlSchemeHTTPS || parsed.Hostname() == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.ForceQuery || strings.ContainsAny(raw, "#\\") {
		return "", fmt.Errorf("use an absolute HTTPS URL without user information, query or fragment")
	}
	if c.EffectiveAuth() != ProviderVertexAuthAPIKey {
		return "", fmt.Errorf("only Gemini Express Mode accepts a custom discovery endpoint")
	}
	return parsed.String(), nil
}
