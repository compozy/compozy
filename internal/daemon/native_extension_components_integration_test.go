//go:build integration && !windows

package daemon

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil/e2e"
	toolspkg "github.com/compozy/compozy/internal/tools"
	builtintools "github.com/compozy/compozy/internal/tools/builtin"
)

func TestNativeExtensionComponentViews(t *testing.T) {
	t.Parallel()
	t.Run("Should return and validate compact and full component entries from extensions info", func(t *testing.T) {
		t.Parallel()
		deps, extensions, _, _ := newNativeExtensionToolDeps(t)
		fixture := e2e.BuildTranscriptComponentFixture(t, "0.1.0", filepath.Join(t.TempDir(), "renders.log"))
		if err := extensions.Install(fixture.Manifest, fixture.GenerationDir, fixture.GenerationHash); err != nil {
			t.Fatal(err)
		}
		manager := extensionpkg.NewManager(extensions, extensionpkg.WithHomePaths(deps.HomePaths))
		if err := manager.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := manager.Stop(context.WithoutCancel(t.Context())); err != nil {
				t.Error(err)
			}
		})
		deps.ExtensionRuntime = func() extensionRuntime { return manager }
		registry := newDaemonNativeRegistry(t, deps, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{Operator: true, ProfileID: store.DefaultProfileID}
		descriptors := builtintools.NativeDescriptors()
		id := toolspkg.ToolIDExtensionsInfo
		index := slices.IndexFunc(descriptors, func(descriptor toolspkg.Descriptor) bool { return descriptor.ID == id })
		if index < 0 {
			t.Fatalf("missing %s descriptor", id)
		}
		descriptor := descriptors[index]

		compact := callNativeResultViewIntegration(t, registry, scope, id, `{"name":"fixture"}`)
		requireNativeOutputSchemaAccepts(t, descriptor, compact.Structured)
		got := nativeTranscriptComponent(t, compact.Structured)
		want := map[string]any{
			"id": e2e.TranscriptFixtureID, "openui_name": "Ext_Fixture_IssueCard",
			"live": false, "status": string(contract.ExtensionComponentOK),
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("compact component = %v, want %v", got, want)
		}

		full := callNativeResultViewIntegration(t, registry, scope, id, `{"name":"fixture","result_view":"full"}`)
		descriptor.OutputSchema = descriptor.ResultViews().Full.Schema
		requireNativeOutputSchemaAccepts(t, descriptor, full.Structured)
		want["title"] = "Fixture issue"
		want["description"] = "An issue preview with a title"
		want["tools"] = []any{"ext__fixture__get_issue"}
		want["args"] = []any{"id", "title", "status", "assignee"}
		if got := nativeTranscriptComponent(t, full.Structured); !reflect.DeepEqual(got, want) {
			t.Fatalf("full component = %v, want %v", got, want)
		}
	})
}

func nativeTranscriptComponent(t *testing.T, result json.RawMessage) map[string]any {
	t.Helper()
	var body struct {
		Extension struct {
			TranscriptComponents []map[string]any `json:"transcript_components"`
		} `json:"extension"`
	}
	if err := json.Unmarshal(result, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Extension.TranscriptComponents) != 1 {
		t.Fatalf("native extension response = %s", result)
	}
	return body.Extension.TranscriptComponents[0]
}
