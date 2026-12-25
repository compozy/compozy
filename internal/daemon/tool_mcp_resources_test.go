package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

var (
	errTriggerFailure  = errors.New("trigger failure")
	errProviderFailure = errors.New("provider failure")
)

func testToolSpec(id toolspkg.ToolID) toolspkg.Tool {
	return toolspkg.Tool{
		ID:               id,
		ToolPresentation: toolspkg.NewToolPresentation("lookup", "", ""),
		Description:      "Search extension data",
		Backend: toolspkg.BackendRef{
			Kind:        toolspkg.BackendExtensionHost,
			ExtensionID: "linear",
			Handler:     "lookup",
		},
		InputSchema: json.RawMessage(`{"type":"object"}`),
		Source: toolspkg.SourceRef{
			Kind:        toolspkg.SourceExtension,
			Owner:       "linear",
			RawToolName: "lookup",
		},
		Visibility: toolspkg.VisibilityOperator,
		Risk:       toolspkg.RiskRead,
		ReadOnly:   true,
	}
}

func TestResourceCatalogProjectorBuildAndApply(t *testing.T) {
	t.Parallel()

	t.Run("Should build a projection plan and apply a defensive catalog snapshot", func(t *testing.T) {
		t.Parallel()

		catalog := newResourceCatalog(cloneToolSpec)
		projector := newToolProjector(catalog)
		if projector == nil {
			t.Fatal("newToolProjector() = nil, want projector")
		}
		if got, want := projector.Kind(), toolspkg.ToolResourceKind; got != want {
			t.Fatalf("projector.Kind() = %q, want %q", got, want)
		}
		if got := projector.DependsOn(); got != nil {
			t.Fatalf("projector.DependsOn() = %#v, want nil", got)
		}

		records := []resources.Record[toolspkg.Tool]{{
			ID:      "lookup",
			Version: 3,
			Scope: resources.ResourceScope{
				Kind: resources.ResourceScopeKindUser,
			},
			Spec: testToolSpec("ext__linear__lookup"),
		}}

		plan, err := projector.Build(t.Context(), records)
		if err != nil {
			t.Fatalf("projector.Build() error = %v", err)
		}
		if got, want := plan.Kind(), toolspkg.ToolResourceKind; got != want {
			t.Fatalf("plan.Kind() = %q, want %q", got, want)
		}
		if got, want := plan.Revision(), int64(3); got != want {
			t.Fatalf("plan.Revision() = %d, want %d", got, want)
		}
		if got, want := plan.OperationCount(), 1; got != want {
			t.Fatalf("plan.OperationCount() = %d, want %d", got, want)
		}

		if err := projector.Apply(t.Context(), plan); err != nil {
			t.Fatalf("projector.Apply() error = %v", err)
		}
		if got, want := catalog.Revision(), int64(3); got != want {
			t.Fatalf("catalog.Revision() = %d, want %d", got, want)
		}

		snapshot := catalog.Snapshot()
		if got, want := len(snapshot), 1; got != want {
			t.Fatalf("len(snapshot) = %d, want %d", got, want)
		}
		snapshot[0].Spec.ID = "ext__linear__mutated"
		if got, want := catalog.Snapshot()[0].Spec.ID, toolspkg.ToolID("ext__linear__lookup"); got != want {
			t.Fatalf("catalog.Snapshot()[0].Spec.ID = %q, want %q", got, want)
		}
	})
}

func TestToolMCPComparisonAndNilHelpers(t *testing.T) {
	t.Parallel()

	t.Run("Should handle nil catalog and projector helpers", func(t *testing.T) {
		t.Parallel()

		if got := newToolProjector(nil); got != nil {
			t.Fatalf("newToolProjector(nil) = %#v, want nil", got)
		}
		if got := newMCPServerProjector(nil); got != nil {
			t.Fatalf("newMCPServerProjector(nil) = %#v, want nil", got)
		}

		var nilCatalog *resourceCatalog[toolspkg.Tool]
		nilCatalog.Replace(9, []resources.Record[toolspkg.Tool]{{ID: "ignored"}})
		if got := nilCatalog.Snapshot(); got != nil {
			t.Fatalf("nilCatalog.Snapshot() = %#v, want nil", got)
		}
		if got := nilCatalog.Revision(); got != 0 {
			t.Fatalf("nilCatalog.Revision() = %d, want 0", got)
		}

		var nilPlan *resourceCatalogProjectionPlan[toolspkg.Tool]
		if got := nilPlan.Kind(); got != "" {
			t.Fatalf("nilPlan.Kind() = %q, want empty", got)
		}
		if got := nilPlan.Revision(); got != 0 {
			t.Fatalf("nilPlan.Revision() = %d, want 0", got)
		}
		if got := nilPlan.OperationCount(); got != 0 {
			t.Fatalf("nilPlan.OperationCount() = %d, want 0", got)
		}

		var nilProjector *resourceCatalogProjector[toolspkg.Tool]
		if got := nilProjector.Kind(); got != "" {
			t.Fatalf("nilProjector.Kind() = %q, want empty", got)
		}
		if got := nilProjector.DependsOn(); got != nil {
			t.Fatalf("nilProjector.DependsOn() = %#v, want nil", got)
		}
		if _, err := nilProjector.Build(t.Context(), nil); err == nil {
			t.Fatal("nilProjector.Build() error = nil, want non-nil")
		}
		if err := nilProjector.Apply(
			t.Context(),
			&resourceCatalogProjectionPlan[toolspkg.Tool]{},
		); err == nil {
			t.Fatal("nilProjector.Apply() error = nil, want non-nil")
		}
		if got := newToolMCPSourceSyncer(nil, nil, nil, nil, nil, resources.MutationActor{}, nil, nil); got != nil {
			t.Fatalf("newToolMCPSourceSyncer(nil deps) = %#v, want nil", got)
		}
	})

	t.Run("Should compare encoded resources and their attribution", func(t *testing.T) {
		t.Parallel()

		toolCodec, err := toolspkg.NewResourceCodec()
		if err != nil {
			t.Fatalf("toolspkg.NewResourceCodec() error = %v", err)
		}

		userScope := resources.ResourceScope{Kind: resources.ResourceScopeKindUser}
		workspaceScope := resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-1"}

		toolSpec := testToolSpec("ext__linear__lookup")
		toolEncoded, err := toolCodec.Encode(toolSpec)
		if err != nil {
			t.Fatalf("toolCodec.Encode() error = %v", err)
		}
		toolRecord := resources.RawRecord{
			Scope:    userScope,
			SpecJSON: toolEncoded,
		}
		if !sameManagedRawRecord(toolRecord, userScope, toolEncoded) {
			t.Fatal("sameManagedRawRecord(tool) = false, want true for matching scope and spec")
		}
		if sameManagedRawRecord(toolRecord, workspaceScope, toolEncoded) {
			t.Fatal("sameManagedRawRecord(tool) = true, want false for mismatched scope")
		}
		if sameManagedRawRecord(toolRecord, userScope, []byte(`{"bad":true}`)) {
			t.Fatal("sameManagedRawRecord(tool) = true, want false for mismatched encoding")
		}

		owner := extensionOwner(" kit ").Normalize()
		source := resources.ResourceSource{Kind: "daemon", ID: "extension-tool-mcp-sync"}.Normalize()
		attributed := toolRecord
		attributed.Owner = owner
		attributed.Source = source
		if !sameManagedRawRecord(attributed, userScope, toolEncoded, managedRecordAttribution{
			owner: owner, source: source,
		}) {
			t.Fatal("sameManagedRawRecord(attributed) = false, want matching owner and source")
		}
		if sameManagedRawRecord(toolRecord, userScope, toolEncoded, managedRecordAttribution{
			owner: owner, source: source,
		}) {
			t.Fatal("sameManagedRawRecord(unowned) = true, want first reconcile rewrite")
		}
		if sameManagedRawRecord(attributed, userScope, toolEncoded, managedRecordAttribution{
			owner: owner,
			source: resources.ResourceSource{
				Kind: "daemon", ID: "different-sync",
			},
		}) {
			t.Fatal("sameManagedRawRecord(wrong source) = true, want source-aware rewrite")
		}
		if owner.Kind != extensionResourceOwnerKind || owner.ID != "kit" {
			t.Fatalf("extensionOwner() = %#v, want normalized extension/kit", owner)
		}
	})

	t.Run("Should treat publisher helpers as noop or passthrough", func(t *testing.T) {
		t.Parallel()

		var nilPublisher toolMCPPublisherFunc
		if err := nilPublisher.Sync(t.Context()); err != nil {
			t.Fatalf("nilPublisher.Sync() error = %v", err)
		}
		called := false
		publisher := toolMCPPublisherFunc(func(context.Context) error {
			called = true
			return nil
		})
		if err := publisher.Sync(t.Context()); err != nil {
			t.Fatalf("publisher.Sync() error = %v", err)
		}
		if !called {
			t.Fatal("publisher.Sync() did not invoke wrapped function")
		}
	})

	t.Run("Should build syncer even when logger is nil", func(t *testing.T) {
		t.Parallel()

		raw, toolStore, toolCodec, mcpStore, mcpCodec := toolMCPSyncStores(t)
		syncerWithNilLogger := newToolMCPSourceSyncer(
			raw,
			toolStore,
			toolCodec,
			mcpStore,
			mcpCodec,
			toolMCPSyncActor(),
			nil,
			nil,
		)
		if syncerWithNilLogger == nil {
			t.Fatal("newToolMCPSourceSyncer(nil logger) = nil, want syncer")
		}
		concreteSyncer, ok := syncerWithNilLogger.(*toolMCPSourceSyncer)
		if !ok {
			t.Fatalf("syncerWithNilLogger type = %T, want *toolMCPSourceSyncer", syncerWithNilLogger)
		}
		if err := concreteSyncer.Sync(t.Context()); err != nil {
			t.Fatalf("syncerWithNilLogger.Sync() error = %v", err)
		}
	})
}

