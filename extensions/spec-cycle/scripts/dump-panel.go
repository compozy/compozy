//go:build ignore

// dump-panel builds the spec-cycle panel tree for each sample run state and writes the trees as
// one JSON object keyed by state. Web fixtures and stories read this file, so they show the tree
// that the Go producer draws. Run it from extensions/spec-cycle:
//
//	go run ./scripts/dump-panel.go -out ../../web/src/systems/session-panels/mocks/panel-spec-cycle-states.json
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"

	speccycle "github.com/compozy/compozy/extensions/spec-cycle"
)

const sampleDir = "testdata/panel-sample"

func main() {
	out := flag.String("out", "", "Path of the JSON file to write")
	flag.Parse()
	if err := dump(context.Background(), *out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func dump(ctx context.Context, out string) error {
	if out == "" {
		return fmt.Errorf("set -out to the JSON file to write")
	}
	runs, err := filepath.Glob(filepath.Join(sampleDir, "states", "*.run.md"))
	if err != nil {
		return err
	}
	trees := make(map[string]contracts.Panel, len(runs))
	for _, run := range runs {
		state := strings.TrimSuffix(filepath.Base(run), ".run.md")
		tree, err := render(ctx, state, run)
		if err != nil {
			return fmt.Errorf("state %s: %w", state, err)
		}
		trees[state] = tree
	}
	data, err := json.MarshalIndent(trees, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(out, append(data, '\n'), 0o600)
}

// render copies the sample spec folder into a temporary workspace, adds the run checkpoint of
// one state and draws the panel tree from the recorded facts of that state.
func render(ctx context.Context, state, run string) (contracts.Panel, error) {
	root, err := os.MkdirTemp("", "spec-cycle-panel-")
	if err != nil {
		return contracts.Panel{}, err
	}
	defer os.RemoveAll(root)
	specDir := filepath.Join(root, ".compozy", "tasks", "billing-export")
	if err := os.CopyFS(specDir, os.DirFS(filepath.Join(sampleDir, "billing-export"))); err != nil {
		return contracts.Panel{}, err
	}
	// A state can replace the reviewer findings, for example while blockers are still open.
	if review := filepath.Join(sampleDir, "states", state+".review"); isDir(review) {
		reviewDir := filepath.Join(specDir, "review")
		if err := os.RemoveAll(reviewDir); err != nil {
			return contracts.Panel{}, err
		}
		if err := os.CopyFS(reviewDir, os.DirFS(review)); err != nil {
			return contracts.Panel{}, err
		}
	}
	checkpoint, err := os.ReadFile(run)
	if err != nil {
		return contracts.Panel{}, err
	}
	if err := os.WriteFile(filepath.Join(specDir, "_run.md"), checkpoint, 0o600); err != nil {
		return contracts.Panel{}, err
	}
	raw, err := os.ReadFile(filepath.Join(sampleDir, "states", state+".facts.json"))
	if err != nil {
		return contracts.Panel{}, err
	}
	facts := speccycle.OfflineFacts{ReadAt: time.Date(2026, time.December, 10, 18, 9, 0, 0, time.UTC)}
	if err := json.Unmarshal(raw, &facts); err != nil {
		return contracts.Panel{}, err
	}
	return speccycle.RenderPanelOffline(ctx, root, specDir, facts)
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
