package swarm

import (
	"embed"
	"sync"
	"time"

	"github.com/compozy/compozy/sdk/go/panel"
)

//go:embed messages/swarm/*.json
var panelFiles embed.FS

var panelCatalog = sync.OnceValue(func() *panel.Messages {
	return panel.MustLoadMessages(panelFiles)
})

const (
	paramCount  = "count"
	paramMember = "member"
)

type panelLanguage string

func (l panelLanguage) text(key string) string {
	return panelCatalog().Text(string(l), key)
}

func (l panelLanguage) format(key string, values map[string]any) string {
	return panelCatalog().Format(string(l), key, values)
}

func (l panelLanguage) tokens(count int64) string {
	key := "swarm_tokens"
	if count == 1 {
		key = "swarm_token"
	}
	return l.format(key, map[string]any{paramCount: count})
}

// dateTime is for a reader without a clock of its own, such as the text of a headless read.
func (l panelLanguage) dateTime(at time.Time) string {
	layout := "2006-01-02 15:04 UTC"
	if l == "pt-BR" {
		layout = "02/01/2006 15:04 UTC"
	}
	return at.UTC().Format(layout)
}
