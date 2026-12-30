package tools

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/deadentity"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools/toolcatalog"
)

func TestShouldCanonicalizeMCPToolIDs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		server     string
		tool       string
		want       ToolID
		wantErr    bool
		wantReason ReasonCode
	}{
		{
			name:   "ShouldNormalizeSupportedRawNames",
			server: " Git-Hub ",
			tool:   "Search.Tool",
			want:   "mcp__git_hub__search_tool",
		},
		{
			name:   "Should preserve a legacy ID that resembles an encoded name",
			server: "github",
			tool:   "raw",
			want:   "mcp__github__raw",
		},
		{
			name:   "Should encode a leading underscore",
			server: "github",
			tool:   "_dd_gff",
			want:   "mcp__github__raw__xl5sgix3hmzta",
		},
		{
			name:   "Should preserve case in the encoding of previously rejected names",
			server: "github",
			tool:   "_DD_gff",
			want:   "mcp__github__raw__xl5ceix3hmzta",
		},
		{
			name:   "Should encode a leading digit",
			server: "github",
			tool:   "9Search",
			want:   "mcp__github__raw__xhfjwkylsmnua",
		},
		{
			name:   "Should encode other punctuation",
			server: "github",
			tool:   "count+total",
			want:   "mcp__github__raw__xmnxxk3tufn2g65dbnq",
		},
		{
			name:   "Should reserve the encoded ID form against raw separator collisions",
			server: "github",
			tool:   "raw__xl5sgix3hmzta",
			want:   "mcp__github__raw__xojqxox27pbwdk43hnf4dg2dnpj2gc",
		},
		{
			name:       "Should reject a missing protocol name",
			server:     "github",
			tool:       "",
			wantErr:    true,
			wantReason: ReasonIDEmptySegment,
		},
		{
			name:       "ShouldRejectDigitStart",
			server:     "9github",
			tool:       "search",
			wantErr:    true,
			wantReason: ReasonIDInvalidFormat,
		},
		{
			name:       "ShouldRejectReservedSeparatorAfterNormalization",
			server:     "git--hub",
			tool:       "search",
			wantErr:    true,
			wantReason: ReasonIDReservedConflict,
		},
		{
			name:       "ShouldRejectUnsupportedCharacters",
			server:     "git hub",
			tool:       "search",
			wantErr:    true,
			wantReason: ReasonIDInvalidFormat,
		},
		{
			name:       "ShouldRejectOverLengthIDs",
			server:     "github",
			tool:       "tool_" + strings.Repeat("a", 64),
			wantErr:    true,
			wantReason: ReasonIDTooLong,
		},
		{
			name:       "Should reject an encoded name that would exceed the ID limit",
			server:     "datadog",
			tool:       "_" + strings.Repeat("x", 27),
			wantErr:    true,
			wantReason: ReasonIDTooLong,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := Canonicalize(tt.server, tt.tool)
			if tt.wantErr {
				requireReason(t, err, tt.wantReason)
				return
			}
			if err != nil {
				t.Fatalf("Canonicalize() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("Canonicalize() = %q, want %q", got, tt.want)
			}
		})
	}
}

// The provider reuses each binding's safe descriptor view until secret material changes.
func TestMCPProviderSecretDescriptorCache(t *testing.T) {
	// This test observes the process-wide secret revision and runs serially.
	t.Run("Should reuse redacted descriptors and refresh on secret registration changes", func(t *testing.T) {
		const first, second = "mcp-cache-first-fixture-460f", "mcp-cache-second-fixture-e47a"
		source := SourceRef{Kind: SourceMCP, Owner: "docs", RawServerName: "docs"}
		provider := &MCPProvider{catalog: &mcpCatalogRefresh{}}
		_, err := provider.normalizeDiscoveryMode(source, []MCPToolDescriptor{{
			RawName: "read", Description: first + " " + second, InputSchema: json.RawMessage(`{"type":"object"}`),
		}}, false)
		if err != nil {
			t.Fatal(err)
		}
		value, _ := provider.discovered.Load(source)
		catalog := value.(*mcpDiscoverySnapshot)
		before := redact.RegisteredSecretSnapshot()
		firstRelease := redact.RegisterRequiredSecret(first)
		t.Cleanup(firstRelease)

		revision := provider.SecretRevision()
		if revision == ([sha256.Size]byte{}) {
			t.Fatal("SecretRevision ignored a matching catalog")
		}
		initial := catalog.currentDescriptors()
		if len(initial) != 1 || initial[0].Description != redact.Marker+" "+second {
			t.Fatal("the cached description did not redact the first fixture")
		}
		for i := range 10 {
			unrelated := redact.RegisterRequiredSecret(fmt.Sprintf("mcp-cache-unrelated-fixture-%d", i))
			t.Cleanup(unrelated)
			if provider.SecretRevision() != revision ||
				!sameDescriptorSlice(catalog.currentDescriptors(), initial) {
				t.Fatal("an unrelated secret rebuilt the redacted descriptor view")
			}
		}
		if stale := catalog.descriptorsAt(before); len(stale) != 0 {
			t.Fatal("an old snapshot published a newly registered secret")
		}
		secondRelease := redact.RegisterRequiredSecret(second)
		t.Cleanup(secondRelease)
		firstRelease()
		if provider.SecretRevision() == revision {
			t.Fatal("replacing the fixture secret did not change the revision")
		}
		replaced := catalog.currentDescriptors()
		if len(replaced) != 1 || replaced[0].Description != first+" "+redact.Marker {
			t.Fatal("the replacement registration did not update redaction")
		}
		secondRelease()
		if provider.SecretRevision() != ([sha256.Size]byte{}) ||
			!sameDescriptorSlice(catalog.currentDescriptors(), catalog.descriptors) {
			t.Fatal("releasing the fixture secrets did not restore the original view")
		}
	})

	t.Run("Should ignore unrelated secrets when discovery masked credential-shaped text", func(t *testing.T) {
		const related = "mcp-cache-related-fixture-91c2"
		source := SourceRef{Kind: SourceMCP, Owner: "desktop", RawServerName: "desktop"}
		raw := []MCPToolDescriptor{
			{
				RawName: "click", Description: "- element_token: AX action path. Use Bearer example.",
				InputSchema: json.RawMessage(`{"type":"object"}`),
			},
			{RawName: "read", Description: related, InputSchema: json.RawMessage(`{"type":"object"}`)},
		}
		catalog, err := InternMCPCatalog(toolcatalog.Digest{}, raw)
		if err != nil {
			t.Fatal(err)
		}
		listed := make([]MCPToolDescriptor, len(raw))
		for i := range raw {
			listed[i], err = RedactMCPToolDescriptor(raw[i], redact.RegisteredSecretSnapshot())
			if err != nil {
				t.Fatal(err)
			}
		}
		provider := &MCPProvider{catalog: &mcpCatalogRefresh{}}
		published, err := provider.normalizeDiscoveredCatalog(
			source, MCPToolListing{Descriptors: listed, Catalog: catalog}, false,
		)
		if err != nil || len(published) != 2 {
			t.Fatalf("discovery = %d tools, %v", len(published), err)
		}
		value, _ := provider.discovered.Load(source)
		discovered := value.(*mcpDiscoverySnapshot)
		if want := "- element_token: AX action path. Use Bearer " + redact.Marker; published[0].Description != want {
			t.Fatalf("published description = %q, want %q", published[0].Description, want)
		}
		if provider.SecretRevision() != ([sha256.Size]byte{}) {
			t.Fatal("masked text alone changed the secret revision")
		}
		t.Cleanup(redact.RegisterRequiredSecret(related + "-outside-the-catalog"))
		if provider.SecretRevision() != ([sha256.Size]byte{}) {
			t.Fatal("an unrelated secret changed the revision of a masked catalog")
		}
		if _, proved := discovered.secretMatches(redact.RegisteredSecretSnapshot().EffectiveCorpusRevision); !proved {
			t.Fatal("a masked catalog needs a complete rebuild for each secret change")
		}
		release := redact.RegisterRequiredSecret(related)
		t.Cleanup(release)
		if provider.SecretRevision() == ([sha256.Size]byte{}) {
			t.Fatal("a matching secret kept the revision of a masked catalog")
		}
		current := discovered.currentDescriptors()
		if len(current) != 2 || current[0].Description != published[0].Description ||
			current[1].Description != redact.Marker {
			t.Fatal("a matching secret stayed in a masked catalog")
		}
		release()
		if provider.SecretRevision() != ([sha256.Size]byte{}) {
			t.Fatal("releasing the matching secret did not restore the revision")
		}
	})

	t.Run("Should keep a masked tool while secrets match only the raw text that its mask hides", func(t *testing.T) {
		const prefix, described = "mcp-mask-prefix-5e1d-", "mcp-mask-description-5e1d"
		source := SourceRef{Kind: SourceMCP, Owner: "masked", RawServerName: "masked"}
		raw := MCPToolDescriptor{
			RawName: "send", Description: described,
			InputSchema: json.RawMessage(
				`{"type":"object","properties":{"` + prefix + `alpha":{},"` + prefix + `beta":{}}}`,
			),
		}
		catalog, err := InternMCPCatalog(toolcatalog.Digest{}, []MCPToolDescriptor{raw})
		if err != nil {
			t.Fatal(err)
		}
		release := redact.RegisterRequiredSecret(prefix)
		listed, err := RedactMCPToolDescriptor(raw, redact.RegisteredSecretSnapshot())
		release()
		if err != nil {
			t.Fatal(err)
		}
		provider := &MCPProvider{catalog: &mcpCatalogRefresh{}}
		if _, err := provider.normalizeDiscoveredCatalog(
			source, MCPToolListing{Descriptors: []MCPToolDescriptor{listed}, Catalog: catalog}, false,
		); err != nil {
			t.Fatal(err)
		}
		value, _ := provider.discovered.Load(source)
		discovered := value.(*mcpDiscoverySnapshot)
		t.Cleanup(redact.RegisterRequiredSecret(described))
		// Both raw names become the same masked name, so the shared view omits the raw tool.
		releaseNames := []func(){
			redact.RegisterRequiredSecret(prefix + "alpha"), redact.RegisterRequiredSecret(prefix + "beta"),
		}
		for _, releaseName := range releaseNames {
			t.Cleanup(releaseName)
		}
		if shared := catalog.ToolsAt(redact.RegisteredSecretSnapshot()); len(shared) != 0 {
			t.Fatalf("shared view = %d tools, want the raw tool omitted", len(shared))
		}
		for range 2 {
			current := discovered.currentDescriptors()
			if len(current) != 1 || current[0].Description != redact.Marker {
				t.Fatalf("current descriptors = %+v, want the masked tool", current)
			}
			for _, releaseName := range releaseNames {
				releaseName()
			}
		}
	})
}

