package daemon

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerenv"
	skillspkg "github.com/compozy/compozy/internal/skills"
)

// SkillInjectionFilter starts one pass over the skills of a prompt catalog. The first result decides
// whether a skill remains in the catalog. The second logs the skills that the pass suppressed.
type SkillInjectionFilter func(context.Context) (keep func(*skillspkg.Skill) bool, report func())

// suppressedSkill describes one skill of a skills.injection.suppressed log line.
type suppressedSkill struct {
	Skill  string `json:"skill"`
	Source string `json:"source"`
	Reason string `json:"reason"`
}

// skillSuppressedProviderNative means that the provider already loads the same file itself.
const skillSuppressedProviderNative = "provider_native"

// HarnessContextResolverOption configures provider-native skill-root resolution.
type HarnessContextResolverOption func(*HarnessContextResolver)

// WithHarnessSkillInjectionHome configures the operator and managed provider homes.
func WithHarnessSkillInjectionHome(homePaths compozyconfig.HomePaths) HarnessContextResolverOption {
	return func(resolver *HarnessContextResolver) {
		resolver.skillInjection.homePaths = homePaths
	}
}

// WithHarnessSkillInjectionLogger configures suppression decision logging.
func WithHarnessSkillInjectionLogger(logger *slog.Logger) HarnessContextResolverOption {
	return func(resolver *HarnessContextResolver) {
		if logger != nil {
			resolver.skillInjection.logger = logger
		}
	}
}

// WithHarnessSkillInjectionEnvLookup configures the effective provider environment lookup.
func WithHarnessSkillInjectionEnvLookup(
	lookup func(string) (string, bool),
) HarnessContextResolverOption {
	return func(resolver *HarnessContextResolver) {
		if lookup != nil {
			resolver.skillInjection.lookupEnv = lookup
		}
	}
}

type skillInjectionPolicyResolver struct {
	mu           sync.Mutex
	profiles     map[string]*sessionSkillInjectionProfile
	profileOrder []string
	homePaths    compozyconfig.HomePaths
	lookupEnv    func(string) (string, bool)
	logger       *slog.Logger
}

type sessionSkillInjectionProfile struct {
	sessionID   string
	provider    string
	nativeRoots map[string]struct{}
	logger      *slog.Logger

	// Turns of one session share the profile.
	reportMu sync.Mutex
	reported []suppressedSkill
}

const (
	maxSkillInjectionProfiles = 512
	maxLoggedSuppressedSkills = 5
	nativeProviderClaude      = "claude"
)

func newSkillInjectionPolicyResolver() skillInjectionPolicyResolver {
	return skillInjectionPolicyResolver{
		profiles:  make(map[string]*sessionSkillInjectionProfile),
		lookupEnv: os.LookupEnv,
		logger:    slog.Default(),
	}
}

func (r *skillInjectionPolicyResolver) resolve(sessionCtx HarnessSessionContext) SkillInjectionFilter {
	if r == nil || sessionCtx.Provider == "" {
		return nil
	}
	key := strings.TrimSpace(sessionCtx.SessionID)
	if key != "" {
		r.mu.Lock()
		if profile := r.profiles[key]; profile != nil {
			r.mu.Unlock()
			return profile.filter
		}
		profile := r.newProfile(sessionCtx)
		if len(r.profileOrder) >= maxSkillInjectionProfiles {
			oldest := r.profileOrder[0]
			r.profileOrder = r.profileOrder[1:]
			delete(r.profiles, oldest)
		}
		r.profiles[key] = profile
		r.profileOrder = append(r.profileOrder, key)
		r.mu.Unlock()
		return profile.filter
	}
	return r.newProfile(sessionCtx).filter
}

