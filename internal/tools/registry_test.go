package tools

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/redact"
)

type registryTestProvider struct {
	source      SourceRef
	descriptors []Descriptor
	list        func() []Descriptor
	listScoped  func(Scope) []Descriptor
	handles     map[ToolID]Handle
	resolveErr  map[ToolID]error
	deferred    bool
}

var _ Provider = registryTestProvider{}

type projectionAvailabilityTestProvider struct {
	registryTestProvider
	availability func(context.Context, Scope, []ToolID) map[ToolID]Availability
}

var _ ProjectionAvailabilityProvider = (*projectionAvailabilityTestProvider)(nil)

func (p *projectionAvailabilityTestProvider) ProjectionAvailability(
	ctx context.Context, scope Scope, ids []ToolID,
) map[ToolID]Availability {
	return p.availability(ctx, scope, ids)
}

// workspaceAvailabilityTestProvider lists the same tools for every session of a workspace, as extensions do.
type workspaceAvailabilityTestProvider struct {
	projectionAvailabilityTestProvider
}

var _ ProjectionScopeProvider = (*workspaceAvailabilityTestProvider)(nil)

func (p *workspaceAvailabilityTestProvider) ProjectionScope(scope Scope) Scope {
	return Scope{ProfileID: scope.ProfileID, WorkspaceID: scope.WorkspaceID}
}

func (p registryTestProvider) ID() SourceRef {
	return p.source
}

func (p registryTestProvider) DeferInitialDiscovery() bool {
	return p.deferred
}

func (p registryTestProvider) List(_ context.Context, scope Scope) ([]Descriptor, error) {
	if p.listScoped != nil {
		return append([]Descriptor(nil), p.listScoped(scope)...), nil
	}
	if p.list != nil {
		return append([]Descriptor(nil), p.list()...), nil
	}
	return append([]Descriptor(nil), p.descriptors...), nil
}

func (p registryTestProvider) Resolve(_ context.Context, _ Scope, id ToolID) (Handle, bool, error) {
	if err, ok := p.resolveErr[id]; ok {
		return nil, false, err
	}
	handle, ok := p.handles[id]
	return handle, ok, nil
}

type scopedListingTestProvider struct {
	registryTestProvider
	calls      atomic.Int64
	fail       atomic.Bool
	beforeList func(context.Context) error
}

var _ ProjectionScopeProvider = (*scopedListingTestProvider)(nil)

func (p *scopedListingTestProvider) List(ctx context.Context, scope Scope) ([]Descriptor, error) {
	p.calls.Add(1)
	if p.fail.Load() {
		return nil, errors.New("listing failed")
	}
	if p.beforeList != nil {
		if err := p.beforeList(ctx); err != nil {
			return nil, err
		}
	}
	return p.registryTestProvider.List(ctx, scope)
}

func (p *scopedListingTestProvider) ProjectionScope(scope Scope) Scope {
	return Scope{ProfileID: scope.ProfileID, WorkspaceID: scope.WorkspaceID}
}

type registryTestHandle struct {
	descriptor   Descriptor
	availability Availability
	result       ToolResult
	callErr      error
	call         func(context.Context, CallRequest) (ToolResult, error)
}

var _ Handle = (*registryTestHandle)(nil)

func (h *registryTestHandle) Descriptor() Descriptor {
	return h.descriptor
}

func (h *registryTestHandle) Availability(_ context.Context, _ Scope) Availability {
	return h.availability
}

func (h *registryTestHandle) Call(ctx context.Context, req CallRequest) (ToolResult, error) {
	if h.call != nil {
		return h.call(ctx, req)
	}
	if h.callErr != nil {
		return ToolResult{}, h.callErr
	}
	if len(h.result.Content) > 0 || len(h.result.Structured) > 0 || h.result.Preview != "" {
		return h.result, nil
	}
	return ToolResult{Content: []ToolContent{{Type: "text", Text: "ok"}}}, nil
}

type staticPolicyEvaluator struct {
	decision EffectiveToolDecision
}

var _ PolicyEvaluator = staticPolicyEvaluator{}

func (e staticPolicyEvaluator) Evaluate(_ context.Context, _ Scope, _ Descriptor) (EffectiveToolDecision, error) {
	return e.decision, nil
}

func TestRuntimeRegistryIndexingAndCollisions(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	t.Run("Should drop only the invalid descriptor introduced by a dynamic provider reindex", func(t *testing.T) {
		t.Parallel()

		descriptor := validDescriptor()
		sibling := descriptorWithID(ToolIDLoopStatus, "Read Task")
		provider := registryTestProvider{
			source: descriptor.Source,
			list: func() []Descriptor {
				return []Descriptor{descriptor, sibling}
			},
		}
		registry, err := NewRegistry(WithProviders(provider))
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}
		views, err := registry.DiagnosticProjection(t.Context(), Scope{})
		if err != nil {
			t.Fatalf("DiagnosticProjection(initial) error = %v", err)
		}
		requireToolIDs(t, views, descriptor.ID, sibling.ID)
		descriptor.InputSchema = json.RawMessage(`{"type":false}`)
		views, err = registry.DiagnosticProjection(t.Context(), Scope{})
		if err != nil {
			t.Fatalf("DiagnosticProjection(invalid sibling) error = %v", err)
		}
		requireToolIDs(t, views, sibling.ID)
	})

	t.Run("Should keep native tools callable when a dynamic provider fails to list", func(t *testing.T) {
		t.Parallel()

		native := validDescriptor()
		nativeProvider, err := NewNativeProvider(native.Source, NativeTool{
			Descriptor: native,
			Call: func(context.Context, Scope, CallRequest) (ToolResult, error) {
				return ToolResult{Structured: json.RawMessage(`{"ok":true}`)}, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		healthy := descriptorWithID(ToolIDLoopStatus, "Read Task")
		broken := &scopedListingTestProvider{registryTestProvider: providerWithDescriptors(
			SourceRef{Kind: SourceExtension, Owner: "broken"},
		)}
		broken.fail.Store(true)
		registry, err := NewRegistry(WithProviders(
			nativeProvider, broken, providerWithDescriptors(healthy.Source, healthy),
		))
		if err != nil {
			t.Fatal(err)
		}
		views, err := registry.SessionProjection(t.Context(), Scope{})
		if err != nil {
			t.Fatalf("SessionProjection with a failed provider error = %v", err)
		}
		requireToolIDs(t, views, native.ID, healthy.ID)
		result, err := registry.Call(t.Context(), Scope{ProfileID: "profile-a"},
			CallRequest{ToolID: native.ID, Input: json.RawMessage(`{}`)})
		if err != nil || string(result.Structured) != `{"ok":true}` {
			t.Fatalf("native Call with a failed provider = %+v, %v", result, err)
		}

		// The caller's own cancellation still aborts the aggregate listing.
		ctx, cancel := context.WithCancel(t.Context())
		broken.fail.Store(false)
		broken.beforeList = func(context.Context) error {
			cancel()
			return context.Canceled
		}
		if _, err := registry.SessionProjection(ctx, Scope{}); !errors.Is(err, context.Canceled) &&
			!errors.Is(err, ErrToolCanceled) {
			t.Fatalf("SessionProjection after caller cancellation error = %v, want the caller cancellation", err)
		}
	})

	t.Run("Should recompute native conflicts and ordering when dynamic providers change", func(t *testing.T) {
		t.Parallel()

		descriptor := validDescriptor()
		provider, err := NewNativeProvider(descriptor.Source, NativeTool{
			Descriptor: descriptor,
			Call: func(context.Context, Scope, CallRequest) (ToolResult, error) {
				return ToolResult{}, nil
			},
		})
		if err != nil {
			t.Fatalf("NewNativeProvider() error = %v", err)
		}
		first := descriptorWithID(ToolIDLoopStatus, "Read Task")
		last := descriptorWithID(ToolIDToolList, "List Tools")
		descriptors := []Descriptor{last, descriptor, first}
		dynamic := providerWithDescriptors(descriptor.Source, descriptors...)
		dynamic.list = func() []Descriptor { return descriptors }
		registry, err := NewRegistry(WithProviders(provider, dynamic))
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}
		views, err := registry.OperatorProjection(t.Context(), Scope{Operator: true})
		if err != nil {
			t.Fatalf("OperatorProjection(conflicted) error = %v", err)
		}
		requireToolIDs(t, views, descriptor.ID, first.ID, last.ID)
		requireViewReason(t, views, descriptor.ID, ReasonConflictedID)
		descriptors = []Descriptor{last, first}
		views, err = registry.SessionProjection(t.Context(), Scope{})
		if err != nil {
			t.Fatalf("SessionProjection(recovered) error = %v", err)
		}
		ids := make([]ToolID, len(views))
		for i := range views {
			ids[i] = views[i].Descriptor.ID
		}
		if want := []ToolID{first.ID, descriptor.ID, last.ID}; !slices.Equal(ids, want) {
			t.Fatalf("SessionProjection(recovered) IDs = %#v, want ordered IDs %#v", ids, want)
		}
	})

	t.Run("Should mark duplicate canonical IDs as conflicted and hide from session projection", func(t *testing.T) {
		t.Parallel()

		descriptor := validDescriptor()
		provider := providerWithDescriptors(SourceRef{Kind: SourceBuiltin, Owner: "daemon"}, descriptor, descriptor)
		registry, err := NewRegistry(WithProviders(provider))
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}
		operatorViews, err := registry.OperatorProjection(ctx, Scope{Operator: true})
		if err != nil {
			t.Fatalf("OperatorProjection() error = %v", err)
		}
		if got, want := len(operatorViews), 1; got != want {
			t.Fatalf("len(operatorViews) = %d, want %d", got, want)
		}
		if !operatorViews[0].Availability.Conflicted {
			t.Fatalf("operator view availability = %#v, want conflicted", operatorViews[0].Availability)
		}
		requireDecisionReason(t, operatorViews[0].Decision, ReasonConflictedID)
		sessionViews, err := registry.SessionProjection(ctx, Scope{})
		if err != nil {
			t.Fatalf("SessionProjection() error = %v", err)
		}
		if len(sessionViews) != 0 {
			t.Fatalf("sessionViews = %#v, want empty", sessionViews)
		}
	})

	t.Run("Should replace descriptor metadata after a provider reindex", func(t *testing.T) {
		t.Parallel()

		first := validDescriptor()
		first.ToolPresentation = NewToolPresentation(first.DisplayTitle, "Reading skill", "arg:name")
		second := validDescriptor()
		second.ID = "compozy__skill_search"
		second.Backend.NativeName = "skill_search"
		second.ToolPresentation = NewToolPresentation(second.DisplayTitle, "Searching skills", "query")
		descriptors := []Descriptor{first, second}
		provider := registryTestProvider{
			source: first.Source,
			list: func() []Descriptor {
				return descriptors
			},
		}
		registry, err := NewRegistry(WithProviders(provider))
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}
		if _, err := registry.DiagnosticProjection(ctx, Scope{Operator: true}); err != nil {
			t.Fatalf("DiagnosticProjection(initial) error = %v", err)
		}
		metadata, ok := registry.LookupToolMetadata("", second.ID.String())
		if !ok {
			t.Fatal("LookupToolMetadata(initial) ok = false, want true")
		}
		if metadata.ReadOnly != second.ReadOnly {
			t.Fatalf("read-only metadata=%v, descriptor=%v", metadata.ReadOnly, second.ReadOnly)
		}
		secondPresentation := second.Presentation()
		if got, want := metadata.FriendlyVerb, secondPresentation.FriendlyVerb; got != want {
			t.Fatalf("LookupToolMetadata(initial).FriendlyVerb = %q, want %q", got, want)
		}

		descriptors = []Descriptor{first}
		if _, err := registry.DiagnosticProjection(ctx, Scope{Operator: true}); err != nil {
			t.Fatalf("DiagnosticProjection(reindex) error = %v", err)
		}
		if metadata, ok := registry.LookupToolMetadata("", second.ID.String()); ok {
			t.Fatalf("LookupToolMetadata(removed) = %#v, true; want zero, false", metadata)
		}
	})

	t.Run("Should isolate descriptor metadata across concurrent workspace reindexes", func(t *testing.T) {
		t.Parallel()

		descriptor := validDescriptor()
		removedFromWorkspaceA := false
		provider := registryTestProvider{
			source: descriptor.Source,
			listScoped: func(scope Scope) []Descriptor {
				scoped := cloneDescriptor(descriptor)
				switch scope.WorkspaceID {
				case "":
					scoped.ToolPresentation = NewToolPresentation(scoped.DisplayTitle, "Global lookup", "arg:query")
					scoped.Source.Scope = "global"
				case "ws-a":
					if removedFromWorkspaceA {
						return nil
					}
					scoped.ToolPresentation = NewToolPresentation(scoped.DisplayTitle, "Workspace A lookup", "arg:a")
					scoped.Source.Scope = "workspace"
					scoped.Source.WorkspaceID = "ws-a"
				case "ws-b":
					scoped.ToolPresentation = NewToolPresentation(scoped.DisplayTitle, "Workspace B lookup", "arg:b")
					scoped.Source.Scope = "workspace"
					scoped.Source.WorkspaceID = "ws-b"
				default:
					return nil
				}
				return []Descriptor{scoped}
			},
		}
		registry, err := NewRegistry(WithProviders(provider))
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}
		if _, err := registry.DiagnosticProjection(ctx, Scope{Operator: true}); err != nil {
			t.Fatalf("DiagnosticProjection(global) error = %v", err)
		}

		type projectionResult struct {
			workspaceID string
			err         error
		}
		start := make(chan struct{})
		results := make(chan projectionResult, 2)
		for _, scope := range []Scope{{WorkspaceID: "ws-a"}, {WorkspaceID: "ws-b"}} {
			go func() {
				<-start
				_, projectionErr := registry.DiagnosticProjection(ctx, scope)
				results <- projectionResult{workspaceID: scope.WorkspaceID, err: projectionErr}
			}()
		}
		close(start)
		for range 2 {
			result := <-results
			if result.err != nil {
				t.Fatalf("DiagnosticProjection(%s) error = %v", result.workspaceID, result.err)
			}
		}

		for _, expected := range []struct {
			workspaceID  string
			friendlyVerb string
		}{
			{workspaceID: "ws-a", friendlyVerb: "Workspace A lookup"},
			{workspaceID: "ws-b", friendlyVerb: "Workspace B lookup"},
			{workspaceID: "ws-c", friendlyVerb: "Global lookup"},
		} {
			metadata, ok := registry.LookupToolMetadata(expected.workspaceID, descriptor.ID.String())
			if !ok {
				t.Fatalf("LookupToolMetadata(%s) ok = false, want true", expected.workspaceID)
			}
			if got := metadata.FriendlyVerb; got != expected.friendlyVerb {
				t.Fatalf(
					"LookupToolMetadata(%s).FriendlyVerb = %q, want %q",
					expected.workspaceID,
					got,
					expected.friendlyVerb,
				)
			}
		}

		removedFromWorkspaceA = true
		if _, err := registry.DiagnosticProjection(ctx, Scope{WorkspaceID: "ws-a"}); err != nil {
			t.Fatalf("DiagnosticProjection(ws-a removal) error = %v", err)
		}
		if metadata, ok := registry.LookupToolMetadata("ws-a", descriptor.ID.String()); ok {
			t.Fatalf("LookupToolMetadata(ws-a removed) = %#v, true; want zero, false", metadata)
		}
		metadata, ok := registry.LookupToolMetadata("ws-b", descriptor.ID.String())
		if !ok || metadata.FriendlyVerb != "Workspace B lookup" {
			t.Fatalf("LookupToolMetadata(ws-b after ws-a removal) = %#v, %v", metadata, ok)
		}
	})

	t.Run("Should exclude workspace metadata from the global fallback", func(t *testing.T) {
		t.Parallel()

		descriptor := validDescriptor()
		descriptor.ToolPresentation = NewToolPresentation(
			descriptor.DisplayTitle,
			"Workspace A secret lookup",
			"arg:private",
		)
		descriptor.Source.Scope = "workspace"
		descriptor.Source.WorkspaceID = "ws-a"
		registry, err := NewRegistry(WithProviders(registryTestProvider{
			source:      descriptor.Source,
			descriptors: []Descriptor{descriptor},
		}))
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}
		if _, err := registry.DiagnosticProjection(ctx, Scope{Operator: true}); err != nil {
			t.Fatalf("DiagnosticProjection(global) error = %v", err)
		}
		for _, workspaceID := range []string{"ws-a", "ws-b"} {
			if metadata, ok := registry.LookupToolMetadata(workspaceID, descriptor.ID.String()); ok {
				t.Fatalf(
					"LookupToolMetadata(%s before scoped index) = %#v, true; want zero, false",
					workspaceID,
					metadata,
				)
			}
		}

		if _, err := registry.DiagnosticProjection(ctx, Scope{WorkspaceID: "ws-a"}); err != nil {
			t.Fatalf("DiagnosticProjection(ws-a) error = %v", err)
		}
		metadata, ok := registry.LookupToolMetadata("ws-a", descriptor.ID.String())
		if !ok || metadata.FriendlyVerb != "Workspace A secret lookup" {
			t.Fatalf("LookupToolMetadata(ws-a after scoped index) = %#v, %v", metadata, ok)
		}
		if metadata, ok := registry.LookupToolMetadata("ws-b", descriptor.ID.String()); ok {
			t.Fatalf("LookupToolMetadata(ws-b) = %#v, true; want zero, false", metadata)
		}
	})

	t.Run("Should mark sanitized external name collisions with specific reason code", func(t *testing.T) {
		t.Parallel()

		first := mcpDescriptor("mcp__github__create_issue", "github", "create issue")
		second := mcpDescriptor("mcp__github__create_issue", "github", "create-issue")
		provider := providerWithDescriptors(first.Source, first, second)
		registry, err := NewRegistry(WithProviders(provider))
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}
		views, err := registry.OperatorProjection(ctx, Scope{Operator: true})
		if err != nil {
			t.Fatalf("OperatorProjection() error = %v", err)
		}
		if got, want := len(views), 1; got != want {
			t.Fatalf("len(views) = %d, want %d", got, want)
		}
		if !slices.Contains(views[0].Availability.ReasonCodes, ReasonConflictedSanitizedName) {
			t.Fatalf("availability reasons = %#v, want sanitized collision", views[0].Availability.ReasonCodes)
		}
	})

	t.Run("Should fail closed on over length canonical IDs", func(t *testing.T) {
		t.Parallel()

		descriptor := validDescriptor()
		descriptor.ID = ToolID("compozy__" + longASCII(65))
		sibling := descriptorWithID(ToolIDLoopStatus, "Read Task")
		provider := providerWithDescriptors(SourceRef{Kind: SourceBuiltin, Owner: "daemon"}, descriptor, sibling)
		registry, err := NewRegistry(WithProviders(provider))
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}
		// The over length ID never reaches the projection; its valid sibling still does.
		views, err := registry.OperatorProjection(ctx, Scope{Operator: true})
		if err != nil {
			t.Fatalf("OperatorProjection() error = %v", err)
		}
		requireToolIDs(t, views, sibling.ID)
	})
}

