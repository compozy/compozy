package skills

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	compozyconfig "github.com/compozy/compozy/internal/config"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const (
	catalogDescriptionLimit = 200
	catalogEllipsis         = "..."
	currentCatalogOpen      = "<current-available-skills>"
	currentCatalogClose     = "</current-available-skills>"
	// ManagedSkillLoadingInstructions keeps managed skill loading on canonical native tools.
	ManagedSkillLoadingInstructions = "Do not invoke `compozy skill view` or read skill files directly from a managed session. " +
		"If current tool policy denies canonical `compozy__skill_view`, report that the skill cannot be loaded; `compozy skill view` is an operator-shell command only."
	catalogUsageInstructions = "Resolve canonical `compozy__skill_view` through the active harness, then call the returned tool reference to load full instructions for any skill.\n" +
		"Use the returned tool reference for canonical `compozy__skill_view` to read a specific skill resource file when the skill references one.\n" +
		ManagedSkillLoadingInstructions
	currentCatalogInstructions = "" +
		"The <current-available-skills> block above is the authoritative current skill state for this turn.\n" +
		"If it differs from any earlier <available-skills> startup snapshot, trust the current block."
	currentCatalogUnchangedInstructions = "" +
		"Previous catalog remains current; resolve canonical `compozy__skill_view` for full skill/resource instructions."
)

var (
	catalogTextReplacer = strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
	)
	catalogAttrReplacer = strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
	)
)

// CatalogProvider builds the workspace-scoped skill catalog section expected by
// the composed prompt assembly pipeline.
type CatalogProvider struct {
	registry *Registry
	maxRunes int
}

// NewCatalogProvider constructs a CatalogProvider backed by the provided registry.
func NewCatalogProvider(registry *Registry) *CatalogProvider {
	return &CatalogProvider{registry: registry}
}

// NewBoundedCatalogProvider constructs a CatalogProvider that keeps every
// advertised skill identity while fitting the rendered catalog within maxRunes.
func NewBoundedCatalogProvider(registry *Registry, maxRunes int) *CatalogProvider {
	return &CatalogProvider{registry: registry, maxRunes: max(maxRunes, 0)}
}

// PromptSection loads the workspace-scoped skills and returns their XML-like
// catalog representation.
func (cp *CatalogProvider) PromptSection(
	ctx context.Context,
	workspace *workspacepkg.ResolvedWorkspace,
) (string, error) {
	if cp == nil || cp.registry == nil {
		return "", nil
	}

	skills, err := cp.registry.ForWorkspace(ctx, workspace)
	if err != nil {
		return "", fmt.Errorf("skills: build catalog for workspace %q: %w", catalogWorkspaceLabel(workspace), err)
	}

	return cp.buildCatalog(skills), nil
}

// PromptStartupSection resolves the effective catalog for the concrete agent
// being started when the prompt assembler provides that identity.
func (cp *CatalogProvider) PromptAgentSection(
	ctx context.Context,
	agent compozyconfig.AgentDef,
	workspace *workspacepkg.ResolvedWorkspace,
) (string, error) {
	if cp == nil || cp.registry == nil {
		return "", nil
	}

	skills, err := cp.registry.ForAgentDef(ctx, workspace, agent)
	if err != nil {
		return "", fmt.Errorf("skills: build catalog for agent %q: %w", agent.Name, err)
	}
	return cp.buildCatalog(skills), nil
}

// PromptAgentSessionSection resolves activation gates against the concrete startup session.
func (cp *CatalogProvider) PromptAgentSessionSection(
	ctx context.Context,
	sessionID string,
	agent compozyconfig.AgentDef,
	workspace *workspacepkg.ResolvedWorkspace,
) (string, error) {
	if cp == nil || cp.registry == nil {
		return "", nil
	}

	skills, err := cp.registry.ForAgentDefSession(ctx, workspace, agent, sessionID)
	if err != nil {
		return "", fmt.Errorf("skills: build catalog for agent %q session %q: %w", agent.Name, sessionID, err)
	}
	return cp.buildCatalog(skills), nil
}

