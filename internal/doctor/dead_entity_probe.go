package doctor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const deadEntityProbeIDPrefix = "runtime.dead_entities."

// DeadEntitySource is the read-only durable reliability surface required by doctor.
type DeadEntitySource interface {
	List(ctx context.Context, workspaceID string) ([]store.DeadEntity, error)
}

// DeadEntityWorkspaceSource lists the workspace authorities doctor must inspect.
type DeadEntityWorkspaceSource interface {
	List(context.Context) ([]workspacepkg.Workspace, error)
}

// DeadEntityProbe projects one runtime family without mutating its recovery state.
type DeadEntityProbe struct {
	Source     DeadEntitySource
	Workspaces DeadEntityWorkspaceSource
	Kind       store.DeadEntityKind
}

var _ Probe = (*DeadEntityProbe)(nil)

func (p *DeadEntityProbe) ID() string {
	spec, ok := deadEntityDiagnosticSpec(p.Kind)
	if !ok {
		return deadEntityProbeIDPrefix + "invalid"
	}
	return deadEntityProbeIDPrefix + spec.id
}

func (p *DeadEntityProbe) Category() string {
	spec, ok := deadEntityDiagnosticSpec(p.Kind)
	if !ok {
		return ""
	}
	return spec.category
}

func (p *DeadEntityProbe) Run(
	ctx context.Context,
	_ *ProbeEnv,
) ([]contract.DiagnosticItem, error) {
	if p == nil || p.Source == nil {
		return nil, errors.New("doctor: dead-entity source is required")
	}
	if p.Workspaces == nil {
		return nil, errors.New("doctor: dead-entity workspace source is required")
	}
	spec, ok := deadEntityDiagnosticSpec(p.Kind)
	if !ok {
		return nil, fmt.Errorf("doctor: unsupported dead-entity kind %q", p.Kind)
	}
	workspaces, err := p.Workspaces.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("doctor: list dead-entity workspaces: %w", err)
	}
	slices.SortFunc(workspaces, func(left, right workspacepkg.Workspace) int {
		return cmp.Compare(left.ID, right.ID)
	})

	items := make([]contract.DiagnosticItem, 0)
	for _, workspace := range workspaces {
		entities, err := p.Source.List(ctx, workspace.ID)
		if err != nil {
			return nil, fmt.Errorf("doctor: list dead entities for workspace %q: %w", workspace.ID, err)
		}
		for _, entity := range entities {
			if entity.Kind != p.Kind {
				continue
			}
			items = append(items, deadEntityDiagnosticItem(spec, workspace, entity))
		}
	}
	return items, nil
}

type deadEntitySpec struct {
	id       string
	category string
	code     string
	title    string
}

func deadEntityDiagnosticSpec(kind store.DeadEntityKind) (deadEntitySpec, bool) {
	switch kind {
	case store.DeadEntityKindMCPSidecar:
		return deadEntitySpec{
			id:       "mcp",
			category: contract.CategoryMCP,
			code:     contract.CodeMCPServerUnavailable,
			title:    "MCP server is marked dead",
		}, true
	case store.DeadEntityKindExtension:
		return deadEntitySpec{
			id:       "extension",
			category: contract.CategoryExtension,
			code:     contract.CodeExtensionRuntimeUnavailable,
			title:    "Extension runtime is marked dead",
		}, true
	default:
		return deadEntitySpec{}, false
	}
}

func deadEntityDiagnosticItem(
	spec deadEntitySpec,
	workspace workspacepkg.Workspace,
	entity store.DeadEntity,
) contract.DiagnosticItem {
	markedAt := ""
	if !entity.MarkedAt.IsZero() {
		markedAt = entity.MarkedAt.UTC().Format(time.RFC3339Nano)
	}
	diagnosticID := "doctor.dead_entity." + spec.id + "." +
		diagnosticIDPart(entity.ProfileID) + "." + diagnosticIDPart(workspace.ID) + "." +
		diagnosticIDPart(entity.EntityID)
	return diagnostics.NewItem(diagnostics.ItemSpec{
		ID:       diagnosticID,
		Code:     spec.code,
		Category: spec.category,
		Title:    spec.title,
		Message: "Compozy is suppressing ordinary attempts and will admit a bounded recovery probe " +
			"when the retry window opens.",
		Severity:      contract.SeverityError,
		DataFreshness: contract.FreshnessLive,
	},
		diagnostics.WithEvidence(map[string]any{
			evidenceWorkspaceID: strings.TrimSpace(workspace.ID),
			"workspace_name":    strings.TrimSpace(workspace.Name),
			"profile_id":        strings.TrimSpace(entity.ProfileID),
			"kind":              entity.Kind,
			"entity_id":         strings.TrimSpace(entity.EntityID),
			"reason":            strings.TrimSpace(entity.Reason),
			"marked_at":         markedAt,
		}),
	)
}

func diagnosticIDPart(value string) string {
	var builder strings.Builder
	separatorPending := false
	for _, char := range strings.ToLower(strings.TrimSpace(value)) {
		switch {
		case unicode.IsLetter(char), unicode.IsDigit(char):
			if separatorPending && builder.Len() > 0 {
				builder.WriteByte('-')
			}
			builder.WriteRune(char)
			separatorPending = false
		case builder.Len() > 0:
			separatorPending = true
		}
	}
	return builder.String()
}
