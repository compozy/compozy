package cli

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/store"
	"github.com/spf13/cobra"
)

// configWorksOffline reports a failure to ask the daemon about the workspace and the profile. The
// config commands work on files, so they continue: they are the way to repair this state.
func configWorksOffline(err error) bool {
	if _, ok := errors.AsType[*configNotLoadedError](err); ok {
		return true
	}
	return isDaemonUnavailableTransportError(err)
}

// offlineConfigWorkspace uses a folder instead of a workspace registration. An ID or a name needs the
// daemon, so the original failure stays. The current folder counts only when it has its own config.
func offlineConfigWorkspace(deps commandDeps, raw string, cause error) (root string, resolved bool, err error) {
	cwd, err := currentWorkingDirectory(deps)
	if err != nil {
		return "", false, err
	}
	if explicit := cmp.Or(strings.TrimSpace(raw), strings.TrimSpace(deps.getenv(workspaceEnvName))); explicit != "" {
		if !filepath.IsAbs(explicit) {
			explicit = filepath.Join(cwd, explicit)
		}
		if info, statErr := os.Stat(explicit); statErr != nil || !info.IsDir() {
			return "", false, cause
		}
		deps.noteConfigOffline()
		return filepath.Clean(explicit), true, nil
	}
	deps.noteConfigOffline()
	homePaths, err := deps.resolveHome()
	if err != nil {
		return "", false, err
	}
	overlay := filepath.Join(cwd, compozyconfig.DirName, compozyconfig.ConfigName)
	if info, statErr := os.Stat(overlay); statErr != nil || info.IsDir() || overlay == homePaths.ConfigFile {
		return "", false, nil
	}
	return cwd, true, nil
}

// Explicit default access also allows repairs when the catalog cannot open.
func offlineConfigProfile(cmd *cobra.Command, deps commandDeps) (string, error) {
	flag, err := requestedProfileName(cmd)
	if err != nil {
		return "", err
	}
	requested := cmp.Or(strings.TrimSpace(flag), strings.TrimSpace(deps.getenv(profileEnvName)))
	deps.noteConfigOffline()
	if requested == configDefaultKey {
		return requested, nil
	}
	paths, err := deps.resolveHome()
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(paths.DatabaseFile); errors.Is(err, os.ErrNotExist) {
		if requested == "" {
			return configDefaultKey, nil
		}
		return "", newProfileSelectionError(
			"profile_unavailable",
			"profile client is unavailable",
			"start the daemon and retry",
		)
	} else if err != nil {
		return "", err
	}
	db, err := store.OpenSQLiteReadPool(cmd.Context(), paths.DatabaseFile)
	if err != nil {
		return "", err
	}
	selection, readErr := profilepkg.ResolveOffline(cmd.Context(), db, requested)
	if err := errors.Join(readErr, db.Close()); err != nil {
		return "", err
	}
	return selection.Profile.Name, nil
}

func configOfflineNoteOutput(cmd *cobra.Command) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			const note = "note: no daemon answers. This command reads local files and the saved profile selection."
			cmd.PrintErrln(commandLabel(cmd, note))
		})
	}
}

func (d commandDeps) noteConfigOffline() {
	if d.configOfflineNote != nil {
		d.configOfflineNote()
	}
}