// PromptAgentSessionFilteredSection applies one session-resolved injection-only filter.
func (cp *CatalogProvider) PromptAgentSessionFilteredSection(
	ctx context.Context,
	sessionID string,
	agent compozyconfig.AgentDef,
	workspace *workspacepkg.ResolvedWorkspace,
	filter func(*Skill) bool,
) (string, error) {
	if cp == nil || cp.registry == nil {
		return "", nil
	}
	skills, err := cp.registry.ForAgentDefSession(ctx, workspace, agent, sessionID)
	if err != nil {
		return "", fmt.Errorf("skills: build filtered catalog for agent %q session %q: %w", agent.Name, sessionID, err)
	}
	return cp.buildCatalog(filterInjectedSkills(skills, filter)), nil
}

func (cp *CatalogProvider) buildCatalog(skills []*Skill) string {
	if cp == nil || cp.maxRunes <= 0 {
		return BuildCatalog(skills)
	}
	return BuildCatalogWithinBudget(skills, cp.maxRunes)
}

func filterInjectedSkills(skills []*Skill, filter func(*Skill) bool) []*Skill {
	if filter == nil {
		return skills
	}
	filtered := make([]*Skill, 0, len(skills))
	for _, skill := range skills {
		if skill != nil && filter(skill) {
			filtered = append(filtered, skill)
		}
	}
	return filtered
}

// BuildCatalog renders the XML-like available-skills block injected into agent
// system prompts.
func BuildCatalog(skills []*Skill) string {
	return buildCatalog(skills, "<available-skills>", "</available-skills>", catalogUsageInstructions, 0)
}

// BuildCatalogWithinBudget renders a complete catalog within maxRunes by
// shortening descriptions. It returns an empty string when every identity
// cannot fit without cutting the catalog structure.
func BuildCatalogWithinBudget(skills []*Skill, maxRunes int) string {
	return buildCatalog(
		skills,
		"<available-skills>",
		"</available-skills>",
		catalogUsageInstructions,
		maxRunes,
	)
}

// BuildCurrentCatalog renders the authoritative per-turn skills block injected
// ahead of live prompts.
func BuildCurrentCatalog(skills []*Skill) string {
	return buildCatalog(
		skills,
		currentCatalogOpen,
		currentCatalogClose,
		currentCatalogInstructions+"\n"+catalogUsageInstructions,
		0,
	)
}

// BuildCurrentCatalogWithinBudget renders the authoritative per-turn catalog
// without cutting tags or dropping individual skill identities.
func BuildCurrentCatalogWithinBudget(skills []*Skill, maxRunes int) string {
	return buildCatalog(
		skills,
		currentCatalogOpen,
		currentCatalogClose,
		currentCatalogInstructions+"\n"+catalogUsageInstructions,
		maxRunes,
	)
}

// BuildCurrentCatalogUnchanged renders the compact per-turn marker used when
// the catalog did not change.
func BuildCurrentCatalogUnchanged() string {
	return strings.Join([]string{
		currentCatalogOpen,
		"  <catalog-state unchanged=\"true\">" + currentCatalogUnchangedInstructions + "</catalog-state>",
		currentCatalogClose,
		"",
		ManagedSkillLoadingInstructions,
	}, "\n")
}

func buildCatalog(skills []*Skill, openTag string, closeTag string, instructions string, maxRunes int) string {
	entries := make([]catalogEntry, 0, len(skills))
	for _, skill := range skills {
		if skill == nil || !skill.Enabled || !skillIsActive(skill) {
			continue
		}

		name := strings.TrimSpace(skill.Meta.Name)
		if name == "" {
			continue
		}

		entries = append(entries, catalogEntry{
			name:        name,
			description: skill.Meta.Description,
		})
	}

	if len(entries) == 0 {
		return ""
	}

	slices.SortFunc(entries, func(left, right catalogEntry) int {
		return strings.Compare(left.name, right.name)
	})
	limit, size := catalogBudget(entries, openTag, closeTag, instructions, maxRunes)
	if limit < 0 {
		return ""
	}
	return renderCatalog(entries, openTag, closeTag, instructions, limit, size)
}

const (
	catalogRowStart = `  <skill name="`
	catalogRowBody  = `">`
	catalogRowEnd   = "</skill>\n"
)