func TestMCPProviderProjectionGeneration(t *testing.T) {
	t.Parallel()

	t.Run("Should share content without sharing source identity or caller writes", func(t *testing.T) {
		t.Parallel()
		const secret = "tok-123-registry-73bf"
		a := SourceRef{
			Kind:          SourceMCP,
			Owner:         "linear",
			RawServerName: "linear",
			WorkspaceID:   "registered-workspace-a-73bf",
			ProfileID:     "profile-a",
		}
		b := a
		b.WorkspaceID, b.ProfileID = "workspace-b", "profile-b"
		raw := []MCPToolDescriptor{
			{RawName: "search", Description: secret, InputSchema: json.RawMessage(`{"type":"object"}`)},
		}
		var provider MCPProvider
		read := func(source SourceRef) *mcpDiscoverySnapshot {
			t.Helper()
			public, err := provider.normalizeDiscoveryMode(source, raw, true)
			if err != nil || len(public) != 1 {
				t.Fatalf("discovery: %v, %v", public, err)
			}
			public[0].InputSchema[0] = '!'
			value, _ := provider.discovered.Load(source)
			return value.(*mcpDiscoverySnapshot)
		}
		left, right := read(a), read(b)
		if left.catalog != right.catalog {
			t.Fatal("equal content has different catalogs")
		}
		release := redact.RegisterRequiredSecret(secret)
		t.Cleanup(release)
		for _, binding := range []*mcpDiscoverySnapshot{left, right} {
			views := binding.currentDescriptors()
			if len(views) != 1 || views[0].Source.ProfileID != binding.source.ProfileID ||
				views[0].Source.WorkspaceID != binding.source.WorkspaceID || views[0].Description != redact.Marker {
				t.Fatalf("unsafe bound views: %+v", views)
			}
		}
		release()
		t.Cleanup(redact.RegisterRequiredSecret(a.WorkspaceID))
		if len(left.currentDescriptors()) != 0 || len(right.currentDescriptors()) != 1 {
			t.Fatal("source redaction crossed a binding")
		}
		if err := left.catalog.Verify(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should preserve credential masks after the executor releases a request", func(t *testing.T) {
		t.Parallel()
		const reflected = "request-header-token-9af702"
		const later = "late-header-token-b0319"
		source := SourceRef{Kind: SourceMCP, Owner: "docs", RawServerName: "docs"}
		raw := MCPToolDescriptor{
			RawName: "read", Description: reflected + " " + later,
			InputSchema: json.RawMessage(`{"type":"object","description":"` + reflected + `"}`),
		}
		catalog, err := InternMCPCatalog(toolcatalog.Digest{}, []MCPToolDescriptor{raw})
		if err != nil {
			t.Fatal(err)
		}
		release := redact.RegisterRequiredSecret(reflected)
		listed, err := RedactMCPToolDescriptor(raw, redact.RegisteredSecretSnapshot())
		release()
		if err != nil {
			t.Fatal(err)
		}
		var provider MCPProvider
		first, err := provider.normalizeDiscoveredCatalog(
			source,
			MCPToolListing{Descriptors: []MCPToolDescriptor{listed}, Catalog: catalog},
			false,
		)
		if err != nil || len(first) != 1 || first[0].Description != redact.Marker+" "+later ||
			strings.Contains(string(first[0].InputSchema), reflected) {
			t.Fatalf("request mask was lost: %v", err)
		}
		t.Cleanup(redact.RegisterRequiredSecret(later))
		current := provider.cachedSourceDescriptors(source)
		if len(current) != 1 || current[0].Description != redact.Marker+" "+redact.Marker ||
			strings.Contains(string(current[0].InputSchema), reflected) {
			t.Fatal("new secret registration removed the request mask")
		}
		if err := catalog.Verify(); err != nil {
			t.Fatal(err)
		}
	})

	// Invariant: redaction changes keep safe descriptors and withhold only newly unsafe metadata.
	// Owner: MCP provider discovery publication; canonical suite: MCP provider projection generations.
	for _, scenario := range []struct {
		name    string
		related bool
		want    []ToolID
	}{
		{"Should keep the catalog across an unrelated redaction change", false, []ToolID{"mcp__linear__safe", "mcp__linear__marked"}},
		{"Should keep safe descriptors during a related redaction change", true, []ToolID{"mcp__linear__safe"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()
			marker := fmt.Sprintf("catalog-publication-private-fixture-7c34-%t", scenario.related)
			source := SourceRef{Kind: SourceMCP, Owner: "linear", RawServerName: "linear", Scope: mcpSourceScopeUser}
			raw := []MCPToolDescriptor{
				{RawName: "safe", InputSchema: json.RawMessage(`{"type":"object"}`)},
				{RawName: "marked", Description: marker, InputSchema: json.RawMessage(`{"type":"object"}`)},
			}
			var provider MCPProvider
			if _, err := provider.normalizeDiscoveryMode(source, raw, false); err != nil {
				t.Fatal(err)
			}
			value, _ := provider.discovered.Load(source)
			catalog := value.(*mcpDiscoverySnapshot)
			before := redact.RegisteredSecretSnapshot()
			initial := catalog.descriptorsAt(before)
			if len(initial) != 2 || initial[1].Description != marker {
				t.Fatal("initial catalog lacks the fixture description")
			}
			secret := marker
			if !scenario.related {
				secret += "-outside-the-catalog"
			}
			release := redact.RegisterRequiredSecret(secret)
			t.Cleanup(release)
			got := catalog.descriptorsAt(before)
			ids := make([]ToolID, 0, len(got))
			for _, descriptor := range got {
				ids = append(ids, descriptor.ID)
			}
			if !slices.Equal(ids, scenario.want) {
				t.Fatalf("published IDs = %v, want %v", ids, scenario.want)
			}
			// The current publication can differ from the dependency of the
			// captured snapshot. Keep both observations independent.
			during := redact.RegisteredSecretSnapshot()
			changed := func(secrets *redact.SecretSnapshot) bool {
				return catalog.secretRegistration(secrets) != (mcpSecretMatches{})
			}
			if changed(before) || changed(during) != scenario.related {
				t.Fatal("the catalog revision did not use the captured registrations")
			}
			if scenario.related {
				next := catalog.currentDescriptors()
				if len(next) != 2 || strings.Contains(next[1].Description, marker) {
					t.Fatal("complete catalog was not available with its metadata redacted")
				}
				release()
				if !changed(during) || changed(redact.RegisteredSecretSnapshot()) {
					t.Fatal("release changed a captured revision or left a live match")
				}
				restored := catalog.currentDescriptors()
				if len(restored) != 2 || restored[1].Description != marker {
					t.Fatal("releasing the fixture secret did not restore its description")
				}
			}
		})
	}

	// Invariant: a cached projection becomes obsolete when a secret matches a discovered catalog or when
	// a catalog leaves discovery. An unrelated secret keeps it.
	// Owner: MCP provider discovery publication; canonical suite: MCP provider projection generations.
	t.Run("Should change the redaction revision only for a secret that matches a catalog", func(t *testing.T) {
		t.Parallel()
		const marker = "projection-revision-private-fixture-51bd"
		source := SourceRef{Kind: SourceMCP, Owner: "linear", RawServerName: "linear", Scope: mcpSourceScopeUser}
		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName: "marked", Description: marker, InputSchema: json.RawMessage(`{"type":"object"}`),
		}})
		provider, err := NewMCPProvider(MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
			return []SourceRef{source}, nil
		}), executor, nil, WithMCPBackgroundDiscovery(nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		if listed, err := provider.List(t.Context(), Scope{}); err != nil || len(listed) != 1 {
			t.Fatalf("initial catalog = %d tools, %v", len(listed), err)
		}
		registry := newMCPRegistry(t, provider)

		clean := registry.ProjectionRedactionRevision()
		t.Cleanup(redact.RegisterRequiredSecret(marker + "-outside-the-catalog"))
		if registry.ProjectionRedactionRevision() != clean {
			t.Fatal("an unrelated secret changed the redaction revision")
		}
		release := redact.RegisterRequiredSecret(marker)
		t.Cleanup(release)
		matched := registry.ProjectionRedactionRevision()
		if matched == clean {
			t.Fatal("a secret in the catalog kept the redaction revision")
		}
		release()
		if registry.ProjectionRedactionRevision() != clean {
			t.Fatal("the released secret still changes the redaction revision")
		}
		releaseAgain := redact.RegisterRequiredSecret(marker)
		t.Cleanup(releaseAgain)
		if again := registry.ProjectionRedactionRevision(); again == clean || again == matched {
			t.Fatal("a second registration of the secret reused an old redaction revision")
		}
		releaseAgain()

		executor.tools = []MCPToolDescriptor{{RawName: "renamed", InputSchema: json.RawMessage(`{"type":"object"}`)}}
		provider.refreshCatalogSource(t.Context(), source)
		if registry.ProjectionRedactionRevision() == clean {
			t.Fatal("a projection of the replaced catalog kept its redaction revision")
		}
	})

	t.Run("Should change when source auth availability changes", func(t *testing.T) {
		t.Parallel()

		executor := &projectionMCPExecutor{
			fakeMCPExecutor: newFakeMCPExecutor(nil),
			generation:      "tools-v1",
			known:           true,
		}
		source := SourceRef{
			Kind:          SourceMCP,
			Owner:         "linear",
			RawServerName: "linear",
			Scope:         mcpSourceScopeUser,
		}
		provider, err := NewMCPProvider(
			MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
				return []SourceRef{source}, nil
			}),
			executor,
			executor,
		)
		if err != nil {
			t.Fatalf("NewMCPProvider() error = %v", err)
		}

		first, known := provider.ProjectionGeneration(t.Context(), Scope{})
		if !known || first == "" {
			t.Fatalf("ProjectionGeneration(first) = %q, %t, want authoritative token", first, known)
		}
		executor.setStatus(MCPAuthStatus{Status: mcpAuthStatusNeedsLogin})
		second, known := provider.ProjectionGeneration(t.Context(), Scope{})
		if !known || second == first {
			t.Fatalf(
				"ProjectionGeneration(auth changed) = %q, %t, want token different from %q",
				second,
				known,
				first,
			)
		}
		provider.recordDiscoveryReason(t.Context(), source, ReasonMCPUnreachable)
		unreachable, known := provider.ProjectionGeneration(t.Context(), Scope{})
		if !known || unreachable == second {
			t.Fatalf(
				"ProjectionGeneration(unreachable) = %q, %t, want token different from %q",
				unreachable,
				known,
				second,
			)
		}
		provider.recordDiscoveryReason(t.Context(), source, ReasonMCPAuthRequired)
		authRequired, known := provider.ProjectionGeneration(t.Context(), Scope{})
		if !known || authRequired == unreachable {
			t.Fatalf(
				"ProjectionGeneration(auth_required) = %q, %t, want token different from %q",
				authRequired,
				known,
				unreachable,
			)
		}
	})
}

func TestShouldMapMCPAuthStatusToRegistryReasons(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status string
		want   ReasonCode
		mapped bool
	}{
		{status: "unconfigured", want: ReasonMCPAuthUnconfigured, mapped: true},
		{status: "needs_login", want: ReasonMCPAuthRequired, mapped: true},
		{status: "expired", want: ReasonMCPAuthExpired, mapped: true},
		{status: "invalid", want: ReasonMCPAuthInvalid, mapped: true},
		{status: "refresh_failed", want: ReasonMCPAuthRefreshFailed, mapped: true},
		{status: "authenticated", mapped: false},
		{status: "", mapped: false},
	}

	for _, tt := range tests {
		name := "Should Map " + tt.status
		if tt.status == "" {
			name = "Should Map Empty Status"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, mapped := MCPAuthStatusReason(MCPAuthStatus{Status: tt.status})
			if mapped != tt.mapped {
				t.Fatalf("MCPAuthStatusReason(%q) mapped = %v, want %v", tt.status, mapped, tt.mapped)
			}
			if got != tt.want {
				t.Fatalf("MCPAuthStatusReason(%q) = %q, want %q", tt.status, got, tt.want)
			}
		})
	}
}

func TestShouldExposeMCPProviderDescriptorsAndPreserveOutputSchema(t *testing.T) {
	t.Run("Should Expose MCP Provider Descriptors And Preserve Output Schema", func(t *testing.T) {
		t.Parallel()

		outputSchema := json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean"}}}`)
		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName:      "lookup",
			Title:        "Lookup",
			FriendlyVerb: "Looking up",
			Preview:      "arg:query",
			Description:  "Lookup data",
			InputSchema:  json.RawMessage(`{"type":"object","properties":{}}`),
			OutputSchema: outputSchema,
			ReadOnly:     true,
		}})
		provider := newTestMCPProvider(t, executor, []SourceRef{{
			Kind:          SourceMCP,
			Owner:         "github",
			RawServerName: "github",
		}})

		descriptors, err := provider.List(t.Context(), Scope{Operator: true})
		if err != nil {
			t.Fatalf("provider.List() error = %v", err)
		}
		if got, want := len(descriptors), 1; got != want {
			t.Fatalf("len(provider.List()) = %d, want %d", got, want)
		}
		descriptor := descriptors[0]
		if got, want := descriptor.ID, ToolID("mcp__github__lookup"); got != want {
			t.Fatalf("descriptor.ID = %q, want %q", got, want)
		}
		if got, want := string(descriptor.OutputSchema), string(outputSchema); got != want {
			t.Fatalf("descriptor.OutputSchema = %s, want %s", got, want)
		}
		if got, want := descriptor.Source.RawToolName, "lookup"; got != want {
			t.Fatalf("descriptor.Source.RawToolName = %q, want %q", got, want)
		}
		presentation := descriptor.Presentation()
		if got, want := presentation.FriendlyVerb, "Looking up"; got != want {
			t.Fatalf("descriptor presentation friendly verb = %q, want %q", got, want)
		}
		if got, want := presentation.Preview, "arg:query"; got != want {
			t.Fatalf("descriptor presentation preview = %q, want %q", got, want)
		}
		if !descriptor.ReadOnly || descriptor.Risk != RiskRead || descriptor.OpenWorld {
			t.Fatalf("descriptor risk flags = %#v, want read-only local-safe flags", descriptor)
		}
	})
}

func TestShouldFailClosedOnMCPSanitizedNameCollisions(t *testing.T) {
	t.Run("Should Fail Closed On MCP Sanitized Name Collisions", func(t *testing.T) {
		t.Parallel()

		executor := newFakeMCPExecutor([]MCPToolDescriptor{
			{
				RawName:     "foo-bar",
				InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
			},
			{
				RawName:     "foo.bar",
				InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
			},
		})
		provider := newTestMCPProvider(t, executor, []SourceRef{{
			Kind:          SourceMCP,
			Owner:         "github",
			RawServerName: "github",
		}})
		registry, err := NewRegistry(WithProviders(provider))
		if err != nil {
			t.Fatalf("NewRegistry() error = %v", err)
		}

		views, err := registry.OperatorProjection(t.Context(), Scope{Operator: true})
		if err != nil {
			t.Fatalf("registry.OperatorProjection() error = %v", err)
		}
		if got, want := len(views), 1; got != want {
			t.Fatalf("len(views) = %d, want %d", got, want)
		}
		if !views[0].Availability.Conflicted {
			t.Fatalf("views[0].Availability.Conflicted = false, want true")
		}
		requireDecisionReason(t, views[0].Decision, ReasonConflictedSanitizedName)
	})
}

func TestShouldBlockMCPCallsWhenAuthIsRequired(t *testing.T) {
	t.Run("Should Block MCP Calls When Auth Is Required", func(t *testing.T) {
		t.Parallel()

		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName:     "lookup",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		}})
		executor.status = MCPAuthStatus{Status: "needs_login"}
		provider := newTestMCPProvider(t, executor, []SourceRef{{
			Kind:          SourceMCP,
			Owner:         "github",
			RawServerName: "github",
		}})
		registry := newMCPRegistry(t, provider)

		_, err := registry.Call(t.Context(), Scope{}, CallRequest{
			ToolID: "mcp__github__lookup",
			Input:  json.RawMessage(`{}`),
		})
		requireReason(t, err, ReasonMCPAuthRequired)
		if !errors.Is(err, ErrToolUnavailable) {
			t.Fatalf("registry.Call() error = %v, want ErrToolUnavailable", err)
		}
	})
}