// External projection validation must sort its own copy of an immutable MCP listing.
func TestExternalProjectionFingerprintBorrowedMCP(t *testing.T) {
	// This test keeps the process-wide secret registry stable between two reads.

	t.Run("Should preserve the borrowed MCP descriptor order during fingerprinting", func(t *testing.T) {
		const marker = "mcp-borrowed-view-fixture-6dd4"
		source := SourceRef{Kind: SourceMCP, Owner: "docs", RawServerName: "docs", Scope: mcpSourceScopeUser}
		descriptors := []MCPToolDescriptor{
			{RawName: "z_last", Description: marker, InputSchema: json.RawMessage(`{"type":"object"}`)},
			{RawName: "a_first", InputSchema: json.RawMessage(`{"type":"object"}`)},
		}
		provider, err := NewMCPProvider(MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
			return []SourceRef{source}, nil
		}), newFakeMCPExecutor(descriptors), nil, WithMCPBackgroundDiscovery(nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := provider.normalizeDiscoveryMode(source, descriptors, false); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(redact.RegisterRequiredSecret(marker))
		borrowed, complete, err := provider.listProjectionBorrowed(t.Context(), Scope{})
		if err != nil || !complete || len(borrowed) != 2 || borrowed[0].Source.RawToolName != "z_last" ||
			borrowed[0].Description != redact.Marker {
			t.Fatalf(
				"expected a borrowed unsorted redacted view, got %v, complete=%t, error=%v",
				borrowed,
				complete,
				err,
			)
		}
		registry := newMCPRegistry(t, provider)
		if _, err := registry.ExternalProjectionFingerprint(t.Context(), Scope{}); err != nil {
			t.Fatal(err)
		}
		if borrowed[0].Source.RawToolName != "z_last" || borrowed[1].Source.RawToolName != "a_first" {
			t.Fatal("fingerprinting reordered the cached descriptor slice")
		}
	})
}