func (r *skillInjectionPolicyResolver) newProfile(
	sessionCtx HarnessSessionContext,
) *sessionSkillInjectionProfile {
	resolution := nativeSkillRootResolution{
		Provider:           sessionCtx.Provider,
		ProviderHomePolicy: sessionCtx.ProviderHomePolicy,
		Workspace:          sessionCtx.Workspace,
		HomePaths:          r.homePaths,
		LookupEnv:          r.lookupEnv,
	}
	roots := resolveSessionNativeSkillRoots(&resolution)
	set := make(map[string]struct{}, len(roots))
	for _, root := range roots {
		set[root] = struct{}{}
	}
	return &sessionSkillInjectionProfile{
		sessionID:   strings.TrimSpace(sessionCtx.SessionID),
		provider:    sessionCtx.Provider,
		nativeRoots: set,
		logger:      r.logger,
	}
}

func (p *sessionSkillInjectionProfile) filter(ctx context.Context) (func(*skillspkg.Skill) bool, func()) {
	var suppressed []suppressedSkill
	keep := func(skill *skillspkg.Skill) bool {
		if skill == nil || len(p.nativeRoots) == 0 || !p.hasNativeExposure(skill) {
			return true
		}
		suppressed = append(suppressed, suppressedSkill{
			Skill:  strings.TrimSpace(skill.Meta.Name),
			Source: strings.TrimSpace(skill.Origin),
			Reason: skillSuppressedProviderNative,
		})
		return false
	}
	return keep, func() { p.logSuppressed(ctx, suppressed) }
}

// Compare the full list so a change outside the logged names still produces a report.
func (p *sessionSkillInjectionProfile) logSuppressed(ctx context.Context, suppressed []suppressedSkill) {
	changed := p.replaceReported(suppressed)
	if len(suppressed) == 0 {
		return
	}
	logger := p.logger
	if logger == nil {
		logger = slog.Default()
	}
	level := slog.LevelDebug
	attrs := []slog.Attr{
		slog.String("session_id", p.sessionID),
		slog.String("provider", p.provider),
		slog.Int("count", len(suppressed)),
	}
	if changed {
		level = slog.LevelInfo
		shown := min(len(suppressed), maxLoggedSuppressedSkills)
		attrs = append(attrs, slog.Any("skills", suppressed[:shown]))
		if omitted := len(suppressed) - shown; omitted > 0 {
			attrs = append(attrs, slog.Int("omitted", omitted))
		}
	}
	logger.LogAttrs(ctx, level, "skills.injection.suppressed", attrs...)
}

func (p *sessionSkillInjectionProfile) replaceReported(suppressed []suppressedSkill) bool {
	p.reportMu.Lock()
	defer p.reportMu.Unlock()
	if slices.Equal(p.reported, suppressed) {
		return false
	}
	p.reported = suppressed
	return true
}