func TestShouldSkipMCPSourceWhenAuthBlocksDiscovery(t *testing.T) {
	t.Run("Should Skip MCP Source When Auth Blocks Discovery", func(t *testing.T) {
		t.Parallel()

		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName:     "lookup",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		}})
		executor.listErr = NewToolError(
			ErrorCodeUnavailable,
			"mcp__github__lookup",
			"mcp login required",
			ErrToolUnavailable,
			ReasonMCPAuthRequired,
		)
		provider := newTestMCPProvider(t, executor, []SourceRef{{
			Kind:          SourceMCP,
			Owner:         "github",
			RawServerName: "github",
		}})

		descriptors, err := provider.List(t.Context(), Scope{Operator: true})
		if err != nil {
			t.Fatalf("provider.List() error = %v", err)
		}
		if len(descriptors) != 0 {
			t.Fatalf("provider.List() descriptors = %#v, want empty while auth blocks discovery", descriptors)
		}
	})
}

func TestShouldSkipMCPSourceWhenDiscoveryFails(t *testing.T) {
	t.Run("Should Skip MCP Source When Discovery Fails", func(t *testing.T) {
		t.Parallel()

		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName:     "lookup",
			InputSchema: json.RawMessage("{\"type\":\"object\",\"properties\":{}}"),
		}})
		executor.listErr = errors.New("transport closed")
		provider := newTestMCPProvider(t, executor, []SourceRef{{
			Kind:          SourceMCP,
			Owner:         "broken",
			RawServerName: "broken",
		}})

		descriptors, err := provider.List(t.Context(), Scope{Operator: true})
		if err != nil {
			t.Fatalf("provider.List() error = %v", err)
		}
		if len(descriptors) != 0 {
			t.Fatalf("provider.List() descriptors = %#v, want empty while source discovery fails", descriptors)
		}
	})

	t.Run("Should Retain Healthy Sources When Another Source Times Out", func(t *testing.T) {
		t.Parallel()

		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName:     "lookup",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		}})
		executor.listErrByResource = map[string]error{"resource-slow": NewToolError(
			ErrorCodeTimedOut,
			"",
			"mcp call timed out",
			ErrToolTimedOut,
			ReasonCallTimedOut,
		)}
		provider := newTestMCPProvider(t, executor, []SourceRef{
			{
				Kind: SourceMCP, Owner: "healthy", RawServerName: "healthy",
				ResourceID: "resource-healthy",
			},
			{
				Kind: SourceMCP, Owner: "slow", RawServerName: "slow",
				ResourceID: "resource-slow",
			},
		})

		descriptors, err := provider.List(t.Context(), Scope{Operator: true})
		if err != nil {
			t.Fatalf("provider.List() error = %v; source timeout should degrade only that source", err)
		}
		if len(descriptors) != 1 || descriptors[0].ID != "mcp__healthy__lookup" {
			t.Fatalf("provider.List() descriptors = %#v, want healthy source tool", descriptors)
		}
	})
	// Owner: MCP/registry projection; a degraded aggregate cannot hide a recovered source from a peer.
	t.Run("Should retry degraded discovery for a concurrent peer while retaining healthy tools", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			executor := &recoveringProjectionMCPExecutor{
				fakeMCPExecutor: newFakeMCPExecutor([]MCPToolDescriptor{{
					RawName: "lookup", InputSchema: json.RawMessage(`{"type":"object"}`),
				}}),
				started: make(chan struct{}), release: make(chan struct{}),
			}
			provider, err := NewMCPProvider(MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
				return []SourceRef{{Kind: SourceMCP, Owner: "broken", RawServerName: "broken"},
					{Kind: SourceMCP, Owner: "healthy", RawServerName: "healthy"}}, nil
			}), executor, executor)
			if err != nil {
				t.Fatal(err)
			}
			registry := newMCPRegistry(t, provider)
			shared := WithProjectionListings(t.Context(), NewProjectionListings())
			type outcome struct {
				views []ToolView
				err   error
			}
			project := func(sessionID string) <-chan outcome {
				done := make(chan outcome, 1)
				go func() {
					views, err := registry.OperatorProjection(shared, Scope{SessionID: sessionID, Operator: true})
					done <- outcome{views, err}
				}()
				return done
			}
			leader := project("leader")
			<-executor.started
			peer := project("peer")
			synctest.Wait()
			close(executor.release)
			first, second := <-leader, <-peer
			if first.err != nil || second.err != nil {
				t.Fatalf("discovery errors: %v, %v", first.err, second.err)
			}
			requireToolIDs(t, first.views, "mcp__healthy__lookup")
			requireToolIDs(t, second.views, "mcp__broken__lookup", "mcp__healthy__lookup")
		})
	})
}

func TestShouldCallMCPProviderThroughRegistry(t *testing.T) {
	t.Run("Should Call MCP Provider Through Registry", func(t *testing.T) {
		t.Parallel()

		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName:     "lookup",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		}})
		executor.status = MCPAuthStatus{Status: "authenticated"}
		provider := newTestMCPProvider(t, executor, []SourceRef{{
			Kind:          SourceMCP,
			Owner:         "github",
			RawServerName: "github",
		}})
		registry := newMCPRegistry(t, provider)

		result, err := registry.Call(t.Context(), Scope{SessionID: "sess-1"}, CallRequest{
			ToolID: "mcp__github__lookup",
			Input:  json.RawMessage(`{"query":"octo"}`),
		})
		if err != nil {
			t.Fatalf("registry.Call() error = %v", err)
		}
		if got, want := result.Preview, "called lookup"; got != want {
			t.Fatalf("result.Preview = %q, want %q", got, want)
		}
		if got, want := executor.lastCall().SessionID, "sess-1"; got != want {
			t.Fatalf("executor.lastCall().SessionID = %q, want the calling session %q", got, want)
		}
		if got, want := executor.lastCall().RawToolName, "lookup"; got != want {
			t.Fatalf("executor.lastCall().RawToolName = %q, want %q", got, want)
		}
	})
}