func TestRuntimeRegistryProjections(t *testing.T) {
	// Invariant: slow projection work cannot block other keys, and a shared wait is cancelable.
	// Owner: registry projection memoization; canonical suite: TestRuntimeRegistryProjections.
	t.Run("Should isolate in-flight projection builds by key", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			cache := &projectionMemo[string, string]{}
			build := func() (string, bool, error) { return "cached", true, nil }
			if _, err := cache.load(t.Context(), "peer", build); err != nil {
				t.Fatal(err)
			}
			release := make(chan struct{})
			built := make(chan error, 1)
			go func() {
				_, err := cache.load(t.Context(), "slow", func() (string, bool, error) {
					<-release
					return "slow result", true, nil
				})
				built <- err
			}()
			synctest.Wait()

			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if got, err := cache.load(ctx, "peer", build); err != nil || got != "cached" {
				t.Errorf("peer result = %q, %v", got, err)
			}
			if _, err := cache.load(ctx, "slow", build); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("same-key wait error = %v, want deadline", err)
			}
			close(release)
			if err := <-built; err != nil {
				t.Fatal(err)
			}
			if got, err := cache.load(t.Context(), "slow", build); err != nil || got != "slow result" {
				t.Fatalf("shared result = %q, %v", got, err)
			}
		})
	})

	t.Run(
		"Should keep static native availability separate from policy, conflicts and scoped checks",
		func(t *testing.T) {
			t.Parallel()

			fixed := descriptorWithID("compozy__fixed", "Fixed")
			scoped := descriptorWithID("compozy__scoped", "Scoped")
			hidden := descriptorWithID("compozy__hidden", "Hidden")
			call := func(context.Context, Scope, CallRequest) (ToolResult, error) { return ToolResult{}, nil }
			check := &NativeAvailabilityGroup{Check: func(_ context.Context, scope Scope) Availability {
				if scope.SessionID == "ready" {
					return Available()
				}
				return Unavailable(ReasonDependencyMissing)
			}}
			native, err := NewNativeProvider(fixed.Source,
				NativeTool{Descriptor: fixed, Call: call},
				NativeTool{Descriptor: scoped, Call: call, Availability: check},
				NativeTool{Descriptor: hidden, Call: call},
			)
			if err != nil {
				t.Fatal(err)
			}
			inputs := DefaultPolicyInputs()
			inputs.Session.Enforced = true
			inputs.Session.Tools = []ToolID{fixed.ID, scoped.ID}
			r, err := NewRegistry(WithProviders(native), WithPolicyInputs(inputs, ToolsetCatalog{}))
			if err != nil {
				t.Fatal(err)
			}
			ctx := r.ReadContext(t.Context())
			for _, session := range []string{"ready", "offline", "ready"} {
				views, err := r.SessionProjection(ctx, Scope{SessionID: session})
				if err != nil {
					t.Fatal(err)
				}
				want := []ToolID{fixed.ID}
				if session == "ready" {
					want = append(want, scoped.ID)
				}
				requireToolIDs(t, views, want...)
				available := Available()
				available.Registered = true
				if !reflect.DeepEqual(views[0].Availability, available) {
					t.Fatalf("static availability = %+v, want %+v", views[0].Availability, available)
				}
			}

			conflict, err := NewRegistry(WithProviders(native, providerWithDescriptors(fixed.Source, fixed)))
			if err != nil {
				t.Fatal(err)
			}
			views, err := conflict.DiagnosticProjection(conflict.ReadContext(t.Context()), Scope{SessionID: "ready"})
			if err != nil {
				t.Fatal(err)
			}
			requireViewReason(t, views, fixed.ID, ReasonConflictedID)
		},
	)

	t.Run("Should retain conflicts after native availability was classified in the same read", func(t *testing.T) {
		t.Parallel()
		descriptor := validDescriptor()
		native, err := NewNativeProvider(descriptor.Source, NativeTool{
			Descriptor: descriptor,
			Call:       func(context.Context, Scope, CallRequest) (ToolResult, error) { return ToolResult{}, nil },
			Availability: &NativeAvailabilityGroup{
				Check: func(context.Context, Scope) Availability { return Available() },
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		registry, err := NewRegistry(WithProviders(native, providerWithDescriptors(descriptor.Source, descriptor)))
		if err != nil {
			t.Fatal(err)
		}
		ctx := registry.ReadContext(t.Context())
		registry.ProjectionVisibility(ctx, Scope{})
		views, err := registry.DiagnosticProjection(ctx, Scope{})
		if err != nil || len(views) != 1 || !views[0].Availability.Conflicted {
			t.Fatalf("classified conflict = %+v, %v", views, err)
		}
		requireViewReason(t, views, descriptor.ID, ReasonConflictedID)
		visible, err := registry.SessionProjection(ctx, Scope{})
		if err != nil || len(visible) != 0 {
			t.Fatalf("conflicted session projection = %+v, %v", visible, err)
		}
	})
	// Invariant: a policy projection built from a partial provider listing never enters the shared memo.
	// Owner: registry projection memoization; canonical suite: TestRuntimeRegistryProjections.
	t.Run("Should not memoize a policy projection built from a partial listing", func(t *testing.T) {
		t.Parallel()
		valid := descriptorWithID(ToolIDLoopStatus, "Read Task")
		invalid := descriptorWithID(ToolIDToolList, "List Tools")
		invalid.InputSchema = json.RawMessage(`{"type":"not-a-schema-type"}`)
		provider := &scopedListingTestProvider{
			registryTestProvider: providerWithDescriptors(valid.Source, valid, invalid),
		}
		registry, err := NewRegistry(WithProviders(provider))
		if err != nil {
			t.Fatal(err)
		}
		ctx := WithCachedMCPProjection(WithProjectionListings(t.Context(), NewProjectionListings()))
		scope := Scope{SessionID: "sess-a", WorkspaceID: "ws-1"}
		before := provider.calls.Load()
		for range 2 {
			views, err := registry.PolicyProjection(ctx, scope, DefaultPolicyInputs())
			if err != nil {
				t.Fatal(err)
			}
			requireToolIDs(t, views, valid.ID)
		}
		if calls := provider.calls.Load() - before; calls != 2 {
			t.Fatalf("partial projection listed %d times across two passes, want 2", calls)
		}
	})
	t.Run("Should reject changed schemas after a valid catalog was cached", func(t *testing.T) {
		t.Parallel()
		descriptor := validDescriptor()
		provider := providerWithDescriptors(descriptor.Source, descriptor)
		provider.list = func() []Descriptor { return []Descriptor{descriptor} }
		registry, err := NewRegistry(WithProviders(provider))
		if err != nil {
			t.Fatal(err)
		}
		for _, scope := range []Scope{{WorkspaceID: "first"}, {WorkspaceID: "second"}} {
			if _, err := registry.OperatorProjection(t.Context(), scope); err != nil {
				t.Fatal(err)
			}
		}
		descriptor.InputSchema = json.RawMessage(`{"type":"not-a-schema-type"}`)
		// The cached valid catalog is not reused: the changed descriptor drops out of every scope.
		for _, scope := range []Scope{{WorkspaceID: "first"}, {WorkspaceID: "second"}} {
			views, err := registry.OperatorProjection(t.Context(), scope)
			if err != nil {
				t.Fatalf("OperatorProjection(%s) error = %v", scope.WorkspaceID, err)
			}
			requireToolIDs(t, views)
		}
	})
	// Invariant: a visibility class and its view use the same native availability snapshot.
	// Owner: registry projection reads; canonical suite: runtime projections.
	t.Run("Should share native availability between classification and projection", func(t *testing.T) {
		t.Parallel()
		descriptor := validDescriptor()
		calls := 0
		provider, err := NewNativeProvider(descriptor.Source, NativeTool{
			Descriptor: descriptor,
			Call:       func(context.Context, Scope, CallRequest) (ToolResult, error) { return ToolResult{}, nil },
			Availability: &NativeAvailabilityGroup{Check: func(context.Context, Scope) Availability {
				calls++
				if calls == 1 {
					return Available()
				}
				return Unavailable(ReasonDependencyMissing)
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		registry, err := NewRegistry(WithProviders(provider))
		if err != nil {
			t.Fatal(err)
		}
		ctx := registry.ReadContext(t.Context())
		class, known := registry.ProjectionVisibility(ctx, Scope{})
		if !known {
			t.Fatal("unknown visibility")
		}
		views, err := registry.SessionProjection(ctx, Scope{})
		if err != nil || len(views) != 1 {
			t.Fatalf("snapshot = %+v, %v", views, err)
		}
		again, known := registry.ProjectionVisibility(ctx, Scope{})
		if !known || class != again || calls != 1 {
			t.Fatalf("class changed or availability repeated: calls=%d", calls)
		}
		views, err = registry.SessionProjection(t.Context(), Scope{})
		if err != nil || len(views) != 0 {
			t.Fatalf("fresh snapshot = %+v, %v", views, err)
		}
	})

	// Invariant: external fingerprints describe the same providers regardless of sibling read order.
	// Owner: registry projection inputs; canonical suite: runtime projections.
	t.Run("Should hash only each provider's own availability", func(t *testing.T) {
		t.Parallel()
		first, second := validDescriptor(), validDescriptor()
		second.ID = "compozy__second"
		firstProvider := providerWithDescriptors(first.Source, first)
		secondProvider := providerWithDescriptors(second.Source, second)
		registry, err := NewRegistry(WithProviders(firstProvider, secondProvider))
		if err != nil {
			t.Fatal(err)
		}
		ctx := registry.ReadContext(EnsureProjectionListings(t.Context()))
		if _, err := registry.DiagnosticProjection(ctx, Scope{}); err != nil {
			t.Fatal(err)
		}
		afterSibling, err := registry.ExternalProjectionFingerprint(ctx, Scope{})
		if err != nil {
			t.Fatal(err)
		}
		fresh, err := registry.ExternalProjectionFingerprint(t.Context(), Scope{})
		if err != nil || afterSibling != fresh {
			t.Fatalf("fingerprint after sibling = %q, fresh = %q, error=%v", afterSibling, fresh, err)
		}
		secondProvider.handles[second.ID].(*registryTestHandle).availability = Unavailable(ReasonDependencyMissing)
		changed, err := registry.ExternalProjectionFingerprint(t.Context(), Scope{})
		if err != nil {
			t.Fatal(err)
		}
		const width = 2 * sha256.Size
		if len(fresh) != 2*width || len(changed) != len(fresh) {
			t.Fatalf("fingerprint lengths = %d and %d; want %d", len(fresh), len(changed), 2*width)
		}
		if changed[:width] != fresh[:width] || changed[width:] == fresh[width:] {
			t.Fatal("the availability change must update only the second provider's fingerprint")
		}
	})
	// Invariant: sibling views share policy/index/availability, while returned schemas remain caller-owned.
	// Owner: registry read boundary; canonical suite: runtime projections.
	t.Run("Should share one read without leaking schema mutations", func(t *testing.T) {
		t.Parallel()
		descriptor := validDescriptor()
		var lists, availabilities int
		provider := &projectionAvailabilityTestProvider{
			registryTestProvider: providerWithDescriptors(descriptor.Source, descriptor),
			availability: func(_ context.Context, _ Scope, ids []ToolID) map[ToolID]Availability {
				availabilities++
				return map[ToolID]Availability{ids[0]: Available()}
			},
		}
		provider.list = func() []Descriptor { lists++; return []Descriptor{descriptor} }
		resolver := &mutablePolicyInputResolver{inputs: DefaultPolicyInputs()}
		registry, err := NewRegistry(WithProviders(provider), WithPolicyInputResolver(resolver, ToolsetCatalog{}))
		if err != nil {
			t.Fatal(err)
		}
		ctx := registry.ReadContext(t.Context())
		views, err := registry.SessionProjection(ctx, Scope{WorkspaceID: "ws-a", ProfileID: "pf-a"})
		if err != nil || len(views) != 1 {
			t.Fatalf("projection = %+v, %v", views, err)
		}
		views[0].Descriptor.InputSchema[0] = '['
		views, err = registry.DiagnosticProjection(ctx, Scope{WorkspaceID: "ws-a", ProfileID: "pf-a"})
		if err != nil || len(views) != 1 || views[0].Descriptor.InputSchema[0] != '{' {
			t.Fatalf("sibling projection = %+v, %v", views, err)
		}
		if lists != 1 || resolver.resolveCalls != 1 || availabilities != 1 {
			t.Fatalf("lists/policy/availability = %d/%d/%d, want 1/1/1", lists, resolver.resolveCalls, availabilities)
		}
		if _, err := registry.DiagnosticProjection(ctx, Scope{WorkspaceID: "ws-b", ProfileID: "pf-a"}); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.DiagnosticProjection(ctx, Scope{WorkspaceID: "ws-a", ProfileID: "pf-b"}); err != nil {
			t.Fatal(err)
		}
		if lists != 3 || resolver.resolveCalls != 3 {
			t.Fatalf("scopes shared: lists=%d policy=%d", lists, resolver.resolveCalls)
		}
		if _, err := registry.PolicyProjection(t.Context(), Scope{}, DefaultPolicyInputs()); err != nil {
			t.Fatal(err)
		}
		if availabilities != 3 {
			t.Fatal("authority consulted backend availability")
		}
	})
	t.Parallel()

	// Invariant: entitlement changes the advertised catalog, transient health never does (UT-029/UT-113).
	// Owner: registry projection; canonical suite: TestRuntimeRegistryProjections.
	t.Run(
		"Should retain advertised extension tools through health loss and withdraw auth or policy loss",
		func(t *testing.T) {
			t.Parallel()
			descriptor := descriptorWithID("ext__notes__ping", "Ping")
			descriptor.Source = SourceRef{Kind: SourceExtension, Owner: "notes"}
			descriptor.Backend = BackendRef{Kind: BackendExtensionHost, ExtensionID: "notes", Handler: "ping"}
			availability := Available()
			provider := &projectionAvailabilityTestProvider{
				registryTestProvider: providerWithDescriptors(descriptor.Source, descriptor),
				availability: func(context.Context, Scope, []ToolID) map[ToolID]Availability {
					return map[ToolID]Availability{descriptor.ID: availability}
				},
			}
			inputs := DefaultPolicyInputs()
			inputs.ExternalDefault = ExternalDefaultEnabled
			resolver := &mutablePolicyInputResolver{inputs: inputs}
			registry, err := NewRegistry(WithProviders(provider), WithPolicyInputResolver(resolver, ToolsetCatalog{}))
			if err != nil {
				t.Fatal(err)
			}
			scope := Scope{SessionID: "session-catalog"}
			digest := func() string {
				t.Helper()
				views, err := registry.AdvertisedSessionProjection(t.Context(), scope)
				if err != nil {
					t.Fatal(err)
				}
				return AdvertisedCatalogDigest(views)
			}
			bound := digest()
			empty := AdvertisedCatalogDigest(nil)
			if bound == empty {
				t.Fatal("entitled extension missing")
			}
			for _, health := range []Availability{Unavailable(ReasonBackendUnhealthy), Unavailable(ReasonBackendDead), Unavailable(ReasonExtensionInactive), Available()} {
				availability = health
				if got := digest(); got != bound {
					t.Fatal("health changed advertised catalog")
				}
			}
			for _, withdrawal := range []Availability{Unavailable(ReasonMCPAuthRequired), {Enabled: false, ReasonCodes: []ReasonCode{ReasonSourceDisabled}}} {
				availability = withdrawal
				if got := digest(); got != empty {
					t.Fatal("withdrawn entitlement remained advertised")
				}
			}
			availability = Available()
			resolver.inputs.Session = SessionToolPolicy{Enforced: true, Tools: []ToolID{ToolIDToolList}}
			if digest() != empty {
				t.Fatal("narrowed session kept extension")
			}
			resolver.inputs.Session = SessionToolPolicy{}
			resolver.inputs.ExternalDefault = ExternalDefaultDisabled
			if digest() != empty {
				t.Fatal("revoked source policy kept extension")
			}
		},
	)

	// Invariant: sessions with equal policy share one immutable hosted projection that includes extension
	// tools, and a session that denies a tool never receives it from a sibling's snapshot.
	// Owner: registry projection; canonical suite: TestRuntimeRegistryProjections.
	t.Run("Should share hosted extension views only between sessions with equal policy", func(t *testing.T) {
		t.Parallel()
		native := descriptorWithID("compozy__alpha", "Alpha")
		native.Source = BuiltinSource()
		builtin, err := NewNativeProvider(BuiltinSource(), NativeTool{
			Descriptor: native,
			Call:       func(context.Context, Scope, CallRequest) (ToolResult, error) { return ToolResult{}, nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		ping, pong := descriptorWithID("ext__notes__ping", "Ping"), descriptorWithID("ext__notes__pong", "Pong")
		for _, descriptor := range []*Descriptor{&ping, &pong} {
			descriptor.Source = SourceRef{Kind: SourceExtension, Owner: "notes"}
			descriptor.Backend = BackendRef{
				Kind: BackendExtensionHost, ExtensionID: "notes", Handler: descriptor.ID.String(),
			}
		}
		pongAvailability := Available()
		provider := &workspaceAvailabilityTestProvider{projectionAvailabilityTestProvider{
			registryTestProvider: providerWithDescriptors(ping.Source, ping, pong),
			availability: func(context.Context, Scope, []ToolID) map[ToolID]Availability {
				return map[ToolID]Availability{ping.ID: Available(), pong.ID: pongAvailability}
			},
		}}
		denyPong, err := ParseToolPattern(pong.ID.String())
		if err != nil {
			t.Fatal(err)
		}
		registry, err := NewRegistry(WithProviders(builtin, provider), WithPolicyInputResolver(
			policyInputResolverFunc(func(_ context.Context, scope Scope) (PolicyInputs, error) {
				inputs := DefaultPolicyInputs()
				inputs.ExternalDefault = ExternalDefaultEnabled
				if scope.SessionID == "narrowed" {
					inputs.DenyTools = []ToolPattern{denyPong}
				}
				return inputs, nil
			}), ToolsetCatalog{}))
		if err != nil {
			t.Fatal(err)
		}
		project := func(session string) []ToolView {
			t.Helper()
			ctx := registry.FreshReadContext(WithImmutableProjection(t.Context()))
			views, err := registry.HostedSessionProjection(ctx, Scope{SessionID: session})
			if err != nil {
				t.Fatal(err)
			}
			return views
		}
		ids := func(views []ToolView) []ToolID {
			result := make([]ToolID, 0, len(views))
			for i := range views {
				result = append(result, views[i].Descriptor.ID)
			}
			return result
		}
		first, second := project("first"), project("second")
		if want := []ToolID{native.ID, ping.ID, pong.ID}; !slices.Equal(ids(first), want) {
			t.Fatalf("projection = %v, want %v", ids(first), want)
		}
		if &first[0] != &second[0] {
			t.Fatal("equal policies did not share one projection")
		}
		if want := []ToolID{native.ID, ping.ID}; !slices.Equal(ids(project("narrowed")), want) {
			t.Fatalf("denied tool leaked: %v", ids(project("narrowed")))
		}
		// Health stays advertised with its new state; withdrawn entitlement removes the tool.
		pongAvailability = Unavailable(ReasonBackendUnhealthy)
		if views := project("first"); len(views) != 3 || views[2].Availability.Executable {
			t.Fatalf("unhealthy extension projection = %+v", views)
		}
		pongAvailability = Unavailable(ReasonMCPAuthRequired)
		if want := []ToolID{native.ID, ping.ID}; !slices.Equal(ids(project("first")), want) {
			t.Fatalf("withdrawn extension projection = %v", ids(project("first")))
		}
		pongAvailability = Available()
		if views := project("second"); &views[0] != &first[0] {
			t.Fatal("restored availability did not reuse its projection")
		}
	})

	t.Run(
		"Should batch only allowed tools by provider instance and refresh availability on every projection",
		func(t *testing.T) {
			t.Parallel()

			alpha := descriptorWithID(ToolIDLoopStatus, "Read task")
			beta := descriptorWithID(ToolIDToolList, "List tools")
			hidden := validDescriptor()
			firstCalls, secondCalls := 0, 0
			diagnostics := false
			available := false
			first := &projectionAvailabilityTestProvider{
				registryTestProvider: providerWithDescriptors(alpha.Source, alpha, hidden),
				availability: func(_ context.Context, scope Scope, ids []ToolID) map[ToolID]Availability {
					firstCalls++
					expected := []ToolID{alpha.ID}
					if diagnostics {
						expected = []ToolID{alpha.ID, hidden.ID}
					}
					if scope.SessionID != "session-batch" || !slices.Equal(ids, expected) {
						t.Fatalf("first provider batch scope = %#v, IDs = %#v", scope, ids)
					}
					return map[ToolID]Availability{alpha.ID: Available()}
				},
			}
			second := &projectionAvailabilityTestProvider{
				registryTestProvider: providerWithDescriptors(alpha.Source, beta),
				availability: func(_ context.Context, _ Scope, ids []ToolID) map[ToolID]Availability {
					secondCalls++
					if !slices.Equal(ids, []ToolID{beta.ID}) {
						t.Fatalf("second provider batch IDs = %#v", ids)
					}
					if !available {
						return nil
					}
					return map[ToolID]Availability{beta.ID: Available()}
				},
			}
			inputs := DefaultPolicyInputs()
			inputs.Session = SessionToolPolicy{Enforced: true, Tools: []ToolID{alpha.ID, beta.ID}}
			registry, err := NewRegistry(WithProviders(first, second), WithPolicyInputs(inputs, ToolsetCatalog{}))
			if err != nil {
				t.Fatal(err)
			}
			scope := Scope{SessionID: "session-batch"}
			views, err := registry.SessionProjection(t.Context(), scope)
			if err != nil {
				t.Fatal(err)
			}
			requireToolIDs(t, views, alpha.ID)
			available = true
			views, err = registry.SessionProjection(t.Context(), scope)
			if err != nil {
				t.Fatal(err)
			}
			requireToolIDs(t, views, alpha.ID, beta.ID)
			if firstCalls != 2 || secondCalls != 2 {
				t.Fatalf("provider batch calls = %d, %d; want 2 each", firstCalls, secondCalls)
			}
			// Invariant: session diagnostics batch providers without changing operator diagnostic semantics.
			// Owner: tool projections; canonical suite: TestRuntimeRegistryProjections.
			diagnostics = true
			views, err = registry.DiagnosticProjection(t.Context(), scope)
			if err != nil {
				t.Fatal(err)
			}
			requireToolIDs(t, views, alpha.ID, beta.ID, hidden.ID)
			views, err = registry.OperatorProjection(t.Context(), Scope{Operator: true})
			if err != nil {
				t.Fatal(err)
			}
			requireToolIDs(t, views, alpha.ID, beta.ID, hidden.ID)
			if firstCalls != 3 || secondCalls != 3 {
				t.Fatal("operator diagnostics used session-only availability batches")
			}
		},
	)

	t.Run("Should list a scoped provider once per projection scope among passes sharing listings", func(t *testing.T) {
		t.Parallel()

		// Invariant: passes sharing ProjectionListings reuse one successful listing per provider
		// projection scope, never reuse a failure, and keep caller views isolated.
		alpha := descriptorWithID(ToolIDLoopStatus, "Read task")
		provider := &scopedListingTestProvider{registryTestProvider: providerWithDescriptors(alpha.Source, alpha)}
		inputs := DefaultPolicyInputs()
		inputs.Session = SessionToolPolicy{Enforced: true, Tools: []ToolID{alpha.ID}}
		registry, err := NewRegistry(WithProviders(provider), WithPolicyInputs(inputs, ToolsetCatalog{}))
		if err != nil {
			t.Fatal(err)
		}
		project := func(ctx context.Context, sessionID string, workspaceID string) []ToolView {
			t.Helper()
			views, err := registry.SessionProjection(ctx, Scope{SessionID: sessionID, WorkspaceID: workspaceID})
			if err != nil {
				t.Fatal(err)
			}
			requireToolIDs(t, views, alpha.ID)
			return views
		}
		shared := WithProjectionListings(t.Context(), NewProjectionListings())
		wantSchema := string(alpha.InputSchema)
		first := project(shared, "sess-a", "ws-1")
		first[0].Descriptor.Description = "caller mutation"
		first[0].Descriptor.InputSchema[0] = '['
		if second := project(shared, "sess-b", "ws-1"); second[0].Descriptor.Description != alpha.Description ||
			string(second[0].Descriptor.InputSchema) != wantSchema {
			t.Fatalf("shared listing leaked a caller mutation: %#v", second[0].Descriptor)
		}
		if calls := provider.calls.Load(); calls != 1 {
			t.Fatalf("same projection scope listed %d times, want 1", calls)
		}
		project(shared, "sess-c", "ws-2")
		project(t.Context(), "sess-a", "ws-1")
		if calls := provider.calls.Load(); calls != 3 {
			t.Fatalf("distinct scope and unshared pass listed %d times in total, want 3", calls)
		}

		retry := WithProjectionListings(t.Context(), NewProjectionListings())
		provider.fail.Store(true)
		// A failed provider degrades only its own tools; the projection itself still succeeds.
		failed, err := registry.SessionProjection(retry, Scope{SessionID: "sess-a", WorkspaceID: "ws-1"})
		if err != nil {
			t.Fatalf("failed listing error = %v, want the provider isolated", err)
		}
		requireToolIDs(t, failed)
		provider.fail.Store(false)
		project(retry, "sess-b", "ws-1")
		if calls := provider.calls.Load(); calls != 5 {
			t.Fatalf("listing after a failure ran %d times in total, want 5", calls)
		}
	})

	t.Run("Should coordinate passes waiting on an in-flight shared listing", func(t *testing.T) {
		t.Parallel()

		// Invariant: a waiter joins the leader's in-flight listing, stops on its own cancellation
		// without disturbing the leader, and lists on its own when the leader fails.
		alpha := descriptorWithID(ToolIDLoopStatus, "Read task")
		inputs := DefaultPolicyInputs()
		inputs.Session = SessionToolPolicy{Enforced: true, Tools: []ToolID{alpha.ID}}
		type outcome struct {
			views []ToolView
			err   error
		}
		// gated makes the first listing park until release closes, then fail when failLeader is set.
		gated := func(t *testing.T, failLeader bool) (*RuntimeRegistry, *scopedListingTestProvider, chan struct{}) {
			t.Helper()
			release := make(chan struct{})
			provider := &scopedListingTestProvider{registryTestProvider: providerWithDescriptors(alpha.Source, alpha)}
			provider.beforeList = func(ctx context.Context) error {
				if provider.calls.Load() != 1 {
					return nil
				}
				select {
				case <-release:
				case <-ctx.Done():
					return ctx.Err()
				}
				if failLeader {
					return errors.New("leader listing failed")
				}
				return nil
			}
			registry, err := NewRegistry(WithProviders(provider), WithPolicyInputs(inputs, ToolsetCatalog{}))
			if err != nil {
				t.Fatal(err)
			}
			return registry, provider, release
		}
		project := func(ctx context.Context, registry *RuntimeRegistry, sessionID string) <-chan outcome {
			done := make(chan outcome, 1)
			go func() {
				views, err := registry.SessionProjection(ctx, Scope{SessionID: sessionID, WorkspaceID: "ws-1"})
				done <- outcome{views, err}
			}()
			return done
		}

		t.Run("Should share one in-flight listing between concurrent passes", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				registry, provider, release := gated(t, false)
				shared := WithProjectionListings(t.Context(), NewProjectionListings())
				leader := project(shared, registry, "sess-leader")
				synctest.Wait()
				waiter := project(shared, registry, "sess-waiter")
				synctest.Wait()
				if calls := provider.calls.Load(); calls != 1 {
					t.Fatalf("parked waiter listed on its own: %d listings", calls)
				}
				close(release)
				for _, done := range []<-chan outcome{leader, waiter} {
					result := <-done
					if result.err != nil {
						t.Fatal(result.err)
					}
					requireToolIDs(t, result.views, alpha.ID)
				}
				if calls := provider.calls.Load(); calls != 1 {
					t.Fatalf("concurrent passes listed %d times, want 1", calls)
				}
			})
		})

		t.Run("Should return a canceled waiter's context error while the leader lists", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				registry, provider, release := gated(t, false)
				shared := WithProjectionListings(t.Context(), NewProjectionListings())
				leader := project(shared, registry, "sess-leader")
				synctest.Wait()
				waiterCtx, cancel := context.WithCancel(shared)
				waiter := project(waiterCtx, registry, "sess-waiter")
				synctest.Wait()
				cancel()
				if result := <-waiter; !errors.Is(result.err, ErrToolCanceled) {
					t.Fatalf("canceled waiter error = %v, want ErrToolCanceled", result.err)
				}
				close(release)
				result := <-leader
				if result.err != nil {
					t.Fatalf("leader error = %v", result.err)
				}
				requireToolIDs(t, result.views, alpha.ID)
				if calls := provider.calls.Load(); calls != 1 {
					t.Fatalf("waiter cancellation caused %d listings, want 1", calls)
				}
			})
		})

		t.Run("Should let a parked waiter list on its own after the leader fails", func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				registry, provider, release := gated(t, true)
				shared := WithProjectionListings(t.Context(), NewProjectionListings())
				leader := project(shared, registry, "sess-leader")
				synctest.Wait()
				waiter := project(shared, registry, "sess-waiter")
				synctest.Wait()
				close(release)
				// The leader's failed listing leaves the provider out of its projection only.
				if result := <-leader; result.err != nil || len(result.views) != 0 {
					t.Fatalf("leader = %v, %v, want an empty projection without error", result.views, result.err)
				}
				result := <-waiter
				if result.err != nil {
					t.Fatalf("waiter error = %v", result.err)
				}
				requireToolIDs(t, result.views, alpha.ID)
				if calls := provider.calls.Load(); calls != 2 {
					t.Fatalf("waiter after a failed leader listed %d times in total, want 2", calls)
				}
				result = <-project(shared, registry, "sess-later")
				if result.err != nil {
					t.Fatalf("pass after a failed leader error = %v", result.err)
				}
				if calls := provider.calls.Load(); calls != 3 {
					t.Fatalf("failed listing was cached: %d listings in total, want 3", calls)
				}
			})
		})
	})

	t.Run("Should avoid probing denied backends while retaining operator diagnostics", func(t *testing.T) {
		t.Parallel()

		descriptor := validDescriptor()
		probes := 0
		provider, err := NewNativeProvider(descriptor.Source, NativeTool{
			Descriptor: descriptor,
			Availability: &NativeAvailabilityGroup{Check: func(context.Context, Scope) Availability {
				probes++
				return Unavailable(ReasonBackendUnhealthy)
			}},
			Call: func(context.Context, Scope, CallRequest) (ToolResult, error) {
				return ToolResult{}, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		inputs := DefaultPolicyInputs()
		inputs.Session.Enforced = true
		registry, err := NewRegistry(WithProviders(provider), WithPolicyInputs(inputs, ToolsetCatalog{}))
		if err != nil {
			t.Fatal(err)
		}
		views, err := registry.SessionProjection(t.Context(), Scope{})
		if err != nil || len(views) != 0 || probes != 0 {
			t.Fatalf("denied session projection = %#v, probes = %d, error = %v", views, probes, err)
		}
		views, err = registry.OperatorProjection(t.Context(), Scope{Operator: true})
		if err != nil || probes != 1 {
			t.Fatalf("operator projection probes = %d, error = %v", probes, err)
		}
		requireViewReason(t, views, descriptor.ID, ReasonSessionDenied)
		requireViewReason(t, views, descriptor.ID, ReasonBackendUnhealthy)
	})

	t.Run("Should keep operator diagnostics broader than session projection", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		skillView := validDescriptor()
		taskUpdate := validDescriptor()
		taskUpdate.ID = "compozy__task_update"
		taskUpdate.ReadOnly = false
		taskUpdate.Risk = RiskMutating
		terminalExec := validDescriptor()
		terminalExec.ID = ToolIDTerminalExec
		terminalExec.ReadOnly = false
		terminalExec.OpenWorld = true
		terminalExec.Risk = RiskOpenWorld
		conflicted := mcpDescriptor("mcp__github__search", "github", "search")
		conflictedDuplicate := mcpDescriptor("mcp__github__search", "github", "Search")
		provider := providerWithDescriptors(
			SourceRef{Kind: SourceBuiltin, Owner: "daemon"},
			skillView,
			taskUpdate,
			terminalExec,
			conflicted,
			conflictedDuplicate,
		)
		provider.handles[terminalExec.ID] = &registryTestHandle{
			descriptor: terminalExec,
			availability: Availability{
				Registered:  true,
				Enabled:     true,
				ReasonCodes: []ReasonCode{ReasonBackendUnhealthy},
			},
		}
		denyTaskPattern, err := ParseToolPattern("compozy__task_*")
		if err != nil {
			t.Fatalf("ParseToolPattern() error = %v", err)
		}
		registry, err := NewRegistry(
			WithProviders(provider),
			WithPolicyInputs(PolicyInputs{
				SystemPermissionMode: PermissionModeApproveAll,
				ExternalDefault:      ExternalDefaultEnabled,
				DenyTools:            []ToolPattern{denyTaskPattern},
			}, ToolsetCatalog{}),
		)
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}

		operatorViews, err := registry.OperatorProjection(ctx, Scope{Operator: true})
		if err != nil {
			t.Fatalf("OperatorProjection() error = %v", err)
		}
		if got, want := len(operatorViews), 4; got != want {
			t.Fatalf("len(operatorViews) = %d, want %d", got, want)
		}
		requireViewReason(t, operatorViews, taskUpdate.ID, ReasonPolicyDenied)
		requireViewReason(t, operatorViews, terminalExec.ID, ReasonBackendUnhealthy)
		requireViewReason(t, operatorViews, conflicted.ID, ReasonConflictedSanitizedName)

		sessionViews, err := registry.SessionProjection(ctx, Scope{})
		if err != nil {
			t.Fatalf("SessionProjection() error = %v", err)
		}
		if got, want := len(sessionViews), 1; got != want {
			t.Fatalf("len(sessionViews) = %d, want %d: %#v", got, want, sessionViews)
		}
		if sessionViews[0].Descriptor.ID != skillView.ID {
			t.Fatalf("session tool = %q, want %q", sessionViews[0].Descriptor.ID, skillView.ID)
		}
	})

	t.Run("Should defer remote discovery from the bootstrap projection", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		local := descriptorWithID(ToolIDGoalReport, "Claim Task Run", ToolsetIDSessions)
		secondLocal := descriptorWithID(ToolIDLoopStatus, "Read Task", ToolsetIDLoops)
		remote := mcpDescriptor("mcp__github__search", "github", "search")
		localProvider := providerWithDescriptors(
			SourceRef{Kind: SourceBuiltin, Owner: "daemon"},
			local,
			secondLocal,
		)
		remoteProvider := providerWithDescriptors(SourceRef{Kind: SourceDynamic, Owner: "mcp"}, remote)
		remoteListCalls := 0
		remoteProvider.deferred = true
		remoteProvider.list = func() []Descriptor {
			remoteListCalls++
			return []Descriptor{remote}
		}
		registry, err := NewRegistry(
			WithProviders(localProvider, remoteProvider),
			WithPolicyInputs(PolicyInputs{
				SystemPermissionMode: PermissionModeApproveAll,
				ExternalDefault:      ExternalDefaultEnabled,
			}, ToolsetCatalog{}),
		)
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}

		bootstrap, err := registry.BootstrapSessionProjection(ctx, Scope{})
		if err != nil {
			t.Fatalf("BootstrapSessionProjection() error = %v", err)
		}
		requireToolIDs(t, bootstrap, local.ID, secondLocal.ID)
		if remoteListCalls != 0 {
			t.Fatalf("deferred provider list calls = %d, want 0 during bootstrap", remoteListCalls)
		}
		localHandle, ok := localProvider.handles[secondLocal.ID].(*registryTestHandle)
		if !ok {
			t.Fatalf("local provider handle = %T, want *registryTestHandle", localProvider.handles[secondLocal.ID])
		}
		localHandle.result = ToolResult{Content: []ToolContent{{Type: "text", Text: "read"}}}
		result, err := registry.BootstrapSessionCall(ctx, Scope{}, CallRequest{ToolID: secondLocal.ID})
		if err != nil {
			t.Fatalf("BootstrapSessionCall() error = %v", err)
		}
		if len(result.Content) != 1 || result.Content[0].Text != "read" {
			t.Fatalf("BootstrapSessionCall() result = %#v, want read text", result)
		}
		if got, want := remoteListCalls, 1; got != want {
			t.Fatalf("deferred provider list calls = %d, want %d during bootstrap call", got, want)
		}

		full, err := registry.SessionProjection(ctx, Scope{})
		if err != nil {
			t.Fatalf("SessionProjection() error = %v", err)
		}
		requireToolIDs(t, full, local.ID, secondLocal.ID, remote.ID)
		if remoteListCalls == 0 {
			t.Fatal("deferred provider list calls = 0, want discovery during full projection")
		}
	})

	t.Run("Should discover a deferred tool required by the agent policy during bootstrap", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		local := descriptorWithID(ToolIDLoopStatus, "Read Task", ToolsetIDLoops)
		remote := mcpDescriptor("mcp__github__search", "github", "search")
		remotePattern, err := ParseToolPattern(remote.ID.String())
		if err != nil {
			t.Fatalf("ParseToolPattern() error = %v", err)
		}
		remoteProvider := providerWithDescriptors(SourceRef{Kind: SourceDynamic, Owner: "mcp"}, remote)
		remoteProvider.deferred = true
		remoteListCalls := 0
		remoteProvider.list = func() []Descriptor {
			remoteListCalls++
			return []Descriptor{remote}
		}
		registry, err := NewRegistry(
			WithProviders(
				providerWithDescriptors(SourceRef{Kind: SourceBuiltin, Owner: "daemon"}, local),
				remoteProvider,
			),
			WithPolicyInputs(PolicyInputs{
				SystemPermissionMode: PermissionModeApproveAll,
				ExternalDefault:      ExternalDefaultEnabled,
				Agent: AgentToolPolicy{
					Tools: []ToolPattern{remotePattern},
				},
			}, ToolsetCatalog{}),
		)
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}

		bootstrap, err := registry.BootstrapSessionProjection(ctx, Scope{})
		if err != nil {
			t.Fatalf("BootstrapSessionProjection() error = %v", err)
		}
		requireToolIDs(t, bootstrap, remote.ID)
		if got, want := remoteListCalls, 1; got != want {
			t.Fatalf("deferred provider list calls = %d, want %d during required bootstrap", got, want)
		}
	})

	t.Run("Should discover a deferred server granted by the session during bootstrap", func(t *testing.T) {
		t.Parallel()

		local := descriptorWithID(ToolIDLoopStatus, "Read Task", ToolsetIDLoops)
		remote := mcpDescriptor("mcp__github__search", "github", "search")
		remoteProvider := providerWithDescriptors(SourceRef{Kind: SourceDynamic, Owner: "mcp"}, remote)
		remoteProvider.deferred = true
		registry, err := NewRegistry(
			WithProviders(
				providerWithDescriptors(SourceRef{Kind: SourceBuiltin, Owner: "daemon"}, local),
				remoteProvider,
			),
			WithPolicyInputs(PolicyInputs{
				SystemPermissionMode: PermissionModeApproveAll,
				ExternalDefault:      ExternalDefaultEnabled,
				Session: SessionToolPolicy{
					Enforced:    true,
					Tools:       []ToolID{local.ID},
					MCPServers:  []string{"github"},
					MCPByServer: true, // This fixture represents a generated delegation budget.
				},
			}, ToolsetCatalog{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		bootstrap, err := registry.BootstrapSessionProjection(t.Context(), Scope{})
		if err != nil {
			t.Fatal(err)
		}
		requireToolIDs(t, bootstrap, local.ID, remote.ID)
	})

	t.Run("Should retain deferred descriptor metadata after a bootstrap projection", func(t *testing.T) {
		t.Parallel()

		local := descriptorWithID(ToolIDLoopStatus, "Read Task", ToolsetIDLoops)
		remote := mcpDescriptor("mcp__github__search", "github", "search")
		remote.ToolPresentation = NewToolPresentation(remote.DisplayTitle, "Searching GitHub", "query")
		remoteProvider := providerWithDescriptors(SourceRef{Kind: SourceDynamic, Owner: "mcp"}, remote)
		remoteProvider.deferred = true
		registry, err := NewRegistry(
			WithProviders(
				providerWithDescriptors(SourceRef{Kind: SourceBuiltin, Owner: "daemon"}, local),
				remoteProvider,
			),
			WithPolicyInputs(PolicyInputs{
				SystemPermissionMode: PermissionModeApproveAll,
				ExternalDefault:      ExternalDefaultEnabled,
			}, ToolsetCatalog{}),
		)
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}

		if _, err := registry.SessionProjection(t.Context(), Scope{}); err != nil {
			t.Fatalf("SessionProjection() error = %v", err)
		}
		if _, ok := registry.LookupToolMetadata("", remote.ID.String()); !ok {
			t.Fatal("LookupToolMetadata(remote before bootstrap) ok = false, want true")
		}
		if _, err := registry.BootstrapSessionProjection(t.Context(), Scope{}); err != nil {
			t.Fatalf("BootstrapSessionProjection() error = %v", err)
		}
		if _, ok := registry.LookupToolMetadata("", remote.ID.String()); !ok {
			t.Fatal("LookupToolMetadata(remote after bootstrap) ok = false, want true")
		}
	})

	t.Run("Should reject a bootstrap call when deferred discovery conflicts with its tool ID", func(t *testing.T) {
		t.Parallel()

		local := descriptorWithID(ToolIDLoopStatus, "Read Task", ToolsetIDLoops)
		localCalled := false
		localProvider := providerWithDescriptors(SourceRef{Kind: SourceBuiltin, Owner: "daemon"}, local)
		localProvider.handles[local.ID] = &registryTestHandle{
			descriptor:   local,
			availability: availableDispatchHandle(),
			call: func(context.Context, CallRequest) (ToolResult, error) {
				localCalled = true
				return ToolResult{Content: []ToolContent{{Type: "text", Text: "unexpected"}}}, nil
			},
		}
		remote := mcpDescriptor(local.ID, "github", "read")
		remoteProvider := providerWithDescriptors(SourceRef{Kind: SourceDynamic, Owner: "mcp"}, remote)
		remoteProvider.deferred = true
		remoteListCalls := 0
		remoteProvider.list = func() []Descriptor {
			remoteListCalls++
			return []Descriptor{remote}
		}
		registry, err := NewRegistry(
			WithProviders(localProvider, remoteProvider),
			WithPolicyInputs(PolicyInputs{
				SystemPermissionMode: PermissionModeApproveAll,
				ExternalDefault:      ExternalDefaultEnabled,
			}, ToolsetCatalog{}),
		)
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}

		_, err = registry.BootstrapSessionCall(t.Context(), Scope{}, CallRequest{ToolID: local.ID})
		if !errors.Is(err, ErrToolConflict) {
			t.Fatalf("BootstrapSessionCall() error = %v, want ErrToolConflict", err)
		}
		if localCalled {
			t.Fatal("local provider handle was called for conflicted tool")
		}
		if got, want := remoteListCalls, 1; got != want {
			t.Fatalf("deferred provider list calls = %d, want %d for authoritative conflict detection", got, want)
		}
	})
}