// Check the winning file, not just its name: a native homonym can contain a
// different skill. Resolve the original root path on every check: symlinks can change.
func (p *sessionSkillInjectionProfile) hasNativeExposure(skill *skillspkg.Skill) bool {
	if skill.FilePath == "" || skill.Meta.Name == "" || skill.Meta.Name == "." || skill.Meta.Name == ".." ||
		strings.ContainsAny(skill.Meta.Name, `/\`) {
		return false
	}
	winner, err := os.Stat(skill.FilePath)
	if err != nil || !winner.Mode().IsRegular() {
		return false
	}
	// The stat above already checked this exact path. Keep the same-file
	// comparison for aliases, symlinked roots, and homonyms.
	if _, native := p.nativeRoots[skill.RootDir]; native &&
		isDirectSkillFilePath(skill.RootDir, skill.Meta.Name, skill.FilePath) {
		return true
	}
	for root := range p.nativeRoots {
		exposed, statErr := os.Stat(filepath.Join(root, skill.Meta.Name, "SKILL.md"))
		if statErr == nil && os.SameFile(winner, exposed) {
			return true
		}
	}
	return false
}

func isDirectSkillFilePath(rootDir, skillName, filePath string) bool {
	const skillFile = "SKILL.md"
	if rootDir == "" {
		return false
	}
	if os.IsPathSeparator(rootDir[len(rootDir)-1]) {
		return filePath == filepath.Join(rootDir, skillName, skillFile)
	}
	expectedLen := len(rootDir) + 1 + len(skillName) + 1 + len(skillFile)
	if len(filePath) != expectedLen {
		return false
	}
	nameStart := len(rootDir) + 1
	fileStart := nameStart + len(skillName) + 1
	return filePath[len(rootDir)] == filepath.Separator &&
		filePath[fileStart-1] == filepath.Separator &&
		filePath[:len(rootDir)] == rootDir &&
		filePath[nameStart:fileStart-1] == skillName &&
		filePath[fileStart:] == skillFile
}

type nativeSkillRootResolution struct {
	Provider           string
	ProviderHomePolicy compozyconfig.ProviderHomePolicy
	Workspace          string
	HomePaths          compozyconfig.HomePaths
	LookupEnv          func(string) (string, bool)
}

func resolveSessionNativeSkillRoots(input *nativeSkillRootResolution) []string {
	if input == nil {
		return nil
	}
	provider := canonicalNativeSkillProvider(input.Provider)
	if provider == "" {
		return nil
	}
	spec, ok := providerenv.NativeProviderHomeSpec(provider)
	if !ok || spec.WorkspaceSkillDir == "" {
		return nil
	}
	lookup := input.LookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	workspace := strings.TrimSpace(input.Workspace)
	home := nativeProviderHome(input.HomePaths, provider, input.ProviderHomePolicy)
	roots := make([]string, 0, 2)
	if workspace != "" {
		roots = append(roots, filepath.Join(workspace, spec.WorkspaceSkillDir, "skills"))
	}
	providerDir := ""
	if len(spec.EnvKeys) > 0 {
		providerDir = lookupTrimmed(lookup, spec.EnvKeys[0])
	}
	if input.ProviderHomePolicy == compozyconfig.ProviderHomePolicyIsolated && home != "" {
		providerDir = filepath.Join(home, spec.IsolatedChild)
	} else if providerDir == "" && home != "" {
		providerDir = filepath.Join(home, spec.OperatorFallback)
	}
	if providerDir != "" {
		roots = append(roots, filepath.Join(providerDir, "skills"))
	}
	return canonicalNativeSkillRoots(roots)
}

func canonicalNativeSkillProvider(provider string) string {
	switch compozyconfig.CanonicalProviderName(provider) {
	case nativeProviderClaude:
		return nativeProviderClaude
	default:
		return ""
	}
}

func nativeProviderHome(
	homePaths compozyconfig.HomePaths,
	provider string,
	policy compozyconfig.ProviderHomePolicy,
) string {
	if policy == compozyconfig.ProviderHomePolicyIsolated {
		if strings.TrimSpace(homePaths.HomeDir) == "" {
			return ""
		}
		return filepath.Join(homePaths.HomeDir, "providers", provider)
	}
	return strings.TrimSpace(homePaths.OperatorHomeDir)
}

func canonicalNativeSkillRoots(roots []string) []string {
	seen := make(map[string]struct{}, len(roots))
	result := make([]string, 0, len(roots))
	for _, root := range roots {
		canonical := canonicalNativeSkillRoot(root)
		if canonical == "" {
			continue
		}
		if _, duplicate := seen[canonical]; duplicate {
			continue
		}
		seen[canonical] = struct{}{}
		result = append(result, canonical)
	}
	return result
}

func canonicalNativeSkillRoot(root string) string {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return ""
	}
	absolute, err := filepath.Abs(trimmed)
	if err != nil {
		return filepath.Clean(trimmed)
	}
	return filepath.Clean(absolute)
}

func lookupTrimmed(lookup func(string) (string, bool), key string) string {
	value, ok := lookup(key)
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}
