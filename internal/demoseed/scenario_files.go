package demoseed

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed captures/pix-baseline.png
var pixBaseline string

//go:embed captures/pix-revised.png
var pixRevised string

// projectFile is a seed-owned file used by the demo agents.
type projectFile struct{ workspaceKey, path, content string }

func projectFiles() []projectFile {
	return []projectFile{
		{workspaceKeyCheckout, "captures/pix-baseline.png", pixBaseline},
		{workspaceKeyCheckout, "captures/pix-revised.png", pixRevised},
		{
			workspaceKeyLaunch,
			riskAlertsFeed,
			`{"items":[{"key":"mx-disputes-1800","title":"Mexico dispute rate 0.21%",` +
				`"summary":"18:00-22:00 window, below the 0.40% launch threshold"}]}` + "\n",
		},
		{workspaceKeyPlatform, settlementLogFeed, `{"items":[{"key":"sig:queue-handoff-timeout",` +
			`"title":"settlement queue handoff timeout","summary":"7 since the cutover started"}]}` + "\n"},
		{workspaceKeyRisk, riskAlertsFeed, `{"items":[{"key":"br-disputes-0800","title":"Brazil dispute rate 0.33%",` +
			`"summary":"08:00-12:00 window, below the 0.40% launch threshold"}]}` + "\n"},
		{workspaceKeyRisk, settlementLogFeed, `{"items":[{"key":"sig:model-store-timeout",` +
			`"title":"dispute model store timeout","summary":"2 since the last export"}]}` + "\n"},
	}
}

// projectFilePaths lists the files the seed writes in one project.
func projectFilePaths(workspaceKey string) []string {
	paths := []string{}
	for _, file := range projectFiles() {
		if file.workspaceKey == workspaceKey {
			paths = append(paths, file.path)
		}
	}
	return paths
}

func writeProjectFiles(state *scenario) error {
	for _, file := range projectFiles() {
		record, err := state.recordFor(file.workspaceKey)
		if err != nil {
			return err
		}
		path := filepath.Join(record.RootDir, filepath.FromSlash(file.path))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fmt.Errorf("demo seed: create project folder: %w", err)
		}
		if err := os.WriteFile(path, []byte(file.content), 0o600); err != nil {
			return fmt.Errorf("demo seed: write project file %q: %w", file.path, err)
		}
	}
	return nil
}
