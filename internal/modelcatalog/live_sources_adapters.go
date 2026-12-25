package modelcatalog

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerexec"
)

type liveDiscoveryKind string

const (
	liveDiscoveryNone    liveDiscoveryKind = ""
	liveDiscoveryHTTP    liveDiscoveryKind = "http"
	liveDiscoveryCommand liveDiscoveryKind = "command"
	liveDiscoveryACP     liveDiscoveryKind = "acp"
	cursorModelsCommand                    = "cursor-agent models"
)

type liveAuthScheme string

const (
	liveAuthNone      liveAuthScheme = ""
	liveAuthBearer    liveAuthScheme = "bearer"
	liveAuthAnthropic liveAuthScheme = "anthropic"
	liveAuthGemini    liveAuthScheme = "gemini"
)

type liveProviderAdapter struct {
	defaultKind             liveDiscoveryKind
	defaultEndpoint         string
	defaultCommand          string
	bootstrapOnList         bool
	commandOnly             bool
	retainContextPartitions bool
	parseCommandRows        liveCommandRowsParser
	parseACPModelRows       liveACPModelRowsParser
	authScheme              liveAuthScheme
	authRequired            bool
	credentialEnvKeys       []string
	headers                 map[string]string
}

type liveCommandRowsParser func(string, string, time.Time) ([]ModelRow, error)

type liveACPModelRowsParser func(
	string,
	compozyconfig.ProviderModelsConfig,
	acp.SessionConfigOption,
	time.Time,
) []ModelRow

type liveDiscoveryTarget struct {
	kind     liveDiscoveryKind
	endpoint string
	command  string
	timeout  time.Duration
}

var liveProviderAdapters = map[string]liveProviderAdapter{
	liveSourcesCodexKey: {
		defaultKind:       liveDiscoveryACP,
		bootstrapOnList:   true,
		authScheme:        liveAuthBearer,
		authRequired:      true,
		credentialEnvKeys: []string{liveSourcesOpenAIEnvName},
	},
	liveSourcesOpenaiKey: {
		defaultKind:       liveDiscoveryHTTP,
		defaultEndpoint:   "https://api.openai.com/v1/models",
		authScheme:        liveAuthBearer,
		authRequired:      true,
		credentialEnvKeys: []string{liveSourcesOpenAIEnvName},
	},
	liveSourcesClaudeKey: {
		defaultKind:       liveDiscoveryACP,
		bootstrapOnList:   true,
		parseACPModelRows: parseClaudeModelRows,
		authScheme:        liveAuthAnthropic,
		authRequired:      true,
		credentialEnvKeys: []string{"ANTHROPIC_API_KEY"},
		headers:           map[string]string{"anthropic-version": "2023-06-01"},
	},
	"anthropic": {
		defaultKind:       liveDiscoveryHTTP,
		defaultEndpoint:   "https://api.anthropic.com/v1/models",
		authScheme:        liveAuthAnthropic,
		authRequired:      true,
		credentialEnvKeys: []string{"ANTHROPIC_API_KEY"},
		headers:           map[string]string{"anthropic-version": "2023-06-01"},
	},
	string(liveAuthGemini): {
		defaultKind:       liveDiscoveryHTTP,
		defaultEndpoint:   "https://generativelanguage.googleapis.com/v1beta/models",
		authScheme:        liveAuthGemini,
		authRequired:      true,
		credentialEnvKeys: []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"},
	},
	liveSourcesOpenrouterKey: {
		defaultKind:       liveDiscoveryHTTP,
		defaultEndpoint:   "https://openrouter.ai/api/v1/models",
		authScheme:        liveAuthBearer,
		authRequired:      true,
		credentialEnvKeys: []string{"OPENROUTER_API_KEY"},
	},
	liveSourcesVercelAIGatewayValue: {
		defaultKind:       liveDiscoveryHTTP,
		defaultEndpoint:   "https://ai-gateway.vercel.sh/v1/models",
		authScheme:        liveAuthBearer,
		authRequired:      false,
		credentialEnvKeys: []string{"AI_GATEWAY_API_KEY", "VERCEL_AI_GATEWAY_API_KEY"},
	},
	liveSourcesOllamaKey: {
		defaultKind:     liveDiscoveryHTTP,
		defaultEndpoint: "http://localhost:11434/api/tags",
	},
	liveSourcesOpencodeKey: {
		defaultKind:             liveDiscoveryCommand,
		defaultCommand:          "opencode models --verbose",
		bootstrapOnList:         true,
		parseCommandRows:        parseOpenCodeV1ModelRows,
		retainContextPartitions: true,
	},
	liveSourcesCursorKey: {
		defaultKind:      liveDiscoveryCommand,
		defaultCommand:   cursorModelsCommand,
		bootstrapOnList:  true,
		parseCommandRows: parseCursorModelRows,
		commandOnly:      true,
	},
	liveSourcesAgyKey: {
		defaultKind:     liveDiscoveryACP,
		bootstrapOnList: true,
	},
	liveSourcesCopilotKey: {
		defaultKind:     liveDiscoveryACP,
		bootstrapOnList: true,
	},
	"pi": {
		defaultKind: liveDiscoveryNone,
	},
}

