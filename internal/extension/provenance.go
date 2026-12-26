package extensionpkg

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	contract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/vault"
)

const (
	ExtensionInstalledFromMarketplace = "marketplace_registry"
	ExtensionInstalledFromBundled     = "bundled"
	ExtensionInstalledFromGitHub      = "github"
	ExtensionInstalledFromLocalPath   = "local_path"
	ExtensionInstalledFromGitURL      = "git_url"

	ExtensionRegistryTierOfficial   = "official"
	ExtensionRegistryTierCommunity  = "community"
	ExtensionRegistryTierUnverified = "unverified"

	ExtensionTrustDecisionVerified          = "verified"
	ExtensionTrustDecisionAllowedUnverified = "allowed_unverified"
	ExtensionTrustDecisionBlocked           = "blocked"

	extensionTrustInstalledByOperator = "operator"
	extensionTrustEvidenceSourceKey   = "source"
	extensionTrustEvidenceVersionKey  = "version"
	extensionRegistrySourceGit        = "git"
)

var ErrExtensionChecksumUnverified = errors.New("extension: checksum is unverified")

// ExtensionProvenance records one installed extension's source and trust state.
type ExtensionProvenance struct {
	Asset               string                    `json:"asset,omitempty"`
	SourceName          string                    `json:"source_name,omitempty"`
	SourceRef           string                    `json:"source_ref,omitempty"`
	EntryID             string                    `json:"entry_id,omitempty"`
	ResolvedRef         string                    `json:"resolved_ref,omitempty"`
	Layout              string                    `json:"layout,omitempty"`
	Slug                string                    `json:"slug,omitempty"`
	CatalogEntryID      string                    `json:"catalog_entry_id,omitempty"`
	InstalledFrom       string                    `json:"installed_from"`
	SourceURL           string                    `json:"source_url,omitempty"`
	ChecksumSHA256      string                    `json:"checksum_sha256"`
	ArchiveDigestSHA256 string                    `json:"archive_digest_sha256,omitempty"`
	DigestMatched       bool                      `json:"digest_matched"`
	ChecksumVerified    bool                      `json:"checksum_verified"`
	RegistryTier        string                    `json:"registry_tier"`
	Permissions         []string                  `json:"permissions,omitempty"`
	InstalledAt         time.Time                 `json:"installed_at"`
	InstalledBy         string                    `json:"installed_by"`
	AllowUnverified     bool                      `json:"allow_unverified"`
	Warnings            []contract.DiagnosticItem `json:"warnings,omitempty"`
}

// ExtensionTrustError carries the canonical diagnostic for a denied extension
// trust decision.
type ExtensionTrustError struct {
	Slug   string
	Source string
	Item   contract.DiagnosticItem
}

func (e *ExtensionTrustError) Error() string {
	slug := strings.TrimSpace(e.Slug)
	if slug == "" {
		slug = managerExtensionKey
	}
	return fmt.Sprintf("%s: %s", ErrExtensionChecksumUnverified, slug)
}

func (e *ExtensionTrustError) Unwrap() error {
	return ErrExtensionChecksumUnverified
}

func (e *ExtensionTrustError) DiagnosticItem() contract.DiagnosticItem {
	if e == nil {
		return diagnostics.EmptyItem()
	}
	return e.Item
}

func newExtensionChecksumUnverifiedError(slug string, source string) *ExtensionTrustError {
	item := extensionChecksumUnverifiedDiagnostic(slug, source, false)
	return &ExtensionTrustError{Slug: strings.TrimSpace(slug), Source: strings.TrimSpace(source), Item: item}
}

// NewExtensionChecksumUnverifiedError returns the canonical trust-gate error.
func NewExtensionChecksumUnverifiedError(slug string, source string) *ExtensionTrustError {
	return newExtensionChecksumUnverifiedError(slug, source)
}

// LocalPathProvenance records an explicit trust decision for a local install.
func LocalPathProvenance(
	manifest *Manifest,
	sourcePath string,
	checksum string,
	installedAt time.Time,
	allowUnverified bool,
) ExtensionProvenance {
	provenance := ExtensionProvenance{
		InstalledFrom:    ExtensionInstalledFromLocalPath,
		SourceURL:        strings.TrimSpace(sourcePath),
		ChecksumSHA256:   strings.TrimSpace(checksum),
		ChecksumVerified: false,
		RegistryTier:     ExtensionRegistryTierUnverified,
		InstalledAt:      installedAt.UTC(),
		InstalledBy:      extensionTrustInstalledByOperator,
		AllowUnverified:  allowUnverified,
	}
	if manifest != nil {
		provenance.Layout = manifest.Layout
		provenance.Permissions = extensionPermissions(manifest)
		provenance.Warnings = []contract.DiagnosticItem{
			extensionChecksumUnverifiedDiagnostic(manifest.Name, sourcePath, allowUnverified),
		}
	}
	return provenance
}