func TestToolMCPSourceSyncerHandlesNilReceiverAndTriggerFailures(t *testing.T) {
	t.Parallel()

	t.Run("Should treat nil receiver as noop and return trigger failures", func(t *testing.T) {
		t.Parallel()

		var nilSyncer *toolMCPSourceSyncer
		if err := nilSyncer.Sync(t.Context()); err != nil {
			t.Fatalf("nilSyncer.Sync() error = %v", err)
		}

		raw, toolStore, toolCodec, mcpStore, mcpCodec := toolMCPSyncStores(t)
		syncer := newToolMCPSourceSyncer(
			raw,
			toolStore,
			toolCodec,
			mcpStore,
			mcpCodec,
			toolMCPSyncActor(),
			discardLogger(),
			func(context.Context, resources.ResourceKind, resources.ReconcileReason) error {
				return errTriggerFailure
			},
			func(context.Context) (toolMCPDesiredResources, error) {
				return toolMCPDesiredResources{
					tools: []toolPublicationInput{{
						sourceKey: "test/tool/lookup",
						scope:     resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
						spec:      testToolSpec("ext__linear__lookup"),
					}},
				}, nil
			},
		)

		err := syncer.Sync(t.Context())
		if err == nil {
			t.Fatal("syncer.Sync() error = nil, want trigger failure")
		}
		if !errors.Is(err, errTriggerFailure) {
			t.Fatalf("syncer.Sync() error = %v, want %v", err, errTriggerFailure)
		}
	})
}

func TestToolMCPSourceSyncerSyncPropagatesProviderFailure(t *testing.T) {
	t.Parallel()

	t.Run("Should propagate provider failures", func(t *testing.T) {
		t.Parallel()

		raw, toolStore, toolCodec, mcpStore, mcpCodec := toolMCPSyncStores(t)
		syncer := newToolMCPSourceSyncer(
			raw,
			toolStore,
			toolCodec,
			mcpStore,
			mcpCodec,
			toolMCPSyncActor(),
			discardLogger(),
			nil,
			func(context.Context) (toolMCPDesiredResources, error) {
				return toolMCPDesiredResources{}, errProviderFailure
			},
		)

		err := syncer.Sync(t.Context())
		if err == nil {
			t.Fatal("syncer.Sync() error = nil, want provider failure")
		}
		if !errors.Is(err, errProviderFailure) {
			t.Fatalf("syncer.Sync() error = %v, want %v", err, errProviderFailure)
		}
	})
}