func liveProviderAdapterFor(providerID string, provider compozyconfig.ProviderConfig) (liveProviderAdapter, bool) {
	adapter, ok := liveProviderAdapters[compozyconfig.CanonicalProviderName(providerID)]
	if ok {
		return adapter, true
	}
	adapter, ok = liveProviderAdapters[compozyconfig.CanonicalProviderName(provider.RuntimeProvider)]
	return adapter, ok
}

func (s *LiveProviderSource) discoveryTarget(
	provider compozyconfig.ProviderConfig,
) (liveDiscoveryTarget, error) {
	discovery := provider.Models.Discovery
	configuredCommand := discoveryCommandOverride(provider)
	if err := prepareVertexSessionCommand(&provider); err != nil {
		return liveDiscoveryTarget{}, err
	}
	configuredEndpoint, err := s.discoveryEndpoint(provider)
	if err != nil {
		return liveDiscoveryTarget{}, permanentSourceFailure(err)
	}
	hasConfiguredPath := configuredCommand != "" || configuredEndpoint != ""
	if discovery.Enabled != nil && !*discovery.Enabled {
		return liveDiscoveryTarget{}, ErrSourceDisabled
	}
	if s.adapter.defaultKind == liveDiscoveryNone && discovery.Enabled == nil {
		if hasConfiguredPath {
			return liveDiscoveryTarget{}, ErrSourceDisabled
		}
		return liveDiscoveryTarget{}, permanentSourceFailure(fmt.Errorf(
			"model catalog: provider %q has no configured model discovery path",
			s.providerID,
		))
	}
	timeout, err := s.discoveryTimeout(discovery.Timeout)
	if err != nil {
		return liveDiscoveryTarget{}, permanentSourceFailure(err)
	}
	if configuredEndpoint != "" {
		if s.isGeminiVertexADC(provider) {
			return liveDiscoveryTarget{}, permanentSourceFailure(
				errors.New("model catalog: Vertex ADC discovery requires the Gemini ACP command, not an HTTP endpoint"),
			)
		}
		if s.adapter.commandOnly {
			return liveDiscoveryTarget{}, permanentSourceFailure(fmt.Errorf(
				"model catalog: provider %q requires a model discovery command, not an endpoint",
				s.providerID,
			))
		}
		return liveDiscoveryTarget{kind: liveDiscoveryHTTP, endpoint: configuredEndpoint, timeout: timeout}, nil
	}
	if configuredCommand != "" {
		kind := liveDiscoveryCommand
		if s.adapter.defaultKind == liveDiscoveryACP {
			kind = liveDiscoveryACP
		}
		return liveDiscoveryTarget{kind: kind, command: configuredCommand, timeout: timeout}, nil
	}
	if provider.VertexRuntimeFamily(s.providerID) == string(liveAuthGemini) {
		return liveDiscoveryTarget{
			kind:    liveDiscoveryACP,
			command: strings.TrimSpace(provider.Command),
			timeout: timeout,
		}, nil
	}
	switch s.adapter.defaultKind {
	case liveDiscoveryHTTP:
		return liveDiscoveryTarget{
			kind:     liveDiscoveryHTTP,
			endpoint: s.defaultEndpoint(provider),
			timeout:  timeout,
		}, nil
	case liveDiscoveryCommand:
		if _, registered := liveProviderAdapters[s.providerID]; !registered {
			return liveDiscoveryTarget{}, permanentSourceFailure(fmt.Errorf(
				"model catalog: provider overlay %q requires models.discovery.command for command discovery",
				s.providerID,
			))
		}
		return liveDiscoveryTarget{
			kind:    liveDiscoveryCommand,
			command: s.adapter.defaultCommand,
			timeout: timeout,
		}, nil
	case liveDiscoveryACP:
		command := strings.TrimSpace(provider.Command)
		if command == "" {
			command = s.adapter.defaultCommand
		}
		return liveDiscoveryTarget{
			kind:    liveDiscoveryACP,
			command: command,
			timeout: timeout,
		}, nil
	default:
		return liveDiscoveryTarget{}, permanentSourceFailure(fmt.Errorf(
			"model catalog: provider %q has no configured model discovery path",
			s.providerID,
		))
	}
}

