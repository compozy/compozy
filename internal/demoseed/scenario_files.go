package demoseed

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
)

//go:embed captures/pix-baseline.png
var pixBaseline string

//go:embed captures/pix-revised.png
var pixRevised string

//go:embed captures/pix-route-incident.png
var routeIncident string

//go:embed captures/pix-route-replay.png
var routeReplay string

//go:embed captures/pix-ledger.png
var ledgerCapture string

//go:embed captures/pix-gates.png
var gateCapture string

//go:embed evidence/route-windows.csv
var routeWindows string

//go:embed evidence/ledger-exceptions.csv
var ledgerExceptions string

//go:embed evidence/replay-cohorts.csv
var replayCohorts string

//go:embed evidence/decision-ready.mjs
var pixDecisionScript string

//go:embed evidence/replay-pix.mjs
var pixReplayScript string

//go:embed evidence/rollout-gates.csv
var rolloutGates string

// projectFile is a seed-owned file used by the demo agents.
type projectFile struct{ workspaceKey, path, content string }

func projectFiles() []projectFile {
	return []projectFile{
		{workspaceKeyCheckout, "captures/pix-baseline.png", pixBaseline},
		{workspaceKeyCheckout, "captures/pix-revised.png", pixRevised},
		{workspaceKeyCheckout, "captures/pix-route-incident.png", routeIncident},
		{workspaceKeyCheckout, "captures/pix-route-replay.png", routeReplay},
		{workspaceKeyCheckout, "captures/pix-ledger.png", ledgerCapture},
		{workspaceKeyCheckout, "captures/pix-gates.png", gateCapture},
		{workspaceKeyCheckout, "evidence/route-windows.csv", routeWindows},
		{workspaceKeyCheckout, "evidence/ledger-exceptions.csv", ledgerExceptions},
		{workspaceKeyCheckout, "evidence/replay-cohorts.csv", replayCohorts},
		{workspaceKeyCheckout, "evidence/rollout-gates.csv", rolloutGates},
		{workspaceKeyCheckout, "evidence/replay-pix.mjs", pixReplayScript},
		{workspaceKeyCheckout, "evidence/decision-ready.mjs", pixDecisionScript},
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

// finishProjectFiles commits each project's files and ownership marker together.
func finishProjectFiles(ctx context.Context, dir, key string) (err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("demo seed: open project directory: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	var created []string
	defer func() {
		if err != nil && !errors.Is(err, fileutil.ErrPublishedNotDurable) {
			for _, path := range created {
				err = errors.Join(err, root.Remove(path))
			}
		}
	}()
	for _, file := range projectFiles() {
		if file.workspaceKey != key {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.FromSlash(file.path)
		if err := root.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fmt.Errorf("demo seed: create project folder: %w", err)
		}
		dst, err := root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return fmt.Errorf("demo seed: create project file %q: %w", path, err)
		}
		created = append(created, path)
		_, writeErr := dst.WriteString(file.content)
		if err := errors.Join(writeErr, dst.Close()); err != nil {
			return fmt.Errorf("demo seed: write project file %q: %w", path, err)
		}
	}
	return writeSeedMarker(dir, key)
}