func extensionInstallProvenance(
	source ExtensionSource,
	sourceURL string,
	checksum string,
	permissions []string,
	installedAt time.Time,
) ExtensionProvenance {
	provenance := ExtensionProvenance{
		InstalledFrom:  installedFromForSource(source),
		SourceURL:      strings.TrimSpace(sourceURL),
		ChecksumSHA256: strings.TrimSpace(checksum),
		RegistryTier:   ExtensionRegistryTierUnverified,
		Permissions:    append([]string(nil), permissions...),
		InstalledAt:    installedAt.UTC(),
		InstalledBy:    extensionTrustInstalledByOperator,
	}
	switch source {
	case SourceBundled:
		provenance.ChecksumVerified = true
		provenance.RegistryTier = ExtensionRegistryTierOfficial
	case SourceMarketplace, SourceUser, SourceWorkspace:
		// Checksum evidence for these sources arrives only via explicit install provenance.
	}
	return provenance
}

func extensionChecksumUnverifiedDiagnostic(
	slug string,
	source string,
	allowed bool,
) contract.DiagnosticItem {
	title := "Extension checksum is unverified"
	message := "The extension source did not provide a verifiable checksum."
	if allowed {
		message = "The extension was installed after an explicit allow_unverified trust decision."
	}
	return diagnostics.NewItem(diagnostics.ItemSpec{
		ID:            "extension.checksum_unverified",
		Code:          contract.CodeExtensionChecksumUnverified,
		Category:      contract.CategoryExtension,
		Title:         title,
		Message:       message,
		Severity:      contract.SeverityWarn,
		DataFreshness: contract.FreshnessLive,
	},
		diagnostics.WithEvidence(map[string]any{
			marketplaceDiagnosticSlugKey:    strings.TrimSpace(slug),
			extensionTrustEvidenceSourceKey: strings.TrimSpace(source),
			"allow_unverified":              allowed,
		}),
	)
}

func normalizeExtensionProvenance(value ExtensionProvenance, fallback ExtensionProvenance) ExtensionProvenance {
	if strings.TrimSpace(value.InstalledFrom) == "" {
		value.InstalledFrom = fallback.InstalledFrom
	}
	if strings.TrimSpace(value.SourceURL) == "" {
		value.SourceURL = fallback.SourceURL
	}
	if strings.TrimSpace(value.CatalogEntryID) == "" {
		value.CatalogEntryID = fallback.CatalogEntryID
	}
	if strings.TrimSpace(value.ChecksumSHA256) == "" {
		value.ChecksumSHA256 = fallback.ChecksumSHA256
	}
	if strings.TrimSpace(value.ArchiveDigestSHA256) == "" {
		value.ArchiveDigestSHA256 = fallback.ArchiveDigestSHA256
	}
	if strings.TrimSpace(value.RegistryTier) == "" {
		value.RegistryTier = fallback.RegistryTier
	}
	if strings.TrimSpace(value.InstalledBy) == "" {
		value.InstalledBy = fallback.InstalledBy
	}
	if value.InstalledAt.IsZero() {
		value.InstalledAt = fallback.InstalledAt
	}
	if len(value.Permissions) == 0 {
		value.Permissions = append([]string(nil), fallback.Permissions...)
	}
	if len(value.Warnings) > 0 {
		value.Warnings = append([]contract.DiagnosticItem(nil), value.Warnings...)
	}
	if value.SourceRef == "" && value.EntryID == "" {
		value.SourceName = fallback.SourceName
		value.SourceRef = fallback.SourceRef
		value.EntryID = fallback.EntryID
		value.ResolvedRef = firstNonEmpty(value.ResolvedRef, fallback.ResolvedRef)
	}
	if strings.TrimSpace(value.Layout) == "" {
		value.Layout = fallback.Layout
	}
	value.Asset = strings.TrimSpace(value.Asset)
	value.SourceName = strings.TrimSpace(value.SourceName)
	value.SourceRef = strings.TrimSpace(value.SourceRef)
	value.EntryID = strings.TrimSpace(value.EntryID)
	value.ResolvedRef = strings.TrimSpace(value.ResolvedRef)
	value.Layout = strings.TrimSpace(value.Layout)
	value.Slug = strings.TrimSpace(value.Slug)
	value.CatalogEntryID = strings.TrimSpace(value.CatalogEntryID)
	value.InstalledFrom = strings.TrimSpace(value.InstalledFrom)
	value.SourceURL = strings.TrimSpace(value.SourceURL)
	value.ChecksumSHA256 = strings.TrimSpace(value.ChecksumSHA256)
	value.ArchiveDigestSHA256 = strings.TrimSpace(value.ArchiveDigestSHA256)
	value.RegistryTier = strings.TrimSpace(value.RegistryTier)
	value.InstalledBy = strings.TrimSpace(value.InstalledBy)
	return value
}