func (s *LiveProviderSource) discoveryTimeout(raw string) (time.Duration, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return s.defaultTimeout, nil
	}
	timeout, err := time.ParseDuration(trimmed)
	if err != nil || timeout <= 0 {
		return 0, fmt.Errorf("model catalog: provider %q discovery timeout must be a positive duration", s.providerID)
	}
	return timeout, nil
}

func (s *LiveProviderSource) defaultEndpoint(provider compozyconfig.ProviderConfig) string {
	defaultURL := s.adapter.defaultEndpoint
	baseURL := strings.TrimSpace(provider.BaseURL)
	if baseURL == "" {
		return defaultURL
	}
	return joinEndpoint(baseURL, defaultEndpointPath(defaultURL))
}

func (s *LiveProviderSource) isGeminiVertexADC(provider compozyconfig.ProviderConfig) bool {
	return provider.VertexRuntimeFamily(s.providerID) == string(liveAuthGemini) &&
		provider.Vertex.EffectiveAuth() == compozyconfig.ProviderVertexAuthADC
}

func (s *LiveProviderSource) isGeminiVertexAPIKey(provider compozyconfig.ProviderConfig) bool {
	return provider.VertexRuntimeFamily(s.providerID) == string(liveAuthGemini) &&
		provider.Vertex.EffectiveAuth() == compozyconfig.ProviderVertexAuthAPIKey
}

func (s *LiveProviderSource) credentialEnvKeys(provider compozyconfig.ProviderConfig) []string {
	if s.isGeminiVertexAPIKey(provider) {
		return []string{"GOOGLE_API_KEY"}
	}
	return s.adapter.credentialEnvKeys
}

// CatalogExecutionFingerprint identifies the effective live discovery invocation without storing secrets.
func (s *LiveProviderSource) CatalogExecutionFingerprint() (string, error) {
	if s == nil {
		return "", fmt.Errorf("model catalog: live provider source is required")
	}
	return s.executionFingerprint(s.providerSnapshot(), s.workingDir)
}