func TestToolMCPSourceSyncerReplacesCanonicalSnapshot(t *testing.T) {
	t.Parallel()

	t.Run("Should replace canonical snapshots and avoid noop triggers", func(t *testing.T) {
		t.Parallel()

		raw, toolStore, toolCodec, mcpStore, mcpCodec := toolMCPSyncStores(t)
		desired := toolMCPDesiredResources{
			tools: []toolPublicationInput{{
				sourceKey: "test/tool/lookup",
				scope:     resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
				spec:      testToolSpec("ext__linear__lookup"),
			}},
			mcpServers: []mcpServerPublicationInput{{
				sourceKey: "test/mcp/git",
				scope:     resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
				spec: compozyconfig.MCPServer{
					Name:    "git",
					Command: "npx",
					Args:    []string{"@modelcontextprotocol/server-git"},
				},
			}},
		}
		triggered := make(map[resources.ResourceKind]int)
		syncer := newToolMCPSourceSyncer(
			raw,
			toolStore,
			toolCodec,
			mcpStore,
			mcpCodec,
			toolMCPSyncActor(),
			discardLogger(),
			func(_ context.Context, kind resources.ResourceKind, _ resources.ReconcileReason) error {
				triggered[kind]++
				return nil
			},
			func(context.Context) (toolMCPDesiredResources, error) {
				return desired, nil
			},
		)

		if err := syncer.Sync(t.Context()); err != nil {
			t.Fatalf("Sync() error = %v", err)
		}
		assertToolMCPStoreCounts(t, toolStore, mcpStore, 1, 1)
		if triggered[toolspkg.ToolResourceKind] != 1 || triggered[compozyconfig.MCPServerResourceKind] != 1 {
			t.Fatalf("triggered = %#v, want one trigger per resource kind", triggered)
		}

		if err := syncer.Sync(t.Context()); err != nil {
			t.Fatalf("second Sync() error = %v", err)
		}
		if triggered[toolspkg.ToolResourceKind] != 1 || triggered[compozyconfig.MCPServerResourceKind] != 1 {
			t.Fatalf("triggered after no-op = %#v, want no additional triggers", triggered)
		}

		desired.tools = nil
		desired.mcpServers[0].spec.Command = "node"
		if err := syncer.Sync(t.Context()); err != nil {
			t.Fatalf("third Sync() error = %v", err)
		}
		assertToolMCPStoreCounts(t, toolStore, mcpStore, 0, 1)
		if triggered[toolspkg.ToolResourceKind] != 2 || triggered[compozyconfig.MCPServerResourceKind] != 2 {
			t.Fatalf("triggered after replacement = %#v, want delete/update triggers", triggered)
		}
	})

	// Invariant: an invalid item of one extension never blocks the publication, and only a change of this
	// extension sees the error.
	t.Run("Should publish the healthy tools beside an invalid extension tool", func(t *testing.T) {
		t.Parallel()

		raw, toolStore, toolCodec, mcpStore, mcpCodec := toolMCPSyncStores(t)
		userScope := resources.ResourceScope{Kind: resources.ResourceScopeKindUser}
		syncer := newToolMCPSourceSyncer(
			raw, toolStore, toolCodec, mcpStore, mcpCodec, toolMCPSyncActor(), discardLogger(), nil,
			func(context.Context) (toolMCPDesiredResources, error) {
				return toolMCPDesiredResources{tools: []toolPublicationInput{
					{
						sourceKey: "extension/broken/tool/invalid", scope: userScope,
						owner: extensionOwner("broken"), spec: toolspkg.Tool{},
					},
					{sourceKey: "test/tool/lookup", scope: userScope, spec: testToolSpec("ext__linear__lookup")},
				}}, nil
			},
		)
		err := syncer.Sync(t.Context())
		assertToolMCPStoreCounts(t, toolStore, mcpStore, 1, 0)
		if projectionErrorFor(err, []string{"broken"}) == nil {
			t.Fatalf("Sync() error = %v, want the failure for a change of the broken extension", err)
		}
		if err := projectionErrorFor(err, []string{"healthy"}); err != nil {
			t.Fatalf("failure for another extension = %v, want none", err)
		}
		if err := ignoreHeldExtensions(err); err != nil {
			t.Fatalf("failure for the start = %v, want none", err)
		}
	})

	t.Run("Should keep a held scope's published servers until its declarations read again", func(t *testing.T) {
		t.Parallel()

		raw, toolStore, toolCodec, mcpStore, mcpCodec := toolMCPSyncStores(t)
		workspace := resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-held"}
		desired := toolMCPDesiredResources{mcpServers: []mcpServerPublicationInput{{
			sourceKey: "config/workspace/ws-held/local",
			scope:     workspace,
			spec:      compozyconfig.MCPServer{Name: "local", Command: "local-server"},
		}, {
			sourceKey: "extension/removed-kit/mcp/remote",
			scope:     workspace,
			owner:     extensionOwner("removed-kit"),
			spec:      compozyconfig.MCPServer{Name: "remote", Command: "remote-server"},
		}}}
		syncer := newToolMCPSourceSyncer(
			raw, toolStore, toolCodec, mcpStore, mcpCodec, toolMCPSyncActor(), discardLogger(), nil,
			func(context.Context) (toolMCPDesiredResources, error) { return desired, nil },
		)
		if err := syncer.Sync(t.Context()); err != nil {
			t.Fatalf("Sync() error = %v", err)
		}
		assertToolMCPStoreCounts(t, toolStore, mcpStore, 0, 2)

		// The held scope keeps its own server. The server of the removed extension goes away.
		desired = toolMCPDesiredResources{heldMCPScopes: []resources.ResourceScope{workspace}}
		if err := syncer.Sync(t.Context()); err != nil {
			t.Fatalf("Sync(held) error = %v", err)
		}
		assertToolMCPStoreCounts(t, toolStore, mcpStore, 0, 1)

		desired = toolMCPDesiredResources{}
		if err := syncer.Sync(t.Context()); err != nil {
			t.Fatalf("Sync(released) error = %v", err)
		}
		assertToolMCPStoreCounts(t, toolStore, mcpStore, 0, 0)
	})
}

func TestNewToolMCPPublisherFallsBackToNoopWithoutResourceRuntime(t *testing.T) {
	t.Parallel()

	t.Run("Should fall back to noop publisher without resource runtime", func(t *testing.T) {
		t.Parallel()

		daemon := &Daemon{}

		publisher, err := daemon.newToolMCPPublisher(nil, nil)
		if err != nil {
			t.Fatalf("newToolMCPPublisher(nil state) error = %v", err)
		}
		if publisher == nil {
			t.Fatal("newToolMCPPublisher(nil state) = nil, want no-op publisher")
		}
		if err := publisher.Sync(t.Context()); err != nil {
			t.Fatalf("publisher.Sync(nil state) error = %v", err)
		}

		publisher, err = daemon.newToolMCPPublisher(&bootState{}, nil)
		if err != nil {
			t.Fatalf("newToolMCPPublisher(empty state) error = %v", err)
		}
		if publisher == nil {
			t.Fatal("newToolMCPPublisher(empty state) = nil, want no-op publisher")
		}
		if err := publisher.Sync(t.Context()); err != nil {
			t.Fatalf("publisher.Sync(empty state) error = %v", err)
		}
	})
}

func TestNewToolMCPPublisherBuildsSyncerWhenResourceRuntimeIsReady(t *testing.T) {
	t.Parallel()

	t.Run("Should build syncer when resource runtime is ready", func(t *testing.T) {
		t.Parallel()

		db := openDaemonTestGlobalDB(t)
		kernel, err := resources.NewKernel(db.DB())
		if err != nil {
			t.Fatalf("resources.NewKernel() error = %v", err)
		}

		toolCodec, err := toolspkg.NewResourceCodec()
		if err != nil {
			t.Fatalf("toolspkg.NewResourceCodec() error = %v", err)
		}
		mcpCodec, err := compozyconfig.NewMCPServerResourceCodec()
		if err != nil {
			t.Fatalf("compozyconfig.NewMCPServerResourceCodec() error = %v", err)
		}

		codecs := resources.NewCodecRegistry()
		if err := resources.RegisterCodec(codecs, toolCodec); err != nil {
			t.Fatalf("RegisterCodec(tool) error = %v", err)
		}
		if err := resources.RegisterCodec(codecs, mcpCodec); err != nil {
			t.Fatalf("RegisterCodec(mcp) error = %v", err)
		}

		daemon := &Daemon{getenv: func(string) string { return "" }}
		publisher, err := daemon.newToolMCPPublisher(&bootState{
			logger:         discardLogger(),
			resourceKernel: kernel,
			resourceCodecs: codecs,
		}, nil)
		if err != nil {
			t.Fatalf("newToolMCPPublisher(ready state) error = %v", err)
		}
		if publisher == nil {
			t.Fatal("newToolMCPPublisher(ready state) = nil, want syncer")
		}
		if err := publisher.Sync(t.Context()); err != nil {
			t.Fatalf("publisher.Sync(ready state) error = %v", err)
		}
	})
}

func TestNewToolMCPPublisherReturnsCodecResolutionErrors(t *testing.T) {
	t.Parallel()

	t.Run("Should return codec resolution errors", func(t *testing.T) {
		t.Parallel()

		db := openDaemonTestGlobalDB(t)
		kernel, err := resources.NewKernel(db.DB())
		if err != nil {
			t.Fatalf("resources.NewKernel() error = %v", err)
		}

		daemon := &Daemon{}
		emptyCodecs := resources.NewCodecRegistry()
		_, err = daemon.newToolMCPPublisher(&bootState{
			logger:         discardLogger(),
			resourceKernel: kernel,
			resourceCodecs: emptyCodecs,
		}, nil)
		if err == nil {
			t.Fatal("newToolMCPPublisher(empty codecs) error = nil, want tool codec failure")
		}
		if !errors.Is(err, resources.ErrCodecNotFound) {
			t.Fatalf("newToolMCPPublisher(empty codecs) error = %v, want %v", err, resources.ErrCodecNotFound)
		}

		toolCodec, err := toolspkg.NewResourceCodec()
		if err != nil {
			t.Fatalf("toolspkg.NewResourceCodec() error = %v", err)
		}
		toolOnlyCodecs := resources.NewCodecRegistry()
		if err := resources.RegisterCodec(toolOnlyCodecs, toolCodec); err != nil {
			t.Fatalf("RegisterCodec(tool) error = %v", err)
		}

		_, err = daemon.newToolMCPPublisher(&bootState{
			logger:         discardLogger(),
			resourceKernel: kernel,
			resourceCodecs: toolOnlyCodecs,
		}, nil)
		if err == nil {
			t.Fatal("newToolMCPPublisher(tool-only codecs) error = nil, want mcp codec failure")
		}
		if !errors.Is(err, resources.ErrCodecNotFound) {
			t.Fatalf("newToolMCPPublisher(tool-only codecs) error = %v, want %v", err, resources.ErrCodecNotFound)
		}
	})
}