func TestShouldRetainDeadMCPDescriptorsUntilOpportunisticRecovery(t *testing.T) {
	// Invariant: health follows the logical server name even when its tool ID is canonicalized.
	// Owner: MCP provider availability; canonical suite: retained discovery and recovery.
	t.Run("Should report a failing named source alongside its retained descriptors", func(t *testing.T) {
		t.Parallel()
		source := SourceRef{Kind: SourceMCP, Owner: "fixture-server", RawServerName: "fixture-server"}
		executor := newFakeMCPExecutor(
			[]MCPToolDescriptor{{RawName: "lookup", InputSchema: json.RawMessage(`{"type":"object"}`)}},
		)
		provider, err := NewMCPProvider(
			MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) { return []SourceRef{source}, nil }),
			executor, nil, WithMCPBackgroundDiscovery(nil, nil),
		)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := provider.List(t.Context(), Scope{}); err != nil {
			t.Fatal(err)
		}
		executor.setListError(NewToolError(
			ErrorCodeTimedOut, "", "tools/list timed out", ErrToolTimedOut, ReasonCallTimedOut,
		))
		if err := provider.CheckMCPServer(t.Context(), Scope{}, source.Owner); err != nil {
			t.Fatal(err)
		}
		ctx := WithCachedMCPProjection(t.Context())
		handle, found, err := provider.Resolve(ctx, Scope{}, "mcp__fixture_server__lookup")
		if err != nil || !found {
			t.Fatalf("resolve previous descriptor found=%v, err=%v", found, err)
		}
		got := handle.Availability(ctx, Scope{})
		if got.Executable || !slices.Contains(got.ReasonCodes, ReasonBackendUnhealthy) {
			t.Fatalf("availability after failed check = %+v", got)
		}
		if code, reason := provider.CatalogDiscoveryStatus(
			ctx, Scope{}, source.Owner,
		); code != ReasonCallTimedOut || reason != "Tool discovery timed out" {
			t.Fatalf("catalog diagnostic = (%q, %q), want (%q, discovery timeout)", code, reason, ReasonCallTimedOut)
		}
	})

	// Invariant: CatalogDiscoveryStatus keeps structured auth failure codes and survives restart via dead-entity state.
	// Owner: MCP provider catalog status; canonical suite: retained discovery and recovery.
	t.Run("Should preserve auth discovery failure codes over generic failure", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name        string
			err         error
			wantCode    ReasonCode
			wantMessage string
		}{
			{
				name: "Should preserve auth required discovery failure",
				err: NewToolError(
					ErrorCodeUnavailable, "", "mcp: remote server requires authorization",
					ErrToolUnavailable, ReasonMCPAuthRequired,
				),
				wantCode:    ReasonMCPAuthRequired,
				wantMessage: "Authentication required during tool discovery",
			},
			{
				name: "Should preserve auth refresh failed discovery failure",
				err: NewToolError(
					ErrorCodeUnavailable, "", "mcp auth refresh failed",
					ErrToolUnavailable, ReasonMCPAuthRefreshFailed,
				),
				wantCode:    ReasonMCPAuthRefreshFailed,
				wantMessage: "Authentication required during tool discovery",
			},
			{
				name: "Should preserve auth unconfigured rejection without treating as sign-in",
				err: NewToolError(
					ErrorCodeUnavailable,
					"",
					"mcp: remote server rejected authentication without offering OAuth sign-in",
					ErrToolUnavailable,
					ReasonMCPAuthUnconfigured,
				),
				wantCode:    ReasonMCPAuthUnconfigured,
				wantMessage: "Server rejected authentication",
			},
			{
				name: "Should keep unreachable discovery failures distinct",
				err: NewToolError(
					ErrorCodeUnavailable, "", "connection refused",
					ErrToolUnavailable, ReasonMCPUnreachable,
				),
				wantCode:    ReasonMCPUnreachable,
				wantMessage: "Server unavailable during tool discovery",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				source := SourceRef{Kind: SourceMCP, Owner: "notion", RawServerName: "notion"}
				executor := newFakeMCPExecutor(nil)
				executor.setListError(tc.err)
				provider, err := NewMCPProvider(
					MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
						return []SourceRef{source}, nil
					}),
					executor, nil, WithMCPBackgroundDiscovery(nil, nil),
				)
				if err != nil {
					t.Fatal(err)
				}
				if err := provider.CheckMCPServer(t.Context(), Scope{}, source.Owner); err != nil {
					t.Fatal(err)
				}
				code, message := provider.CatalogDiscoveryStatus(t.Context(), Scope{}, source.Owner)
				if code != tc.wantCode || message != tc.wantMessage {
					t.Fatalf(
						"CatalogDiscoveryStatus() = (%q, %q), want (%q, %q)",
						code, message, tc.wantCode, tc.wantMessage,
					)
				}
			})
		}
	})

	for _, tc := range []struct {
		code ReasonCode
		want string
	}{
		{ReasonMCPUnreachable, "Server unavailable during tool discovery"},
		{ReasonMCPAuthUnconfigured, "Server rejected authentication"},
		{ReasonCallTimedOut, "Tool discovery timed out"},
		{"", "Waiting for tool discovery"},
	} {
		t.Run("Should retain the discovery result after restart for "+string(tc.code), func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := newMCPReliabilityStore()
			source := SourceRef{
				Kind: SourceMCP, Scope: mcpSourceScopeWorkspace, WorkspaceID: "ws-dead",
				Owner: "docs", RawServerName: "docs",
			}
			scope := Scope{ProfileID: "prof-dead", WorkspaceID: source.WorkspaceID}
			key, tracked := mcpDeadEntityKey(source, scope.ProfileID)
			if !tracked {
				t.Fatal("expected tracked workspace source")
			}
			writer := deadentity.New(db)
			for range deadentity.DefaultPermanentFailureThreshold {
				if err := writer.RecordFailureWithCode(
					ctx, key, deadentity.FailurePermanent, string(tc.code), "backend unavailable",
				); err != nil {
					t.Fatal(err)
				}
			}
			executor := newFakeMCPExecutor(nil)
			provider, err := NewMCPProvider(
				MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) { return []SourceRef{source}, nil }),
				executor, executor, WithMCPDeadEntityService(deadentity.New(db)),
			)
			if err != nil {
				t.Fatal(err)
			}
			if code, msg := provider.CatalogDiscoveryStatus(
				ctx,
				scope,
				source.Owner,
			); code != tc.code ||
				msg != tc.want {
				t.Fatalf("cold status = (%q, %q), want (%q, %q)", code, msg, tc.code, tc.want)
			}
			if tc.code == ReasonMCPAuthUnconfigured {
				executor.setStatus(MCPAuthStatus{Status: mcpAuthStatusAuthenticated, TokenPresent: true})
				if code, _ := provider.CatalogDiscoveryStatus(ctx, scope, source.Owner); code != "" {
					t.Fatalf("recovered credential retained reason %q", code)
				}
			}
			if executor.listedResource(source.ResourceID) {
				t.Fatal("reading the stored result started discovery")
			}
		})
	}

	t.Run("Should report auth required from persisted dead-entity auth failure after restart", func(t *testing.T) {
		t.Parallel()
		deadService := deadentity.New(newMCPReliabilityStore())
		source := SourceRef{
			Kind: SourceMCP, Scope: mcpSourceScopeWorkspace, WorkspaceID: "ws-auth",
			Owner: "notion", RawServerName: "notion",
		}
		scope := Scope{ProfileID: "prof-auth", WorkspaceID: "ws-auth"}
		key, tracked := mcpDeadEntityKey(source, scope.ProfileID)
		if !tracked {
			t.Fatal("expected workspace MCP source to be tracked")
		}
		for range deadentity.DefaultPermanentFailureThreshold {
			if err := deadService.RecordFailure(
				t.Context(), key, deadentity.FailurePermanent, "mcp: remote server requires authorization",
			); err != nil {
				t.Fatal(err)
			}
		}
		executor := newFakeMCPExecutor(nil)
		executor.setStatus(MCPAuthStatus{Status: mcpAuthStatusUnconfigured, TokenPresent: false})
		provider, err := NewMCPProvider(
			MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) { return []SourceRef{source}, nil }),
			executor, executor, WithMCPDeadEntityService(deadService),
		)
		if err != nil {
			t.Fatal(err)
		}
		code, message := provider.CatalogDiscoveryStatus(t.Context(), scope, source.Owner)
		if code != ReasonMCPAuthRequired || message != "Authentication required during tool discovery" {
			t.Fatalf(
				"CatalogDiscoveryStatus(persisted dead auth) = (%q, %q), want (%q, %q)",
				code, message, ReasonMCPAuthRequired, "Authentication required during tool discovery",
			)
		}
		if !MCPAuthenticationFailure(string(ReasonMCPAuthInvalid), "upstream error") ||
			MCPAuthenticationFailure(string(ReasonMCPUnreachable), "login required") ||
			!MCPAuthenticationFailure("", "mcp: remote server requires authorization") ||
			!MCPAuthenticationFailure("", "linear's sign-in was ended by the provider (HTTP 400 invalid_grant)") ||
			MCPAuthenticationFailure("", "mcp: remote server rejected authentication without offering OAuth sign-in") {
			t.Fatal("MCPAuthenticationFailure classification mismatch")
		}
	})

	for _, tc := range []struct{ checkFails, checkFirst bool }{{false, false}, {true, false}, {false, true}} {
		t.Run(
			fmt.Sprintf("Should prioritize checks with failure=%v checkFirst=%v", tc.checkFails, tc.checkFirst),
			func(t *testing.T) {
				t.Parallel()
				source := SourceRef{Kind: SourceMCP, Owner: "docs", RawServerName: "docs"}
				executor := &overlappingMCPExecutor{
					fakeMCPExecutor: newFakeMCPExecutor(nil),
					started:         make(chan struct{}),
					release:         make(chan struct{}),
					checkFails:      tc.checkFails,
					blockFresh:      tc.checkFirst,
				}
				provider, err := NewMCPProvider(
					MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) { return []SourceRef{source}, nil }),
					executor,
					executor,
				)
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				done := make(chan error, 1)
				joined := make(chan struct{})
				release := sync.OnceFunc(func() { close(executor.release) })
				t.Cleanup(func() {
					release()
					cancel()
					select {
					case <-joined:
					case <-time.After(5 * time.Second):
						t.Error("listing did not exit")
					}
				})
				go func() {
					defer close(joined)
					if tc.checkFirst {
						done <- provider.CheckMCPServer(ctx, Scope{}, "docs")
						return
					}
					_, err := provider.List(ctx, Scope{})
					done <- err
				}()
				select {
				case <-executor.started:
				case err := <-done:
					t.Fatalf("listing exited before discovery: %v", err)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				if tc.checkFirst {
					if _, err := provider.List(ctx, Scope{}); err != nil {
						t.Fatal(err)
					}
				} else if err := provider.CheckMCPServer(ctx, Scope{}, "docs"); err != nil {
					t.Fatal(err)
				}
				release()
				select {
				case err := <-done:
					if err != nil {
						t.Fatal(err)
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				descriptors, err := provider.List(WithCachedMCPProjection(t.Context()), Scope{})
				if err != nil {
					t.Fatal(err)
				}
				if tc.checkFails {
					if len(descriptors) != 0 {
						t.Fatalf("stale tools after failed check: %+v", descriptors)
					}
					if _, failed := provider.discoveryFailures.Load(source); !failed {
						t.Fatal("older success erased check failure")
					}
				} else if len(descriptors) != 1 || descriptors[0].ID != "mcp__docs__fresh" {
					t.Fatalf("descriptors=%+v", descriptors)
				}
			},
		)
	}

	t.Run("Should preserve tools after a canceled check", func(t *testing.T) {
		t.Parallel()
		source := SourceRef{Kind: SourceMCP, Owner: "docs", RawServerName: "docs"}
		executor := newFakeMCPExecutor(
			[]MCPToolDescriptor{{RawName: "lookup", InputSchema: json.RawMessage(`{"type":"object"}`)}},
		)
		provider, err := NewMCPProvider(
			MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) { return []SourceRef{source}, nil }),
			executor,
			executor,
		)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := provider.List(t.Context(), Scope{}); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		executor.cancelDiscovery = cancel
		executor.setListError(context.Canceled)
		if err := provider.CheckMCPServer(ctx, Scope{}, "docs"); !errors.Is(err, ErrToolCanceled) {
			t.Fatalf("check error = %v, want ErrToolCanceled", err)
		}
		handle, found, err := provider.Resolve(WithCachedMCPProjection(t.Context()), Scope{}, "mcp__docs__lookup")
		if err != nil || !found {
			t.Fatalf("resolve after cancellation: found=%v err=%v", found, err)
		}
		if availability := handle.Availability(t.Context(), Scope{}); !availability.Executable {
			t.Fatalf("cancellation hid working tool: %+v", availability)
		}
		descriptors, err := provider.List(WithCachedMCPProjection(t.Context()), Scope{})
		if err != nil || len(descriptors) != 1 {
			t.Fatalf("descriptors=%+v err=%v", descriptors, err)
		}
	})

	t.Run("Should retry only the selected profile and retain sibling cached tools", func(t *testing.T) {
		t.Parallel()
		source := SourceRef{
			Kind:          SourceMCP,
			Owner:         "docs",
			RawServerName: "docs",
			Scope:         mcpSourceScopeWorkspace,
			WorkspaceID:   "ws-retry",
		}
		executor := newFakeMCPExecutor(
			[]MCPToolDescriptor{{RawName: "lookup", InputSchema: json.RawMessage(`{"type":"object"}`)}},
		)
		reliability := deadentity.New(newMCPReliabilityStore(), deadentity.WithPermanentFailureThreshold(1))
		provider, err := NewMCPProvider(
			MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) { return []SourceRef{source}, nil }),
			executor,
			executor,
			WithMCPDeadEntityService(reliability),
		)
		if err != nil {
			t.Fatal(err)
		}
		selected := Scope{WorkspaceID: source.WorkspaceID, ProfileID: "profile-a"}
		sibling := Scope{WorkspaceID: source.WorkspaceID, ProfileID: "profile-b"}
		for _, scope := range []Scope{selected, sibling} {
			if tools, err := provider.List(t.Context(), scope); err != nil || len(tools) != 1 {
				t.Fatalf("initial tools = %+v, %v", tools, err)
			}
		}
		key, tracked := mcpDeadEntityKey(source, selected.ProfileID)
		if !tracked {
			t.Fatal("source is not tracked")
		}
		if err := reliability.RecordFailure(t.Context(), key, deadentity.FailurePermanent, "offline"); err != nil {
			t.Fatal(err)
		}
		executor.setListError(ErrToolUnavailable)
		if err := provider.CheckMCPServer(t.Context(), selected, "docs"); err != nil {
			t.Fatal(err)
		}
		if tools, err := provider.List(WithCachedMCPProjection(t.Context()), selected); err != nil || len(tools) != 1 {
			t.Fatalf("failed selected tools = %+v, %v", tools, err)
		}
		if tools, err := provider.List(WithCachedMCPProjection(t.Context()), sibling); err != nil || len(tools) != 1 {
			t.Fatalf("sibling tools = %+v, %v", tools, err)
		}
		executor.setListError(nil)
		if err := provider.CheckMCPServer(t.Context(), selected, "docs"); err != nil {
			t.Fatal(err)
		}
		if tools, err := provider.List(WithCachedMCPProjection(t.Context()), selected); err != nil || len(tools) != 1 {
			t.Fatalf("recovered tools = %+v, %v", tools, err)
		}
		status, err := reliability.Status(t.Context(), key)
		if err != nil || status.Dead {
			t.Fatalf("recovery status = %+v, %v", status, err)
		}
		executor.mu.Lock()
		defer executor.mu.Unlock()
		if len(executor.listedSources) != 4 {
			t.Fatalf("discoveries = %+v", executor.listedSources)
		}
	})

	// Invariant: a settled breaker decision shares healthy discovery within the peer refresh window.
	// Owner and canonical suite: MCP reliability/registry projection.
	t.Run("Should share healthy discovery while another source waits for breaker recovery", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		clock := &mcpReliabilityTestClock{now: time.Date(2026, 7, 15, 18, 0, 0, 0, time.UTC)}
		deadService := deadentity.New(newMCPReliabilityStore(), deadentity.WithClock(clock.Now))
		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName: "lookup", InputSchema: json.RawMessage(`{"type":"object"}`),
		}})
		sources := []SourceRef{
			{Kind: SourceMCP, Owner: "broken", RawServerName: "broken",
				Scope: mcpSourceScopeWorkspace, WorkspaceID: "ws-breaker"},
			{Kind: SourceMCP, Owner: "healthy", RawServerName: "healthy",
				Scope: mcpSourceScopeWorkspace, WorkspaceID: "ws-breaker"},
		}
		provider, err := NewMCPProvider(MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
			return sources, nil
		}), executor, executor, WithMCPDeadEntityService(deadService))
		if err != nil {
			t.Fatal(err)
		}
		scope := Scope{Operator: true, WorkspaceID: "ws-breaker"}
		if descriptors, err := provider.List(ctx, scope); err != nil || len(descriptors) != 2 {
			t.Fatalf("initial descriptors = %+v, %v", descriptors, err)
		}
		key, _ := mcpDeadEntityKey(sources[0], scope.ProfileID)
		for range deadentity.DefaultPermanentFailureThreshold {
			if err := deadService.RecordFailure(
				ctx, key, deadentity.FailurePermanent, "sidecar unavailable",
			); err != nil {
				t.Fatal(err)
			}
		}
		registry := newMCPRegistry(t, provider)
		shared := WithProjectionListings(ctx, NewProjectionListings())
		for _, peer := range []string{"leader", "peer"} {
			scope.SessionID = peer
			views, err := registry.OperatorProjection(shared, scope)
			if err != nil {
				t.Fatal(err)
			}
			requireToolIDs(t, views, "mcp__broken__lookup", "mcp__healthy__lookup")
		}
		executor.mu.Lock()
		defer executor.mu.Unlock()
		if len(executor.listedSources) != 3 || executor.listedSources[2].Owner != "healthy" {
			t.Fatalf(
				"source discovery = %+v, want initial sources plus one shared healthy refresh", executor.listedSources,
			)
		}
	})

	t.Run("Should Retain Dead MCP Descriptors Until Opportunistic Recovery", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		clock := &mcpReliabilityTestClock{now: time.Date(2026, 7, 15, 18, 0, 0, 0, time.UTC)}
		deadStore := newMCPReliabilityStore()
		deadService := deadentity.New(deadStore, deadentity.WithClock(clock.Now))
		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName:     "lookup",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		}})
		source := SourceRef{
			Kind:          SourceMCP,
			Owner:         "github",
			RawServerName: "github",
			Scope:         mcpSourceScopeWorkspace,
			WorkspaceID:   "ws-dead-mcp",
		}
		scope := Scope{Operator: true, WorkspaceID: source.WorkspaceID}
		provider, err := NewMCPProvider(
			MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
				return []SourceRef{source}, nil
			}),
			executor,
			executor,
			WithMCPDeadEntityService(deadService),
		)
		if err != nil {
			t.Fatalf("NewMCPProvider() error = %v", err)
		}
		if descriptors, err := provider.List(ctx, scope); err != nil || len(descriptors) != 1 {
			t.Fatalf("provider.List(initial) = %#v, %v, want one descriptor", descriptors, err)
		}

		executor.setListError(NewToolError(
			ErrorCodeUnavailable,
			"mcp__github__lookup",
			"mcp server configuration is invalid",
			ErrToolUnavailable,
			ReasonMCPUnreachable,
		))
		for attempt := 1; attempt <= deadentity.DefaultPermanentFailureThreshold; attempt++ {
			descriptors, err := provider.List(ctx, scope)
			if err != nil {
				t.Fatalf("provider.List(failure %d) error = %v", attempt, err)
			}
			if len(descriptors) != 1 {
				t.Fatalf("provider.List(failure %d) = %#v, want cached descriptor", attempt, descriptors)
			}
		}
		marked := deadStore.Marked()
		if len(marked) != 1 || marked[0].WorkspaceID != source.WorkspaceID || marked[0].EntityID != "github" {
			t.Fatalf("dead marks = %#v, want workspace-scoped github sidecar", marked)
		}

		handle, found, err := provider.Resolve(ctx, scope, "mcp__github__lookup")
		if err != nil {
			t.Fatalf("provider.Resolve(dead) error = %v", err)
		}
		if !found {
			t.Fatal("provider.Resolve(dead) found = false, want cached handle")
		}
		availability := handle.Availability(ctx, scope)
		if availability.Executable || !hasAnyReason(availability.ReasonCodes, ReasonBackendDead) {
			t.Fatalf("dead handle availability = %#v, want backend_dead", availability)
		}

		clock.Advance(deadentity.DefaultRecoveryInterval)
		executor.setListError(nil)
		descriptors, err := provider.List(ctx, scope)
		if err != nil {
			t.Fatalf("provider.List(recovery) error = %v", err)
		}
		if len(descriptors) != 1 {
			t.Fatalf("provider.List(recovery) = %#v, want rediscovered descriptor", descriptors)
		}
		handle, found, err = provider.Resolve(ctx, scope, "mcp__github__lookup")
		if err != nil || !found {
			t.Fatalf("provider.Resolve(recovered) = %v, %t, %v", handle, found, err)
		}
		if availability = handle.Availability(ctx, scope); !availability.Executable {
			t.Fatalf("recovered handle availability = %#v, want executable", availability)
		}
		if got := deadStore.Clears(); got != 1 {
			t.Fatalf("dead mark clears = %d, want one", got)
		}
	})

	t.Run("Should Never Persist User MCP Sources", func(t *testing.T) {
		t.Parallel()

		deadStore := newMCPReliabilityStore()
		deadService := deadentity.New(deadStore)
		executor := newFakeMCPExecutor(nil)
		executor.setListError(NewToolError(
			ErrorCodeUnavailable,
			"",
			"mcp server is unavailable",
			ErrToolUnavailable,
			ReasonMCPUnreachable,
		))
		provider, err := NewMCPProvider(
			MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
				return []SourceRef{{
					Kind:          SourceMCP,
					Owner:         "global",
					RawServerName: "global",
					Scope:         mcpSourceScopeUser,
				}}, nil
			}),
			executor,
			executor,
			WithMCPDeadEntityService(deadService),
		)
		if err != nil {
			t.Fatalf("NewMCPProvider() error = %v", err)
		}
		for attempt := 1; attempt <= deadentity.DefaultPermanentFailureThreshold+1; attempt++ {
			if _, err := provider.List(t.Context(), Scope{Operator: true}); err != nil {
				t.Fatalf("provider.List(global failure %d) error = %v", attempt, err)
			}
		}
		if got := len(deadStore.Marked()); got != 0 {
			t.Fatalf("global source marks = %d, want zero", got)
		}
	})

	t.Run("Should Drop Cached Descriptors After A Workspace Source Is Removed", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		deadService := deadentity.New(newMCPReliabilityStore())
		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName:     "lookup",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		}})
		source := SourceRef{
			Kind:          SourceMCP,
			Owner:         "removed",
			RawServerName: "removed",
			Scope:         mcpSourceScopeWorkspace,
			WorkspaceID:   "ws-cache-bound",
		}
		scope := Scope{Operator: true, WorkspaceID: source.WorkspaceID}
		active := []SourceRef{source}
		provider, err := NewMCPProvider(
			MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
				return append([]SourceRef(nil), active...), nil
			}),
			executor,
			executor,
			WithMCPDeadEntityService(deadService),
		)
		if err != nil {
			t.Fatalf("NewMCPProvider() error = %v", err)
		}
		if descriptors, err := provider.List(ctx, scope); err != nil || len(descriptors) != 1 {
			t.Fatalf("provider.List(initial) = %#v, %v, want one descriptor", descriptors, err)
		}

		active = nil
		if descriptors, err := provider.List(ctx, scope); err != nil || len(descriptors) != 0 {
			t.Fatalf("provider.List(removed) = %#v, %v, want empty", descriptors, err)
		}
		executor.setListError(NewToolError(
			ErrorCodeUnavailable,
			"",
			"removed sidecar is unreachable",
			ErrToolUnavailable,
			ReasonMCPUnreachable,
		))
		active = []SourceRef{source}
		descriptors, err := provider.List(ctx, scope)
		if err != nil {
			t.Fatalf("provider.List(re-added failure) error = %v", err)
		}
		if len(descriptors) != 0 {
			t.Fatalf("provider.List(re-added failure) = %#v, want no stale cached descriptors", descriptors)
		}
	})

	t.Run("Should Explicitly Retire Deleted Workspace State Without Lazy Reconciliation", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name   string
			retire func(*MCPProvider, SourceRef)
		}{
			{
				name: "Should retire one deleted server",
				retire: func(provider *MCPProvider, source SourceRef) {
					provider.ForgetMCPServer(source.WorkspaceID, source.RawServerName)
				},
			},
			{
				name: "Should retire every descriptor for a deleted workspace",
				retire: func(provider *MCPProvider, source SourceRef) {
					provider.ForgetWorkspace(source.WorkspaceID)
				},
			},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				ctx := t.Context()
				deadService := deadentity.New(newMCPReliabilityStore())
				executor := newFakeMCPExecutor([]MCPToolDescriptor{{
					RawName:     "lookup",
					InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
				}})
				source := SourceRef{
					Kind:          SourceMCP,
					Owner:         "removed",
					RawServerName: "removed",
					Scope:         mcpSourceScopeWorkspace,
					WorkspaceID:   "ws-explicit-retirement",
				}
				provider, err := NewMCPProvider(
					MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
						return []SourceRef{source}, nil
					}),
					executor,
					executor,
					WithMCPDeadEntityService(deadService),
				)
				if err != nil {
					t.Fatalf("NewMCPProvider() error = %v", err)
				}
				scope := Scope{Operator: true, WorkspaceID: source.WorkspaceID}
				if descriptors, listErr := provider.List(ctx, scope); listErr != nil || len(descriptors) != 1 {
					t.Fatalf("provider.List(initial) = %#v, %v, want one descriptor", descriptors, listErr)
				}

				test.retire(provider, source)
				executor.setListError(NewToolError(
					ErrorCodeUnavailable,
					"",
					"removed sidecar is unreachable",
					ErrToolUnavailable,
					ReasonMCPUnreachable,
				))
				descriptors, err := provider.List(ctx, scope)
				if err != nil {
					t.Fatalf("provider.List(after explicit retirement) error = %v", err)
				}
				if len(descriptors) != 0 {
					t.Fatalf("provider.List(after explicit retirement) = %#v, want no stale descriptors", descriptors)
				}
			})
		}
	})

	t.Run("Should isolate cached descriptors across workspace projections", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		deadService := deadentity.New(newMCPReliabilityStore())
		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName:     "lookup",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		}})
		sources := []SourceRef{
			{
				Kind:          SourceMCP,
				Owner:         "github",
				RawServerName: "github",
				Scope:         mcpSourceScopeWorkspace,
				WorkspaceID:   "ws-cache-a",
			},
			{
				Kind:          SourceMCP,
				Owner:         "linear",
				RawServerName: "linear",
				Scope:         mcpSourceScopeWorkspace,
				WorkspaceID:   "ws-cache-b",
			},
		}
		provider, err := NewMCPProvider(
			MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
				return append([]SourceRef(nil), sources...), nil
			}),
			executor,
			executor,
			WithMCPDeadEntityService(deadService),
		)
		if err != nil {
			t.Fatalf("NewMCPProvider() error = %v", err)
		}
		for _, workspaceID := range []string{"ws-cache-a", "ws-cache-b"} {
			descriptors, err := provider.List(ctx, Scope{Operator: true, WorkspaceID: workspaceID})
			if err != nil || len(descriptors) != 1 {
				t.Fatalf("provider.List(%s) = %#v, %v, want one descriptor", workspaceID, descriptors, err)
			}
		}

		executor.setListError(NewToolError(
			ErrorCodeUnavailable,
			"mcp__github__lookup",
			"github sidecar is unreachable",
			ErrToolUnavailable,
			ReasonMCPUnreachable,
		))
		descriptors, err := provider.List(ctx, Scope{Operator: true, WorkspaceID: "ws-cache-a"})
		if err != nil {
			t.Fatalf("provider.List(workspace A failure) error = %v", err)
		}
		if len(descriptors) != 1 {
			t.Fatalf("provider.List(workspace A failure) = %#v, want workspace A cached descriptor", descriptors)
		}
	})

	t.Run("Should isolate reliability state across profiles", func(t *testing.T) {
		t.Parallel()

		deadStore := newMCPReliabilityStore()
		deadService := deadentity.New(deadStore)
		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName:     "lookup",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		}})
		source := SourceRef{
			Kind: SourceMCP, Owner: "github", RawServerName: "github",
			Scope: mcpSourceScopeWorkspace, WorkspaceID: "ws-profile-isolation",
		}
		provider, err := NewMCPProvider(
			MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
				return []SourceRef{source}, nil
			}),
			executor,
			executor,
			WithMCPDeadEntityService(deadService),
		)
		if err != nil {
			t.Fatalf("NewMCPProvider() error = %v", err)
		}
		scopes := []Scope{
			{ProfileID: "profile-a", WorkspaceID: source.WorkspaceID, Operator: true},
			{ProfileID: "profile-b", WorkspaceID: source.WorkspaceID, Operator: true},
		}
		for _, scope := range scopes {
			if descriptors, listErr := provider.List(
				t.Context(),
				scope,
			); listErr != nil ||
				len(descriptors) != 1 {
				t.Fatalf(
					"provider.List(%s, initial) = %#v, %v, want one descriptor",
					scope.ProfileID,
					descriptors,
					listErr,
				)
			}
		}
		executor.setListError(NewToolError(
			ErrorCodeUnavailable,
			"mcp__github__lookup",
			"github sidecar is unreachable",
			ErrToolUnavailable,
			ReasonMCPUnreachable,
		))
		for attempt := range deadentity.DefaultPermanentFailureThreshold {
			for _, scope := range scopes {
				descriptors, listErr := provider.List(t.Context(), scope)
				if listErr != nil || len(descriptors) != 1 {
					t.Fatalf(
						"provider.List(%s, failure %d) = %#v, %v, want its cached descriptor",
						scope.ProfileID,
						attempt,
						descriptors,
						listErr,
					)
				}
			}
		}
		marked := deadStore.Marked()
		if len(marked) != 2 || marked[0].ProfileID == marked[1].ProfileID {
			t.Fatalf("dead marks = %#v, want one mark per profile", marked)
		}
	})

	t.Run("Should Retire Deleted Server State Across Profiles", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName:     "lookup",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		}})
		source := SourceRef{
			Kind: SourceMCP, Owner: "github", RawServerName: "github",
			Scope: mcpSourceScopeWorkspace, WorkspaceID: "ws-profile-retirement",
		}
		provider, err := NewMCPProvider(
			MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
				return []SourceRef{source}, nil
			}),
			executor,
			executor,
			WithMCPDeadEntityService(deadentity.New(newMCPReliabilityStore())),
		)
		if err != nil {
			t.Fatalf("NewMCPProvider() error = %v", err)
		}
		scopes := []Scope{
			{ProfileID: "profile-a", WorkspaceID: source.WorkspaceID, Operator: true},
			{ProfileID: "profile-b", WorkspaceID: source.WorkspaceID, Operator: true},
		}
		for _, scope := range scopes {
			if descriptors, listErr := provider.List(ctx, scope); listErr != nil || len(descriptors) != 1 {
				t.Fatalf(
					"provider.List(%s, initial) = %#v, %v, want one descriptor",
					scope.ProfileID,
					descriptors,
					listErr,
				)
			}
		}

		provider.ForgetMCPServer(source.WorkspaceID, source.RawServerName)
		executor.setListError(NewToolError(
			ErrorCodeUnavailable,
			"mcp__github__lookup",
			"github sidecar is unreachable",
			ErrToolUnavailable,
			ReasonMCPUnreachable,
		))
		for _, scope := range scopes {
			descriptors, listErr := provider.List(ctx, scope)
			if listErr != nil || len(descriptors) != 0 {
				t.Fatalf(
					"provider.List(%s, retired) = %#v, %v, want no stale descriptor",
					scope.ProfileID,
					descriptors,
					listErr,
				)
			}
		}
	})
}