func (s *LiveProviderSource) executionFingerprint(provider compozyconfig.ProviderConfig, cwd string) (string, error) {
	target, err := s.discoveryTarget(provider)
	if err != nil {
		target = s.discoveryFingerprintTarget(provider, err)
	}
	command := strings.TrimSpace(target.command)
	if command != "" {
		bin, args, parseErr := parseDiscoveryCommand(command)
		if parseErr == nil {
			command = strings.Join(append([]string{bin}, args...), "\x1f")
		}
	}
	if target.kind == liveDiscoveryACP && s.usesNativeCodexDiscovery(provider) {
		command += "\x1fnative-model/list-v1"
	}
	credentialShape := make([]string, 0, len(provider.EffectiveLaunchCredentialSlots()))
	for _, slot := range provider.EffectiveLaunchCredentialSlots() {
		credentialShape = append(credentialShape, strings.Join([]string{
			strings.TrimSpace(slot.Name),
			strings.TrimSpace(slot.TargetEnv),
			fmt.Sprintf("%t", slot.Required),
		}, "\x1f"))
	}
	modelMappings := ""
	if s.adapter.parseACPModelRows != nil {
		modelMappings = providerModelMappingFingerprint(liveModelMappings(s.providerID, provider))
	}
	providerIdentity := s.providerID
	if _, registered := liveProviderAdapters[s.providerID]; !registered {
		providerIdentity += "\x1f" + provider.RuntimeProviderName(s.providerID)
	}
	origin := "authored"
	if provider.CommandIsBuiltin {
		origin = "builtin"
	}
	assignments := ""
	if parsed, parseErr := compozyconfig.ParseLaunchCommand(provider.Command); parseErr == nil {
		assignments = strings.Join(parsed.Environment, "\x1f")
	}
	invocationIdentity := ""
	if target.kind == liveDiscoveryCommand && isAutomaticOpenCodeDiscovery(s.providerID, provider) {
		if resolved, err := providerexec.ResolveOpenCodeCommand(provider, s.baseEnv, cwd); err == nil {
			invocationIdentity = providerexec.OpenCodeInvocationFingerprint(
				resolved,
				provider.CommandIsBuiltin,
			)
		} else {
			invocationIdentity = "unresolved-opencode-discovery"
		}
	}
	parts := []string{
		providerIdentity,
		string(target.kind),
		strings.TrimSpace(target.endpoint),
		command,
		strings.TrimSpace(cwd),
		string(provider.EffectiveHarness()),
		string(provider.EffectiveAuthMode()),
		string(provider.EffectiveEnvPolicy()),
		string(provider.EffectiveHomePolicy()),
		strings.Join(credentialShape, "\x1e"),
		modelMappings,
		origin,
		assignments,
		invocationIdentity,
	}
	if provider.VertexEnabled() {
		parts = append(parts, liveVertexFingerprint(provider))
	}
	return CatalogExecutionFingerprint(parts...), nil
}

func liveVertexFingerprint(provider compozyconfig.ProviderConfig) string {
	if !provider.VertexEnabled() {
		return ""
	}
	parts := provider.Vertex.IdentityParts()
	if endpoint := strings.TrimSpace(provider.Vertex.ExpressDiscoveryEndpoint); endpoint != "" {
		parts = append(parts, endpoint)
	}
	if selectors := provider.VertexADCDeclarations(); len(selectors) > 0 {
		parts = append(parts, (compozyconfig.ResolvedAgent{SessionEnv: selectors}).LaunchFingerprint())
	}
	return strings.Join(parts, "\x1f")
}

// CanReuseHistory permits stale transfer only inside the same backend and credential identity.
func (s *LiveProviderSource) CanReuseHistory(previous *LiveProviderSource) bool {
	current, prior := s.providerSnapshot(), previous.providerSnapshot()
	if !current.VertexEnabled() && !prior.VertexEnabled() {
		return true
	}
	return liveVertexFingerprint(current) == liveVertexFingerprint(prior)
}

func providerModelMappingFingerprint(models compozyconfig.ProviderModelsConfig) string {
	modelIDs := make([]string, 0, len(models.Curated)+1)
	modelIDs = append(modelIDs, strings.TrimSpace(models.Default))
	for _, model := range models.Curated {
		modelIDs = append(modelIDs, strings.TrimSpace(model.ID))
	}
	slices.Sort(modelIDs)
	return strings.Join(modelIDs, "\x1e")
}