func catalogBudget(entries []catalogEntry, openTag, closeTag, instructions string, maxRunes int) (int, int) {
	framing := len(entries)*len(catalogRowStart+catalogRowBody+catalogRowEnd) + 3
	size := framing + len(openTag) + len(closeTag) + len(instructions)
	// Byte counts bound rune counts, even when the visible prefix is entirely multibyte.
	for i := range entries {
		entry := &entries[i]
		entry.name = escapeCatalogAttr(entry.name)
		description := entry.description[:min(len(entry.description), catalogDescriptionLimit*utf8.UTFMax)]
		escaped := min(len(description), catalogDescriptionLimit)
		escaped += strings.Count(description, "&") * (len("&amp;") - 1)
		escaped += (strings.Count(description, "<") + strings.Count(description, ">")) * (len("&lt;") - 1)
		size += len(entry.name) + min(escaped, catalogDescriptionLimit*len("&amp;"))
	}
	if maxRunes <= 0 || size <= maxRunes {
		return catalogDescriptionLimit, size
	}
	framing += utf8.RuneCountInString(openTag) + utf8.RuneCountInString(closeTag)
	framing += utf8.RuneCountInString(instructions)
	return boundedCatalogBudget(entries, framing, maxRunes)
}

// Charge escaped runes when they become visible, including those that replace the ellipsis.
func boundedCatalogBudget(entries []catalogEntry, size, maxRunes int) (int, int) {
	var ending, escapes [catalogDescriptionLimit + 1]int
	for _, entry := range entries {
		size += utf8.RuneCountInString(entry.name)
		n := utf8.RuneCountInString(entry.description)
		ending[min(n, catalogDescriptionLimit)]++
		if !needsCatalogTextEscape(entry.description) {
			continue
		}
		position := 0
		for _, r := range entry.description {
			position++
			visibleAt := min(n, position+len(catalogEllipsis))
			if visibleAt > catalogDescriptionLimit {
				break
			}
			switch r {
			case '&':
				escapes[visibleAt] += len("&amp;") - 1
			case '<', '>':
				escapes[visibleAt] += len("&lt;") - 1
			}
		}
	}
	if size > maxRunes {
		return -1, 0
	}
	growing := len(entries) - ending[0]
	for limit := 1; limit <= catalogDescriptionLimit; limit++ {
		next := size + growing + escapes[limit]
		if next > maxRunes {
			return limit - 1, size
		}
		size = next
		growing -= ending[limit]
	}
	return catalogDescriptionLimit, size
}

type catalogEntry struct {
	name        string
	description string
}

func renderCatalog(
	entries []catalogEntry,
	openTag string,
	closeTag string,
	instructions string,
	descriptionLimit, size int,
) string {
	var builder strings.Builder
	builder.Grow(size)
	builder.WriteString(openTag)
	builder.WriteString("\n")
	for _, entry := range entries {
		builder.WriteString(catalogRowStart)
		builder.WriteString(entry.name)
		builder.WriteString(catalogRowBody)
		builder.WriteString(escapeCatalogText(truncateCatalogDescriptionToLimit(entry.description, descriptionLimit)))
		builder.WriteString(catalogRowEnd)
	}
	builder.WriteString(closeTag)
	builder.WriteString("\n\n")
	builder.WriteString(instructions)

	return builder.String()
}

func truncateCatalogDescriptionToLimit(description string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(description) <= limit || utf8.RuneCountInString(description) <= limit {
		return description
	}

	if limit <= len(catalogEllipsis) {
		return catalogEllipsis[:limit]
	}
	truncationLimit := limit - len(catalogEllipsis)
	runeCount := 0
	for idx := range description {
		if runeCount == truncationLimit {
			return description[:idx] + catalogEllipsis
		}
		runeCount++
	}

	return description
}

func escapeCatalogText(value string) string {
	if !needsCatalogTextEscape(value) {
		return value
	}
	return catalogTextReplacer.Replace(value)
}

func needsCatalogTextEscape(value string) bool {
	return strings.IndexByte(value, '&') >= 0 ||
		strings.IndexByte(value, '<') >= 0 ||
		strings.IndexByte(value, '>') >= 0
}

func escapeCatalogAttr(value string) string {
	return catalogAttrReplacer.Replace(value)
}

func catalogWorkspaceLabel(workspace *workspacepkg.ResolvedWorkspace) string {
	if workspace == nil {
		return "<global>"
	}
	if name := strings.TrimSpace(workspace.Name); name != "" {
		return name
	}
	if root := strings.TrimSpace(workspace.RootDir); root != "" {
		return root
	}
	if id := strings.TrimSpace(workspace.ID); id != "" {
		return id
	}
	return "<global>"
}