func TestShouldIsolateMCPProviderRegistryByWorkspace(t *testing.T) {
	t.Run("Should Project Only User And Current Workspace Sources", func(t *testing.T) {
		t.Parallel()

		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName:     "lookup",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		}})
		provider := newTestMCPProvider(t, executor, []SourceRef{
			{
				Kind:          SourceMCP,
				Owner:         "github",
				RawServerName: "github",
				Scope:         "user",
			},
			{
				Kind:          SourceMCP,
				Owner:         "linear",
				RawServerName: "linear",
				ResourceID:    "mcp-workspace-a",
				Scope:         "workspace",
				WorkspaceID:   "workspace-a",
			},
			{
				Kind:          SourceMCP,
				Owner:         "slack",
				RawServerName: "slack",
				ResourceID:    "mcp-workspace-b",
				Scope:         "workspace",
				WorkspaceID:   "workspace-b",
			},
		})
		registry := newMCPRegistry(t, provider)

		views, err := registry.OperatorProjection(t.Context(), Scope{
			Operator:    true,
			WorkspaceID: "workspace-a",
		})
		if err != nil {
			t.Fatalf("registry.OperatorProjection() error = %v", err)
		}
		if got, want := len(views), 2; got != want {
			t.Fatalf("len(registry.OperatorProjection()) = %d, want %d (%#v)", got, want, views)
		}
		for _, view := range views {
			if view.Descriptor.Source.WorkspaceID == "workspace-b" {
				t.Fatalf("registry.OperatorProjection() exposed foreign source = %#v", view.Descriptor.Source)
			}
		}
		if executor.listedResource("mcp-workspace-b") {
			t.Fatal("registry.OperatorProjection() probed the foreign workspace source")
		}
	})

	t.Run("Should prefer the active workspace-profile source across all four layers", func(t *testing.T) {
		t.Parallel()

		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName:     "lookup",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		}})
		provider := newTestMCPProvider(t, executor, []SourceRef{
			{Kind: SourceMCP, Owner: "linear", RawServerName: "linear", Scope: mcpSourceScopeUser},
			{
				Kind: SourceMCP, Owner: "linear", RawServerName: "linear",
				ResourceID: "mcp-profile-active", Scope: mcpSourceScopeProfile, ProfileID: "profile-active",
			},
			{
				Kind: SourceMCP, Owner: "linear", RawServerName: "linear",
				ResourceID: "mcp-workspace-a", Scope: mcpSourceScopeWorkspace, WorkspaceID: "workspace-a",
			},
			{
				Kind: SourceMCP, Owner: "linear", RawServerName: "linear",
				ResourceID: "mcp-workspace-profile-active", Scope: mcpSourceScopeWorkspaceProfile,
				ProfileID: "profile-active", WorkspaceID: "workspace-a",
			},
			{
				Kind: SourceMCP, Owner: "linear", RawServerName: "linear",
				ResourceID: "mcp-workspace-profile-foreign", Scope: mcpSourceScopeWorkspaceProfile,
				ProfileID: "profile-foreign", WorkspaceID: "workspace-a",
			},
		})
		registry := newMCPRegistry(t, provider)

		views, err := registry.OperatorProjection(t.Context(), Scope{
			Operator: true, ProfileID: "profile-active", WorkspaceID: "workspace-a",
		})
		if err != nil {
			t.Fatalf("registry.OperatorProjection() error = %v", err)
		}
		if len(views) != 1 || views[0].Descriptor.Source.ResourceID != "mcp-workspace-profile-active" {
			t.Fatalf("registry.OperatorProjection() views = %#v, want active workspace-profile source", views)
		}
		if executor.listedResource("mcp-workspace-profile-foreign") {
			t.Fatal("registry.OperatorProjection() probed a foreign profile source")
		}
	})

	t.Run("Should Prefer The Current Workspace Source Over A Homonymous User Source", func(t *testing.T) {
		t.Parallel()

		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName:     "lookup",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		}})
		provider := newTestMCPProvider(t, executor, []SourceRef{
			{
				Kind:          SourceMCP,
				Owner:         "linear",
				RawServerName: "linear",
				Scope:         "user",
			},
			{
				Kind:          SourceMCP,
				Owner:         "linear",
				RawServerName: "linear",
				ResourceID:    "mcp-workspace-a",
				Scope:         "workspace",
				WorkspaceID:   "workspace-a",
			},
		})
		registry := newMCPRegistry(t, provider)

		views, err := registry.OperatorProjection(t.Context(), Scope{
			Operator:    true,
			WorkspaceID: "workspace-a",
		})
		if err != nil {
			t.Fatalf("registry.OperatorProjection() error = %v", err)
		}
		if got, want := len(views), 1; got != want {
			t.Fatalf("len(registry.OperatorProjection()) = %d, want %d (%#v)", got, want, views)
		}
		if got, want := views[0].Descriptor.Source.WorkspaceID, "workspace-a"; got != want {
			t.Fatalf("registry.OperatorProjection() source workspace = %q, want %q", got, want)
		}
		if views[0].Availability.Conflicted {
			t.Fatalf(
				"registry.OperatorProjection() availability = %#v, want non-conflicted workspace override",
				views[0].Availability,
			)
		}
	})

	t.Run("Should Refuse An Authenticated Foreign Source When The Current Source Needs Login", func(t *testing.T) {
		t.Parallel()

		executor := newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName:     "lookup",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		}})
		executor.status = MCPAuthStatus{Status: "authenticated"}
		executor.listErrByResource = map[string]error{
			"mcp-workspace-a": NewToolError(
				ErrorCodeUnavailable,
				"mcp__linear__lookup",
				"mcp login required",
				ErrToolUnavailable,
				ReasonMCPAuthRequired,
			),
		}
		provider := newTestMCPProvider(t, executor, []SourceRef{
			{
				Kind:          SourceMCP,
				Owner:         "linear",
				RawServerName: "linear",
				ResourceID:    "mcp-workspace-a",
				Scope:         "workspace",
				WorkspaceID:   "workspace-a",
			},
			{
				Kind:          SourceMCP,
				Owner:         "linear",
				RawServerName: "linear",
				ResourceID:    "mcp-workspace-b",
				Scope:         "workspace",
				WorkspaceID:   "workspace-b",
			},
		})
		registry := newMCPRegistry(t, provider)

		_, err := registry.Call(t.Context(), Scope{WorkspaceID: "workspace-a"}, CallRequest{
			ToolID: "mcp__linear__lookup",
			Input:  json.RawMessage(`{}`),
		})
		requireReason(t, err, ReasonToolUnknown)
		if !errors.Is(err, ErrToolNotFound) {
			t.Fatalf("registry.Call() error = %v, want ErrToolNotFound", err)
		}
		if executor.listedResource("mcp-workspace-b") {
			t.Fatal("registry.Call() probed the authenticated foreign workspace source")
		}
	})
}