func (s *LiveProviderSource) discoveryFingerprintTarget(
	provider compozyconfig.ProviderConfig,
	discoveryErr error,
) liveDiscoveryTarget {
	endpoint, err := s.discoveryEndpoint(provider)
	if err != nil {
		endpoint = "invalid-vertex-endpoint"
	}
	target := liveDiscoveryTarget{
		kind:     s.adapter.defaultKind,
		endpoint: endpoint,
		command:  discoveryCommandOverride(provider),
	}
	if target.endpoint != "" {
		target.kind = liveDiscoveryHTTP
	}
	if target.command != "" {
		target.kind = liveDiscoveryCommand
		if s.adapter.defaultKind == liveDiscoveryACP {
			target.kind = liveDiscoveryACP
		}
	}
	if target.endpoint == "" && target.command == "" {
		switch target.kind {
		case liveDiscoveryHTTP:
			if !s.isGeminiVertexADC(provider) {
				target.endpoint = s.defaultEndpoint(provider)
			}
		case liveDiscoveryCommand:
			target.command = s.adapter.defaultCommand
		case liveDiscoveryACP:
			target.command = strings.TrimSpace(provider.Command)
			if target.command == "" {
				target.command = s.adapter.defaultCommand
			}
		}
	}
	if errors.Is(discoveryErr, ErrSourceDisabled) {
		target.kind = liveDiscoveryKind("disabled:" + string(target.kind))
	} else {
		target.kind = liveDiscoveryKind("invalid:" + string(target.kind))
	}
	return target
}

func joinEndpoint(baseURL string, path string) string {
	trimmedBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmedBase == "" {
		return path
	}
	trimmedPath := strings.TrimSpace(path)
	if trimmedPath == "" {
		return trimmedBase
	}
	if parsed, err := url.Parse(trimmedBase); err == nil {
		basePath := strings.TrimRight(parsed.Path, "/")
		switch {
		case strings.HasSuffix(basePath, "/v1") && strings.HasPrefix(trimmedPath, "/v1/"):
			trimmedPath = strings.TrimPrefix(trimmedPath, "/v1")
		case strings.HasSuffix(basePath, "/v1beta") && strings.HasPrefix(trimmedPath, "/v1beta/"):
			trimmedPath = strings.TrimPrefix(trimmedPath, "/v1beta")
		case strings.HasSuffix(basePath, "/v1beta1") && strings.HasPrefix(trimmedPath, "/v1beta1/"):
			trimmedPath = strings.TrimPrefix(trimmedPath, "/v1beta1")
		case strings.HasSuffix(basePath, "/api/v1") && strings.HasPrefix(trimmedPath, "/api/v1/"):
			trimmedPath = strings.TrimPrefix(trimmedPath, "/api/v1")
		case strings.HasSuffix(basePath, "/api") && strings.HasPrefix(trimmedPath, "/api/"):
			trimmedPath = strings.TrimPrefix(trimmedPath, "/api")
		}
	}
	if strings.HasPrefix(trimmedPath, "/") {
		return trimmedBase + trimmedPath
	}
	return trimmedBase + "/" + trimmedPath
}

// A direct provider discovery override has no authority to receive Vertex credentials.
func discoveryCommandOverride(provider compozyconfig.ProviderConfig) string {
	if provider.VertexEnabled() {
		return ""
	}
	return strings.TrimSpace(provider.Models.Discovery.Command)
}

func prepareVertexSessionCommand(provider *compozyconfig.ProviderConfig) error {
	selectors := provider.VertexADCDeclarations()
	if len(selectors) == 0 || provider.Command == "" {
		return nil
	}
	command, err := selectors.LaunchCommand(provider.Command)
	if err != nil {
		return fmt.Errorf("model catalog: prepare Vertex discovery command: %w", err)
	}
	provider.Command = command
	return nil
}