func TestRuntimeRegistrySearchGetAndCustomEvaluator(t *testing.T) {
	t.Parallel()

	t.Run("Should search and get through a custom evaluator", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		skillView := validDescriptor()
		skillView.Tags = []string{"skills"}
		taskRead := validDescriptor()
		taskRead.ID = "compozy__task_read"
		taskRead.DisplayTitle = "Read Task"
		taskRead.Description = "Read task details"
		taskRead.Tags = []string{"tasks"}
		provider := providerWithDescriptors(SourceRef{Kind: SourceBuiltin, Owner: "daemon"}, skillView, taskRead)
		registry, err := NewRegistry(
			WithProviders(provider),
			WithPolicyEvaluator(staticPolicyEvaluator{decision: EffectiveToolDecision{
				VisibleToOperator:    true,
				VisibleToSession:     true,
				Callable:             true,
				SystemPermissionMode: string(PermissionModeApproveAll),
			}}),
		)
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}

		operatorList, err := registry.List(ctx, Scope{Operator: true})
		if err != nil {
			t.Fatalf("List(operator) error = %v", err)
		}
		if got, want := len(operatorList), 2; got != want {
			t.Fatalf("len(operatorList) = %d, want %d", got, want)
		}
		searchResults, err := registry.Search(ctx, Scope{}, SearchQuery{Query: "task", Limit: 1})
		if err != nil {
			t.Fatalf("Search() error = %v", err)
		}
		if got, want := len(searchResults), 1; got != want {
			t.Fatalf("len(searchResults) = %d, want %d", got, want)
		}
		if searchResults[0].Descriptor.ID != taskRead.ID {
			t.Fatalf("search result = %q, want %q", searchResults[0].Descriptor.ID, taskRead.ID)
		}
		got, err := registry.Get(ctx, Scope{}, skillView.ID)
		if err != nil {
			t.Fatalf("Get() error = %v", err)
		}
		if got.Descriptor.ID != skillView.ID {
			t.Fatalf("Get() = %q, want %q", got.Descriptor.ID, skillView.ID)
		}
	})

	t.Run("Should point-evaluate DiagnosticGet with the projection row's conflicts and denials", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		allowed := validDescriptor()
		denied := validDescriptor()
		denied.ID = "compozy__task_read"
		conflicted := validDescriptor()
		conflicted.ID = "compozy__task_update"
		builtin := SourceRef{Kind: SourceBuiltin, Owner: "daemon"}
		first := providerWithDescriptors(builtin, allowed, denied, conflicted)
		second := providerWithDescriptors(SourceRef{Kind: SourceBuiltin, Owner: "other"}, conflicted)
		evaluator := &countingPolicyEvaluator{deny: denied.ID}
		registry, err := NewRegistry(WithProviders(first, second), WithPolicyEvaluator(evaluator))
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}
		projection, err := registry.DiagnosticProjection(ctx, Scope{})
		if err != nil {
			t.Fatalf("DiagnosticProjection() error = %v", err)
		}
		for i := range projection {
			want := projection[i]
			before := evaluator.calls.Load()
			got, err := registry.DiagnosticGet(ctx, Scope{}, want.Descriptor.ID)
			if err != nil {
				t.Fatalf("DiagnosticGet(%s) error = %v", want.Descriptor.ID, err)
			}
			if calls := evaluator.calls.Load() - before; calls != 1 {
				t.Fatalf("DiagnosticGet(%s) policy evaluations = %d, want 1", want.Descriptor.ID, calls)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("DiagnosticGet(%s) = %#v, want projection row %#v", want.Descriptor.ID, got, want)
			}
		}
		requireViewReason(t, projection, denied.ID, ReasonPolicyDenied)
		conflictView, err := registry.DiagnosticGet(ctx, Scope{}, conflicted.ID)
		if err != nil || !conflictView.Availability.Conflicted {
			t.Fatalf("DiagnosticGet(conflicted) = %#v, %v; want conflicted availability", conflictView, err)
		}
		_, err = registry.DiagnosticGet(ctx, Scope{}, "compozy__missing")
		requireReason(t, err, ReasonToolUnknown)
	})

	t.Run("Should rank multi-word identity matches before legacy description matches", func(t *testing.T) {
		t.Parallel()
		legacy := validDescriptor()
		legacy.ID = "compozy__a_legacy"
		legacy.Description = "Docs for Slack send workflows."
		send := mcpDescriptor("mcp__slack__send_message", "slack", "send_message")
		read := mcpDescriptor("mcp__slack__read_message", "slack", "read_message")
		registry, err := NewRegistry(
			WithProviders(
				providerWithDescriptors(legacy.Source, legacy),
				providerWithDescriptors(send.Source, read, send),
			),
			WithPolicyEvaluator(staticPolicyEvaluator{decision: EffectiveToolDecision{
				VisibleToOperator: true, VisibleToSession: true, Callable: true,
			}}),
		)
		if err != nil {
			t.Fatal(err)
		}
		for _, search := range []func(context.Context, Scope, SearchQuery) ([]ToolView, error){
			registry.Search, registry.DiagnosticSearch,
		} {
			results, err := search(t.Context(), Scope{}, SearchQuery{Query: " SlaCK  send "})
			if err != nil {
				t.Fatal(err)
			}
			if len(results) != 2 || results[0].Descriptor.ID != send.ID || results[1].Descriptor.ID != legacy.ID {
				t.Fatalf("ranked matches = %+v, want %s then %s", results, send.ID, legacy.ID)
			}
			results, err = search(t.Context(), Scope{}, SearchQuery{Query: "Slack send", Limit: 1})
			if err != nil || len(results) != 1 || results[0].Descriptor.ID != send.ID {
				t.Fatalf("ranked and limited matches = %+v, error = %v", results, err)
			}
		}
	})
}

