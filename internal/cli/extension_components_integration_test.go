//go:build integration && !windows

package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/testutil/e2e"
)

const previewProps = `{"title":"Preview from file"}`

func TestCLIExtensionComponents(t *testing.T) {
	t.Parallel()
	t.Run("Should list a fixture and preview its block from a props file", func(t *testing.T) {
		t.Parallel()
		h := e2e.StartTranscriptComponentHarness(t)
		var list contract.ExtensionComponentsResponse
		if err := h.CLI.RunJSON(
			t.Context(),
			&list,
			"extension",
			"components",
			e2e.TranscriptFixtureName,
			"--json",
		); err != nil {
			t.Fatal(err)
		}
		if len(list.Components) != 1 {
			t.Fatalf("component list = %+v", list)
		}
		item := list.Components[0]
		if item.ID != e2e.TranscriptFixtureID || item.Extension != e2e.TranscriptFixtureName ||
			item.OpenUIName != "Ext_Fixture_IssueCard" || item.Title != "Fixture issue" ||
			item.Description != "An issue preview with a title" || item.Live || item.Status != contract.ExtensionComponentOK ||
			!slices.Equal(
				item.Tools,
				[]string{"ext__fixture__get_issue"},
			) || !slices.Equal(item.Args, []string{"id", "title", "status", "assignee"}) {
			t.Fatalf("component list item = %+v", item)
		}

		path := filepath.Join(t.TempDir(), "props.json")
		if err := os.WriteFile(path, []byte(previewProps), 0o600); err != nil {
			t.Fatal(err)
		}
		var preview contract.RenderExtensionComponentResponse
		if err := h.CLI.RunJSON(t.Context(), &preview,
			"extension", "component", "render", e2e.TranscriptFixtureID, "--props", "@"+path, "--json"); err != nil {
			t.Fatal(err)
		}
		if preview.Component != item.ID || !strings.Contains(string(preview.Block.Root.Props), "Preview from file") {
			t.Fatalf("component preview = %+v", preview)
		}
	})

	t.Run("Should return stable component errors with exit code one", func(t *testing.T) {
		t.Parallel()
		h := e2e.StartTranscriptComponentHarness(t)
		requireComponentCLIError(t, h, e2e.TranscriptFixtureID, `{"title":42}`,
			"component_props_invalid: /title: expected string, got number")
		requireComponentCLIError(t, h, "ext.fixture.unknown", previewProps, "component_unknown")

		if _, err := h.SetExtensionEnablement(t.Context(), e2e.TranscriptFixtureName, "default", false); err != nil {
			t.Fatal(err)
		}
		requireComponentCLIError(t, h, e2e.TranscriptFixtureID, previewProps, "component_extension_inactive")
	})
}

func requireComponentCLIError(t *testing.T, h *e2e.RuntimeHarness, component, props, want string) {
	t.Helper()
	stdout, stderr, err := h.CLI.Run(t.Context(), "extension", "component", "render", component, "--props", props)
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok || exit.ExitCode() != 1 || !strings.Contains(stderr, want) {
		t.Fatalf("render %q stdout=%q stderr=%q err=%v, want exit 1 with %q", component, stdout, stderr, err, want)
	}
}
