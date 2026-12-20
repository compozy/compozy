package speccycle

import (
	"embed"
	"sync"

	"github.com/compozy/compozy/sdk/go/panel"
)

//go:embed messages/spec_cycle/*.json
var panelFiles embed.FS

var panelCatalog = sync.OnceValue(func() *panel.Messages {
	return panel.MustLoadMessages(panelFiles)
})

const (
	paramCount  = "count"
	paramNumber = "number"
	paramTotal  = "total"
	paramPart   = "part"
)

type panelLanguage string

func (l panelLanguage) text(key string) string {
	return panelCatalog().Text(string(l), key)
}

func (l panelLanguage) format(key string, values map[string]any) string {
	return panelCatalog().Format(string(l), key, values)
}

func (l panelLanguage) plural(key string, count int) string {
	if count == 1 {
		return key + "_one"
	}
	return key
}

func (l panelLanguage) partialLabel(item string) string {
	switch item {
	case "Spec attachment":
		return l.text("spec_cycle_spec_attachment")
	case "Build plan":
		return l.text("spec_cycle_build_plan")
	case integrationHistoryLabel:
		return l.text("spec_cycle_integration_history_label")
	case "Run ownership":
		return l.text("spec_cycle_run_owner")
	case "Run ownership changed":
		return l.text("spec_cycle_run_owner_changed")
	case "Run checkpoint":
		return l.text("spec_cycle_run_checkpoint")
	case "Reviewer findings":
		return l.text("spec_cycle_reviewer_findings")
	case "Session activity":
		return l.text("spec_cycle_session_activity")
	default:
		return item
	}
}

func (l panelLanguage) findingLabel(disposition string) string {
	switch disposition {
	case findingOpen:
		return l.text("spec_cycle_finding_open")
	case findingSentBack:
		return l.text("spec_cycle_finding_sent_back")
	case findingVerified:
		return l.text("spec_cycle_finding_verified")
	case findingFixed:
		return l.text("spec_cycle_finding_fixed")
	default:
		return disposition
	}
}