func TestValidateAndEncodeToolAndMCPServer(t *testing.T) {
	t.Parallel()

	t.Run("Should validate and encode tool and MCP resources", func(t *testing.T) {
		t.Parallel()

		toolCodec, err := toolspkg.NewResourceCodec()
		if err != nil {
			t.Fatalf("toolspkg.NewResourceCodec() error = %v", err)
		}

		toolScope := resources.ResourceScope{Kind: resources.ResourceScopeKindUser}
		toolSpec := testToolSpec("ext__linear__lookup")
		toolSpec.Description = " Search extension data "
		toolSpec.InputSchema = json.RawMessage(`{"required":["query"],"type":"object"}`)
		toolEncodedSpec, toolEncoded, err := validateAndEncodeTool(t.Context(), toolCodec, toolScope, toolSpec)
		if err != nil {
			t.Fatalf("validateAndEncodeTool(valid) error = %v", err)
		}
		if got, want := toolEncodedSpec.ID, toolspkg.ToolID("ext__linear__lookup"); got != want {
			t.Fatalf("toolSpec.ID = %q, want %q", got, want)
		}
		var toolPayload struct {
			ID          string `json:"id"`
			Description string `json:"description"`
			Source      struct {
				Kind string `json:"kind"`
			} `json:"source"`
			ReadOnly bool `json:"read_only"`
		}
		if err := json.Unmarshal(toolEncoded, &toolPayload); err != nil {
			t.Fatalf("json.Unmarshal(toolEncoded) error = %v", err)
		}
		if got, want := toolPayload.ID, "ext__linear__lookup"; got != want {
			t.Fatalf("toolPayload.ID = %#v, want %#v", got, want)
		}
		if got, want := toolPayload.Description, "Search extension data"; got != want {
			t.Fatalf("toolPayload.Description = %#v, want %#v", got, want)
		}
		if got, want := toolPayload.Source.Kind, "extension"; got != want {
			t.Fatalf("toolPayload.Source.Kind = %#v, want %#v", got, want)
		}
		if got, want := toolPayload.ReadOnly, true; got != want {
			t.Fatalf("toolPayload.ReadOnly = %#v, want %#v", got, want)
		}

		_, _, err = validateAndEncodeTool(t.Context(), toolCodec, toolScope, toolspkg.Tool{
			ID:          "ext__linear__lookup",
			InputSchema: json.RawMessage(`{"type":"object"}`),
		})
		if err == nil {
			t.Fatal("validateAndEncodeTool(invalid) error = nil, want validation failure")
		}
		if !errors.Is(err, resources.ErrValidation) {
			t.Fatalf("validateAndEncodeTool(invalid) error = %v, want %v", err, resources.ErrValidation)
		}
		if !strings.Contains(err.Error(), "backend.kind") {
			t.Fatalf("validateAndEncodeTool(invalid) error = %v, want backend.kind validation context", err)
		}

		mcpCodec, err := compozyconfig.NewMCPServerResourceCodec()
		if err != nil {
			t.Fatalf("compozyconfig.NewMCPServerResourceCodec() error = %v", err)
		}

		mcpSpec, mcpEncoded, err := validateAndEncodeMCPServer(
			t.Context(),
			mcpCodec,
			toolScope,
			compozyconfig.MCPServer{
				Name:    " git ",
				Command: " npx ",
				Args:    []string{" --stdio "},
				SecretEnv: map[string]string{
					" TOKEN ": " env:MCP_TOKEN ",
				},
			},
		)
		if err != nil {
			t.Fatalf("validateAndEncodeMCPServer(valid) error = %v", err)
		}
		if got, want := mcpSpec.Name, "git"; got != want {
			t.Fatalf("mcpSpec.Name = %q, want %q", got, want)
		}
		var mcpPayload struct {
			Name    string
			Command string
		}
		if err := json.Unmarshal(mcpEncoded, &mcpPayload); err != nil {
			t.Fatalf("json.Unmarshal(mcpEncoded) error = %v", err)
		}
		if got, want := mcpPayload.Name, "git"; got != want {
			t.Fatalf("mcpPayload.Name = %#v, want %#v", got, want)
		}
		if got, want := mcpPayload.Command, "npx"; got != want {
			t.Fatalf("mcpPayload.Command = %#v, want %#v", got, want)
		}

		_, _, err = validateAndEncodeMCPServer(
			t.Context(),
			mcpCodec,
			toolScope,
			compozyconfig.MCPServer{Name: "git"},
		)
		if err == nil {
			t.Fatal("validateAndEncodeMCPServer(invalid) error = nil, want validation failure")
		}
		if !strings.Contains(err.Error(), "config: validate mcp resource spec") {
			t.Fatalf("validateAndEncodeMCPServer(invalid) error = %v, want mcp resource spec context", err)
		}
		if !strings.Contains(err.Error(), "mcp_server.command is required") {
			t.Fatalf("validateAndEncodeMCPServer(invalid) error = %v, want missing command validation", err)
		}
	})
}

func toolMCPSyncStores(
	t *testing.T,
) (
	resources.RawStore,
	resources.Store[toolspkg.Tool],
	resources.KindCodec[toolspkg.Tool],
	resources.Store[compozyconfig.MCPServer],
	resources.KindCodec[compozyconfig.MCPServer],
) {
	t.Helper()

	db := openDaemonTestGlobalDB(t)
	kernel, err := resources.NewKernel(db.DB())
	if err != nil {
		t.Fatalf("resources.NewKernel() error = %v", err)
	}

	toolCodec, err := toolspkg.NewResourceCodec()
	if err != nil {
		t.Fatalf("toolspkg.NewResourceCodec() error = %v", err)
	}
	toolStore, err := resources.NewStore(kernel, toolCodec)
	if err != nil {
		t.Fatalf("resources.NewStore(tool) error = %v", err)
	}

	mcpCodec, err := compozyconfig.NewMCPServerResourceCodec()
	if err != nil {
		t.Fatalf("compozyconfig.NewMCPServerResourceCodec() error = %v", err)
	}
	mcpStore, err := resources.NewStore(kernel, mcpCodec)
	if err != nil {
		t.Fatalf("resources.NewStore(mcp) error = %v", err)
	}

	return kernel, toolStore, toolCodec, mcpStore, mcpCodec
}

