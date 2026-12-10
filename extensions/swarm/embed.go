package swarm

import (
	"embed"
	"io/fs"

	"github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
)

const Name = "swarm"

//go:generate go run ./scripts/generate-manifest.go
//go:generate bunx oxfmt extension.json
//go:embed extension.json agents skills
var bundledFS embed.FS

func FS() fs.FS { return bundledFS }

func EnsureManagedInstall(paths config.HomePaths, registry *extensionpkg.Registry) error {
	return extensionpkg.InstallBundledExtension(paths, registry, extensionpkg.BundledInstallSpec{
		Name: Name, FS: FS(),
	})
}