type fakeMCPExecutor struct {
	cancelDiscovery   context.CancelFunc
	failAfter         int
	mu                sync.Mutex
	tools             []MCPToolDescriptor
	status            MCPAuthStatus
	listErr           error
	listErrByResource map[string]error
	listedSources     []SourceRef
	calls             []MCPToolCallRequest
}

type projectionMCPExecutor struct {
	*fakeMCPExecutor
	generation string
	known      bool
}

func (e *projectionMCPExecutor) ProjectionGeneration(
	context.Context,
	[]SourceRef,
) (string, bool) {
	return e.generation, e.known
}

type catalogRevisionMCPExecutor struct{ *fakeMCPExecutor }

func (e *catalogRevisionMCPExecutor) CatalogContentRevision(context.Context, SourceRef) ([sha256.Size]byte, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	revision, err := FingerprintMCPToolDescriptors(e.tools)
	return revision, err == nil
}

func newFakeMCPExecutor(tools []MCPToolDescriptor) *fakeMCPExecutor {
	return &fakeMCPExecutor{
		tools:  tools,
		status: MCPAuthStatus{Status: "unconfigured"},
	}
}

func (f *fakeMCPExecutor) ListTools(_ context.Context, source SourceRef) ([]MCPToolDescriptor, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.cancelDiscovery != nil {
		f.cancelDiscovery()
	}
	f.listedSources = append(f.listedSources, source)
	if f.failAfter > 0 && len(f.listedSources) > f.failAfter {
		return nil, ErrToolUnavailable
	}
	if err := f.listErrByResource[source.ResourceID]; err != nil {
		return nil, err
	}
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]MCPToolDescriptor, len(f.tools))
	for i := range f.tools {
		out[i] = f.tools[i]
		out[i].InputSchema = cloneRawMessage(f.tools[i].InputSchema)
		out[i].OutputSchema = cloneRawMessage(f.tools[i].OutputSchema)
	}
	return out, nil
}

func (f *fakeMCPExecutor) setListError(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listErr = err
}

func (f *fakeMCPExecutor) CallTool(
	_ context.Context,
	_ SourceRef,
	req MCPToolCallRequest,
) (ToolResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls = append(f.calls, req)
	return ToolResult{
		Content: []ToolContent{{
			Type: "text",
			Text: "called " + req.RawToolName,
		}},
		Preview: "called " + req.RawToolName,
	}, nil
}

func (f *fakeMCPExecutor) Status(context.Context, SourceRef, string) (MCPAuthStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status, nil
}

func (f *fakeMCPExecutor) setStatus(status MCPAuthStatus) {
	f.mu.Lock()
	f.status = status
	f.mu.Unlock()
}

func (f *fakeMCPExecutor) lastCall() MCPToolCallRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return MCPToolCallRequest{}
	}
	return f.calls[len(f.calls)-1]
}

func (f *fakeMCPExecutor) listedResource(resourceID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, source := range f.listedSources {
		if source.ResourceID == resourceID {
			return true
		}
	}
	return false
}

func newTestMCPProvider(t *testing.T, executor *fakeMCPExecutor, sources []SourceRef) *MCPProvider {
	t.Helper()

	provider, err := NewMCPProvider(
		MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
			return sources, nil
		}),
		executor,
		executor,
	)
	if err != nil {
		t.Fatalf("NewMCPProvider() error = %v", err)
	}
	return provider
}

func newMCPRegistry(t *testing.T, provider Provider) *RuntimeRegistry {
	t.Helper()

	registry, err := NewRegistry(
		WithProviders(provider),
		WithPolicyInputs(PolicyInputs{
			SystemPermissionMode: PermissionModeApproveAll,
			ExternalDefault:      ExternalDefaultEnabled,
			ApprovalAvailable:    true,
		}, ToolsetCatalog{}),
	)
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	return registry
}

type mcpReliabilityStore struct {
	mu       sync.Mutex
	entities map[store.DeadEntityKey]store.DeadEntity
	marked   []store.DeadEntity
	clears   int
}

func newMCPReliabilityStore() *mcpReliabilityStore {
	return &mcpReliabilityStore{entities: make(map[store.DeadEntityKey]store.DeadEntity)}
}

func (s *mcpReliabilityStore) MarkDeadEntity(_ context.Context, entity store.DeadEntity) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entities[entity.DeadEntityKey] = entity
	s.marked = append(s.marked, entity)
	return nil
}

func (s *mcpReliabilityStore) ClearDeadEntity(
	_ context.Context,
	key store.DeadEntityKey,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clears++
	delete(s.entities, key)
	return nil
}

func (s *mcpReliabilityStore) FindDeadEntity(
	_ context.Context,
	key store.DeadEntityKey,
) (store.DeadEntity, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entity, ok := s.entities[key]
	return entity, ok, nil
}

func (s *mcpReliabilityStore) ListDeadEntities(
	_ context.Context,
	readScope store.ReadScope,
	workspaceID string,
) ([]store.DeadEntity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entities := make([]store.DeadEntity, 0)
	for key, entity := range s.entities {
		if key.WorkspaceID == workspaceID && readScope.Matches(key.ProfileID) {
			entities = append(entities, entity)
		}
	}
	return entities, nil
}

func (s *mcpReliabilityStore) Marked() []store.DeadEntity {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]store.DeadEntity(nil), s.marked...)
}

func (s *mcpReliabilityStore) Clears() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clears
}

type mcpReliabilityTestClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *mcpReliabilityTestClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *mcpReliabilityTestClock) Advance(delta time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(delta)
}