type countingPolicyEvaluator struct {
	deny  ToolID
	calls atomic.Int64
}

func (e *countingPolicyEvaluator) Evaluate(_ context.Context, _ Scope, d Descriptor) (EffectiveToolDecision, error) {
	e.calls.Add(1)
	if d.ID == e.deny {
		return EffectiveToolDecision{
			VisibleToOperator: true,
			ReasonCodes:       []ReasonCode{ReasonPolicyDenied},
		}, nil
	}
	return EffectiveToolDecision{
		VisibleToOperator:    true,
		VisibleToSession:     true,
		Callable:             true,
		SystemPermissionMode: string(PermissionModeApproveAll),
	}, nil
}

func TestRuntimeRegistryDynamicPolicyResolver(t *testing.T) {
	ctx := t.Context()
	// Invariant: catalog dispatch and its nested read share admission, while mutations reread policy.
	// Owner: registry dispatch; canonical suite: dynamic policy resolver.
	for _, catalogRead := range []bool{true, false} {
		name := "Should keep mutation handler policy reads fresh"
		if catalogRead {
			name = "Should share admission with a native catalog handler"
		}
		t.Run(name, func(t *testing.T) {
			descriptor := validDescriptor()
			descriptor.ID = ToolIDToolSearch
			if !catalogRead {
				descriptor.ID = ToolIDSkillView
				descriptor.ReadOnly, descriptor.Risk = false, RiskMutating
			}
			resolver := &mutablePolicyInputResolver{
				inputs: PolicyInputs{SystemPermissionMode: PermissionModeApproveAll},
			}
			var registry *RuntimeRegistry
			provider, err := NewNativeProvider(descriptor.Source, NativeTool{
				Descriptor: descriptor,
				Call: func(ctx context.Context, scope Scope, _ CallRequest) (ToolResult, error) {
					_, err := registry.DiagnosticProjection(ctx, scope)
					return ToolResult{}, err
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			registry, err = NewRegistry(WithProviders(provider), WithPolicyInputResolver(resolver, ToolsetCatalog{}))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := registry.Call(
				t.Context(),
				Scope{},
				CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{}`)},
			); err != nil {
				t.Fatal(err)
			}
			want := 2
			if catalogRead {
				want = 1
			}
			if resolver.resolveCalls != want {
				t.Fatalf("policy resolutions = %d, want %d", resolver.resolveCalls, want)
			}
		})
	}
	toolList := descriptorWithID(ToolIDToolList, "Tool List", ToolsetIDBootstrap)
	toolInfo := descriptorWithID(ToolIDToolInfo, "Tool Info", ToolsetIDBootstrap)
	skillView := descriptorWithID(ToolIDSkillView, "Skill View", ToolsetIDCatalog)
	taskRead := descriptorWithID(ToolIDLoopStatus, "Task Read", ToolsetIDLoops)
	provider := providerWithDescriptors(
		SourceRef{Kind: SourceBuiltin, Owner: "daemon"},
		toolList,
		toolInfo,
		skillView,
		taskRead,
	)
	catalog := defaultDiscoveryTestCatalog(t)
	resolver := &mutablePolicyInputResolver{
		inputs: PolicyInputs{
			SystemPermissionMode: PermissionModeApproveAll,
			ApprovalAvailable:    true,
		},
	}
	registry, err := NewRegistry(
		WithProviders(provider),
		WithPolicyInputResolver(resolver, catalog),
	)
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	sessionScope := Scope{SessionID: "sess-1", AgentName: "coder"}

	// Invariant: a pre-resolved scope projection never reenters policy resolution.
	// Owner: registry policy boundary; canonical suite: dynamic policy resolver.
	t.Run("Should project supplied policy without resolving it again", func(t *testing.T) {
		before := resolver.resolveCalls
		inputs := DefaultPolicyInputs()
		inputs.Session = SessionToolPolicy{Enforced: true, Tools: []ToolID{ToolIDToolList}}
		views, err := registry.PolicyProjection(ctx, sessionScope, inputs)
		if err != nil {
			t.Fatal(err)
		}
		if resolver.resolveCalls != before {
			t.Fatal("supplied policy reentered the resolver")
		}
		for _, view := range views {
			want := view.Descriptor.ID == ToolIDToolList
			if (view.Decision.SessionPolicyResult == "allowed") != want {
				t.Fatalf("supplied policy ignored: %+v", view.Decision)
			}
		}
	})

	t.Run("Should project full catalog until agent policy narrows the allowlist", func(t *testing.T) {
		resolver.inputs = PolicyInputs{
			SystemPermissionMode: PermissionModeApproveAll,
			ApprovalAvailable:    true,
		}
		views, err := registry.SessionProjection(ctx, sessionScope)
		if err != nil {
			t.Fatalf("SessionProjection(full default) error = %v", err)
		}
		requireToolIDs(t, views, ToolIDToolInfo, ToolIDToolList, ToolIDSkillView, ToolIDLoopStatus)

		operatorViews, err := registry.OperatorProjection(ctx, Scope{
			SessionID: "sess-1",
			AgentName: "coder",
			Operator:  true,
		})
		if err != nil {
			t.Fatalf("OperatorProjection(scoped diagnostics) error = %v", err)
		}
		requireToolIDs(t, operatorViews, ToolIDToolInfo, ToolIDToolList, ToolIDSkillView, ToolIDLoopStatus)

		resolver.inputs.Agent.Toolsets = []ToolsetID{ToolsetIDLoops}
		views, err = registry.SessionProjection(ctx, sessionScope)
		if err != nil {
			t.Fatalf("SessionProjection(narrowed agent) error = %v", err)
		}
		requireToolIDs(t, views, ToolIDLoopStatus)
		requireNoToolID(t, views, ToolIDSkillView)
		requireNoToolID(t, views, ToolIDToolList)

		diagnostic, err := registry.DiagnosticGet(ctx, sessionScope, ToolIDToolInfo)
		if err != nil {
			t.Fatalf("DiagnosticGet(narrowed agent) error = %v", err)
		}
		if diagnostic.Decision.Callable {
			t.Fatalf("DiagnosticGet(%s).Callable = true, want denied diagnostic view", ToolIDToolInfo)
		}
		requireDecisionReason(t, diagnostic.Decision, ReasonPolicyDenied)
		diagnostics, err := registry.DiagnosticSearch(ctx, sessionScope, SearchQuery{Query: "Tool Info"})
		if err != nil {
			t.Fatalf("DiagnosticSearch(narrowed agent) error = %v", err)
		}
		requireToolIDs(t, diagnostics, ToolIDToolInfo)
	})

	t.Run("Should let explicit denies and session lineage override full default projection", func(t *testing.T) {
		denySkill, err := ParseToolPattern(ToolIDSkillView.String())
		if err != nil {
			t.Fatalf("ParseToolPattern(skill_view) error = %v", err)
		}
		resolver.inputs = PolicyInputs{
			SystemPermissionMode: PermissionModeApproveAll,
			ApprovalAvailable:    true,
			Agent: AgentToolPolicy{
				DenyTools: []ToolPattern{denySkill},
			},
		}
		views, err := registry.SessionProjection(ctx, sessionScope)
		if err != nil {
			t.Fatalf("SessionProjection(denied full default) error = %v", err)
		}
		requireToolIDs(t, views, ToolIDToolInfo, ToolIDToolList, ToolIDLoopStatus)
		requireNoToolID(t, views, ToolIDSkillView)

		resolver.inputs = PolicyInputs{
			SystemPermissionMode: PermissionModeApproveAll,
			ApprovalAvailable:    true,
			Session: SessionToolPolicy{
				Enforced: true,
				Tools:    []ToolID{ToolIDToolInfo},
			},
		}
		views, err = registry.SessionProjection(ctx, sessionScope)
		if err != nil {
			t.Fatalf("SessionProjection(session lineage) error = %v", err)
		}
		requireToolIDs(t, views, ToolIDToolInfo)
		requireNoToolID(t, views, ToolIDToolList)
		requireNoToolID(t, views, ToolIDSkillView)
	})
}

func TestRuntimeRegistryResolverRevalidatesProjectionAndDispatch(t *testing.T) {
	ctx := t.Context()
	descriptor := descriptorWithID(ToolIDSkillView, "Skill View", ToolsetIDCatalog)
	handle := &registryTestHandle{
		descriptor: descriptor,
		availability: Availability{
			Registered:  true,
			Enabled:     true,
			Available:   true,
			Authorized:  true,
			Executable:  true,
			ReasonCodes: nil,
		},
	}
	callCount := 0
	handle.call = func(context.Context, CallRequest) (ToolResult, error) {
		callCount++
		return ToolResult{Content: []ToolContent{{Type: "text", Text: "ok"}}}, nil
	}
	provider := registryTestProvider{
		source:      SourceRef{Kind: SourceBuiltin, Owner: "daemon"},
		descriptors: []Descriptor{descriptor},
		handles: map[ToolID]Handle{
			descriptor.ID: handle,
		},
		resolveErr: map[ToolID]error{},
	}
	resolver := &mutablePolicyInputResolver{inputs: PolicyInputs{
		SystemPermissionMode: PermissionModeApproveAll,
		ApprovalAvailable:    true,
	}}
	registry, err := NewRegistry(
		WithProviders(provider),
		WithPolicyInputResolver(resolver, defaultDiscoveryTestCatalog(t)),
	)
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}

	views, err := registry.List(ctx, Scope{})
	if err != nil {
		t.Fatalf("List(initial) error = %v", err)
	}
	requireToolIDs(t, views, descriptor.ID)

	denySkill, err := ParseToolPattern(descriptor.ID.String())
	if err != nil {
		t.Fatalf("ParseToolPattern() error = %v", err)
	}
	resolver.inputs.DenyTools = []ToolPattern{denySkill}
	searchResults, err := registry.Search(ctx, Scope{}, SearchQuery{Query: "skill"})
	if err != nil {
		t.Fatalf("Search(after deny) error = %v", err)
	}
	if len(searchResults) != 0 {
		t.Fatalf("Search(after deny) = %#v, want no session-visible results", searchResults)
	}
	_, err = registry.Get(ctx, Scope{}, descriptor.ID)
	if !errors.Is(err, ErrToolNotFound) {
		t.Fatalf("Get(after deny) error = %v, want ErrToolNotFound", err)
	}
	_, err = registry.Call(ctx, Scope{}, CallRequest{ToolID: descriptor.ID})
	if !errors.Is(err, ErrToolDenied) {
		t.Fatalf("Call(after deny) error = %v, want ErrToolDenied", err)
	}
	if callCount != 0 {
		t.Fatalf("call count after denied dispatch = %d, want 0", callCount)
	}

	resolver.inputs.DenyTools = nil
	handle.availability = Availability{
		Registered:  true,
		Enabled:     true,
		Available:   false,
		Authorized:  true,
		Executable:  false,
		ReasonCodes: []ReasonCode{ReasonBackendUnhealthy},
	}
	operatorViews, err := registry.OperatorProjection(ctx, Scope{Operator: true})
	if err != nil {
		t.Fatalf("OperatorProjection(unhealthy) error = %v", err)
	}
	requireViewReason(t, operatorViews, descriptor.ID, ReasonBackendUnhealthy)

	handle.availability = Availability{
		Registered:  true,
		Enabled:     true,
		Available:   true,
		Authorized:  true,
		Executable:  true,
		ReasonCodes: nil,
	}
	_, err = registry.Call(ctx, Scope{}, CallRequest{ToolID: descriptor.ID})
	if err != nil {
		t.Fatalf("Call(after policy and availability recover) error = %v", err)
	}
	if callCount != 1 {
		t.Fatalf("call count after recovered dispatch = %d, want 1", callCount)
	}
	if resolver.resolveCalls < 4 {
		t.Fatalf("resolver calls = %d, want recomputation across list/projection/call paths", resolver.resolveCalls)
	}
}

func providerWithDescriptors(source SourceRef, descriptors ...Descriptor) registryTestProvider {
	handles := make(map[ToolID]Handle, len(descriptors))
	for _, descriptor := range descriptors {
		handles[descriptor.ID] = &registryTestHandle{
			descriptor: descriptor,
			availability: Availability{
				Registered:  true,
				Enabled:     true,
				Available:   true,
				Authorized:  true,
				Executable:  true,
				ReasonCodes: nil,
			},
		}
	}
	return registryTestProvider{
		source:      source,
		descriptors: descriptors,
		handles:     handles,
		resolveErr:  map[ToolID]error{},
	}
}

func mcpDescriptor(id ToolID, owner string, rawName string) Descriptor {
	descriptor := validDescriptor()
	descriptor.ID = id
	descriptor.DisplayTitle = rawName
	descriptor.Backend = BackendRef{
		Kind:      BackendMCP,
		MCPServer: owner,
		MCPTool:   rawName,
	}
	descriptor.Source = SourceRef{
		Kind:          SourceMCP,
		Owner:         owner,
		RawServerName: owner,
		RawToolName:   rawName,
	}
	descriptor.Visibility = VisibilityModel
	descriptor.Risk = RiskRead
	descriptor.ReadOnly = true
	descriptor.Destructive = false
	descriptor.OpenWorld = false
	return descriptor
}

func requireViewReason(t *testing.T, views []ToolView, id ToolID, reason ReasonCode) {
	t.Helper()

	for i := range views {
		if views[i].Descriptor.ID != id {
			continue
		}
		requireDecisionReason(t, views[i].Decision, reason)
		return
	}
	t.Fatalf("view %q not found in %#v", id, views)
}

type policyInputResolverFunc func(context.Context, Scope) (PolicyInputs, error)

func (f policyInputResolverFunc) Resolve(ctx context.Context, scope Scope) (PolicyInputs, error) {
	return f(ctx, scope)
}

type mutablePolicyInputResolver struct {
	inputs       PolicyInputs
	resolveCalls int
}

var _ PolicyInputResolver = (*mutablePolicyInputResolver)(nil)

func (r *mutablePolicyInputResolver) Resolve(_ context.Context, _ Scope) (PolicyInputs, error) {
	r.resolveCalls++
	return clonePolicyInputs(r.inputs), nil
}

func descriptorWithID(id ToolID, title string, toolsets ...ToolsetID) Descriptor {
	descriptor := validDescriptor()
	descriptor.ID = id
	descriptor.DisplayTitle = title
	descriptor.Description = title
	descriptor.Toolsets = append([]ToolsetID(nil), toolsets...)
	return descriptor
}

func defaultDiscoveryTestCatalog(t *testing.T) ToolsetCatalog {
	t.Helper()

	catalog, err := NewToolsetCatalog(
		Toolset{
			ID: ToolsetIDBootstrap,
			Tools: []string{
				ToolIDToolInfo.String(),
				ToolIDToolList.String(),
			},
		},
		Toolset{
			ID:       ToolsetIDCatalog,
			Tools:    []string{ToolIDSkillView.String()},
			Toolsets: []ToolsetID{ToolsetIDBootstrap},
		},
		Toolset{
			ID:    ToolsetIDLoops,
			Tools: []string{ToolIDLoopStatus.String()},
		},
	)
	if err != nil {
		t.Fatalf("NewToolsetCatalog() error = %v", err)
	}
	return catalog
}

func requireToolIDs(t *testing.T, views []ToolView, ids ...ToolID) {
	t.Helper()

	got := make(map[ToolID]struct{}, len(views))
	for i := range views {
		got[views[i].Descriptor.ID] = struct{}{}
	}
	for _, id := range ids {
		if _, ok := got[id]; !ok {
			t.Fatalf("tool %q not found in projection %#v", id, views)
		}
	}
	if len(got) != len(ids) {
		t.Fatalf("projection ids = %#v, want exactly %#v", sortedToolIDsFromSet(got), ids)
	}
}

func requireNoToolID(t *testing.T, views []ToolView, id ToolID) {
	t.Helper()

	for i := range views {
		if views[i].Descriptor.ID == id {
			t.Fatalf("projection contains %q: %#v", id, views)
		}
	}
}

func longASCII(length int) string {
	return string(makeFilledBytes(length, 'a'))
}

func makeFilledBytes(length int, value byte) []byte {
	if length < 0 {
		return nil
	}
	data := make([]byte, length)
	for i := range data {
		data[i] = value
	}
	return data
}

func TestRuntimeRegistryToolsets(t *testing.T) {
	t.Parallel()

	t.Run("Should expand a scoped provider snapshot consistently and refresh the next request", func(t *testing.T) {
		t.Parallel()
		catalog, err := NewToolsetCatalog(
			Toolset{ID: "compozy__first", Tools: []string{"compozy__*"}},
			Toolset{ID: "compozy__second", Tools: []string{"compozy__*"}},
		)
		if err != nil {
			t.Fatal(err)
		}
		calls := 0
		provider := registryTestProvider{
			source: SourceRef{Kind: SourceBuiltin, Owner: "daemon"},
			listScoped: func(scope Scope) []Descriptor {
				if scope.WorkspaceID != "workspace-a" || scope.ProfileID != "profile-a" {
					t.Fatalf("provider scope = %#v, want the request workspace and profile", scope)
				}
				calls++
				id := ToolIDSkillView
				if calls > 1 {
					id = ToolIDLoopStatus
				}
				return []Descriptor{descriptorWithID(id, "Current tool")}
			},
		}
		registry, err := NewRegistry(WithProviders(provider), WithPolicyInputs(DefaultPolicyInputs(), catalog))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []ToolID{ToolIDSkillView, ToolIDLoopStatus} {
			views, err := registry.ListToolsets(t.Context(), Scope{WorkspaceID: "workspace-a", ProfileID: "profile-a"})
			if err != nil {
				t.Fatal(err)
			}
			if len(views) != 2 {
				t.Fatalf("ListToolsets() = %#v, want both toolsets", views)
			}
			for _, view := range views {
				if !slices.Equal(view.ExpandedTools, []ToolID{want}) || len(view.ReasonCodes) != 0 {
					t.Fatalf("toolset view = %#v, want current snapshot tool %q", view, want)
				}
			}
		}
	})

	t.Run("Should skip provider discovery when there are no toolsets", func(t *testing.T) {
		t.Parallel()
		provider := registryTestProvider{
			source: SourceRef{Kind: SourceBuiltin, Owner: "daemon"},
			list: func() []Descriptor {
				t.Fatal("empty toolset list should not discover providers")
				return nil
			},
		}
		registry, err := NewRegistry(WithProviders(provider))
		if err != nil {
			t.Fatal(err)
		}
		views, err := registry.ListToolsets(t.Context(), Scope{})
		if err != nil || len(views) != 0 {
			t.Fatalf("ListToolsets() = %#v, %v; want an empty list", views, err)
		}
	})

	t.Run("Should preserve expansion diagnostics and get one fresh toolset", func(t *testing.T) {
		t.Parallel()
		catalog, err := NewToolsetCatalog(Toolset{ID: "compozy__missing", Tools: []string{string(ToolIDSkillView)}})
		if err != nil {
			t.Fatal(err)
		}
		provider := registryTestProvider{source: SourceRef{Kind: SourceBuiltin, Owner: "daemon"}}
		registry, err := NewRegistry(WithProviders(provider), WithPolicyInputs(DefaultPolicyInputs(), catalog))
		if err != nil {
			t.Fatal(err)
		}
		views, err := registry.ListToolsets(t.Context(), Scope{})
		if err != nil || len(views) != 1 {
			t.Fatalf("ListToolsets() = %#v, %v", views, err)
		}
		view, err := registry.GetToolset(t.Context(), Scope{}, "compozy__missing")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(view, views[0]) || !slices.Equal(view.ReasonCodes, []ReasonCode{ReasonToolUnknown}) {
			t.Fatalf("GetToolset() = %#v, want matching unknown-tool diagnostic %#v", view, views[0])
		}
	})
}

func BenchmarkRegistryListToolsets(b *testing.B) {
	for _, count := range []int{1, 16, 32} {
		b.Run(fmt.Sprintf("toolsets_%d", count), func(b *testing.B) {
			sets := make([]Toolset, count)
			for index := range count {
				sets[index] = Toolset{
					ID:    ToolsetID(fmt.Sprintf("compozy__set_%d", index)),
					Tools: []string{"compozy__*"},
				}
			}
			catalog, err := NewToolsetCatalog(sets...)
			if err != nil {
				b.Fatal(err)
			}
			descriptors := make([]Descriptor, 128)
			for index := range descriptors {
				descriptors[index] = descriptorWithID(ToolID(fmt.Sprintf("compozy__tool_%d", index)), "Tool")
			}
			provider := registryTestProvider{
				source:      SourceRef{Kind: SourceBuiltin, Owner: "daemon"},
				descriptors: descriptors,
			}
			registry, err := NewRegistry(WithProviders(provider), WithPolicyInputs(DefaultPolicyInputs(), catalog))
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				views, err := registry.ListToolsets(b.Context(), Scope{})
				if err != nil || len(views) != count {
					b.Fatalf("ListToolsets() count=%d error=%v", len(views), err)
				}
			}
		})
	}
}

func TestRuntimeRegistryProjectionInvalidation(t *testing.T) {
	t.Parallel()
	// Invariant: only invoked, potentially mutating backends invalidate, including partial failures.
	// Owner: central dispatch; canonical suite: registry.
	for _, tc := range []struct {
		name       string
		read, deny bool
		failure    error
		want       int
	}{
		{name: "Should keep read-only native calls local", read: true},
		{name: "Should keep denied calls local", deny: true},
		{name: "Should invalidate after a mutation", want: 1},
		{name: "Should invalidate after a partially failed mutation", failure: errors.New("partial failure"), want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			descriptor := validDescriptor()
			descriptor.ReadOnly, descriptor.OpenWorld, descriptor.Destructive = tc.read, false, false
			descriptor.RequiresInteraction = false
			descriptor.Risk = RiskMutating
			if tc.read {
				descriptor.Risk = RiskRead
			}
			handle := &registryTestHandle{descriptor: descriptor, availability: Available(), callErr: tc.failure}
			provider := providerWithDescriptors(descriptor.Source, descriptor)
			provider.handles[descriptor.ID] = handle
			inputs := DefaultPolicyInputs()
			inputs.SystemPermissionMode = PermissionModeApproveAll
			if tc.deny {
				pattern, err := ParseToolPattern(descriptor.ID.String())
				if err != nil {
					t.Fatal(err)
				}
				inputs.DenyTools = []ToolPattern{pattern}
			}
			invalidations := 0
			registry, err := NewRegistry(WithProviders(provider), WithPolicyInputs(inputs, ToolsetCatalog{}),
				WithProjectionInvalidator(func() { invalidations++ }))
			if err != nil {
				t.Fatal(err)
			}
			_, err = registry.Call(
				t.Context(),
				Scope{},
				CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{}`)},
			)
			if tc.deny && !errors.Is(err, ErrToolDenied) {
				t.Fatalf("denied call = %v", err)
			}
			if !tc.deny && tc.failure == nil && err != nil {
				t.Fatal(err)
			}
			if tc.failure != nil && !errors.Is(err, tc.failure) {
				t.Fatal("partial failure was lost")
			}
			if invalidations != tc.want {
				t.Fatalf("invalidations=%d want %d", invalidations, tc.want)
			}
		})
	}
}

// Invariant: a missing caller session is a denial with operator guidance, never an
// unavailable tool. Owner: registry admission diagnostics.
func TestDenialErrorForSessionRequired(t *testing.T) {
	t.Parallel()
	err := denialErrorForView(&ToolView{
		Descriptor:   validDescriptor(),
		Availability: Availability{ReasonCodes: []ReasonCode{ReasonSessionRequired}},
		Decision:     EffectiveToolDecision{ReasonCodes: []ReasonCode{ReasonSessionRequired}},
	})
	toolErr, ok := errors.AsType[*ToolError](err)
	if !ok || toolErr.Code != ErrorCodeDenied || !errors.Is(err, ErrToolDenied) {
		t.Fatalf("error=%#v", err)
	}
	if toolErr.Operator == nil || toolErr.Operator.Cause != SessionRequiredCause ||
		toolErr.Operator.Recovery != SessionRequiredRecovery {
		t.Fatalf("operator guidance=%#v", toolErr.Operator)
	}
}
