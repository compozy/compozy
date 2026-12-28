package speccycle

import (
	"embed"
	"github.com/compozy/compozy/sdk/go/panel"
	"io/fs"
	"sync"
)

//go:generate go run ./scripts/generate-manifest.go
//go:generate bunx oxfmt extension.json
//go:embed extension.json agents skills
var bundledFS embed.FS

// FS returns the embedded spec-cycle extension payload.
func FS() fs.FS {
	return bundledFS
}

//go:embed messages/spec_overview/*.json
var overviewFiles embed.FS

var overviewCatalog = sync.OnceValue(func() *panel.Messages { return panel.MustLoadMessages(overviewFiles) })
