package cli

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/retired"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/tools/builtin"
)

// Native toolsets belong to the binary. Extension toolsets require a live registry.
func agentToolsetDiagnostics(
	name string,
	ids []string,
	label func(string) string,
) ([]contract.AgentDiagnosticPayload, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	catalog, err := builtin.ToolsetCatalog()
	if err != nil {
		return nil, fmt.Errorf("cli: load native toolsets: %w", err)
	}
	var results []contract.AgentDiagnosticPayload
	for i, raw := range ids {
		id := strings.TrimSpace(raw)
		if !strings.HasPrefix(id, "compozy__") {
			continue
		}
		if _, ok := catalog.Get(toolspkg.ToolsetID(id)); ok {
			continue
		}
		if _, ok := retired.Lookup(retired.Toolset, id); ok {
			continue
		}
		results = append(results, contract.AgentDiagnosticPayload{
			Path:      fmt.Sprintf("toolsets[%d]", i),
			ErrorKind: string(toolspkg.ReasonToolsetUnknown),
			Message: fmt.Sprintf(
				label("Agent %q names an unknown toolset %q. Check the IDs with compozy toolsets list."),
				name,
				id,
			),
		})
	}
	return results, nil
}

func renderAgentDiagnostics(items []contract.AgentDiagnosticPayload, format OutputFormat) string {
	if len(items) == 0 {
		return ""
	}
	rows := make([][]string, 0, len(items))
	for _, item := range items {
		rows = append(rows, []string{item.Path, item.ErrorKind, item.Message})
	}
	if format == OutputToon {
		return renderToonArray("diagnostics", []string{cliPathKey, "error_kind", clientMessageKey}, rows)
	}
	return renderHumanTable("Diagnostics", []string{"Path", cliCodeValue, "Message"}, rows)
}