func extensionPermissions(manifest *Manifest) []string {
	if manifest == nil {
		return nil
	}
	items := permissionSet{}
	items.addValues(manifestFieldCapabilitiesProvides, manifest.Capabilities.Provides)
	items.addValues("permissions.requires", manifest.Permissions.Requires)
	items.addValues("requires_env", manifest.RequiresEnv)
	if len(manifest.Resources.Publish.Families) > 0 {
		items.addValues("resources.publish.family", manifest.Resources.Publish.Families)
	}
	if strings.TrimSpace(string(manifest.Resources.Publish.MaxScope)) != "" {
		items.add("resources.publish.max_scope", string(manifest.Resources.Publish.MaxScope))
	}
	for name := range manifest.Resources.MCPServers {
		items.add("resources.mcp_server", name)
		server := manifest.Resources.MCPServers[name]
		items.addDaemonEnv(server.Command, server.Args, server.Env, server.SecretEnv)
		items.addDaemonEnv(server.URL, nil, server.Headers, nil)
	}
	for name := range manifest.Resources.Tools {
		tool := manifest.Resources.Tools[name]
		toolName := strings.TrimSpace(name)
		if strings.TrimSpace(tool.Backend.Kind) != "" {
			items.add("tool.backend", toolName+":"+strings.TrimSpace(tool.Backend.Kind))
		}
		items.addValues("tool.required_capability:"+toolName, tool.RequiredCapabilities)
		items.addValues("tool.requires_env:"+toolName, tool.RequiresEnv)
	}
	if strings.TrimSpace(manifest.Subprocess.Command) != "" {
		items.add("subprocess.command", manifest.Subprocess.Command)
	}
	items.addMapKeys("subprocess.env", manifest.Subprocess.Env)
	items.addMapKeys("subprocess.secret_env", manifest.Subprocess.SecretEnv)
	items.addDaemonEnv(
		manifest.Subprocess.Command, manifest.Subprocess.Args, manifest.Subprocess.Env, manifest.Subprocess.SecretEnv,
	)
	for i := range manifest.Resources.Hooks {
		hook := &manifest.Resources.Hooks[i]
		hookName := strings.TrimSpace(hook.Name)
		items.addMapKeys("hook.env:"+hookName, hook.Env)
		items.addMapKeys("hook.secret_env:"+hookName, hook.SecretEnv)
		items.addMapKeys("hook.executor.env:"+hookName, hook.Executor.Env)
		items.addMapKeys("hook.executor.secret_env:"+hookName, hook.Executor.SecretEnv)
		items.addDaemonEnv(hook.Command, hook.Args, hook.Env, hook.SecretEnv)
		items.addDaemonEnv(hook.Executor.Command, hook.Executor.Args, hook.Executor.Env, hook.Executor.SecretEnv)
	}
	return items.sorted()
}

func extensionPermissionsFromParts(capabilities CapabilitiesConfig, permissions PermissionsConfig) []string {
	items := permissionSet{}
	items.addValues(manifestFieldCapabilitiesProvides, capabilities.Provides)
	items.addValues("permissions.requires", permissions.Requires)
	return items.sorted()
}

type permissionSet map[string]struct{}

func (s permissionSet) add(prefix string, value string) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return
	}
	s[prefix+":"+trimmed] = struct{}{}
}

func (s permissionSet) addValues(prefix string, values []string) {
	for _, value := range values {
		s.add(prefix, value)
	}
}

func (s permissionSet) addMapKeys(prefix string, values map[string]string) {
	for key := range values {
		s.add(prefix, key)
	}
}

// addDaemonEnv lists each daemon variable that a launch reads through a template or an env: reference.
// The name of the target variable alone does not tell the operator which value the extension receives.
func (s permissionSet) addDaemonEnv(command string, args []string, env, secretEnv map[string]string) {
	const prefix = "daemon_env"
	s.addValues(prefix, envTemplateNames(command))
	for _, arg := range args {
		s.addValues(prefix, envTemplateNames(arg))
	}
	for _, value := range env {
		s.addValues(prefix, envTemplateNames(value))
	}
	for _, ref := range secretEnv {
		if name, err := vault.EnvNameFromRef(ref); err == nil {
			s.add(prefix, name)
		}
	}
}

func (s permissionSet) sorted() []string {
	if len(s) == 0 {
		return nil
	}
	items := slices.Sorted(maps.Keys(s))
	return items
}

func installedFromForSource(source ExtensionSource) string {
	switch source {
	case SourceMarketplace:
		return ExtensionInstalledFromMarketplace
	case SourceBundled:
		return ExtensionInstalledFromBundled
	case SourceUser, SourceWorkspace:
		return ExtensionInstalledFromLocalPath
	default:
		return ExtensionInstalledFromLocalPath
	}
}

func installedFromForRegistrySource(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case ExtensionInstalledFromGitHub:
		return ExtensionInstalledFromGitHub
	case extensionRegistrySourceGit:
		return ExtensionInstalledFromGitURL
	default:
		return ExtensionInstalledFromMarketplace
	}
}

func extensionTrustDecision(provenance ExtensionProvenance) string {
	if strings.EqualFold(strings.TrimSpace(provenance.RegistryTier), ExtensionRegistryTierUnverified) {
		if provenance.AllowUnverified {
			return ExtensionTrustDecisionAllowedUnverified
		}
		return ExtensionTrustDecisionBlocked
	}
	if provenance.ChecksumVerified {
		return ExtensionTrustDecisionVerified
	}
	if provenance.AllowUnverified {
		return ExtensionTrustDecisionAllowedUnverified
	}
	return ExtensionTrustDecisionBlocked
}