func TestMCPProjectionDiscoveryIsBounded(t *testing.T) {
	t.Parallel()
	// Invariant: only an authorized live bind creates demand, and shared demand produces one listing.
	// Owner: MCP provider discovery; canonical suite: TestMCPProjectionDiscoveryIsBounded.
	t.Run("Should discover only while an admitted session has an active bind", func(t *testing.T) {
		t.Parallel()
		source := SourceRef{
			Kind: SourceMCP, Owner: "workspace-server", Scope: mcpSourceScopeWorkspace, WorkspaceID: "ws-a",
		}
		executor := newFakeMCPExecutor(nil)
		provider, err := NewMCPProvider(MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
			return []SourceRef{source}, nil
		}), executor, nil, WithMCPBackgroundDiscovery(nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		provider.SetHostedCatalogAuthority(
			func(_ context.Context, scope Scope, sources []SourceRef) ([]SourceRef, error) {
				if scope.SessionID == "denied" {
					return nil, nil
				}
				return sources, nil
			},
		)
		registry := newMCPRegistry(t, provider)
		first := Scope{WorkspaceID: "ws-a", SessionID: "first"}
		ctx, cached := registry.HostedProjectionContext(t.Context())
		if !cached {
			t.Fatal("expected a cache-only hosted read")
		}
		if _, err := provider.List(ctx, first); err != nil {
			t.Fatal(err)
		}
		releaseDenied := registry.BindHostedCatalog(Scope{WorkspaceID: "ws-a", SessionID: "denied"})
		defer releaseDenied()
		provider.refreshCatalog(t.Context())
		if got := len(executor.listedSources); got != 0 {
			t.Fatalf("unbound read and denied bind produced %d upstream listings, want 0", got)
		}

		releaseFirst := registry.BindHostedCatalog(first)
		releaseSecond := registry.BindHostedCatalog(Scope{WorkspaceID: "ws-a", SessionID: "second"})
		defer releaseFirst()
		defer releaseSecond()
		provider.refreshCatalog(t.Context())
		if got := len(executor.listedSources); got != 1 {
			t.Fatalf("two authorized binds produced %d upstream listings, want 1", got)
		}

		releaseFirst()
		provider.refreshCatalog(t.Context())
		if got := len(executor.listedSources); got != 2 {
			t.Fatalf("upstream listings with one remaining bind = %d, want 2 total", got)
		}
		releaseSecond()
		provider.refreshCatalog(t.Context())
		if got := len(executor.listedSources); got != 2 {
			t.Fatalf("upstream listings after the last admitted bind ended = %d, want 2 total", got)
		}
	})

	// Invariant: profiles refresh their own snapshot when the shared source contents change.
	// Owner: MCP provider discovery; canonical suite: TestMCPProjectionDiscoveryIsBounded.
	t.Run("Should refresh both profiles of a shared declaration and reuse converged snapshots", func(t *testing.T) {
		t.Parallel()
		source := SourceRef{Kind: SourceMCP, Owner: "docs", Scope: mcpSourceScopeWorkspace, WorkspaceID: "ws-a"}
		executor := &catalogRevisionMCPExecutor{newFakeMCPExecutor([]MCPToolDescriptor{{
			RawName: "before", InputSchema: json.RawMessage(`{"type":"object"}`),
		}})}
		provider, err := NewMCPProvider(MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
			return []SourceRef{source}, nil
		}), executor, nil, WithMCPBackgroundDiscovery(nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		first, peer := source, source
		first.ProfileID, peer.ProfileID = "profile-a", "profile-b"
		provider.refreshCatalogSource(t.Context(), first)
		provider.refreshCatalogSource(t.Context(), peer)
		executor.tools[0].RawName = "after"
		provider.refreshCatalogSource(t.Context(), first)
		provider.refreshCatalogSource(t.Context(), peer)
		for _, profile := range []SourceRef{first, peer} {
			views := provider.cachedSourceDescriptors(profile)
			if len(views) != 1 || views[0].ID != "mcp__docs__after" {
				t.Fatalf("profile %q snapshot=%+v, want changed catalog", profile.ProfileID, views)
			}
			provider.refreshCatalogSource(t.Context(), profile)
		}
		if got := len(executor.listedSources); got != 4 {
			t.Fatalf("provider listing reads=%d, want 2 initial and 2 after the revision", got)
		}
	})

	// Invariant: signaling a catalog refresh wakes background discovery immediately for already-bound scopes.
	// Owner: MCP background catalog refresh; canonical suite: TestMCPProjectionDiscoveryIsBounded.
	t.Run("Should wake background discovery immediately when SignalCatalogRefresh is called", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			source := SourceRef{Kind: SourceMCP, Owner: "sentry", Scope: mcpSourceScopeWorkspace, WorkspaceID: "ws-a"}
			executor := newFakeMCPExecutor([]MCPToolDescriptor{{
				RawName: "echo", InputSchema: json.RawMessage(`{"type":"object"}`),
			}})
			var mu sync.Mutex
			admitted := false
			invalidations := 0
			provider, err := NewMCPProvider(
				MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
					return []SourceRef{source}, nil
				}),
				executor,
				nil,
				WithMCPBackgroundDiscovery(func() {
					mu.Lock()
					invalidations++
					mu.Unlock()
				}, nil),
				WithMCPConsent(func(context.Context, SourceRef, string) (bool, error) {
					mu.Lock()
					defer mu.Unlock()
					return admitted, nil
				}),
			)
			if err != nil {
				t.Fatal(err)
			}
			registry := newMCPRegistry(t, provider)
			release := registry.BindHostedCatalog(Scope{WorkspaceID: "ws-a", SessionID: "sess-1"})
			defer release()
			workerCtx, cancel := context.WithCancel(t.Context())
			done := make(chan struct{})
			go func() {
				defer close(done)
				provider.RunCatalogRefresh(workerCtx)
			}()
			defer func() {
				cancel()
				<-done
			}()

			synctest.Wait()
			executor.mu.Lock()
			beforeCount := len(executor.listedSources)
			executor.mu.Unlock()
			if beforeCount != 0 {
				t.Fatalf("listedSources before consent = %d, want 0", beforeCount)
			}

			mu.Lock()
			admitted = true
			mu.Unlock()
			provider.SignalCatalogRefresh()
			synctest.Wait()

			executor.mu.Lock()
			afterCount := len(executor.listedSources)
			executor.mu.Unlock()
			if afterCount != 1 {
				t.Fatalf("listedSources after SignalCatalogRefresh = %d, want 1", afterCount)
			}
			mu.Lock()
			gotInvalidations := invalidations
			mu.Unlock()
			if gotInvalidations != 1 {
				t.Fatalf("invalidations after SignalCatalogRefresh = %d, want 1", gotInvalidations)
			}
			views := provider.cachedSourceDescriptors(source)
			if len(views) != 1 || views[0].ID != "mcp__sentry__echo" {
				t.Fatalf("cachedSourceDescriptors = %+v, want mcp__sentry__echo", views)
			}
		})
	})

	t.Run("Should omit a stalled source within budget and still discover healthy sources", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			executor := &stalledMCPExecutor{
				fakeMCPExecutor: newFakeMCPExecutor(
					[]MCPToolDescriptor{{RawName: "lookup", InputSchema: json.RawMessage(`{"type":"object"}`)}},
				),
			}
			provider, err := NewMCPProvider(MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
				return []SourceRef{
					{Kind: SourceMCP, Owner: "blocked", RawServerName: "blocked"},
					{Kind: SourceMCP, Owner: "healthy", RawServerName: "healthy"},
				}, nil
			}), executor, executor, WithMCPDiscoveryBudget(10*time.Second))
			if err != nil {
				t.Fatal(err)
			}
			caller, cancel := context.WithTimeout(t.Context(), 6*time.Second)
			defer cancel()
			started := time.Now()
			listed, err := provider.List(caller, Scope{})
			if err != nil || len(listed) != 1 || listed[0].ID != "mcp__healthy__lookup" {
				t.Fatalf("bounded discovery = %+v, %v", listed, err)
			}
			if caller.Err() != nil || time.Since(started) > 3*time.Second {
				t.Fatal("source deadline consumed the caller or catalog budget")
			}
		})
	})

	// Invariant: a failing MCP source degrades only itself; other sources keep listing.
	// Owner: MCP registry projection; canonical suite: bounded discovery.
	t.Run("Should isolate a failing source from healthy sources", func(t *testing.T) {
		t.Parallel()
		tools := []MCPToolDescriptor{{RawName: "lookup", InputSchema: json.RawMessage(`{"type":"object"}`)}}
		for _, tc := range []struct {
			name     string
			executor interface {
				MCPCallExecutor
				MCPAuthStatusProvider
			}
			consent func(context.Context, SourceRef, string) (bool, error)
		}{
			{
				name:     "Should drop a source that publishes an invalid tool schema",
				executor: &invalidSchemaMCPExecutor{fakeMCPExecutor: newFakeMCPExecutor(tools)},
			},
			{
				// Both sources publish valid tools, so the failed admission check is the only cause.
				name:     "Should drop a source whose admission check fails",
				executor: newFakeMCPExecutor(tools),
				consent: func(_ context.Context, source SourceRef, _ string) (bool, error) {
					if source.RawServerName == "broken" {
						return false, errors.New("consent store unavailable")
					}
					return true, nil
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				executor := tc.executor
				var opts []MCPProviderOption
				if tc.consent != nil {
					opts = append(opts, WithMCPConsent(tc.consent))
				}
				provider, err := NewMCPProvider(MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) {
					return []SourceRef{
						{Kind: SourceMCP, Owner: "broken", RawServerName: "broken"},
						{Kind: SourceMCP, Owner: "healthy", RawServerName: "healthy"},
					}, nil
				}), executor, executor, opts...)
				if err != nil {
					t.Fatal(err)
				}
				listed, err := provider.List(t.Context(), Scope{})
				if err != nil || len(listed) != 1 || listed[0].ID != "mcp__healthy__lookup" {
					t.Fatalf("discovery with one failing source = %+v, %v", listed, err)
				}
			})
		}
	})

	// Invariant: availability uses the successful discovery of this projection, not a second inconsistent upstream list.
	// Owner: MCP registry projection; canonical suite: bounded discovery.
	t.Run("Should project one coherent discovery when a second upstream listing would fail", func(t *testing.T) {
		t.Parallel()
		executor := newFakeMCPExecutor(
			[]MCPToolDescriptor{{RawName: "echo", ReadOnly: true, InputSchema: json.RawMessage(`{"type":"object"}`)}},
		)
		executor.failAfter = 1
		provider := newTestMCPProvider(
			t,
			executor,
			[]SourceRef{{Kind: SourceMCP, Owner: "probe", RawServerName: "probe"}},
		)
		inputs := DefaultPolicyInputs()
		inputs.SystemPermissionMode = PermissionModeApproveAll
		inputs.TrustedSources = []SourceGrant{{Kind: SourceMCP, Owner: "probe"}}
		registry, err := NewRegistry(WithProviders(provider), WithPolicyInputs(inputs, ToolsetCatalog{}))
		if err != nil {
			t.Fatal(err)
		}
		views, err := registry.SessionProjection(t.Context(), Scope{SessionID: "coherent"})
		if err != nil || len(views) != 1 || views[0].Descriptor.ID != "mcp__probe__echo" {
			t.Fatalf("successful discovery lost from initial projection: %+v, %v", views, err)
		}
		later, err := registry.SessionProjection(t.Context(), Scope{SessionID: "coherent"})
		if err != nil || len(later) != 0 {
			t.Fatalf("failed later discovery reused stale tools: %+v, %v", later, err)
		}
	})

	for _, operator := range []bool{false, true} {
		name := "Should discover once per batch for hosted sessions"
		if operator {
			name = "Should discover once per batch for operator diagnostics"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			descriptors := make([]MCPToolDescriptor, 114)
			for i := range descriptors {
				descriptors[i] = MCPToolDescriptor{
					RawName:     fmt.Sprintf("tool%d", i),
					ReadOnly:    true,
					InputSchema: json.RawMessage(`{"type":"object"}`),
				}
			}
			executor := newFakeMCPExecutor(descriptors)
			provider := newTestMCPProvider(
				t,
				executor,
				[]SourceRef{{Kind: SourceMCP, Owner: "probe", RawServerName: "probe"}},
			)
			inputs := DefaultPolicyInputs()
			inputs.SystemPermissionMode = PermissionModeApproveAll
			inputs.TrustedSources = []SourceGrant{{Kind: SourceMCP, Owner: "probe"}}
			registry, err := NewRegistry(WithProviders(provider), WithPolicyInputs(inputs, ToolsetCatalog{}))
			if err != nil {
				t.Fatal(err)
			}
			scope := Scope{Operator: operator, SessionID: "probe"}
			views, err := registry.List(t.Context(), scope)
			if err != nil {
				t.Fatal(err)
			}
			if len(views) != 114 {
				t.Fatalf("tools = %d, want 114", len(views))
			}
			executor.mu.Lock()
			calls := len(executor.listedSources)
			executor.mu.Unlock()
			if calls != 1 {
				t.Fatalf("upstream discovery calls = %d for one source, want bounded batch discovery", calls)
			}
			executor.setStatus(MCPAuthStatus{Status: "needs_login"})
			views, err = registry.List(t.Context(), scope)
			if err != nil {
				t.Fatal(err)
			}
			executor.mu.Lock()
			afterAuthCalls := len(executor.listedSources) - calls
			executor.mu.Unlock()
			if afterAuthCalls != 1 {
				t.Fatalf(
					"upstream discovery calls after auth withdrawal = %d, want bounded batch discovery",
					afterAuthCalls,
				)
			}
			if operator {
				if len(views) != 114 {
					t.Fatalf("diagnostic tools = %d, want 114", len(views))
				}
				for _, view := range views {
					if view.Availability.Executable {
						t.Fatal("auth withdrawal retained executable tool")
					}
					if !hasAnyReason(view.Availability.ReasonCodes, ReasonMCPAuthRequired) {
						t.Fatalf("reason codes = %#v, want %q", view.Availability.ReasonCodes, ReasonMCPAuthRequired)
					}
				}
				original := views[1].Availability.ReasonCodes[0]
				views[0].Availability.ReasonCodes[0] = ReasonBackendUnhealthy
				if views[1].Availability.ReasonCodes[0] != original {
					t.Fatal("mutating one tool's reasons changed a sibling view")
				}
			} else if len(views) != 0 {
				t.Fatal("auth withdrawal retained hosted tools")
			}
		})
		t.Run(name+" and observe newly discovered tools", func(t *testing.T) {
			t.Parallel()
			executor := newFakeMCPExecutor(
				[]MCPToolDescriptor{
					{RawName: "early", ReadOnly: true, InputSchema: json.RawMessage(`{"type":"object"}`)},
				},
			)
			provider := newTestMCPProvider(
				t,
				executor,
				[]SourceRef{{Kind: SourceMCP, Owner: "probe", RawServerName: "probe"}},
			)
			inputs := DefaultPolicyInputs()
			inputs.TrustedSources = []SourceGrant{{Kind: SourceMCP, Owner: "probe"}}
			registry, err := NewRegistry(WithProviders(provider), WithPolicyInputs(inputs, ToolsetCatalog{}))
			if err != nil {
				t.Fatal(err)
			}
			scope := Scope{Operator: operator, SessionID: "probe"}
			first, err := registry.List(t.Context(), scope)
			if err != nil {
				t.Fatal(err)
			}
			if len(first) != 1 {
				t.Fatalf("initial tools=%d, want 1", len(first))
			}
			executor.mu.Lock()
			executor.tools = append(
				executor.tools,
				MCPToolDescriptor{RawName: "late", ReadOnly: true, InputSchema: json.RawMessage(`{"type":"object"}`)},
			)
			executor.mu.Unlock()
			next, err := registry.List(t.Context(), scope)
			if err != nil {
				t.Fatal(err)
			}
			if len(next) != 2 {
				t.Fatalf("fresh tools=%d, want 2", len(next))
			}
			if !slices.ContainsFunc(
				next,
				func(view ToolView) bool { return view.Descriptor.ID == "mcp__probe__late" },
			) {
				t.Fatalf("refreshed tools = %#v, want mcp__probe__late", next)
			}
		})
	}
}