func assertToolMCPStoreCounts(
	t *testing.T,
	toolStore resources.Store[toolspkg.Tool],
	mcpStore resources.Store[compozyconfig.MCPServer],
	wantTools int,
	wantMCPServers int,
) {
	t.Helper()

	source := toolMCPSyncActor().Source
	tools, err := toolStore.List(testutil.Context(t), toolMCPSyncActor(), resources.ResourceFilter{Source: &source})
	if err != nil {
		t.Fatalf("toolStore.List() error = %v", err)
	}
	if got := len(tools); got != wantTools {
		t.Fatalf("len(toolStore.List()) = %d, want %d", got, wantTools)
	}

	mcpServers, err := mcpStore.List(testutil.Context(t), toolMCPSyncActor(), resources.ResourceFilter{Source: &source})
	if err != nil {
		t.Fatalf("mcpStore.List() error = %v", err)
	}
	if got := len(mcpServers); got != wantMCPServers {
		t.Fatalf("len(mcpStore.List()) = %d, want %d", got, wantMCPServers)
	}
}

type mcpDeclarationWorkspaceStub struct {
	resolved map[string]workspacepkg.ResolvedWorkspace
}

func (s mcpDeclarationWorkspaceStub) ListWorkspaces(context.Context) ([]workspacepkg.Workspace, error) {
	workspaces := make([]workspacepkg.Workspace, 0, len(s.resolved))
	for id := range s.resolved {
		workspaces = append(workspaces, s.resolved[id].Workspace)
	}
	return workspaces, nil
}

