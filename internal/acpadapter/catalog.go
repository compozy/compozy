// Package acpadapter installs, selects, and updates the ACP adapters that
// CompozyOS launches for its built-in providers.
package acpadapter

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/Masterminds/semver/v3"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

// Each baseline is the exact dependency tree that this release was tested with.
// scripts/update-acp-adapter-baselines.sh owns these files.
//
//go:embed baselines
var baselineFiles embed.FS

// Adapter identifies one npm package that CompozyOS installs and launches itself.
type Adapter struct {
	// ID is the package name without its scope. It names the install directory.
	ID       string
	Package  string
	Baseline string
	// The bridges run the CLI that the user installed. Their optional packages
	// hold a second copy of that CLI, which no start uses.
	omitOptional bool
	args         []string
	integrity    string
	manifest     []byte
	lockfile     []byte
}

type catalog struct {
	adapters map[string]Adapter
	commands map[string]Adapter
}

var loadCatalog = sync.OnceValues(func() (catalog, error) {
	c := catalog{adapters: make(map[string]Adapter), commands: make(map[string]Adapter)}
	for name, provider := range compozyconfig.BuiltinProviders() {
		parsed, err := compozyconfig.ParseLaunchCommand(provider.Command)
		if err != nil || parsed.Executable != NPXExecutable || len(parsed.Args) < 2 {
			continue
		}
		pkg, tag, _ := cutVersion(parsed.Args[1])
		if parsed.Args[0] != "-y" || tag != "latest" {
			continue
		}
		adapter, err := loadAdapter(pkg)
		if err != nil {
			return catalog{}, fmt.Errorf("acpadapter: baseline for provider %q: %w", name, err)
		}
		adapter.args = slices.Clone(parsed.Args[2:])
		c.adapters[adapter.ID] = adapter
		c.commands[commandKey(parsed.Args)] = adapter
	}
	return c, nil
})

func commandKey(args []string) string { return strings.Join(args, "\x00") }

func cutVersion(spec string) (name, version string, found bool) {
	if i := strings.LastIndex(spec, "@"); i > 0 {
		return spec[:i], spec[i+1:], true
	}
	return spec, "", false
}

type lockedPackage struct {
	Version   string `json:"version"`
	Integrity string `json:"integrity"`
}

func readLockedPackage(lockfile []byte, pkg string) (lockedPackage, error) {
	var lock struct {
		Packages map[string]lockedPackage `json:"packages"`
	}
	if err := json.Unmarshal(lockfile, &lock); err != nil {
		return lockedPackage{}, err
	}
	locked := lock.Packages["node_modules/"+pkg]
	if locked.Version == "" || locked.Integrity == "" {
		return lockedPackage{}, errors.New("the lockfile has no verified adapter package")
	}
	return locked, nil
}

func loadAdapter(pkg string) (Adapter, error) {
	adapter := Adapter{ID: path.Base(pkg), Package: pkg, omitOptional: strings.HasPrefix(pkg, "@agentclientprotocol/")}
	var err error
	if adapter.manifest, err = baselineFiles.ReadFile(path.Join("baselines", adapter.ID, manifestFile)); err != nil {
		return Adapter{}, err
	}
	if adapter.lockfile, err = baselineFiles.ReadFile(path.Join("baselines", adapter.ID, lockFile)); err != nil {
		return Adapter{}, err
	}
	locked, err := readLockedPackage(adapter.lockfile, pkg)
	if err != nil {
		return Adapter{}, err
	}
	if _, err := semver.StrictNewVersion(locked.Version); err != nil {
		return Adapter{}, fmt.Errorf("baseline version %q: %w", locked.Version, err)
	}
	adapter.Baseline, adapter.integrity = locked.Version, locked.Integrity
	return adapter, nil
}

// Adapters returns the managed adapters in a stable order.
func Adapters() ([]Adapter, error) {
	c, err := loadCatalog()
	if err != nil {
		return nil, err
	}
	return slices.SortedFunc(
		maps.Values(c.adapters),
		func(a, b Adapter) int { return strings.Compare(a.ID, b.ID) },
	), nil
}

const (
	// NPXExecutable identifies the bare runner in managed adapter commands.
	NPXExecutable = "npx"
	// WrapperFlag opts a setup executable into managed adapter selection.
	WrapperFlag = "--compozy-acp"
)

// Match keeps the configured wrapper and manages only an exact built-in command.
func Match(command string) (Adapter, []string, bool) {
	parsed, err := compozyconfig.ParseLaunchCommand(command)
	if err != nil {
		return Adapter{}, nil, false
	}
	return MatchLaunch(parsed)
}

// MatchLaunch shares one selection rule between provider status and local launches.
func MatchLaunch(parsed compozyconfig.LaunchCommand) (Adapter, []string, bool) {
	args := parsed.Args
	if parsed.Executable != NPXExecutable {
		if len(args) < 2 || args[0] != WrapperFlag || args[1] != NPXExecutable {
			return Adapter{}, nil, false
		}
		args = args[2:]
	}
	if slices.ContainsFunc(parsed.Environment, selectsPackage) {
		return Adapter{}, nil, false
	}
	c, err := loadCatalog()
	if err != nil {
		return Adapter{}, nil, false
	}
	adapter, ok := c.commands[commandKey(args)]
	if !ok {
		return Adapter{}, nil, false
	}
	return adapter, slices.Clone(args[2:]), true
}

// selectsPackage reports an assignment that can change the package or the runtime
// that npx selects. Other assignments only configure the adapter, such as an account.
func selectsPackage(assignment string) bool {
	name, _, _ := strings.Cut(assignment, "=")
	name = strings.ToUpper(name)
	switch name {
	case "NODE_OPTIONS", "NODE_PATH", "PATH", "HOME", "USERPROFILE", "APPDATA":
		return true
	}
	return strings.HasPrefix(name, "NPM_CONFIG_") || strings.HasPrefix(name, "XDG_")
}