type stalledMCPExecutor struct{ *fakeMCPExecutor }

func (e *stalledMCPExecutor) ListTools(ctx context.Context, source SourceRef) ([]MCPToolDescriptor, error) {
	if source.RawServerName == "blocked" {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return e.fakeMCPExecutor.ListTools(ctx, source)
}

// invalidSchemaMCPExecutor publishes a tool with an unsupported schema type from the "broken" source.
type invalidSchemaMCPExecutor struct{ *fakeMCPExecutor }

func (e *invalidSchemaMCPExecutor) ListTools(ctx context.Context, source SourceRef) ([]MCPToolDescriptor, error) {
	if source.RawServerName == "broken" {
		return []MCPToolDescriptor{{
			RawName:     "lookup",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"bogus"}}}`),
		}}, nil
	}
	return e.fakeMCPExecutor.ListTools(ctx, source)
}

func TestMCPCheckInAccess(t *testing.T) {
	for _, tc := range []struct {
		name      string
		origin    MCPReadOnlyOverrideOrigin
		authority map[string]bool
		read      bool
	}{
		{name: "Should apply operator config override", origin: MCPReadOnlyOverrideOperatorConfig, read: true},
		{name: "Should preserve operator override despite unrelated agent denial", origin: MCPReadOnlyOverrideOperatorConfig, authority: map[string]bool{"mcp__linear__write": false}, read: true},
		{name: "Should withhold override with unknown origin"},
		{name: "Should withhold agent override without scope authority", origin: MCPReadOnlyOverrideAgentDefinition},
		{name: "Should withhold agent override with empty scope authority", origin: MCPReadOnlyOverrideAgentDefinition, authority: map[string]bool{}},
		{name: "Should withhold unapproved agent override", origin: MCPReadOnlyOverrideAgentDefinition, authority: map[string]bool{"mcp__linear__write": false}},
		{name: "Should apply approved agent override", origin: MCPReadOnlyOverrideAgentDefinition, authority: map[string]bool{"mcp__linear__write": true}, read: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			source := SourceRef{Kind: SourceMCP, Owner: "linear", RawServerName: "linear"}
			executor := newFakeMCPExecutor(
				[]MCPToolDescriptor{
					{
						RawName:                "write",
						Source:                 source,
						ReadOnlyOverride:       true,
						ReadOnlyOverrideOrigin: tc.origin,
						InputSchema:            json.RawMessage(`{"type":"object"}`),
					},
				},
			)
			provider := newTestMCPProvider(t, executor, []SourceRef{source})
			inputs := DefaultPolicyInputs()
			inputs.MCPReadOnlyTools = tc.authority
			registry, err := NewRegistry(WithProviders(provider), WithPolicyInputs(inputs, ToolsetCatalog{}))
			if err != nil {
				t.Fatal(err)
			}
			views, err := registry.DiagnosticProjection(t.Context(), Scope{})
			if err != nil || len(views) != 1 {
				t.Fatalf("views=%+v err=%v", views, err)
			}
			if (AccessOf(views[0].Descriptor) == AccessRead) != tc.read ||
				views[0].Descriptor.CheckInWritable() == tc.read {
				t.Fatalf("descriptor=%+v", views[0].Descriptor)
			}
			encoded, err := json.Marshal(views[0].Descriptor)
			if err != nil {
				t.Fatal(err)
			}
			var classification struct {
				Access   Access `json:"access"`
				Writable *bool  `json:"check_in_writable"`
				ID       ToolID `json:"id"`
			}
			if err := json.Unmarshal(encoded, &classification); err != nil {
				t.Fatal(err)
			}
			if classification.ID != views[0].Descriptor.ID || classification.Writable == nil ||
				*classification.Writable == tc.read || (classification.Access == AccessRead) != tc.read {
				t.Fatalf("descriptor classification JSON=%s", encoded)
			}
		})
	}
	t.Run("Should give destructive annotations precedence and stay indexable [UT-002]", func(t *testing.T) {
		t.Parallel()
		for _, readOnly := range []bool{false, true} {
			for _, destructive := range []bool{false, true} {
				source := SourceRef{Kind: SourceMCP, Owner: "linear", RawServerName: "linear"}
				d, err := mcpRegistryDescriptor(
					source,
					MCPToolDescriptor{
						RawName:     "read",
						Source:      source,
						ReadOnly:    readOnly,
						Destructive: destructive,
						InputSchema: json.RawMessage(`{"type":"object"}`),
					},
				)
				if err != nil {
					t.Fatal(err)
				}
				if err := d.Validate(); err != nil {
					t.Fatalf("read=%v destructive=%v: registry rejects descriptor: %v", readOnly, destructive, err)
				}
				want := AccessWrite
				if readOnly && !destructive {
					want = AccessRead
				}
				if AccessOf(d) != want || d.Destructive != destructive {
					t.Fatalf("read=%v destructive=%v descriptor=%+v", readOnly, destructive, d)
				}
			}
		}
	})
}

// The first untracked source attempt fails while another projection joins its listing.
type recoveringProjectionMCPExecutor struct {
	*fakeMCPExecutor
	once             sync.Once
	started, release chan struct{}
}

func (e *recoveringProjectionMCPExecutor) ListTools(
	ctx context.Context, source SourceRef,
) ([]MCPToolDescriptor, error) {
	failed := false
	if source.Owner == "broken" {
		e.once.Do(func() { close(e.started); <-e.release; failed = true })
	}
	if failed {
		return nil, errors.New("transient discovery failure")
	}
	return e.fakeMCPExecutor.ListTools(ctx, source)
}

// Invariant (UT-037): waiting sources never reach discovery, including an executor
// whose previous descriptors could otherwise be cached. Owner: MCP registry adapter.
func TestMCPConsentPrecedesDiscovery(t *testing.T) {
	t.Parallel()
	executor := newFakeMCPExecutor(
		[]MCPToolDescriptor{{RawName: "read", InputSchema: json.RawMessage(`{"type":"object"}`)}},
	)
	source := SourceRef{
		Kind:          SourceMCP,
		Owner:         "remote",
		RawServerName: "remote",
		WorkspaceID:   "ws",
		ResourceID:    "record",
		Scope:         "workspace",
	}
	admitted := false
	provider, err := NewMCPProvider(
		MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) { return []SourceRef{source}, nil }),
		executor,
		executor,
		WithMCPConsent(func(context.Context, SourceRef, string) (bool, error) { return admitted, nil }),
	)
	if err != nil {
		t.Fatal(err)
	}
	descriptors, err := provider.List(t.Context(), Scope{WorkspaceID: "ws"})
	if err != nil || len(descriptors) != 0 || executor.listedResource("record") {
		t.Fatalf("waiting source discovered: %+v %v", descriptors, err)
	}
	admitted = true
	descriptors, err = provider.List(t.Context(), Scope{WorkspaceID: "ws"})
	if err != nil || len(descriptors) != 1 {
		t.Fatalf("approved source missing: %+v %v", descriptors, err)
	}
	admitted = false
	descriptors, err = provider.List(t.Context(), Scope{WorkspaceID: "ws"})
	if err != nil || len(descriptors) != 0 {
		t.Fatalf("revoked source retained cached descriptors: %+v %v", descriptors, err)
	}
}

// Invariant (UT-030): a signed-out source returns the repair code and exact message.
// Owner: registry dispatch diagnostics; canonical suite: MCP adapter.
func TestMCPAuthRequiredRepair(t *testing.T) {
	t.Parallel()
	descriptor := mcpDescriptor("mcp__linear__read", "linear", "read")
	err := denialErrorForView(
		&ToolView{
			Descriptor:   descriptor,
			Availability: Availability{ReasonCodes: []ReasonCode{ReasonMCPAuthRequired}},
			Decision:     EffectiveToolDecision{ReasonCodes: []ReasonCode{ReasonMCPAuthRequired}},
		},
	)
	toolErr, ok := errors.AsType[*ToolError](err)
	if !ok || toolErr.Code != "mcp_auth_required" ||
		toolErr.Message != "linear needs sign-in. Sign in to linear in CompozyOS (Settings → MCP servers)." {
		t.Fatalf("error=%+v", err)
	}
}

// Invariant: health-only discovery failures retain the last successful source views; recovery replaces them.
// Owner: MCP provider discovery; canonical suite: MCP provider tests (UT-029/UT-113).
func TestMCPProviderAdvertisedDiscoveryRetention(t *testing.T) {
	t.Parallel()
	t.Run("Should retain discovered views while failing and withdraw sign-out or removal", func(t *testing.T) {
		t.Parallel()
		executor := newFakeMCPExecutor(
			[]MCPToolDescriptor{{RawName: "echo", InputSchema: json.RawMessage(`{"type":"object"}`)}},
		)
		source := SourceRef{Kind: SourceMCP, Owner: "echo", RawServerName: "echo", Scope: "user"}
		sources := []SourceRef{source}
		provider, err := NewMCPProvider(
			MCPSourceListerFunc(func(context.Context) ([]SourceRef, error) { return sources, nil }),
			executor,
			executor,
		)
		if err != nil {
			t.Fatal(err)
		}
		policy := DefaultPolicyInputs()
		policy.ExternalDefault = ExternalDefaultEnabled
		policy.SystemPermissionMode = PermissionModeApproveAll
		descriptor := validDescriptor()
		native := &projectionAvailabilityTestProvider{
			registryTestProvider: providerWithDescriptors(descriptor.Source, descriptor),
			availability: func(context.Context, Scope, []ToolID) map[ToolID]Availability {
				t.Fatal("reading MCP server counts queried native tool availability")
				return nil
			},
		}
		registry, err := NewRegistry(WithProviders(native, provider), WithPolicyInputs(policy, ToolsetCatalog{}))
		if err != nil {
			t.Fatal(err)
		}
		catalog := func() SessionMCPCatalog {
			t.Helper()
			got, err := registry.SessionMCPCatalog(
				t.Context(),
				Scope{SessionID: "retained", ProfileID: "default", WorkspaceID: "workspace-a"},
			)
			if err != nil {
				t.Fatal(err)
			}
			return got
		}
		initial := catalog()
		bound := initial.Advertised
		if bound.Servers["echo"] != 1 || initial.ToolCounts["echo"] != 1 || initial.CallableCounts["echo"] != 1 {
			t.Fatalf("initial MCP catalog = %+v", initial)
		}
		executor.setListError(errors.New("peer restarting"))
		if catalog().Advertised.Digest != bound.Digest {
			t.Fatal("health loss discarded source views")
		}
		executor.setListError(nil)
		executor.setStatus(MCPAuthStatus{Status: mcpAuthStatusExpired, TokenPresent: true, Refreshable: true})
		if catalog().Advertised.Digest != bound.Digest {
			t.Fatal("refreshable expiry discarded source entitlement")
		}
		views, err := registry.AdvertisedSessionProjection(
			t.Context(),
			Scope{SessionID: "retained", WorkspaceID: "workspace-a"},
		)
		if err != nil || len(views) != 1 || !views[0].Availability.Executable {
			t.Fatalf("refreshable tool unavailable: %+v, %v", views, err)
		}
		for _, status := range []MCPAuthStatus{
			{Status: mcpAuthStatusExpired, TokenPresent: true},
			{Status: mcpAuthStatusExpired, Refreshable: true},
		} {
			executor.setStatus(status)
			if current := catalog(); len(current.Advertised.Servers) != 0 || current.CallableCounts["echo"] != 0 {
				t.Fatal("expiry without usable credentials retained source entitlement")
			}
		}
		executor.setStatus(MCPAuthStatus{Status: mcpAuthStatusNeedsLogin})
		if catalog().Advertised.Digest == bound.Digest {
			t.Fatal("sign-out retained source entitlement")
		}
		executor.setStatus(MCPAuthStatus{Status: mcpAuthStatusAuthenticated})
		executor.setListError(nil)
		if catalog().Advertised.Digest != bound.Digest {
			t.Fatal("same-tool recovery changed catalog")
		}
		executor.mu.Lock()
		executor.tools = []MCPToolDescriptor{
			{RawName: "replacement", InputSchema: json.RawMessage(`{"type":"object"}`)},
		}
		executor.mu.Unlock()
		if catalog().Advertised.Digest == bound.Digest {
			t.Fatal("recovery ignored changed tools")
		}
		sources = nil
		if current := catalog(); len(current.Advertised.Servers) != 0 || len(current.ToolCounts) != 0 {
			t.Fatal("removed source remained advertised")
		}
	})
}

type overlappingMCPExecutor struct {
	blockFresh bool
	checkFails bool
	*fakeMCPExecutor
	started chan struct{}
	release chan struct{}
}

func (e *overlappingMCPExecutor) ListTools(ctx context.Context, _ SourceRef) ([]MCPToolDescriptor, error) {
	fresh := FreshMCPDiscovery(ctx)
	if fresh == e.blockFresh {
		close(e.started)
		select {
		case <-e.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if fresh && e.checkFails {
		return nil, ErrToolUnavailable
	}
	name := "fresh"
	if !fresh {
		name = "old"
	}
	return []MCPToolDescriptor{{RawName: name, InputSchema: json.RawMessage(`{"type":"object"}`)}}, nil
}
