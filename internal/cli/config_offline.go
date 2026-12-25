package cli

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	compozyconfig "github.com/compozy/compozy/internal/config"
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

// offlineConfigProfile keeps the default profile. Only the daemon knows whether another profile exists.
func offlineConfigProfile(cmd *cobra.Command, deps commandDeps) (string, error) {
	flag, err := requestedProfileName(cmd)
	if err != nil {
		return "", err
	}
	requested := cmp.Or(strings.TrimSpace(flag), strings.TrimSpace(deps.getenv(profileEnvName)))
	if requested != "" && requested != configDefaultKey {
		return "", newProfileSelectionError(
			"profile_unavailable", "profile client is unavailable", "start the daemon and retry",
		)
	}
	deps.noteConfigOffline()
	return configDefaultKey, nil
}

func configOfflineNoteOutput(cmd *cobra.Command) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			const note = "note: no daemon answers, so this command uses the current folder and the default profile."
			cmd.PrintErrln(commandLabel(cmd, note))
		})
	}
}

func (d commandDeps) noteConfigOffline() {
	if d.configOfflineNote != nil {
		d.configOfflineNote()
	}
}
