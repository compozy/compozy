package speccycle

import (
	"embed"
	"io/fs"
)

//go:generate go run ./scripts/generate-manifest.go
//go:generate bunx oxfmt extension.json
//go:embed extension.json agents skills
var bundledFS embed.FS

// FS returns the embedded spec-cycle extension payload.
func FS() fs.FS {
	return bundledFS
}
