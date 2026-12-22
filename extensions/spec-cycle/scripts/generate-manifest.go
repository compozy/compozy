//go:build ignore

package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	speccycle "github.com/compozy/compozy/extensions/spec-cycle"
)

func main() {
	check := flag.Bool("check", false, "Check the manifest without writing it")
	flag.Parse()
	if err := generate(*check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// toolDisplayTitles names each tool for catalogs such as the marketplace pages.
var toolDisplayTitles = map[string]string{
	"render_overview": "Render spec overview",
	"attach":          "Attach spec folder",
	"panel_read":      "Read Spec Cycle panel",
}

func generate(check bool) error {
	definition, err := speccycle.Describe()
	if err != nil {
		return err
	}
	tools := make(map[string]any, len(definition.Tools))
	for i := range definition.Tools {
		tool := &definition.Tools[i]
		title, ok := toolDisplayTitles[tool.Handler]
		if !ok {
			return fmt.Errorf("tool %q has no display title", tool.Handler)
		}
		tools[tool.Handler] = map[string]any{
			"description":      tool.Description,
			"display_title":    title,
			"handler":          tool.Handler,
			"read_only":        tool.ReadOnly,
			"risk":             tool.Risk,
			"concurrency_safe": tool.Handler != "render_overview",
			"visibility":       "model",
			"input_schema":     tool.InputSchema,
			"backend":          map[string]any{"kind": "extension_host", "handler": tool.Handler},
		}
	}
	manifest := map[string]any{
		"extension": map[string]any{
			"name": definition.Name, "version": definition.Version, "description": definition.Description,
			"min_compozy_version": definition.SDK.MinCompozyVersion,
		},
		"capabilities": map[string]any{"provides": definition.Provides},
		"permissions":  map[string]any{"requires": definition.Permissions},
		"resources": map[string]any{
			"skills": definition.Resources.Skills, "agents": definition.Resources.Agents, "tools": tools,
			"session_panels": definition.Resources.SessionPanels,
		},
		"subprocess": definition.Subprocess,
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if check {
		current, err := os.ReadFile("extension.json")
		if err != nil {
			return err
		}
		var expectedJSON, currentJSON bytes.Buffer
		if err := json.Compact(&expectedJSON, encoded); err != nil {
			return err
		}
		if err := json.Compact(&currentJSON, current); err != nil {
			return err
		}
		if !bytes.Equal(expectedJSON.Bytes(), currentJSON.Bytes()) {
			return fmt.Errorf("spec-cycle: extension.json is stale; run go generate ./extensions/spec-cycle")
		}
		return nil
	}
	return os.WriteFile("extension.json", append(encoded, '\n'), 0o644)
}