func TestDaemonConfigMCPDeclarationProviderPublishesDeclaringScope(t *testing.T) {
	t.Parallel()
	// Invariant: a workspace MCP record exists only for servers the workspace layer declares, so
	// inherited user servers keep the user scope as their OAuth credential owner (#1072).
	// Owner: daemon config MCP publication; canonical suite: tool_mcp_resources_test.go.
	t.Run("Should retain user ownership when the workspace root shares the Compozy home", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		home, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(root, compozyconfig.DirName))
		if err != nil {
			t.Fatal(err)
		}
		writeMCPDeclarationFile(
			t,
			filepath.Join(home.HomeDir, compozyconfig.MCPJSONName),
			`{"mcpServers":{"docs":{"command":"user-server"}}}`,
		)
		workspaces := mcpDeclarationWorkspaceStub{
			resolved: map[string]workspacepkg.ResolvedWorkspace{
				"ws-home": {Workspace: workspacepkg.Workspace{ID: "ws-home", RootDir: root}},
			},
		}
		provider := daemonConfigMCPDeclarationProvider(
			&compozyconfig.Config{},
			home,
			workspaces,
			discardLogger(),
			nil,
		)
		desired, err := provider(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(desired.mcpServers) != 1 || desired.mcpServers[0].scope.Kind != resources.ResourceScopeKindUser {
			t.Fatalf("duplicated user declaration: %+v", desired.mcpServers)
		}
	})

	t.Run("Should merge partial declarations onto their inherited MCP definitions", func(t *testing.T) {
		t.Parallel()
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		writeMCPDeclarationFile(
			t,
			filepath.Join(root, compozyconfig.DirName, compozyconfig.ConfigName),
			"[[mcp_servers]]\nname = \"docs\"\nargs = [\"workspace\"]\n",
		)
		writeMCPDeclarationFile(
			t,
			filepath.Join(home.ProfilesDir, "marketing", compozyconfig.ConfigName),
			"[[mcp_servers]]\nname = \"docs\"\nenv = {PROFILE = \"yes\"}\n",
		)
		writeMCPDeclarationFile(
			t,
			filepath.Join(
				root,
				compozyconfig.DirName,
				compozyconfig.ProfilesDirName,
				"marketing",
				compozyconfig.ConfigName,
			),
			"[[mcp_servers]]\nname = \"docs\"\nenv = {FINAL = \"yes\"}\n",
		)
		cfg := compozyconfig.Config{MCPServers: []compozyconfig.MCPServer{{Name: "docs", Command: "user-server"}}}
		workspaces := mcpDeclarationWorkspaceStub{
			resolved: map[string]workspacepkg.ResolvedWorkspace{
				"ws-one": {Workspace: workspacepkg.Workspace{ID: "ws-one", RootDir: root}},
			},
		}
		profile := profilepkg.Profile{ID: "profile-one", Name: "marketing", State: profilepkg.StateActive}
		provider := daemonConfigMCPDeclarationProvider(
			&cfg,
			home,
			workspaces,
			discardLogger(),
			mcpDeclarationProfiles{{Profile: profile}},
		)
		desired, err := provider(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(desired.mcpServers) != 4 {
			t.Fatalf("published %d declarations", len(desired.mcpServers))
		}
		for idx := range desired.mcpServers {
			input := &desired.mcpServers[idx]
			if err := input.spec.Validate("server"); err != nil {
				t.Fatal(err)
			}
			if input.spec.Command != "user-server" {
				t.Fatalf("inherited command missing for %v", input.scope)
			}
			if input.scope.Kind == resources.ResourceScopeKindWorkspaceProfile &&
				(!slices.Equal(input.spec.Args, []string{"workspace"}) || input.spec.Env["PROFILE"] != "yes" || input.spec.Env["FINAL"] != "yes") {
				t.Fatalf("workspace-profile inheritance = %+v", input.spec)
			}
		}
	})

	// Invariant: a Settings rollback is not undone by observing its already-written desired file.
	// Owner: daemon MCP publication boundary; canonical suite: declaring scopes.
	t.Run("Should retain rollback until a subsequent external file edit", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		write := func(command string) {
			writeMCPDeclarationFile(t, home.ConfigFile, "[[mcp_servers]]\nname = \"docs\"\ncommand = \""+command+"\"\n")
		}
		write("old")
		previous := compozyconfig.Config{MCPServers: []compozyconfig.MCPServer{{Name: "docs", Command: "old"}}}
		raw, tools, toolCodec, servers, serverCodec := toolMCPSyncStores(t)
		syncer := newToolMCPSourceSyncerWithConfigProvider(raw, tools, toolCodec, servers, serverCodec,
			toolMCPSyncActor(), discardLogger(), nil,
			daemonConfigMCPDeclarationProvider(&previous, home, nil, discardLogger(), nil))
		watcher := &mcpDeclarationWatcher{paths: mcpDeclarationPaths(home, nil, nil), sync: syncer.Sync}
		syncer.declarationWatch = watcher
		assertCommand := func(want string) {
			t.Helper()
			rows, err := servers.List(t.Context(), toolMCPSyncActor(), resources.ResourceFilter{})
			if err != nil || len(rows) != 1 || rows[0].Spec.Command != want {
				t.Fatalf("publication = %+v, %v, want %s", rows, err, want)
			}
		}
		if err := watcher.poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		assertCommand("old")
		write("rejected")
		next := compozyconfig.Config{MCPServers: []compozyconfig.MCPServer{{Name: "docs", Command: "rejected"}}}
		if err := syncer.SyncConfig(t.Context(), &next); err != nil {
			t.Fatal(err)
		}
		if err := syncer.SyncConfig(t.Context(), &previous); err != nil {
			t.Fatal(err)
		}
		if err := watcher.poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		assertCommand("old")
		writeMCPDeclarationFile(
			t,
			filepath.Join(home.ProfilesDir, "default", compozyconfig.MCPJSONName),
			`{"mcpServers":{"other":{"command":"other-scope"}}}`,
		)
		if err := watcher.poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		assertCommand("old") // An unrelated scope must not activate the rejected user file.
		write("external")
		if err := watcher.poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		assertCommand("external")
	})

	// Invariant: a failed file observation cannot activate a rejected user configuration.
	// Owner: active user MCP publication; canonical suite: declaring scopes.
	t.Run("Should retain the active user pin through a stat error and recovery", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		blocked := filepath.Join(t.TempDir(), "blocked")
		if err := os.WriteFile(blocked, []byte("not a directory"), 0o600); err != nil {
			t.Fatal(err)
		}
		home.ConfigFile = filepath.Join(blocked, compozyconfig.ConfigName)
		provider := daemonConfigMCPDeclarationProvider(&compozyconfig.Config{}, home, nil, discardLogger(), nil)
		active := compozyconfig.Config{MCPServers: []compozyconfig.MCPServer{{Name: "docs", Command: "active"}}}
		desired, err := provider(t.Context(), &active)
		if err != nil || len(desired.mcpServers) != 1 {
			t.Fatalf("active publication = %+v, %v", desired, err)
		}
		if err := os.Remove(blocked); err != nil {
			t.Fatal(err)
		}
		writeMCPDeclarationFile(t, home.ConfigFile, "[[mcp_servers]]\nname = \"docs\"\ncommand = \"rejected\"\n")
		desired, err = provider(t.Context(), nil)
		if err != nil || len(desired.mcpServers) != 1 || desired.mcpServers[0].spec.Command != "active" {
			t.Fatalf("stat recovery activated rejected data: %+v, %v", desired, err)
		}
		writeMCPDeclarationFile(t, home.ConfigFile, "[[mcp_servers]]\nname = \"docs\"\ncommand = \"external\"\n")
		desired, err = provider(t.Context(), nil)
		if err != nil || len(desired.mcpServers) != 1 || desired.mcpServers[0].spec.Command != "external" {
			t.Fatalf("external edit did not release pin: %+v, %v", desired, err)
		}
	})

	t.Run("Should retire sidecar-only declarations loaded through daemon boot", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		path := filepath.Join(home.HomeDir, compozyconfig.MCPJSONName)
		writeMCPDeclarationFile(t, path, `{"mcpServers":{"docs":{"command":"sidecar"}}}`)
		cfg, err := loadConfigFromHome(home, func(string) string { return "" })
		if err != nil {
			t.Fatal(err)
		}
		provider := daemonConfigMCPDeclarationProvider(&cfg, home, nil, discardLogger(), nil)
		before, err := provider(t.Context(), nil)
		if err != nil || len(before.mcpServers) != 1 {
			t.Fatalf("boot publication = %+v, %v", before, err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		after, err := provider(t.Context(), nil)
		if err != nil || len(after.mcpServers) != 0 {
			t.Fatalf("removed sidecar resurrected: %+v, %v", after, err)
		}
	})

	t.Run("Should retain injected defaults while retiring an initial sidecar declaration", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		path := filepath.Join(home.HomeDir, compozyconfig.MCPJSONName)
		writeMCPDeclarationFile(t, path, `{"mcpServers":{"docs":{"command":"sidecar"}}}`)
		cfg, err := loadConfigFromHome(home, func(string) string { return "" })
		if err != nil {
			t.Fatal(err)
		}
		cfg.MCPServers = append(cfg.MCPServers, compozyconfig.MCPServer{Name: "injected", Command: "injected"})
		provider := daemonConfigMCPDeclarationProvider(&cfg, home, nil, discardLogger(), nil)
		before, err := provider(t.Context(), nil)
		if err != nil || len(before.mcpServers) != 2 {
			t.Fatalf("initial publication = %+v, %v", before, err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		after, err := provider(t.Context(), nil)
		if err != nil || len(after.mcpServers) != 1 || after.mcpServers[0].spec.Name != "injected" ||
			after.mcpServers[0].spec.Command != "injected" {
			t.Fatalf("publication after sidecar removal = %+v, %v, want only injected default", after, err)
		}
	})

	for _, tc := range []struct {
		name      string
		content   string
		malformed bool
	}{
		{name: "Should retire a sidecar removed before provider creation"},
		{
			name:    "Should retire a sidecar server renamed before provider creation",
			content: `{"mcpServers":{"renamed":{"command":"current"}}}`,
		},
		{
			name:      "Should retire a sidecar corrupted before provider creation after recovery",
			content:   `{"mcpServers":`,
			malformed: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := testHomePaths(t)
			path := filepath.Join(home.HomeDir, compozyconfig.MCPJSONName)
			writeMCPDeclarationFile(t, path, `{"mcpServers":{"docs":{"command":"sidecar"}}}`)
			cfg, err := loadConfigFromHome(home, func(string) string { return "" })
			if err != nil {
				t.Fatal(err)
			}
			cfg.MCPServers = append(cfg.MCPServers, compozyconfig.MCPServer{Name: "injected", Command: "injected"})
			if tc.content == "" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			} else {
				writeMCPDeclarationFile(t, path, tc.content)
			}
			provider := daemonConfigMCPDeclarationProvider(&cfg, home, nil, discardLogger(), nil)
			desired, err := provider(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.malformed {
				if len(desired.heldMCPScopes) != 1 {
					t.Fatalf("malformed sidecar did not hold user publication: %+v", desired)
				}
			} else {
				want := map[string]string{"injected": "injected"}
				if tc.content != "" {
					want["renamed"] = "current"
				}
				if len(desired.mcpServers) != len(want) {
					t.Fatalf("publication = %+v, want %v", desired.mcpServers, want)
				}
				for _, server := range desired.mcpServers {
					if command, ok := want[server.spec.Name]; !ok || server.spec.Command != command {
						t.Fatalf("unexpected publication = %+v, want %v", server.spec, want)
					}
				}
			}
			writeMCPDeclarationFile(t, path, `{"mcpServers":{}}`)
			after, err := provider(t.Context(), nil)
			if err != nil || len(after.mcpServers) != 1 || after.mcpServers[0].spec.Name != "injected" ||
				after.mcpServers[0].spec.Command != "injected" {
				t.Fatalf("publication after sidecar recovery = %+v, %v, want only injected default", after, err)
			}
		})
	}

	// Invariant: external profile file edits and removal republish their declaring layers.
	// Owner: daemon declaration publication; canonical suite: declaring scopes.
	// Invariant: an unobservable workspace retains its records without blocking healthy updates.
	// Owner: daemon MCP declaration watcher; canonical suite: declaring-scope publication.
	t.Run("Should continue healthy publication when a workspace cannot be observed", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		root := t.TempDir()
		workspaceDir := filepath.Join(root, compozyconfig.DirName)
		userFile := filepath.Join(home.HomeDir, compozyconfig.MCPJSONName)
		workspaceFile := filepath.Join(workspaceDir, compozyconfig.MCPJSONName)
		writeMCPDeclarationFile(t, userFile, `{"mcpServers":{"user":{"command":"old"}}}`)
		writeMCPDeclarationFile(t, workspaceFile, `{"mcpServers":{"local":{"command":"retained"}}}`)
		workspaces := mcpDeclarationWorkspaceStub{resolved: map[string]workspacepkg.ResolvedWorkspace{
			"ws-one": {Workspace: workspacepkg.Workspace{ID: "ws-one", RootDir: root}},
		}}
		raw, tools, toolCodec, servers, serverCodec := toolMCPSyncStores(t)
		syncer := newToolMCPSourceSyncerWithConfigProvider(raw, tools, toolCodec, servers, serverCodec,
			toolMCPSyncActor(), discardLogger(), nil,
			daemonConfigMCPDeclarationProvider(&compozyconfig.Config{}, home, workspaces, discardLogger(), nil))
		watcher := mcpDeclarationWatcher{paths: mcpDeclarationPaths(home, workspaces, nil), sync: syncer.Sync}
		assertCommands := func(user, local string) {
			t.Helper()
			rows, err := servers.List(t.Context(), toolMCPSyncActor(), resources.ResourceFilter{})
			if err != nil || len(rows) != 2 {
				t.Fatalf("publication = %+v, %v", rows, err)
			}
			for _, row := range rows {
				want := user
				if row.Spec.Name == "local" {
					want = local
				}
				if row.Spec.Command != want {
					t.Fatalf("%s command = %s, want %s", row.Spec.Name, row.Spec.Command, want)
				}
			}
		}
		if err := watcher.poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		assertCommands("old", "retained")
		if err := os.Rename(workspaceDir, workspaceDir+".held"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(workspaceDir, []byte("not a directory"), 0o600); err != nil {
			t.Fatal(err)
		}
		writeMCPDeclarationFile(t, userFile, `{"mcpServers":{"user":{"command":"changed"}}}`)
		if err := watcher.poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		assertCommands("changed", "retained")
		if err := os.Remove(workspaceDir); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(workspaceDir+".held", workspaceDir); err != nil {
			t.Fatal(err)
		}
		writeMCPDeclarationFile(t, workspaceFile, `{"mcpServers":{"local":{"command":"recovered"}}}`)
		if err := watcher.poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		assertCommands("changed", "recovered")
	})

	t.Run("Should republish edited and removed personal and workspace profile sidecars", func(t *testing.T) {
		t.Parallel()
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		workspaces := mcpDeclarationWorkspaceStub{resolved: map[string]workspacepkg.ResolvedWorkspace{
			"ws-one": {Workspace: workspacepkg.Workspace{ID: "ws-one", RootDir: root}},
		}}
		profile := profilepkg.Profile{ID: "profile-one", Name: "marketing", State: profilepkg.StateActive}
		profiles := mcpDeclarationProfiles{{Profile: profile}}
		provider := daemonConfigMCPDeclarationProvider(
			&compozyconfig.Config{},
			home,
			workspaces,
			discardLogger(),
			profiles,
		)
		var published toolMCPDesiredResources
		watcher := mcpDeclarationWatcher{
			paths: mcpDeclarationPaths(home, workspaces, profiles),
			sync: func(ctx context.Context) error {
				var err error
				published, err = provider(ctx, nil)
				return err
			},
		}
		if err := watcher.poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, dir := range []string{home.HomeDir, filepath.Join(root, compozyconfig.DirName)} {
			path := filepath.Join(dir, compozyconfig.ProfilesDirName, "marketing", compozyconfig.MCPJSONName)
			writeMCPDeclarationFile(t, path, `{"mcpServers":{"docs":{"command":"original"}}}`)
			if err := watcher.poll(t.Context()); err != nil {
				t.Fatal(err)
			}
			if len(published.mcpServers) != 1 || published.mcpServers[0].spec.Command != "original" {
				t.Fatalf("missing publication: %+v", published)
			}
			writeMCPDeclarationFile(t, path, `{"mcpServers":{"docs":{"command":"changed"}}}`)
			if err := watcher.poll(t.Context()); err != nil {
				t.Fatal(err)
			}
			if len(published.mcpServers) != 1 || published.mcpServers[0].spec.Command != "changed" {
				t.Fatalf("stale publication: %+v", published)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := watcher.poll(t.Context()); err != nil {
				t.Fatal(err)
			}
			if len(published.mcpServers) != 0 {
				t.Fatalf("removed declaration survived: %+v", published)
			}
		}
	})

	t.Run("Should publish default profile declarations in their own layers", func(t *testing.T) {
		t.Parallel()
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		writeMCPDeclarationFile(t, filepath.Join(home.ProfilesDir, "default", compozyconfig.MCPJSONName),
			`{"mcpServers":{"personal":{"command":"profile-server"}}}`)
		writeMCPDeclarationFile(
			t,
			filepath.Join(
				root,
				compozyconfig.DirName,
				compozyconfig.ProfilesDirName,
				"default",
				compozyconfig.MCPJSONName,
			),
			`{"mcpServers":{"local":{"command":"workspace-profile-server"}}}`,
		)
		workspaces := mcpDeclarationWorkspaceStub{resolved: map[string]workspacepkg.ResolvedWorkspace{
			"ws-one": {Workspace: workspacepkg.Workspace{ID: "ws-one", RootDir: root}},
		}}
		profile := profilepkg.Profile{ID: store.DefaultProfileID, Name: "default", State: profilepkg.StateActive}
		profiles := mcpDeclarationProfiles{{Profile: profile}}
		provider := daemonConfigMCPDeclarationProvider(
			&compozyconfig.Config{},
			home,
			workspaces,
			discardLogger(),
			profiles,
		)
		desired, err := provider(t.Context(), nil)
		if err != nil || len(desired.mcpServers) != 2 {
			t.Fatalf("default profile declarations = %+v, %v", desired, err)
		}
		for _, input := range desired.mcpServers {
			want := resources.ResourceScope{Kind: resources.ResourceScopeKindProfile, ID: store.DefaultProfileID}
			if input.spec.Name == "local" {
				want = resources.ResourceScope{
					Kind: resources.ResourceScopeKindWorkspaceProfile,
					ID:   "ws-one@pf:default",
				}
			}
			if input.scope != want {
				t.Fatalf("%s scope = %+v, want %+v", input.spec.Name, input.scope, want)
			}
		}
	})

	t.Run("Should keep personal and workspace profile declarations in their owning scopes", func(t *testing.T) {
		t.Parallel()
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		writeMCPDeclarationFile(
			t,
			filepath.Join(home.ProfilesDir, "marketing", compozyconfig.MCPJSONName),
			`{"mcpServers":{"docs":{"command":"personal"}}}`,
		)
		writeMCPDeclarationFile(
			t,
			filepath.Join(
				root,
				compozyconfig.DirName,
				compozyconfig.ProfilesDirName,
				"marketing",
				compozyconfig.MCPJSONName,
			),
			`{"mcpServers":{"docs":{"command":"workspace-profile"}}}`,
		)
		workspaces := mcpDeclarationWorkspaceStub{
			resolved: map[string]workspacepkg.ResolvedWorkspace{
				"ws-one": {Workspace: workspacepkg.Workspace{ID: "ws-one", RootDir: root}},
			},
		}
		profile := profilepkg.Profile{ID: "profile-one", Name: "marketing", State: profilepkg.StateActive}
		profiles := mcpDeclarationProfiles{{Profile: profile}}
		provider := daemonConfigMCPDeclarationProvider(
			&compozyconfig.Config{},
			home,
			workspaces,
			discardLogger(),
			profiles,
		)
		desired, err := provider(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, input := range desired.mcpServers {
			got[string(input.scope.Kind)+"/"+input.scope.ID] = input.spec.Command
		}
		want := map[string]string{
			"profile/profile-one":                   "personal",
			"workspace_profile/ws-one@pf:marketing": "workspace-profile",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("profile ownership = %v, want %v", got, want)
		}
	})

	t.Run("Should publish live user sidecar declarations over the active config", func(t *testing.T) {
		t.Parallel()
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		cfg := compozyconfig.Config{MCPServers: []compozyconfig.MCPServer{{Name: "remote", Command: "old"}}}
		provider := daemonConfigMCPDeclarationProvider(&cfg, home, nil, discardLogger(), nil)
		writeMCPDeclarationFile(t, filepath.Join(home.HomeDir, compozyconfig.MCPJSONName),
			`{"mcpServers":{"remote":{"command":"new"},"added":{"command":"added"}}}`)
		desired, err := provider(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, item := range desired.mcpServers {
			got[item.spec.Name] = item.spec.Command
		}
		if !reflect.DeepEqual(got, map[string]string{"remote": "new", "added": "added"}) {
			t.Fatalf("published = %v", got)
		}
		rolledBack, err := provider(t.Context(), &cfg)
		if err != nil || len(rolledBack.mcpServers) != 1 || rolledBack.mcpServers[0].spec.Command != "old" {
			t.Fatalf("rollback snapshot was replaced by on-disk sidecar: %+v, %v", rolledBack, err)
		}
		cfg.MCPServers = []compozyconfig.MCPServer{{Name: "remote", Command: "new"}, {Name: "added", Command: "added"}}
		writeMCPDeclarationFile(t, filepath.Join(home.HomeDir, compozyconfig.MCPJSONName), `{}`)
		desired, err = provider(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(desired.mcpServers) != 1 || desired.mcpServers[0].spec.Command != "old" {
			t.Fatalf("removed sidecar = %+v", desired.mcpServers)
		}
	})

	t.Run("Should publish inherited user servers only at user scope", func(t *testing.T) {
		t.Parallel()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), ".compozy"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		userServer := compozyconfig.MCPServer{
			Name: "newrelic", Transport: compozyconfig.MCPServerTransportHTTP, URL: "https://user.example/mcp",
		}
		inheritingRoot, overridingRoot := t.TempDir(), t.TempDir()
		writeMCPDeclarationFile(t, filepath.Join(inheritingRoot, compozyconfig.DirName, compozyconfig.MCPJSONName),
			`{"mcpServers":{"local":{"command":"local-server"}}}`)
		writeMCPDeclarationFile(t, filepath.Join(overridingRoot, compozyconfig.DirName, compozyconfig.ConfigName),
			"[[mcp_servers]]\nname = \"newrelic\"\ntransport = \"http\"\nurl = \"https://workspace.example/mcp\"\n")
		overridden := userServer
		overridden.URL = "https://workspace.example/mcp"
		workspaces := mcpDeclarationWorkspaceStub{resolved: map[string]workspacepkg.ResolvedWorkspace{
			"ws-inherit": {
				Workspace: workspacepkg.Workspace{ID: "ws-inherit", RootDir: inheritingRoot},
				Config: compozyconfig.Config{MCPServers: []compozyconfig.MCPServer{
					userServer, {Name: "local", Command: "local-server"},
				}},
			},
			"ws-override": {
				Workspace: workspacepkg.Workspace{ID: "ws-override", RootDir: overridingRoot},
				Config:    compozyconfig.Config{MCPServers: []compozyconfig.MCPServer{overridden}},
			},
		}}
		cfg := compozyconfig.Config{MCPServers: []compozyconfig.MCPServer{userServer}}
		provider := daemonConfigMCPDeclarationProvider(&cfg, homePaths, workspaces, discardLogger(), nil)

		desired, err := provider(t.Context(), nil)
		if err != nil {
			t.Fatalf("provider() error = %v", err)
		}
		got := make(map[string]string, len(desired.mcpServers))
		for i := range desired.mcpServers {
			server := &desired.mcpServers[i]
			got[server.sourceKey] = string(server.scope.Kind) + "/" + server.scope.ID + " " + server.spec.URL
		}
		want := map[string]string{
			"config/global/newrelic":                "user/ https://user.example/mcp",
			"config/workspace/ws-inherit/local":     "workspace/ws-inherit ",
			"config/workspace/ws-override/newrelic": "workspace/ws-override https://workspace.example/mcp",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("published MCP servers = %#v, want %#v", got, want)
		}
	})

	// Invariant: unreadable user config cannot block workspace publication from registered roots.
	// Owner: daemon MCP publication; canonical suite: declaring-scope tests below.
	t.Run("Should hold an unreadable user sidecar while publishing healthy scopes", func(t *testing.T) {
		t.Parallel()
		home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		writeMCPDeclarationFile(t, filepath.Join(home.HomeDir, "mcp.json"), "{broken")
		writeMCPDeclarationFile(
			t,
			filepath.Join(root, compozyconfig.DirName, compozyconfig.ConfigName),
			`[[mcp_servers]]
name = "healthy"
command = "workspace-server"
`,
		)
		workspaces := mcpDeclarationWorkspaceStub{resolved: map[string]workspacepkg.ResolvedWorkspace{
			"ws-healthy": {Workspace: workspacepkg.Workspace{ID: "ws-healthy", RootDir: root}},
		}}
		provider := daemonConfigMCPDeclarationProvider(
			&compozyconfig.Config{},
			home,
			workspaces,
			discardLogger(),
			nil,
		)
		desired, err := provider(t.Context(), nil)
		if err != nil || len(desired.mcpServers) != 1 ||
			desired.mcpServers[0].sourceKey != "config/workspace/ws-healthy/healthy" {
			t.Fatalf("independent publication = %+v, %v", desired, err)
		}
		if !slices.Equal(desired.heldMCPScopes, []resources.ResourceScope{{Kind: resources.ResourceScopeKindUser}}) {
			t.Fatalf("held scopes = %+v", desired.heldMCPScopes)
		}
	})

	t.Run("Should hold an unreadable workspace and keep publishing every other scope", func(t *testing.T) {
		t.Parallel()
		homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), ".compozy"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		brokenRoot, healthyRoot := t.TempDir(), t.TempDir()
		writeMCPDeclarationFile(t, filepath.Join(brokenRoot, compozyconfig.DirName, compozyconfig.MCPJSONName),
			`{"mcpServers":`)
		writeMCPDeclarationFile(t, filepath.Join(healthyRoot, compozyconfig.DirName, compozyconfig.MCPJSONName),
			`{"mcpServers":{"local":{"command":"local-server"}}}`)
		local := compozyconfig.MCPServer{Name: "local", Command: "local-server"}
		workspaces := mcpDeclarationWorkspaceStub{resolved: map[string]workspacepkg.ResolvedWorkspace{
			"ws-broken": {
				Workspace: workspacepkg.Workspace{ID: "ws-broken", RootDir: brokenRoot},
				Config:    compozyconfig.Config{MCPServers: []compozyconfig.MCPServer{local}},
			},
			"ws-healthy": {
				Workspace: workspacepkg.Workspace{ID: "ws-healthy", RootDir: healthyRoot},
				Config:    compozyconfig.Config{MCPServers: []compozyconfig.MCPServer{local}},
			},
		}}
		cfg := compozyconfig.Config{MCPServers: []compozyconfig.MCPServer{{
			Name: "newrelic", Transport: compozyconfig.MCPServerTransportHTTP, URL: "https://user.example/mcp",
		}}}
		provider := daemonConfigMCPDeclarationProvider(&cfg, homePaths, workspaces, discardLogger(), nil)

		desired, err := provider(t.Context(), nil)
		if err != nil {
			t.Fatalf("provider() error = %v, want the unreadable workspace held, not a failed pass", err)
		}
		keys := make([]string, 0, len(desired.mcpServers))
		for i := range desired.mcpServers {
			keys = append(keys, desired.mcpServers[i].sourceKey)
		}
		slices.Sort(keys)
		if want := []string{"config/global/newrelic", "config/workspace/ws-healthy/local"}; !slices.Equal(keys, want) {
			t.Fatalf("published MCP servers = %#v, want %#v", keys, want)
		}
		held := resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-broken"}
		if !slices.Equal(desired.heldMCPScopes, []resources.ResourceScope{held}) {
			t.Fatalf("held scopes = %#v, want only %#v", desired.heldMCPScopes, held)
		}
	})
}

func writeMCPDeclarationFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}
}

type mcpDeclarationProfiles []profilepkg.WithCounts

func (p mcpDeclarationProfiles) List(context.Context) ([]profilepkg.WithCounts, error) { return p, nil }
