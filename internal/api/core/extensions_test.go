package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	diagnosticcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/extension/agentplugin"
	"github.com/compozy/compozy/internal/extensionmcp"
	marketplacepkg "github.com/compozy/compozy/internal/marketplace"
	registrypkg "github.com/compozy/compozy/internal/registry"
	registrygit "github.com/compozy/compozy/internal/registry/gitsrc"
	"github.com/compozy/compozy/internal/resources"
	sessionpkg "github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/gin-gonic/gin"
)

// Invariant: inventory enrichment uses persisted origin and retains local inventory on catalog failure.
// Owner: core installed-extension joins; canonical suite: extensions_test.go.
func TestListExtensionsJoinsMarketplaceByExactOrigin(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		sourceRef string
		version   string
		digest    string
		update    bool
	}{
		{name: "Should enrich a curated extension without browsing the capped catalog", sourceRef: marketplacepkg.CompozyCatalogRef, version: "1.0.0", update: true},
		{name: "Should keep a plugin with the same digest current despite a newer version label", sourceRef: "github:team/plugins", version: "1.0.0", digest: strings.Repeat("a", 64)},
		{name: "Should detect changed plugin bytes even at the same version", sourceRef: "github:team/plugins", version: "1.2.0", digest: strings.Repeat("b", 64), update: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			entry := marketplaceEntryForTest()
			var payload map[string]any
			if err := json.Unmarshal(entry.Payload, &payload); err != nil {
				t.Fatal(err)
			}
			payload["source_ref"] = tc.sourceRef
			var err error
			entry.Payload, err = json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			browseCalled := false
			detailEntryID := ""
			homePaths := testutil.NewTestHomePaths(t)
			cfg := testConfigForTest(homePaths)
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
				TransportName: "http",
				Extensions: extensionServiceStub{listFn: func(context.Context) ([]contract.ExtensionPayload, error) {
					return []contract.ExtensionPayload{
						{
							Name:    "extension",
							Version: tc.version,
							Type:    "wasm",
							Source:  "marketplace",
							Origin: &contract.MarketplaceOriginPayload{
								Source:    marketplacepkg.CompozyCatalogSource,
								SourceRef: tc.sourceRef,
								EntryID:   entry.EntryID,
							},
							Provenance: &contract.ExtensionProvenancePayload{
								Slug: "acme/extension", CatalogEntryID: entry.EntryID, ArchiveDigestSHA256: tc.digest,
							},
						},
					}, nil
				}},
				MarketplaceCatalog: marketplaceCatalogStub{
					browseFn: func(
						context.Context,
						string,
						int,
					) (marketplacepkg.BrowseResult, error) {
						browseCalled = true
						return marketplacepkg.BrowseResult{}, errors.New("capped browse must not own the join")
					},
					entryFn: func(_ context.Context, origin marketplacepkg.Origin) (*marketplacepkg.Entry, error) {
						if origin.SourceRef != tc.sourceRef {
							t.Fatalf("source ref = %q, want %q", origin.SourceRef, tc.sourceRef)
						}
						detailEntryID = origin.EntryID
						return &entry, nil
					},
				},
				HomePaths: homePaths,
				Config:    cfg,
				Logger:    testutil.DiscardLogger(),
			})
			engine := gin.New()
			engine.GET("/extensions", handlers.ListExtensions)

			response := performRequest(t, engine, http.MethodGet, "/extensions", nil)
			if response.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
			}
			var wire struct {
				Extensions []map[string]json.RawMessage `json:"extensions"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &wire); err != nil {
				t.Fatal(err)
			}
			if len(wire.Extensions) != 1 {
				t.Fatalf("unexpected wire inventory: %s", response.Body.String())
			}
			for _, field := range []string{"mcp_servers", "inputs", "missing_inputs"} {
				if _, exists := wire.Extensions[0][field]; exists {
					t.Fatalf("empty optional field %q retained: %s", field, response.Body.String())
				}
			}

			var responsePayload struct {
				Extensions []struct {
					Marketplace     *contract.MarketplaceListingPayload `json:"marketplace"`
					UpdateAvailable bool                                `json:"update_available"`
					RemoteVersion   string                              `json:"remote_version"`
				} `json:"extensions"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &responsePayload); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if browseCalled {
				t.Fatal("list extensions browsed the capped marketplace catalog")
			}
			if detailEntryID != entry.EntryID {
				t.Fatalf("detail entry id = %q, want %q", detailEntryID, entry.EntryID)
			}
			if len(responsePayload.Extensions) != 1 || responsePayload.Extensions[0].Marketplace == nil {
				t.Fatalf("extensions = %#v, want one exact marketplace projection", responsePayload.Extensions)
			}
			listing := responsePayload.Extensions[0].Marketplace
			if listing.EntryID != entry.EntryID || listing.Description != entry.Description ||
				!listing.Installed || listing.InstalledVersion != tc.version || listing.UpdateAvailable != tc.update {
				t.Fatalf("marketplace listing = %#v, want exact installed update projection", listing)
			}
			if responsePayload.Extensions[0].UpdateAvailable != tc.update ||
				(tc.update && responsePayload.Extensions[0].RemoteVersion != entry.Version) {
				t.Fatalf(
					"extension update projection = %#v, want update to %q",
					responsePayload.Extensions[0],
					entry.Version,
				)
			}
		})
	}
	t.Run("Should retain local inventory when exact catalog enrichment is unavailable", func(t *testing.T) {
		t.Parallel()

		homePaths := testutil.NewTestHomePaths(t)
		cfg := testConfigForTest(homePaths)
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName: "http",
			Extensions: extensionServiceStub{listFn: func(context.Context) ([]contract.ExtensionPayload, error) {
				return []contract.ExtensionPayload{
					{
						Name:    "offline-extension",
						Version: "1.0.0",
						Origin: &contract.MarketplaceOriginPayload{
							Source:    marketplacepkg.CompozyCatalogSource,
							SourceRef: marketplacepkg.CompozyCatalogRef,
							EntryID:   "extension.offline",
						},
						Provenance: &contract.ExtensionProvenancePayload{CatalogEntryID: "extension.offline"},
					},
				}, nil
			}},
			MarketplaceCatalog: marketplaceCatalogStub{detailFn: func(
				context.Context,
				string,
				string,
			) (*marketplacepkg.Entry, error) {
				return nil, errors.Join(errors.New("catalog offline"), marketplacepkg.ErrEntryNotFound)
			}},
			HomePaths: homePaths,
			Config:    cfg,
			Logger:    testutil.DiscardLogger(),
		})
		engine := gin.New()
		engine.GET("/extensions", handlers.ListExtensions)

		response := performRequest(t, engine, http.MethodGet, "/extensions", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		var payload contract.ExtensionsResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if len(payload.Extensions) != 1 || payload.Extensions[0].Name != "offline-extension" {
			t.Fatalf("extensions = %#v, want retained local inventory", payload.Extensions)
		}
		if payload.Extensions[0].Marketplace != nil {
			t.Fatalf("marketplace = %#v, want no invented catalog projection", payload.Extensions[0].Marketplace)
		}
	})
}

func TestExtensionDistributionHandlers(t *testing.T) {
	t.Parallel()

	t.Run("Should forward search filters and return the stable source page", func(t *testing.T) {
		t.Parallel()

		service := extensionServiceStub{searchFn: func(
			_ context.Context,
			req contract.ExtensionSearchRequest,
		) (contract.ExtensionSearchResponse, error) {
			want := contract.ExtensionSearchRequest{
				Query: "sample", Sources: []string{"curated", "github"}, Limit: 7, Cursor: "next",
			}
			if !reflect.DeepEqual(req, want) {
				t.Fatalf("Search() request = %#v, want %#v", req, want)
			}
			return contract.ExtensionSearchResponse{
				Items:           []contract.ExtensionSearchItem{{Slug: "acme/sample", Source: "github"}},
				SourcesDegraded: []string{"curated"},
			}, nil
		}}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
		engine := gin.New()
		engine.GET("/extensions/search", handlers.SearchExtensions)
		response := performRequest(
			t,
			engine,
			http.MethodGet,
			"/extensions/search?q=sample&sources=curated,github&limit=7&cursor=next",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		var payload contract.ExtensionSearchResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(search) error = %v", err)
		}
		if len(payload.Items) != 1 || payload.Items[0].Slug != "acme/sample" ||
			!reflect.DeepEqual(payload.SourcesDegraded, []string{"curated"}) {
			t.Fatalf("search response = %#v", payload)
		}
	})

	t.Run("Should return updated and failed batch outcomes without discarding progress", func(t *testing.T) {
		t.Parallel()

		failed := &contract.DiagnosticItem{
			Code: diagnosticcontract.CodeExtensionUpdateFailed, Message: "Extension update failed.",
		}
		items := []contract.ManagedExtensionUpdatePayload{
			{Name: "a-good", Status: extensionpkg.MarketplaceUpdateStatusUpdated},
			{Name: "z-bad", Status: extensionpkg.MarketplaceUpdateStatusFailed, Error: failed},
		}
		service := extensionServiceStub{updateBatchFn: func(
			_ context.Context,
			req contract.UpdateExtensionsRequest,
			actor actorpkg.Context,
		) ([]contract.ManagedExtensionUpdatePayload, error) {
			if !req.All || !req.CheckOnly || !actor.Authority.Write {
				t.Fatalf("UpdateBatch() request=%#v actor=%#v, want writable all/check", req, actor)
			}
			return items, &extensionpkg.MarketplaceUpdateBatchError{
				FailedName: "z-bad", Cause: errors.New("secret-sentinel upstream failure"),
			}
		}}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			Extensions: service, Logger: testutil.DiscardLogger(),
		})
		engine := gin.New()
		engine.POST("/extensions/update", handlers.UpdateExtensions)
		response := performRequest(
			t,
			engine,
			http.MethodPost,
			"/extensions/update",
			[]byte(`{"all":true,"check_only":true}`),
		)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		if strings.Contains(response.Body.String(), "secret-sentinel") {
			t.Fatalf("response leaked internal error: %s", response.Body.String())
		}
		var payload contract.ExtensionUpdateBatchResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(update batch) error = %v", err)
		}
		if !reflect.DeepEqual(payload.Updates, items) {
			t.Fatalf("update batch response = %#v, want %#v", payload.Updates, items)
		}
	})

	t.Run("Should return structured issues for install validation failures", func(t *testing.T) {
		t.Parallel()

		service := extensionServiceStub{installFn: func(
			context.Context,
			contract.InstallExtensionRequest,
			actorpkg.Context,
		) (contract.ExtensionPayload, error) {
			return contract.ExtensionPayload{}, &extensionpkg.ManifestValidationError{
				Field: "capabilities.provides", Value: "invalid.capability",
				Message: "unsupported capability declaration",
			}
		}}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
		engine := gin.New()
		engine.POST("/extensions", handlers.InstallExtension)
		response := performRequest(
			t,
			engine,
			http.MethodPost,
			"/extensions",
			[]byte(`{"source":"local_path","ref":"/tmp/sample-extension","allow_unverified":true}`),
		)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", response.Code, response.Body.String())
		}
		var payload contract.ExtensionValidationErrorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(validation error) error = %v", err)
		}
		if len(payload.Issues) != 1 || payload.Issues[0].Field != "capabilities.provides" ||
			!strings.Contains(payload.Issues[0].Message, "unsupported capability declaration") {
			t.Fatalf("validation issues = %#v", payload.Issues)
		}
	})

	t.Run("Should return branchable portable layout errors", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name string
			err  error
			code string
		}{

			{
				name: "Should classify an unrelated root plugin manifest",
				err:  &extensionpkg.AgentPluginNotManifestError{Root: "/srv/npm"},
				code: diagnosticcontract.CodeExtensionAgentPluginNotManifest,
			},
			{
				name: "Should classify an unsupported portable schema",
				err: &agentplugin.SchemaUnsupportedError{
					Root: "/srv/future", Declared: "https://agent-plugins.org/schemas/2.0.0/plugin.schema.json",
				},
				code: diagnosticcontract.CodeExtensionAgentPluginSchemaUnsupported,
			},
		}
		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()

				service := extensionServiceStub{installFn: func(
					context.Context,
					contract.InstallExtensionRequest,
					actorpkg.Context,
				) (contract.ExtensionPayload, error) {
					return contract.ExtensionPayload{}, testCase.err
				}}
				handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
				engine := gin.New()
				engine.POST("/extensions", handlers.InstallExtension)
				response := performRequest(t, engine, http.MethodPost, "/extensions",
					[]byte(`{"source":"local_path","ref":"/tmp/plugin","allow_unverified":true}`))
				if response.Code != http.StatusUnprocessableEntity {
					t.Fatalf("status = %d, want 422; body=%s", response.Code, response.Body.String())
				}
				var payload contract.ExtensionOperationErrorPayload
				if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
					t.Fatalf("json.Unmarshal(portable error) error = %v", err)
				}
				if payload.Code != testCase.code {
					t.Fatalf("portable error code = %q, want %q", payload.Code, testCase.code)
				}
			})
		}
	})

	t.Run("Should return every fatal portable manifest issue", func(t *testing.T) {
		t.Parallel()

		service := extensionServiceStub{installFn: func(
			context.Context,
			contract.InstallExtensionRequest,
			actorpkg.Context,
		) (contract.ExtensionPayload, error) {
			return contract.ExtensionPayload{}, &extensionpkg.AgentPluginManifestValidationError{
				Path: "/tmp/plugin/.claude-plugin/plugin.json",
				Issues: []agentplugin.Issue{
					{Path: "name", Message: "name contains compozy_claim_secret-123"},
					{Path: "author.email", Message: "must be a string"},
				},
			}
		}}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
		engine := gin.New()
		engine.POST("/extensions", handlers.InstallExtension)
		response := performRequest(t, engine, http.MethodPost, "/extensions",
			[]byte(`{"source":"local_path","ref":"/tmp/plugin","allow_unverified":true}`))
		if response.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422; body=%s", response.Code, response.Body.String())
		}
		var payload contract.ExtensionValidationErrorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(portable validation error) error = %v", err)
		}
		if payload.Diagnostic == nil ||
			payload.Diagnostic.Code != diagnosticcontract.CodeExtensionAgentPluginManifestInvalid ||
			len(
				payload.Issues,
			) != 2 || payload.Issues[0].Field != "name" || payload.Issues[1].Field != "author.email" ||
			payload.Issues[0].Path != ".claude-plugin/plugin.json" || payload.Issues[1].Path != ".claude-plugin/plugin.json" {
			t.Fatalf("portable validation payload = %#v", payload)
		}
		if strings.Contains(response.Body.String(), "compozy_claim_secret-123") ||
			!strings.Contains(payload.Issues[0].Message, "[REDACTED]") {
			t.Fatalf("portable validation payload leaked claim token: %s", response.Body.String())
		}
	})

	t.Run("Should return 422 when preview rejects an unrelated plugin schema", func(t *testing.T) {
		t.Parallel()
		service := extensionServiceStub{previewInstallFn: func(
			context.Context,
			contract.InstallExtensionRequest,
			actorpkg.Context,
		) (contract.ExtensionInstallPreviewPayload, error) {
			return contract.ExtensionInstallPreviewPayload{}, &agentplugin.ManifestError{
				ManifestPath: ".claude-plugin/plugin.json",
				Issues:       []agentplugin.Issue{{Path: "$schema", Message: "unrelated client manifest"}},
			}
		}}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
		engine := gin.New()
		engine.POST("/extensions/preview-install", handlers.PreviewExtensionInstall)
		response := performRequest(t, engine, http.MethodPost, "/extensions/preview-install",
			[]byte(`{"source":"marketplace","ref":"team/tool","allow_unverified":true}`))
		var payload contract.ExtensionValidationErrorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusUnprocessableEntity || payload.Diagnostic == nil ||
			payload.Diagnostic.Code != diagnosticcontract.CodeExtensionAgentPluginManifestInvalid ||
			len(payload.Issues) != 1 || payload.Issues[0].Field != "$schema" ||
			payload.Issues[0].Path != ".claude-plugin/plugin.json" ||
			!strings.Contains(payload.Error, "unrelated client manifest") ||
			strings.Contains(payload.Error, "archive missing") {
			t.Fatalf("preview = %d %s", response.Code, response.Body.String())
		}
	})

	// Install request decoding owns rejection before lifecycle or preview dispatch.
	for _, operation := range []string{"install", "preview"} {
		t.Run("Should reject retired runtime_name before "+operation, func(t *testing.T) {
			t.Parallel()
			service := extensionServiceStub{
				installFn: func(context.Context, contract.InstallExtensionRequest, actorpkg.Context) (contract.ExtensionPayload, error) {
					t.Fatal("retired request dispatched install")
					return contract.ExtensionPayload{}, nil
				},
				previewInstallFn: func(context.Context, contract.InstallExtensionRequest, actorpkg.Context) (contract.ExtensionInstallPreviewPayload, error) {
					t.Fatal("retired request dispatched preview")
					return contract.ExtensionInstallPreviewPayload{}, nil
				},
			}
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
			engine := gin.New()
			handler := handlers.InstallExtension
			if operation == "preview" {
				handler = handlers.PreviewExtensionInstall
			}
			engine.POST("/extensions", handler)
			response := performRequest(
				t,
				engine,
				http.MethodPost,
				"/extensions",
				[]byte(`{"source":"curated","ref":"compozy/kit","runtime_name":"chosen"}`),
			)
			if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "runtime_name") {
				t.Fatalf("retired input: status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}

	t.Run("Should preview the exact install summary without invoking install", func(t *testing.T) {
		t.Parallel()

		want := contract.ExtensionInstallPreviewPayload{
			Name: "growth-kit",
			DeclaredProfiles: []contract.ExtensionInstallDeclaredProfilePayload{{
				Name: "growth", Create: true,
				Credentials: []contract.ProfileCredentialRequirement{{
					Provider: "openai", Slot: "api_key", SourceExtension: "growth-kit", Missing: true,
				}},
			}},
			Placements: []contract.ExtensionPlacementPayload{{
				Kind: "skill", Resource: "tweet-writer", Profile: "growth",
			}},
		}
		installCalled := false
		service := extensionServiceStub{
			installFn: func(
				context.Context,
				contract.InstallExtensionRequest,
				actorpkg.Context,
			) (contract.ExtensionPayload, error) {
				installCalled = true
				return contract.ExtensionPayload{}, nil
			},
			previewInstallFn: func(
				_ context.Context,
				req contract.InstallExtensionRequest,
				actor actorpkg.Context,
			) (contract.ExtensionInstallPreviewPayload, error) {
				if req.Source != contract.InstallExtensionSourceLocalPath || req.Ref != "/tmp/growth-kit" ||
					!req.AllowUnverified || !actor.Authority.Write {
					t.Fatalf("PreviewInstall() req=%#v actor=%#v", req, actor)
				}
				return want, nil
			},
		}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
		engine := gin.New()
		engine.POST("/extensions/preview-install", handlers.PreviewExtensionInstall)
		response := performRequest(t, engine, http.MethodPost, "/extensions/preview-install",
			[]byte(`{"source":"local_path","ref":"/tmp/growth-kit","allow_unverified":true}`))
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		var got contract.ExtensionInstallPreviewPayload
		if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
			t.Fatalf("json.Unmarshal(preview) error = %v", err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("preview = %#v, want %#v", got, want)
		}
		if installCalled {
			t.Fatal("PreviewExtensionInstall invoked Install")
		}
	})
}

type extensionServiceStub struct {
	supersededFn       func(context.Context) ([]contract.DiagnosticItem, error)
	updateFn           func(context.Context, string, contract.UpdateExtensionRequest, actorpkg.Context) (contract.ManagedExtensionUpdatePayload, error)
	listFn             func(context.Context) ([]contract.ExtensionPayload, error)
	searchFn           func(context.Context, contract.ExtensionSearchRequest) (contract.ExtensionSearchResponse, error)
	updateBatchFn      func(context.Context, contract.UpdateExtensionsRequest, actorpkg.Context) ([]contract.ManagedExtensionUpdatePayload, error)
	installFn          func(context.Context, contract.InstallExtensionRequest, actorpkg.Context) (contract.ExtensionPayload, error)
	previewInstallFn   func(context.Context, contract.InstallExtensionRequest, actorpkg.Context) (contract.ExtensionInstallPreviewPayload, error)
	enableFn           func(context.Context, string, contract.EnableExtensionRequest, actorpkg.Context) (contract.ExtensionEnableResult, error)
	inventoryFn        func(context.Context, string, actorpkg.Context) (contract.ExtensionInventoryPayload, error)
	previewFn          func(context.Context, string) (contract.ExtensionEnablePreviewPayload, error)
	listSecretsFn      func(context.Context, string, actorpkg.Context) (contract.ExtensionSecretsPayload, error)
	setSecretsFn       func(context.Context, string, contract.SetExtensionSecretsRequest, actorpkg.Context) (contract.ExtensionSecretsPayload, error)
	deleteSecretFn     func(context.Context, string, string, actorpkg.Context) error
	inputsFn           func(context.Context, string, string, actorpkg.Context) (contract.ExtensionInputsPayload, error)
	setInputsFn        func(context.Context, string, string, contract.SetExtensionInputsRequest, actorpkg.Context) (contract.ExtensionInputsPayload, error)
	marketplaceTrustFn func(context.Context, extensionpkg.MarketplaceTrustEvidence) (contract.ExtensionTrustReportPayload, error)
	devFn              func(context.Context, contract.DevLinkExtensionRequest, actorpkg.Context) (contract.ExtensionPayload, error)
	reloadDevFn        func(context.Context, string, contract.ReloadExtensionRequest, actorpkg.Context) (contract.ExtensionPayload, error)
	logsFn             func(context.Context, string, int64, string, actorpkg.Context) (contract.ExtensionLogsResponse, error)
	listScopedFn       func(context.Context, actorpkg.Context) ([]contract.ExtensionPayload, error)
	statusScopedFn     func(context.Context, string, actorpkg.Context) (contract.ExtensionPayload, error)
	removeScopedFn     func(context.Context, string, actorpkg.Context) (contract.ManagedExtensionRemovePayload, error)
	commandsFn         func(context.Context, string) (contract.ExtensionCommandsResponse, error)
	commandsScopedFn   func(context.Context, string, actorpkg.Context) (contract.ExtensionCommandsResponse, error)
}

func (s extensionServiceStub) SupersededBundledDiagnostics(ctx context.Context) ([]contract.DiagnosticItem, error) {
	if s.supersededFn == nil {
		return nil, nil
	}
	return s.supersededFn(ctx)
}

func (s extensionServiceStub) Search(
	ctx context.Context,
	req contract.ExtensionSearchRequest,
) (contract.ExtensionSearchResponse, error) {
	if s.searchFn != nil {
		return s.searchFn(ctx, req)
	}
	return contract.ExtensionSearchResponse{}, nil
}

func (s extensionServiceStub) List(ctx context.Context) ([]contract.ExtensionPayload, error) {
	if s.listFn != nil {
		return s.listFn(ctx)
	}
	return nil, nil
}

func (s extensionServiceStub) Install(
	ctx context.Context,
	req contract.InstallExtensionRequest,
	actor actorpkg.Context,
) (contract.ExtensionPayload, error) {
	if s.installFn != nil {
		return s.installFn(ctx, req, actor)
	}
	return contract.ExtensionPayload{}, nil
}

func (s extensionServiceStub) PreviewInstall(
	ctx context.Context,
	req contract.InstallExtensionRequest,
	actor actorpkg.Context,
) (contract.ExtensionInstallPreviewPayload, error) {
	if s.previewInstallFn != nil {
		return s.previewInstallFn(ctx, req, actor)
	}
	return contract.ExtensionInstallPreviewPayload{}, nil
}

func (s extensionServiceStub) Update(
	ctx context.Context,
	name string,
	req contract.UpdateExtensionRequest,
	actor actorpkg.Context,
) (contract.ManagedExtensionUpdatePayload, error) {
	if s.updateFn != nil {
		return s.updateFn(ctx, name, req, actor)
	}
	return contract.ManagedExtensionUpdatePayload{}, nil
}

func (s extensionServiceStub) UpdateBatch(
	ctx context.Context,
	req contract.UpdateExtensionsRequest,
	actor actorpkg.Context,
) ([]contract.ManagedExtensionUpdatePayload, error) {
	if s.updateBatchFn != nil {
		return s.updateBatchFn(ctx, req, actor)
	}
	return nil, nil
}

func (extensionServiceStub) Remove(
	context.Context,
	string,
	actorpkg.Context,
) (contract.ManagedExtensionRemovePayload, error) {
	return contract.ManagedExtensionRemovePayload{}, nil
}

func (s extensionServiceStub) Enable(
	ctx context.Context,
	name string,
	req contract.EnableExtensionRequest,
	actor actorpkg.Context,
) (contract.ExtensionEnableResult, error) {
	if s.enableFn != nil {
		return s.enableFn(ctx, name, req, actor)
	}
	return contract.ExtensionEnableResult{}, nil
}

func (extensionServiceStub) Disable(context.Context, string, actorpkg.Context) (contract.ExtensionPayload, error) {
	return contract.ExtensionPayload{}, nil
}

func (extensionServiceStub) Status(context.Context, string) (contract.ExtensionPayload, error) {
	return contract.ExtensionPayload{}, nil
}

func (extensionServiceStub) Provenance(context.Context, string) (contract.ExtensionProvenancePayload, error) {
	return contract.ExtensionProvenancePayload{}, nil
}

func (s extensionServiceStub) InventoryScoped(
	ctx context.Context,
	name string,
	actor actorpkg.Context,
) (contract.ExtensionInventoryPayload, error) {
	if s.inventoryFn != nil {
		return s.inventoryFn(ctx, name, actor)
	}
	return contract.ExtensionInventoryPayload{}, nil
}

func (s extensionServiceStub) Preview(
	ctx context.Context,
	name string,
) (contract.ExtensionEnablePreviewPayload, error) {
	if s.previewFn != nil {
		return s.previewFn(ctx, name)
	}
	return contract.ExtensionEnablePreviewPayload{}, nil
}

func (s extensionServiceStub) ListExtensionSecrets(
	ctx context.Context,
	name string,
	actor actorpkg.Context,
) (contract.ExtensionSecretsPayload, error) {
	if s.listSecretsFn != nil {
		return s.listSecretsFn(ctx, name, actor)
	}
	return contract.ExtensionSecretsPayload{}, nil
}

func (s extensionServiceStub) SetExtensionSecrets(
	ctx context.Context,
	name string,
	req contract.SetExtensionSecretsRequest,
	actor actorpkg.Context,
) (contract.ExtensionSecretsPayload, error) {
	if s.setSecretsFn != nil {
		return s.setSecretsFn(ctx, name, req, actor)
	}
	return contract.ExtensionSecretsPayload{}, nil
}

func (s extensionServiceStub) ExtensionInputs(
	ctx context.Context,
	name string,
	scope string,
	actor actorpkg.Context,
) (contract.ExtensionInputsPayload, error) {
	if s.inputsFn != nil {
		return s.inputsFn(ctx, name, scope, actor)
	}
	return contract.ExtensionInputsPayload{}, nil
}

func (s extensionServiceStub) SetExtensionInputs(
	ctx context.Context,
	name string,
	scope string,
	req contract.SetExtensionInputsRequest,
	actor actorpkg.Context,
) (contract.ExtensionInputsPayload, error) {
	if s.setInputsFn != nil {
		return s.setInputsFn(ctx, name, scope, req, actor)
	}
	return contract.ExtensionInputsPayload{}, nil
}

func (s extensionServiceStub) DeleteExtensionSecret(
	ctx context.Context,
	name string,
	envName string,
	actor actorpkg.Context,
) error {
	if s.deleteSecretFn != nil {
		return s.deleteSecretFn(ctx, name, envName, actor)
	}
	return nil
}

func (s extensionServiceStub) MarketplaceTrust(
	ctx context.Context,
	evidence extensionpkg.MarketplaceTrustEvidence,
) (contract.ExtensionTrustReportPayload, error) {
	if s.marketplaceTrustFn != nil {
		return s.marketplaceTrustFn(ctx, evidence)
	}
	return extensionpkg.MarketplaceEntryTrustReport(evidence, false)
}

func (s extensionServiceStub) Dev(
	ctx context.Context,
	req contract.DevLinkExtensionRequest,
	actor actorpkg.Context,
) (contract.ExtensionPayload, error) {
	if s.devFn != nil {
		return s.devFn(ctx, req, actor)
	}
	return contract.ExtensionPayload{}, nil
}

func (s extensionServiceStub) ReloadDev(
	ctx context.Context,
	name string,
	req contract.ReloadExtensionRequest,
	actor actorpkg.Context,
) (contract.ExtensionPayload, error) {
	if s.reloadDevFn != nil {
		return s.reloadDevFn(ctx, name, req, actor)
	}
	return contract.ExtensionPayload{}, nil
}

func (s extensionServiceStub) ExtensionLogs(
	ctx context.Context,
	name string,
	after int64,
	streamEpoch string,
	actor actorpkg.Context,
) (contract.ExtensionLogsResponse, error) {
	if s.logsFn != nil {
		return s.logsFn(ctx, name, after, streamEpoch, actor)
	}
	return contract.ExtensionLogsResponse{}, nil
}

func (s extensionServiceStub) ListScoped(
	ctx context.Context,
	actor actorpkg.Context,
) ([]contract.ExtensionPayload, error) {
	if s.listScopedFn != nil {
		return s.listScopedFn(ctx, actor)
	}
	return s.List(ctx)
}

func (s extensionServiceStub) StatusScoped(
	ctx context.Context,
	name string,
	actor actorpkg.Context,
) (contract.ExtensionPayload, error) {
	if s.statusScopedFn != nil {
		return s.statusScopedFn(ctx, name, actor)
	}
	return s.Status(ctx, name)
}

func (s extensionServiceStub) RemoveScoped(
	ctx context.Context,
	name string,
	actor actorpkg.Context,
) (contract.ManagedExtensionRemovePayload, error) {
	if s.removeScopedFn != nil {
		return s.removeScopedFn(ctx, name, actor)
	}
	return s.Remove(ctx, name, actor)
}

func (s extensionServiceStub) Commands(
	ctx context.Context,
	extension string,
) (contract.ExtensionCommandsResponse, error) {
	if s.commandsFn != nil {
		return s.commandsFn(ctx, extension)
	}
	return contract.ExtensionCommandsResponse{}, nil
}

func (s extensionServiceStub) CommandsScoped(
	ctx context.Context,
	extension string,
	actor actorpkg.Context,
) (contract.ExtensionCommandsResponse, error) {
	if s.commandsScopedFn != nil {
		return s.commandsScopedFn(ctx, extension, actor)
	}
	return s.Commands(ctx, extension)
}

func TestExtensionStatusCodeMapsDomainErrors(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name string
		err  error
		want int
	}{
		{name: "Should map nil to ok", want: http.StatusOK},
		{name: "Should map a missing extension to not found", err: extensionpkg.ErrExtensionNotFound, want: http.StatusNotFound},
		{name: "Should map a missing catalog entry to not found", err: marketplacepkg.ErrEntryNotFound, want: http.StatusNotFound},
		{name: "Should map a missing registry package to not found", err: registrypkg.ErrPackageNotFound, want: http.StatusNotFound},
		{name: "Should map an existing extension to conflict", err: extensionpkg.ErrExtensionExists, want: http.StatusConflict},
		{name: "Should map a checksum mismatch to bad request", err: extensionpkg.ErrExtensionChecksumMismatch, want: http.StatusBadRequest},
		{name: "Should map an archive digest mismatch to bad request", err: extensionpkg.ErrExtensionArchiveDigestMismatch, want: http.StatusBadRequest},
		{name: "Should map missing unverified consent to unprocessable", err: extensionpkg.ErrExtensionChecksumUnverified, want: http.StatusUnprocessableEntity},
		{name: "Should map blocked unverified policy to unprocessable", err: extensionpkg.ErrExtensionUnverifiedPolicyBlocked, want: http.StatusUnprocessableEntity},
		{name: "Should map an invalid Git repository URL to bad request", err: registrygit.ErrInvalidRepositoryRef, want: http.StatusBadRequest},
		{name: "Should map a blocked Git repository destination to forbidden", err: registrygit.ErrRepositoryDestinationBlocked, want: http.StatusForbidden},
		{name: "Should map resource publication validation to bad request", err: resources.ErrValidation, want: http.StatusBadRequest},
		{name: "Should map manifest validation to bad request", err: extensionpkg.ErrManifestInvalid, want: http.StatusBadRequest},

		{name: "Should map incompatible manifests to bad request", err: extensionpkg.ErrManifestIncompatible, want: http.StatusBadRequest},
		{name: "Should map missing manifests to bad request", err: extensionpkg.ErrManifestNotFound, want: http.StatusBadRequest},
		{name: "Should map a missing development origin to conflict", err: extensionpkg.ErrExtensionDevOriginMissing, want: http.StatusConflict},
		{name: "Should map a missing development link to conflict", err: extensionpkg.ErrExtensionNotDevLinked, want: http.StatusConflict},
		{name: "Should map an invalid generation to bad request", err: extensionpkg.ErrExtensionGenerationInvalid, want: http.StatusBadRequest},
		{name: "Should map cross-workspace access to forbidden", err: extensionpkg.ErrExtensionWorkspaceDenied, want: http.StatusForbidden},
		{name: "Should map denied extension writes to forbidden", err: actorpkg.ErrPermissionDenied, want: http.StatusForbidden},
		{name: "Should map unavailable marketplace sources to unavailable", err: extensionpkg.ErrMarketplaceSourceUnavailable, want: http.StatusServiceUnavailable},
		{name: "Should map an unavailable git binary to unavailable", err: registrygit.ErrGitUnavailable, want: http.StatusServiceUnavailable},
		{name: "Should map an unsupported git version to unavailable", err: registrygit.ErrGitVersionUnsupported, want: http.StatusServiceUnavailable},
		{name: "Should map invalid search cursors to bad request", err: extensionpkg.ErrExtensionSearchInvalid, want: http.StatusBadRequest},
		{name: "Should map a removed provider kind to an unprocessable request", err: extensionpkg.ErrExtensionKindRemoved, want: http.StatusUnprocessableEntity},
		{name: "Should map agent conflicts to conflict", err: extensionpkg.ErrExtensionAgentConflict, want: http.StatusConflict},
		{name: "Should map invalid bindings to bad request", err: extensionpkg.ErrExtensionEnvBindingInvalid, want: http.StatusBadRequest},
		{name: "Should map undeclared bindings to bad request", err: extensionpkg.ErrExtensionEnvBindingUndeclared, want: http.StatusBadRequest},
		{name: "Should map dangling bindings to bad request", err: extensionpkg.ErrExtensionEnvBindingDangling, want: http.StatusBadRequest},
		{name: "Should map missing local paths to bad request", err: os.ErrNotExist, want: http.StatusBadRequest},
		{name: "Should map a failed process start to unprocessable whatever its cause", err: &extensionpkg.ExtensionActivationError{Cause: os.ErrNotExist}, want: http.StatusUnprocessableEntity},
		{name: "Should map a failed restore to internal error when a process did not start", err: fmt.Errorf("%w: %w", extensionpkg.ErrExtensionRestoreFailed, &extensionpkg.ExtensionActivationError{}), want: http.StatusInternalServerError},

		{name: "Should map an unrelated plugin manifest to unprocessable", err: extensionpkg.ErrAgentPluginNotManifest, want: http.StatusUnprocessableEntity},
		{name: "Should map an unsupported plugin schema to unprocessable", err: agentplugin.ErrSchemaUnsupported, want: http.StatusUnprocessableEntity},
		{name: "Should map an invalid plugin manifest to unprocessable", err: extensionpkg.ErrAgentPluginManifestInvalid, want: http.StatusUnprocessableEntity},
		{name: "Should map permanent removal of a non-built-in to unprocessable", err: extensionpkg.ErrExtensionNotBuiltin, want: http.StatusUnprocessableEntity},
		{name: "Should map permanent removal of an attached built-in to conflict", err: extensionpkg.ErrExtensionBuiltinAttached, want: http.StatusConflict},
		{name: "Should map acquisition manifest issues to unprocessable", err: &agentplugin.ManifestError{}, want: http.StatusUnprocessableEntity},
		{name: "Should map unknown failures to internal error", err: errors.New("unknown"), want: http.StatusInternalServerError},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			err := testCase.err
			if err != nil {
				err = fmt.Errorf("wrapped: %w", err)
			}
			if got := core.ExtensionStatusCode(err); got != testCase.want {
				t.Fatalf("ExtensionStatusCode() = %d, want %d", got, testCase.want)
			}
		})
	}
}

func TestExtensionKitHandlersReturnDedicatedPayloads(t *testing.T) {
	t.Parallel()

	t.Run("Should return inventory and preview payloads without mutation wrappers", func(t *testing.T) {
		t.Parallel()

		inventory := contract.ExtensionInventoryPayload{
			Extension: "kit",
			Enabled:   true,
			Items: []contract.ExtensionKitItemPayload{
				{Kind: "agent", ID: "agent/kit/writer", Name: "writer", Live: true},
			},
		}
		preview := contract.ExtensionEnablePreviewPayload{
			Extension: "kit",
			Changes: []contract.ExtensionKitChangePayload{{
				Kind: "agent", ID: "agent/kit/writer", Name: "writer", Change: contract.ExtensionKitChangeChanged,
			}},
			AutomationStarting: []string{"kit/daily"},
		}
		var inventoryActor actorpkg.Context
		service := extensionServiceStub{
			previewFn: func(_ context.Context, name string) (contract.ExtensionEnablePreviewPayload, error) {
				if name != "kit" {
					t.Fatalf("Preview() name = %q, want kit", name)
				}
				return preview, nil
			},
			inventoryFn: func(
				_ context.Context,
				name string,
				actor actorpkg.Context,
			) (contract.ExtensionInventoryPayload, error) {
				if name != "kit" {
					t.Fatalf("InventoryScoped() name = %q, want kit", name)
				}
				inventoryActor = actor
				return inventory, nil
			},
		}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			Extensions: service,
			Profiles:   sessionProfileServiceStub{},
		})
		engine := gin.New()
		engine.GET("/extensions/:name/inventory", handlers.ExtensionInventory)
		engine.GET("/extensions/:name/preview", handlers.PreviewExtensionEnable)
		for _, testCase := range []struct {
			name string
			path string
			want any
		}{
			{
				name: "Should return the inventory payload",
				path: "/extensions/kit/inventory?profile=marketing",
				want: inventory,
			},
			{name: "Should return the enable preview payload", path: "/extensions/kit/preview", want: preview},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				response := performRequest(t, engine, http.MethodGet, testCase.path, nil)
				if response.Code != http.StatusOK {
					t.Fatalf("GET %s status = %d; body=%s", testCase.path, response.Code, response.Body.String())
				}
				got, err := json.Marshal(testCase.want)
				if err != nil {
					t.Fatalf("json.Marshal(want) error = %v", err)
				}
				if strings.TrimSpace(response.Body.String()) != string(got) {
					t.Fatalf("GET %s body = %s, want %s", testCase.path, response.Body.String(), got)
				}
			})
		}
		if inventoryActor.ReadScope.ProfileID != "profile-marketing" {
			t.Fatalf(
				"InventoryScoped() profile ID = %q, want profile-marketing",
				inventoryActor.ReadScope.ProfileID,
			)
		}
	})

	t.Run("Should forward digest consent and return only the enable action result", func(t *testing.T) {
		t.Parallel()

		want := contract.ExtensionEnableResult{
			Extension:         contract.ExtensionPayload{Name: "kit", Enabled: true, State: "running"},
			AutomationStarted: []string{"kit/daily"},
		}
		service := extensionServiceStub{enableFn: func(
			_ context.Context,
			name string,
			req contract.EnableExtensionRequest,
			actor actorpkg.Context,
		) (contract.ExtensionEnableResult, error) {
			if name != "kit" || !actor.Authority.Write {
				t.Fatalf("Enable() name=%q req=%#v actor=%#v", name, req, actor)
			}
			return want, nil
		}}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
		engine := gin.New()
		engine.POST("/extensions/:name/enable", handlers.EnableExtension)
		response := performRequest(
			t,
			engine,
			http.MethodPost,
			"/extensions/kit/enable",
			[]byte(`{}`),
		)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		var got contract.ExtensionEnableResult
		if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
			t.Fatalf("json.Unmarshal(enable) error = %v", err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("enable result = %#v, want %#v", got, want)
		}
		if strings.Contains(response.Body.String(), "bundles") ||
			strings.Contains(string(mustJSONMarshal(t, got.Extension)), "automation_started") {
			t.Fatalf("enable response leaked removed/status-only fields: %s", response.Body.String())
		}
	})

	t.Run("Should accept an empty enable body without Content-Length", func(t *testing.T) {
		t.Parallel()

		called := false
		service := extensionServiceStub{enableFn: func(
			_ context.Context,
			name string,
			req contract.EnableExtensionRequest,
			_ actorpkg.Context,
		) (contract.ExtensionEnableResult, error) {
			called = true
			if name != "kit" || req != (contract.EnableExtensionRequest{}) {
				t.Fatalf("Enable() name=%q req=%#v, want kit with empty request", name, req)
			}
			return contract.ExtensionEnableResult{Extension: contract.ExtensionPayload{Name: name, Enabled: true}}, nil
		}}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
		engine := gin.New()
		engine.POST("/extensions/:name/enable", handlers.EnableExtension)
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"/extensions/kit/enable",
			strings.NewReader(""),
		)
		request.ContentLength = -1
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		if !called {
			t.Fatal("Enable() was not called")
		}
	})
}

func TestExtensionOperationErrorPayloads(t *testing.T) {
	t.Parallel()

	// Invariant: the shared lifecycle decoder preserves structured input/source errors and 409/422 status.
	// Owner: extension HTTP boundary. Canonical suite: operation error payload tests.
	for _, tc := range []struct {
		name   string
		cause  error
		status int
		code   string
	}{
		{"runtime name taken", extensionmcp.ErrNameTaken, http.StatusUnprocessableEntity, "mcp_server_name_taken"},
		{"name conflict", &extensionpkg.ExtensionNameConflictError{Name: "example", SourceName: "team-catalog",
			InstalledOrigin: marketplacepkg.Origin{SourceRef: "https://example.com/catalog", EntryID: "team/example"}},
			http.StatusConflict, diagnosticcontract.CodeExtensionNameConflict},
		{"source changed", &extensionpkg.SourceChangedError{ListedDigest: strings.Repeat("a", 64), FetchedDigest: strings.Repeat("b", 64)}, http.StatusConflict, diagnosticcontract.CodeExtensionSourceChanged},
		{"inputs required", &extensionpkg.InputsRequiredError{MissingInputs: []string{"workspace"}, MissingEnv: []string{"TOKEN"},
			Digest: strings.Repeat("e", 64),
			InputDefinitions: []extensionpkg.ManifestInput{{ID: "workspace", Prompt: "Workspace", Type: "identifier", Required: true,
				Binding: marketplacepkg.InputBinding{Type: "url_query", Name: "workspace"}}}}, http.StatusUnprocessableEntity, diagnosticcontract.CodeExtensionInputsRequired},
		{"invalid input", &extensionpkg.InputValidationError{InputID: "workspace", Reason: "value must be a string"}, http.StatusUnprocessableEntity, diagnosticcontract.CodeExtensionInputInvalid},
		{"failed process start", errors.Join(
			&extensionpkg.ExtensionActivationError{Message: "example did not start: exit status 1"},
			errors.New("rollback at /private/registry"),
		), http.StatusUnprocessableEntity, diagnosticcontract.CodeExtensionActivationFailed},
	} {
		t.Run("Should report "+tc.name+" with structured details", func(t *testing.T) {
			t.Parallel()
			service := extensionServiceStub{
				installFn: func(context.Context, contract.InstallExtensionRequest, actorpkg.Context) (contract.ExtensionPayload, error) {
					return contract.ExtensionPayload{}, tc.cause
				},
			}
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{TransportName: "api-core", Extensions: service})
			engine := gin.New()
			engine.POST("/extensions", handlers.InstallExtension)
			response := performRequest(
				t,
				engine,
				http.MethodPost,
				"/extensions",
				[]byte(`{"source":"curated","ref":"compozy/example"}`),
			)
			if response.Code != tc.status {
				t.Fatalf("status = %d want %d body %s", response.Code, tc.status, response.Body.String())
			}
			var payload contract.ExtensionOperationErrorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Code != tc.code {
				t.Fatalf("code = %s want %s", payload.Code, tc.code)
			}
			switch tc.code {
			case diagnosticcontract.CodeExtensionNameConflict:
				if payload.InstalledOrigin == nil || payload.InstalledOrigin.Source != "team-catalog" ||
					payload.InstalledOrigin.SourceRef != "https://example.com/catalog" || payload.InstalledOrigin.EntryID != "team/example" {
					t.Fatalf("installed origin = %#v", payload.InstalledOrigin)
				}
			case diagnosticcontract.CodeExtensionSourceChanged:
				if payload.ListedDigest != strings.Repeat("a", 64) ||
					payload.FetchedDigest != strings.Repeat("b", 64) {
					t.Fatalf("source mismatch = %#v", payload)
				}
			case diagnosticcontract.CodeExtensionInputsRequired:
				if !reflect.DeepEqual(payload.Inputs, []string{"workspace"}) ||
					!reflect.DeepEqual(payload.MissingEnv, []string{"TOKEN"}) ||
					payload.FetchedDigest != strings.Repeat("e", 64) {
					t.Fatalf("required inputs = %#v", payload)
				}
				if len(payload.InputDefinitions) != 1 || payload.InputDefinitions[0].ID != "workspace" ||
					payload.InputDefinitions[0].Prompt != "Workspace" || payload.InputDefinitions[0].Type != "identifier" ||
					!payload.InputDefinitions[0].Required || payload.InputDefinitions[0].Binding.Name != "workspace" {
					t.Fatalf("candidate definitions = %#v", payload.InputDefinitions)
				}
			case diagnosticcontract.CodeExtensionInputInvalid:
				if payload.InputID != "workspace" {
					t.Fatalf("invalid input id = %s", payload.InputID)
				}
			case diagnosticcontract.CodeExtensionActivationFailed:
				if payload.Error != "example did not start: exit status 1" {
					t.Fatalf("error = %q, want only the cause of the failed start", payload.Error)
				}
			}
		})
	}

	t.Run("Should return sorted conflicting agent names", func(t *testing.T) {
		t.Parallel()

		service := extensionServiceStub{enableFn: func(
			context.Context,
			string,
			contract.EnableExtensionRequest,
			actorpkg.Context,
		) (contract.ExtensionEnableResult, error) {
			return contract.ExtensionEnableResult{}, &extensionpkg.AgentConflictError{
				Agents: []string{"writer", "coder"},
			}
		}}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
		engine := gin.New()
		engine.POST("/extensions/:name/enable", handlers.EnableExtension)
		response := performRequest(t, engine, http.MethodPost, "/extensions/kit/enable", nil)
		if response.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409; body=%s", response.Code, response.Body.String())
		}
		var payload contract.ExtensionOperationErrorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(error) error = %v", err)
		}
		if payload.Code != diagnosticcontract.CodeExtensionAgentConflict ||
			!reflect.DeepEqual(payload.Agents, []string{"coder", "writer"}) {
			t.Fatalf("agent conflict payload = %#v", payload)
		}
	})

	for _, testCase := range []struct {
		name string
		err  error
		code string
	}{
		{
			name: "Should map undeclared binding names",
			err: &extensionpkg.EnvBindingValidationError{
				EnvName: "SECRET_SENTINEL", Declared: []string{"TOKEN", "API_KEY"},
				Cause: extensionpkg.ErrExtensionEnvBindingUndeclared,
			},
			code: diagnosticcontract.CodeExtensionEnvBindingUndeclared,
		},
		{
			name: "Should map dangling Vault refs",
			err: &extensionpkg.EnvBindingValidationError{
				EnvName: "API_KEY", Cause: extensionpkg.ErrExtensionEnvBindingDangling,
			},
			code: diagnosticcontract.CodeExtensionEnvBindingDangling,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			service := extensionServiceStub{setSecretsFn: func(
				context.Context,
				string,
				contract.SetExtensionSecretsRequest,
				actorpkg.Context,
			) (contract.ExtensionSecretsPayload, error) {
				return contract.ExtensionSecretsPayload{}, testCase.err
			}}
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
			engine := gin.New()
			engine.PUT("/extensions/:name/secrets", handlers.SetExtensionSecrets)
			response := performRequest(
				t,
				engine,
				http.MethodPut,
				"/extensions/kit/secrets",
				[]byte(`{"bindings":[{"env_name":"API_KEY","value":"planted-secret-value"}]}`),
			)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body=%s", response.Code, response.Body.String())
			}
			var payload contract.ExtensionOperationErrorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatalf("json.Unmarshal(error) error = %v", err)
			}
			if payload.Code != testCase.code || payload.EnvName == "" ||
				strings.Contains(response.Body.String(), "planted-secret-value") {
				t.Fatalf("binding error payload = %#v body=%s", payload, response.Body.String())
			}
			if errors.Is(testCase.err, extensionpkg.ErrExtensionEnvBindingUndeclared) &&
				!reflect.DeepEqual(payload.DeclaredEnv, []string{"API_KEY", "TOKEN"}) {
				t.Fatalf("declared env = %#v, want sorted names", payload.DeclaredEnv)
			}
		})
	}
}

// Invariant: setup routes map domain refusals onto their stable codes and never echo values.
// Owner: core extension input handlers; suite: TestExtensionInputHandlers.
func TestExtensionInputHandlers(t *testing.T) {
	t.Parallel()
	t.Run("Should read input state with the scope selector [T-08]", func(t *testing.T) {
		t.Parallel()
		var gotScope string
		service := extensionServiceStub{inputsFn: func(
			_ context.Context, name, scope string, _ actorpkg.Context,
		) (contract.ExtensionInputsPayload, error) {
			gotScope = scope
			return contract.ExtensionInputsPayload{Extension: name, Missing: []string{"project"}}, nil
		}}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
		engine := gin.New()
		engine.GET("/extensions/:name/inputs", handlers.GetExtensionInputs)
		response := performRequest(t, engine, http.MethodGet, "/extensions/kit/inputs?scope=global", nil)
		if response.Code != http.StatusOK || gotScope != "global" ||
			!strings.Contains(response.Body.String(), `"missing":["project"]`) {
			t.Fatalf("status=%d scope=%q body=%s", response.Code, gotScope, response.Body.String())
		}
	})
	for _, testCase := range []struct {
		name   string
		err    error
		status int
		check  func(contract.ExtensionOperationErrorPayload) bool
	}{
		{
			name:   "Should refuse an agent overwrite with the listed input ids [T-10]",
			err:    &extensionpkg.InputOverwriteDeniedError{InputIDs: []string{"project"}},
			status: http.StatusForbidden,
			check: func(payload contract.ExtensionOperationErrorPayload) bool {
				return payload.Code == diagnosticcontract.CodeExtensionInputOverwriteDenied &&
					reflect.DeepEqual(payload.InputIDs, []string{"project"})
			},
		},
		{
			name:   "Should map an invalid value onto its input id",
			err:    &extensionpkg.InputValidationError{InputID: "project", Reason: "value must be a string"},
			status: http.StatusUnprocessableEntity,
			check: func(payload contract.ExtensionOperationErrorPayload) bool {
				return payload.Code == diagnosticcontract.CodeExtensionInputInvalid && payload.InputID == "project"
			},
		},
		{
			name:   "Should report an uninstalled extension as not found [T-08]",
			err:    &extensionpkg.ExtensionNotFoundError{Name: "kit"},
			status: http.StatusNotFound,
			check:  func(contract.ExtensionOperationErrorPayload) bool { return true },
		},
		{
			name: "Should list required invalid inputs in invalid",
			err: &extensionpkg.InputsRequiredError{
				MissingInputs: []string{"project"}, InvalidInputs: []string{"project"},
			},
			status: http.StatusUnprocessableEntity,
			check: func(payload contract.ExtensionOperationErrorPayload) bool {
				return payload.Code == diagnosticcontract.CodeExtensionInputsRequired &&
					reflect.DeepEqual(payload.Invalid, []string{"project"})
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			service := extensionServiceStub{setInputsFn: func(
				context.Context, string, string, contract.SetExtensionInputsRequest, actorpkg.Context,
			) (contract.ExtensionInputsPayload, error) {
				return contract.ExtensionInputsPayload{}, testCase.err
			}}
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
			engine := gin.New()
			engine.PUT("/extensions/:name/inputs", handlers.SetExtensionInputs)
			response := performRequest(t, engine, http.MethodPut, "/extensions/kit/inputs",
				[]byte(`{"inputs":{"project":{"value":"planted-input-value"}}}`))
			if response.Code != testCase.status {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, testCase.status, response.Body.String())
			}
			var payload contract.ExtensionOperationErrorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatalf("json.Unmarshal(error) error = %v", err)
			}
			if !testCase.check(payload) || strings.Contains(response.Body.String(), "planted-input-value") {
				t.Fatalf("payload = %#v body=%s", payload, response.Body.String())
			}
		})
	}
}

// Invariant: install and preview carry the experimental dependency fields, and dependency refusals map onto
// their codes naming the dependency and the dependencies already installed [T-16].
// Owner: core extension install handlers; suite: TestExtensionDependencyHandlers.
func TestExtensionDependencyHandlers(t *testing.T) {
	t.Parallel()
	t.Run("Should forward per-dependency consent and report installed dependencies", func(t *testing.T) {
		t.Parallel()
		var got contract.InstallExtensionRequest
		service := extensionServiceStub{installFn: func(
			_ context.Context, req contract.InstallExtensionRequest, _ actorpkg.Context,
		) (contract.ExtensionPayload, error) {
			got = req
			return contract.ExtensionPayload{
				Name:                         "acme-tool",
				InstallDependenciesInstalled: []string{"acme-core"},
			}, nil
		}}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
		engine := gin.New()
		engine.POST("/extensions", handlers.InstallExtension)
		expectedDigest := strings.Repeat("a", 64)
		request := fmt.Appendf(nil, `{"source":"curated","ref":"acme/tool","with_dependencies":true,`+
			`"dependencies":{"acme-core":{"allow_unverified":true,"expected_digest":%q}}}`,
			expectedDigest)
		response := performRequest(t, engine, http.MethodPost, "/extensions", request)
		if response.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body=%s", response.Code, response.Body.String())
		}
		want := map[string]contract.ExtensionDependencyConsent{
			"acme-core": {AllowUnverified: true, ExpectedDigest: expectedDigest},
		}
		if !got.WithDependencies || !reflect.DeepEqual(got.Dependencies, want) {
			t.Fatalf("forwarded request = %+v", got)
		}
		var payload contract.InstallExtensionResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(install) error = %v", err)
		}
		if !reflect.DeepEqual(payload.DependenciesInstalled, []string{"acme-core"}) {
			t.Fatalf("dependencies_installed = %v", payload.DependenciesInstalled)
		}
	})
	selection := registrypkg.NewAssetSelectionError([]string{"linux.tar.gz", "darwin.tar.gz"})
	dependencies := []contract.ExtensionDependencyPayload{{
		Name: "acme-core", Source: "curated", Ref: "acme/core", MinVersion: "0.4.0",
		RequiredBy: []string{"acme-tool"}, Depth: 1, State: "version_unmet", InstalledVersion: "0.3.0",
		RetryCommand: "compozy extension update acme-core",
	}}
	for _, testCase := range []struct {
		name   string
		err    error
		status int
		check  func(contract.ExtensionOperationErrorPayload) bool
	}{
		{
			name:   "Should list unmet dependencies and the update retry command",
			err:    &extensionpkg.DependenciesRequiredError{Dependencies: dependencies},
			status: http.StatusUnprocessableEntity,
			check: func(payload contract.ExtensionOperationErrorPayload) bool {
				return payload.Code == diagnosticcontract.CodeExtensionDependenciesRequired &&
					reflect.DeepEqual(payload.Dependencies, dependencies) &&
					payload.RetryCommand == "compozy extension update acme-core"
			},
		},
		{
			name: "Should describe an invalid graph with its reason, path and parents",
			err: &extensionpkg.DependencyGraphInvalidError{
				Reason: extensionpkg.DependencyGraphReasonConflictingSource, Path: []string{"acme-core"},
				Parents: []contract.ExtensionDependencyParentPayload{
					{Name: "acme-b", Source: "curated", Ref: "acme/core"},
					{Name: "acme-c", Source: "git", Ref: "https://example.test/core.git"},
				},
			},
			status: http.StatusUnprocessableEntity,
			check: func(payload contract.ExtensionOperationErrorPayload) bool {
				return payload.Code == diagnosticcontract.CodeExtensionDependencyGraphInvalid &&
					payload.Reason == "conflicting_source" &&
					reflect.DeepEqual(payload.Parents, []contract.ExtensionDependencyParentPayload{
						{Name: "acme-b", Source: "curated", Ref: "acme/core"},
						{Name: "acme-c", Source: "git", Ref: "https://example.test/core.git"},
					}) &&
					reflect.DeepEqual(payload.Path, []string{"acme-core"})
			},
		},
		{
			name: "Should name the dependency that lacks unverified consent",
			err: &extensionpkg.DependencyGateError{
				Dependency: "acme-core", Err: extensionpkg.NewExtensionChecksumUnverifiedError("acme-core", "git"),
			},
			status: http.StatusUnprocessableEntity,
			check: func(payload contract.ExtensionOperationErrorPayload) bool {
				return payload.Code == diagnosticcontract.CodeExtensionChecksumUnverified &&
					payload.Dependency == "acme-core"
			},
		},
		{
			name:   "Should show only the bounded archive selection error for the root package",
			err:    fmt.Errorf("internal release context: %w", selection),
			status: http.StatusUnprocessableEntity,
			check: func(payload contract.ExtensionOperationErrorPayload) bool {
				return payload.Error == selection.Error() && payload.Code == "" && payload.Dependency == "" &&
					len(payload.DependenciesInstalled) == 0
			},
		},
		{
			name: "Should retain dependency progress when archive selection fails",
			err: &extensionpkg.DependenciesInstalledError{Installed: []string{"acme-base"}, Err: &extensionpkg.DependencyGateError{
				Dependency: "acme-core", Err: fmt.Errorf("internal release context: %w", selection),
			}},
			status: http.StatusUnprocessableEntity,
			check: func(payload contract.ExtensionOperationErrorPayload) bool {
				return payload.Code == diagnosticcontract.CodeExtensionInstallFailed && payload.Error == selection.Error() &&
					payload.Dependency == "acme-core" &&
					reflect.DeepEqual(payload.DependenciesInstalled, []string{"acme-base"})
			},
		},
		{
			name: "Should report the conflicting dependency and the dependencies already installed",
			err: &extensionpkg.DependenciesInstalledError{Installed: []string{"acme-base"}, Err: &extensionpkg.DependencyGateError{
				Dependency: "acme-core", Err: extensionpkg.ErrExtensionExists,
			}},
			status: http.StatusConflict,
			check: func(payload contract.ExtensionOperationErrorPayload) bool {
				return payload.Code == diagnosticcontract.CodeExtensionExists &&
					payload.Dependency == "acme-core" &&
					reflect.DeepEqual(payload.DependenciesInstalled, []string{"acme-base"})
			},
		},
		{
			name: "Should keep extension_exists for a dependency whose installed package differs",
			err: &extensionpkg.DependencyGateError{
				Dependency: "acme-core", Err: fmt.Errorf("%w: acme-core 1.0.0 differs", extensionpkg.ErrExtensionExists),
			},
			status: http.StatusConflict,
			check: func(payload contract.ExtensionOperationErrorPayload) bool {
				return payload.Code == diagnosticcontract.CodeExtensionExists && payload.Dependency == "acme-core"
			},
		},
		{
			name: "Should keep the root agent conflict after dependencies were installed",
			err: &extensionpkg.DependenciesInstalledError{
				Installed: []string{"acme-core"}, Err: &extensionpkg.AgentConflictError{Agents: []string{"zed", "ada"}},
			},
			status: http.StatusConflict,
			check: func(payload contract.ExtensionOperationErrorPayload) bool {
				return payload.Code == diagnosticcontract.CodeExtensionAgentConflict && payload.Dependency == "" &&
					reflect.DeepEqual(payload.Agents, []string{"ada", "zed"}) &&
					reflect.DeepEqual(payload.DependenciesInstalled, []string{"acme-core"})
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			service := extensionServiceStub{installFn: func(
				context.Context, contract.InstallExtensionRequest, actorpkg.Context,
			) (contract.ExtensionPayload, error) {
				return contract.ExtensionPayload{}, testCase.err
			}}
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
			engine := gin.New()
			engine.POST("/extensions", handlers.InstallExtension)
			response := performRequest(t, engine, http.MethodPost, "/extensions",
				[]byte(`{"source":"curated","ref":"acme/tool","with_dependencies":true}`))
			if response.Code != testCase.status {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, testCase.status, response.Body.String())
			}
			var payload contract.ExtensionOperationErrorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatalf("json.Unmarshal(error) error = %v", err)
			}
			if !testCase.check(payload) {
				t.Fatalf("payload = %#v body=%s", payload, response.Body.String())
			}
		})
	}
}

// Dependency validation errors retain attribution and the relevant field or source location.
func TestExtensionDependencyValidationPayload(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the expected_digest issue and name the dependency", func(t *testing.T) {
		t.Parallel()
		service := extensionServiceStub{installFn: func(
			context.Context, contract.InstallExtensionRequest, actorpkg.Context,
		) (contract.ExtensionPayload, error) {
			return contract.ExtensionPayload{}, &extensionpkg.DependenciesInstalledError{
				Installed: []string{"acme-base"},
				Err: &extensionpkg.DependencyGateError{
					Dependency: "acme-core",
					Err: &extensionpkg.ManifestValidationError{
						Field: "expected_digest", Message: "a listed digest is required for marketplace plugins",
					},
				},
			}
		}}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
		engine := gin.New()
		engine.POST("/extensions", handlers.InstallExtension)
		response := performRequest(t, engine, http.MethodPost, "/extensions",
			[]byte(`{"source":"curated","ref":"acme/tool","with_dependencies":true}`))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", response.Code, response.Body.String())
		}
		var payload contract.ExtensionValidationErrorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(error) error = %v", err)
		}
		installed := payload.DependenciesInstalled
		if len(payload.Issues) != 1 || payload.Issues[0].Field != "expected_digest" ||
			payload.Dependency != "acme-core" || !reflect.DeepEqual(installed, []string{"acme-base"}) {
			t.Fatalf("payload = %#v body=%s", payload, response.Body.String())
		}
	})
	t.Run("Should report the dependency and column of a malformed manifest", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "extension.toml")
		content := []byte("\xef\xbb\xbf[extension]\nname = \"acme-core\"\nversion = \"1.0.0\"\n= \"oops\"\n")
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		_, decodeErr := extensionpkg.LoadManifest(dir)
		if decodeErr == nil {
			t.Fatal("LoadManifest accepted the malformed fixture")
		}
		service := extensionServiceStub{installFn: func(
			context.Context, contract.InstallExtensionRequest, actorpkg.Context,
		) (contract.ExtensionPayload, error) {
			return contract.ExtensionPayload{}, &extensionpkg.DependenciesInstalledError{
				Installed: []string{"acme-base"},
				Err:       &extensionpkg.DependencyGateError{Dependency: "acme-core", Err: decodeErr},
			}
		}}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
		engine := gin.New()
		engine.POST("/extensions", handlers.InstallExtension)
		response := performRequest(t, engine, http.MethodPost, "/extensions",
			[]byte(`{"source":"curated","ref":"acme/tool","with_dependencies":true}`))
		if response.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422; body=%s", response.Code, response.Body.String())
		}
		var payload contract.ExtensionValidationErrorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal(error) error = %v", err)
		}
		if !strings.Contains(payload.Error, `dependency "acme-core": extension: decode manifest "extension.toml"`) ||
			!strings.Contains(payload.Error, "dependencies installed: acme-base") ||
			payload.Dependency != "acme-core" || !reflect.DeepEqual(payload.DependenciesInstalled, []string{"acme-base"}) {
			t.Fatalf("payload = %#v, want dependency and partial-install context", payload)
		}
		if len(payload.Issues) != 1 || payload.Issues[0].Path != "extension.toml" ||
			payload.Issues[0].Line != 4 || payload.Issues[0].Column != 1 {
			t.Fatalf("issues = %#v, want extension.toml line 4 column 1", payload.Issues)
		}
	})
}

func mustJSONMarshal(t *testing.T, value any) []byte {
	t.Helper()

	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	return encoded
}

func TestDevelopmentExtensionHandlersBindTrustedWorkspace(t *testing.T) {
	t.Parallel()

	trustedActor, err := actorpkg.DeriveAgentSessionContext("session-a", "workspace-a")
	if err != nil {
		t.Fatalf("DeriveAgentSessionActorContext() error = %v", err)
	}

	for _, testCase := range []struct {
		name       string
		method     string
		path       string
		body       []byte
		configure  func(*extensionServiceStub, func(actorpkg.Context))
		wantStatus int
	}{
		{
			name:       "Should ignore a forged workspace in the dev body",
			method:     http.MethodPost,
			path:       "/extensions/dev",
			body:       []byte(`{"origin_path":"/workspace/a/ext","generation_hash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","workspace_id":"workspace-b"}`),
			wantStatus: http.StatusCreated,
			configure: func(service *extensionServiceStub, record func(actorpkg.Context)) {
				service.devFn = func(
					_ context.Context,
					_ contract.DevLinkExtensionRequest,
					actor actorpkg.Context,
				) (contract.ExtensionPayload, error) {
					record(actor)
					return contract.ExtensionPayload{Name: "bound"}, nil
				}
			},
		},
		{
			name:       "Should ignore a forged workspace in the reload body",
			method:     http.MethodPost,
			path:       "/extensions/bound/reload",
			body:       []byte(`{"generation_hash":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","workspace_id":"workspace-b"}`),
			wantStatus: http.StatusOK,
			configure: func(service *extensionServiceStub, record func(actorpkg.Context)) {
				service.reloadDevFn = func(
					_ context.Context,
					_ string,
					_ contract.ReloadExtensionRequest,
					actor actorpkg.Context,
				) (contract.ExtensionPayload, error) {
					record(actor)
					return contract.ExtensionPayload{Name: "bound"}, nil
				}
			},
		},
		{
			name:       "Should ignore a forged workspace query for agent logs",
			method:     http.MethodGet,
			path:       "/extensions/bound/logs?workspace=workspace-b",
			wantStatus: http.StatusOK,
			configure: func(service *extensionServiceStub, record func(actorpkg.Context)) {
				service.logsFn = func(
					_ context.Context,
					_ string,
					_ int64,
					_ string,
					actor actorpkg.Context,
				) (contract.ExtensionLogsResponse, error) {
					record(actor)
					return contract.ExtensionLogsResponse{Logs: []contract.ExtensionLogPayload{}, StreamEpoch: "epoch-a"}, nil
				}
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			var recorded actorpkg.Context
			service := extensionServiceStub{}
			testCase.configure(&service, func(actor actorpkg.Context) { recorded = actor })
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
				TransportName: "http",
				Extensions:    service,
				ActorContextResolver: func(_ *gin.Context, _ string) (actorpkg.Context, error) {
					return trustedActor, nil
				},
			})
			engine := gin.New()
			engine.POST("/extensions/dev", handlers.DevExtension)
			engine.POST("/extensions/:name/reload", handlers.ReloadDevExtension)
			engine.GET("/extensions/:name/logs", handlers.ExtensionLogs)

			response := performRequest(t, engine, testCase.method, testCase.path, testCase.body)
			if response.Code != testCase.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, testCase.wantStatus, response.Body.String())
			}
			if recorded.Scope.WorkspaceID != "workspace-a" || recorded.Scope.Operator {
				t.Fatalf("recorded actor scope = %#v, want trusted agent workspace A", recorded.Scope)
			}
		})
	}

	for _, testCase := range []struct {
		name       string
		method     string
		path       string
		body       []byte
		wantStatus int
		configure  func(*extensionServiceStub, *bool)
	}{
		{
			name:       "Should reject agent dev links when the trusted session has no workspace",
			method:     http.MethodPost,
			path:       "/extensions/dev",
			body:       []byte(`{"origin_path":"/workspace/a/ext","generation_hash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`),
			wantStatus: http.StatusBadRequest,
			configure: func(service *extensionServiceStub, called *bool) {
				service.devFn = func(
					_ context.Context,
					_ contract.DevLinkExtensionRequest,
					_ actorpkg.Context,
				) (contract.ExtensionPayload, error) {
					*called = true
					return contract.ExtensionPayload{Name: "bound"}, nil
				}
			},
		},
		{
			name:       "Should reject agent reloads when the trusted session has no workspace",
			method:     http.MethodPost,
			path:       "/extensions/bound/reload",
			body:       []byte(`{"generation_hash":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}`),
			wantStatus: http.StatusBadRequest,
			configure: func(service *extensionServiceStub, called *bool) {
				service.reloadDevFn = func(
					_ context.Context,
					_ string,
					_ contract.ReloadExtensionRequest,
					_ actorpkg.Context,
				) (contract.ExtensionPayload, error) {
					*called = true
					return contract.ExtensionPayload{Name: "bound"}, nil
				}
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			called := false
			service := extensionServiceStub{}
			testCase.configure(&service, &called)
			sessions := &testutil.StubSessionManager{
				StatusFn: func(_ context.Context, id string) (*sessionpkg.Info, error) {
					return &sessionpkg.Info{
						ID: id, ProfileID: store.DefaultProfileID, AgentName: "coder", State: sessionpkg.StateActive,
					}, nil
				},
			}
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
				TransportName: "http",
				Extensions:    service,
				Sessions:      sessions,
			})
			engine := gin.New()
			engine.POST("/extensions/dev", handlers.DevExtension)
			engine.POST("/extensions/:name/reload", handlers.ReloadDevExtension)

			response := testutil.PerformRequestWithHeaders(
				t,
				engine,
				testCase.method,
				testCase.path,
				testCase.body,
				map[string]string{
					agentidentity.HeaderSessionID: "session-without-workspace",
					agentidentity.HeaderAgent:     "coder",
				},
			)
			if response.Code != testCase.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, testCase.wantStatus, response.Body.String())
			}
			if called {
				t.Fatal("extension dev service called without a trusted workspace")
			}
			if !strings.Contains(response.Body.String(), "workspace_id is required") {
				t.Fatalf("body = %s, want trusted workspace validation", response.Body.String())
			}
		})
	}
}

func TestExtensionHandlersHaveHTTPUDSParity(t *testing.T) {
	t.Parallel()
	// Invariant: the shared update decoder preserves selectors and typed inputs.
	// Owner: shared update boundary; canonical suite: TestExtensionHandlersHaveHTTPUDSParity.
	t.Run("Should forward scoped updates", func(t *testing.T) {
		t.Parallel()
		assertScope := func(scope, workspaceID, profile string) {
			t.Helper()
			if scope != "workspace" || workspaceID != "ws-install" || profile != "marketing" {
				t.Fatalf("update scope = %s/%s/%s", scope, workspaceID, profile)
			}
		}
		service := extensionServiceStub{
			updateFn: func(_ context.Context, name string, req contract.UpdateExtensionRequest, _ actorpkg.Context) (contract.ManagedExtensionUpdatePayload, error) {
				assertScope(req.Scope, req.WorkspaceID, req.Profile)
				if string(req.Inputs["team"].Value) != `"updated-team"` {
					t.Fatal("update lost typed input")
				}
				return contract.ManagedExtensionUpdatePayload{
					Name:   name,
					Status: extensionpkg.MarketplaceUpdateStatusUpdated,
				}, nil
			},
			updateBatchFn: func(_ context.Context, req contract.UpdateExtensionsRequest, _ actorpkg.Context) ([]contract.ManagedExtensionUpdatePayload, error) {
				assertScope(req.Scope, req.WorkspaceID, req.Profile)
				if len(req.Names) != 1 || string(req.Inputs["team"].Value) != `"updated-team"` {
					t.Fatal("batch lost selected input")
				}
				return []contract.ManagedExtensionUpdatePayload{
					{Name: req.Names[0], Status: extensionpkg.MarketplaceUpdateStatusUpdated},
				}, nil
			},
		}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{TransportName: "api-core", Extensions: service})
		engine := gin.New()
		engine.POST("/extensions/update", handlers.UpdateExtensions)
		engine.PUT("/extensions/:name", handlers.UpdateExtension)
		for _, route := range []string{"/extensions/tool-ext", "/extensions/update"} {
			body := []byte(
				`{"names":["tool-ext"],"scope":"workspace","workspace_id":"ws-install","profile":"marketing","inputs":{"team":{"value":"updated-team"}}}`,
			)
			method := http.MethodPost
			if route == "/extensions/tool-ext" {
				method = http.MethodPut
			}
			response := performRequest(t, engine, method, route, body)
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"updated"`) {
				t.Fatalf("update response = %d, %s", response.Code, response.Body.String())
			}
		}
	})

	// Invariant: the shared install decoder preserves scoped selectors and typed inputs.
	// Owner: shared request boundary; canonical suite: TestExtensionHandlersHaveHTTPUDSParity.
	t.Run("Should forward scoped install and preview", func(t *testing.T) {
		t.Parallel()
		assertRequest := func(request contract.InstallExtensionRequest) {
			t.Helper()
			if request.Scope != "workspace" || request.WorkspaceID != "ws-install" ||
				request.Profile != "marketing" ||
				string(request.Inputs["team"].Value) != `"selected-team"` {
				t.Fatalf("scoped install request = %#v", request)
			}
		}
		service := extensionServiceStub{
			installFn: func(_ context.Context, req contract.InstallExtensionRequest, _ actorpkg.Context) (contract.ExtensionPayload, error) {
				assertRequest(req)
				return contract.ExtensionPayload{
					Name:        "scoped-package",
					Profile:     req.Profile,
					WorkspaceID: req.WorkspaceID,
				}, nil
			},
			previewInstallFn: func(_ context.Context, req contract.InstallExtensionRequest, _ actorpkg.Context) (contract.ExtensionInstallPreviewPayload, error) {
				assertRequest(req)
				return contract.ExtensionInstallPreviewPayload{Name: "scoped-package"}, nil
			},
		}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{TransportName: "api-core", Extensions: service})
		engine := gin.New()
		engine.POST("/extensions", handlers.InstallExtension)
		engine.POST("/extensions/preview-install", handlers.PreviewExtensionInstall)
		body := []byte(
			`{"source":"curated","ref":"compozy/scoped-package","scope":"workspace","workspace_id":"ws-install","profile":"marketing","inputs":{"team":{"value":"selected-team"}}}`,
		)
		for _, route := range []string{"/extensions", "/extensions/preview-install"} {
			response := performRequest(t, engine, http.MethodPost, route, body)
			wantStatus := http.StatusOK
			if route == "/extensions" {
				wantStatus = http.StatusCreated
			}
			if response.Code != wantStatus {
				t.Fatalf("status = %d, want %d: %s", response.Code, wantStatus, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), `"name":"scoped-package"`) {
				t.Fatalf("response = %s", response.Body.String())
			}
		}
	})

	const (
		apiWorkspaceRootCanary = "/private/API-WORKSPACE-ROOT-CANARY"
		apiOriginCanary        = apiWorkspaceRootCanary + "/API-ORIGIN-CANARY"
		apiRawCauseCanary      = "API-RAW-BOOT-CAUSE-CANARY"
	)
	safeBootFailure := extensionpkg.DescribeExtension(&extensionpkg.Extension{
		Info: extensionpkg.ExtensionInfo{
			Name: "boot-failure", Source: extensionpkg.SourceWorkspace, Enabled: true,
		},
		Status: extensionpkg.ExtensionStatus{
			Name: "boot-failure", WorkspaceID: "workspace-a",
			LastError: apiRawCauseCanary + " at " + apiOriginCanary, FailureCode: "missing_origin",
		},
		DevLink: &extensionpkg.DevLink{
			ExtensionName: "boot-failure", WorkspaceID: "workspace-a", OriginPath: apiOriginCanary,
		},
	}, true, time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC))

	actor, err := actorpkg.DeriveHumanContextForWorkspace(
		"operator",
		"workspace-a",
		actorpkg.OriginKindCLI,
		"extension parity",
	)
	if err != nil {
		t.Fatalf("DeriveHumanActorContextForWorkspace() error = %v", err)
	}
	minimum, maximum := float64(1), float64(10)
	service := extensionServiceStub{
		listFn: func(context.Context) ([]contract.ExtensionPayload, error) {
			return []contract.ExtensionPayload{safeBootFailure}, nil
		},
		searchFn: func(
			_ context.Context,
			req contract.ExtensionSearchRequest,
		) (contract.ExtensionSearchResponse, error) {
			return contract.ExtensionSearchResponse{
				Items: []contract.ExtensionSearchItem{{
					Slug: "acme/parity", Name: req.Query, Source: "github", Tier: "unverified",
				}},
			}, nil
		},
		updateBatchFn: func(
			_ context.Context,
			_ contract.UpdateExtensionsRequest,
			_ actorpkg.Context,
		) ([]contract.ManagedExtensionUpdatePayload, error) {
			return []contract.ManagedExtensionUpdatePayload{
				{Name: "a-good", Status: extensionpkg.MarketplaceUpdateStatusUpdated},
				{
					Name: "z-bad", Status: extensionpkg.MarketplaceUpdateStatusFailed,
					Error: &contract.DiagnosticItem{Code: diagnosticcontract.CodeExtensionUpdateFailed},
				},
			}, &extensionpkg.MarketplaceUpdateBatchError{FailedName: "z-bad", Cause: errors.New("upstream failure")}
		},
		devFn: func(
			_ context.Context,
			req contract.DevLinkExtensionRequest,
			actor actorpkg.Context,
		) (contract.ExtensionPayload, error) {
			return contract.ExtensionPayload{
				Name: "parity", WorkspaceID: actor.Scope.WorkspaceID,
				OriginPath: req.OriginPath, GenerationHash: req.GenerationHash, Dev: true,
			}, nil
		},
		reloadDevFn: func(
			_ context.Context,
			name string,
			req contract.ReloadExtensionRequest,
			actor actorpkg.Context,
		) (contract.ExtensionPayload, error) {
			return contract.ExtensionPayload{
				Name: name, WorkspaceID: actor.Scope.WorkspaceID,
				GenerationHash: req.GenerationHash, Dev: true,
			}, nil
		},
		logsFn: func(
			_ context.Context,
			_ string,
			_ int64,
			_ string,
			_ actorpkg.Context,
		) (contract.ExtensionLogsResponse, error) {
			return contract.ExtensionLogsResponse{StreamEpoch: "epoch-a", Logs: []contract.ExtensionLogPayload{{
				Sequence:    1,
				Timestamp:   time.Date(2026, 7, 28, 13, 0, 0, 0, time.UTC),
				Message:     "ready",
				StreamEpoch: "epoch-a",
			}}}, nil
		},
		commandsScopedFn: func(
			_ context.Context,
			filter string,
			actor actorpkg.Context,
		) (contract.ExtensionCommandsResponse, error) {
			if filter != "parity" || actor.Scope.WorkspaceID != "workspace-a" {
				return contract.ExtensionCommandsResponse{}, fmt.Errorf(
					"unexpected command scope filter=%q workspace=%q",
					filter,
					actor.Scope.WorkspaceID,
				)
			}
			return contract.ExtensionCommandsResponse{
				Commands: []contract.ExtensionCommandPayload{{
					Extension: "parity", Verb: "review/fetch", ToolID: "ext__parity__review_fetch",
					Summary: "Fetch review", RiskClass: toolspkg.RiskMutating, ApprovalRequired: true,
					Flags: []toolspkg.CommandFlag{{
						Name: "round", Field: "round", Type: toolspkg.CommandFlagInteger,
						Required: true, Enum: []string{"1", "2"}, Default: json.RawMessage(`1`),
						Minimum: &minimum, Maximum: &maximum,
					}},
				}},
				Groups: []contract.ExtensionCommandGroupPayload{{
					Extension: "parity", Path: "review", Summary: "Review commands",
				}},
			}, nil
		},
		inventoryFn: func(
			_ context.Context,
			name string,
			_ actorpkg.Context,
		) (contract.ExtensionInventoryPayload, error) {
			return contract.ExtensionInventoryPayload{
				Extension: name,
				Items:     []contract.ExtensionKitItemPayload{{Kind: "agent", Name: "writer", Live: true}},
			}, nil
		},
		previewFn: func(_ context.Context, name string) (contract.ExtensionEnablePreviewPayload, error) {
			return contract.ExtensionEnablePreviewPayload{
				Extension: name, AutomationStarting: []string{name + "/daily"},
			}, nil
		},
		listSecretsFn: func(
			_ context.Context,
			_ string,
			_ actorpkg.Context,
		) (contract.ExtensionSecretsPayload, error) {
			return contract.ExtensionSecretsPayload{DeclaredEnv: []string{"API_KEY"}}, nil
		},
		setSecretsFn: func(
			_ context.Context,
			_ string,
			_ contract.SetExtensionSecretsRequest,
			_ actorpkg.Context,
		) (contract.ExtensionSecretsPayload, error) {
			return contract.ExtensionSecretsPayload{
				DeclaredEnv: []string{"API_KEY"}, BoundEnvKeys: []string{"API_KEY"},
			}, nil
		},
	}
	for _, request := range []struct {
		method string
		path   string
		body   []byte
	}{
		{
			method: http.MethodPost,
			path:   "/extensions/dev",
			body: []byte(
				`{"origin_path":"/workspace/a/parity","generation_hash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`,
			),
		},
		{
			method: http.MethodPost,
			path:   "/extensions/parity/reload",
			body: []byte(
				`{"generation_hash":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}`,
			),
		},
		{method: http.MethodGet, path: "/extensions/parity/logs"},
		{method: http.MethodGet, path: "/extensions/search?q=parity&sources=github&limit=1"},
		{method: http.MethodGet, path: "/extensions"},
		{method: http.MethodGet, path: "/extensions/commands?extension=parity&workspace=workspace-a"},
		{method: http.MethodPost, path: "/extensions/update", body: []byte(`{"all":true}`)},
		{method: http.MethodGet, path: "/extensions/parity/inventory"},
		{method: http.MethodGet, path: "/extensions/parity/preview"},
		{method: http.MethodGet, path: "/extensions/parity/secrets"},
		{
			method: http.MethodPut,
			path:   "/extensions/parity/secrets",
			body:   []byte(`{"bindings":[{"env_name":"API_KEY","value":"transport-secret"}]}`),
		},
		{method: http.MethodDelete, path: "/extensions/parity/secrets/API_KEY"},
	} {
		t.Run("Should return identical payloads for "+request.method+" "+request.path, func(t *testing.T) {
			t.Parallel()

			responses := make(map[string]struct {
				status int
				body   string
			})
			for _, transport := range []string{"http", "uds"} {
				handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
					TransportName: transport,
					Extensions:    service,
					ActorContextResolver: func(_ *gin.Context, _ string) (actorpkg.Context, error) {
						return actor, nil
					},
				})
				engine := gin.New()
				engine.POST("/extensions/dev", handlers.DevExtension)
				engine.POST("/extensions/:name/reload", handlers.ReloadDevExtension)
				engine.POST("/extensions/update", handlers.UpdateExtensions)
				engine.GET("/extensions", handlers.ListExtensions)
				engine.GET("/extensions/:name/logs", handlers.ExtensionLogs)
				engine.GET("/extensions/search", handlers.SearchExtensions)
				engine.GET("/extensions/commands", handlers.ExtensionCommands)
				engine.GET("/extensions/:name/inventory", handlers.ExtensionInventory)
				engine.GET("/extensions/:name/preview", handlers.PreviewExtensionEnable)
				engine.GET("/extensions/:name/secrets", handlers.ListExtensionSecrets)
				engine.PUT("/extensions/:name/secrets", handlers.SetExtensionSecrets)
				engine.DELETE("/extensions/:name/secrets/:env_name", handlers.DeleteExtensionSecret)
				response := performRequest(t, engine, request.method, request.path, request.body)
				responses[transport] = struct {
					status int
					body   string
				}{status: response.Code, body: response.Body.String()}
			}
			if !reflect.DeepEqual(responses["http"], responses["uds"]) {
				t.Fatalf("transport responses differ: %#v", responses)
			}
			if request.path == "/extensions" {
				body := responses["http"].body
				for _, forbidden := range []string{apiWorkspaceRootCanary, apiOriginCanary, apiRawCauseCanary} {
					if strings.Contains(body, forbidden) {
						t.Fatalf("extension inventory body leaked %q: %s", forbidden, body)
					}
				}
				if strings.Contains(body, `"origin_path"`) ||
					!strings.Contains(body, `"failure_code":"missing_origin"`) ||
					!strings.Contains(body, `"last_error":"extension development origin is unavailable"`) {
					t.Fatalf("extension inventory body = %s, want safe boot-failure projection", body)
				}
			}
			if strings.Contains(request.path, "/extensions/commands") {
				var payload contract.ExtensionCommandsResponse
				if err := json.Unmarshal([]byte(responses["http"].body), &payload); err != nil {
					t.Fatalf("json.Unmarshal(commands) error = %v", err)
				}
				if len(payload.Commands) != 1 || len(payload.Groups) != 1 {
					t.Fatalf("commands payload = %#v", payload)
				}
				flag := payload.Commands[0].Flags[0]
				if flag.Type != toolspkg.CommandFlagInteger || !flag.Required || flag.Nullable ||
					len(flag.Enum) != 2 || string(flag.Default) != "1" || flag.Minimum == nil || flag.Maximum == nil ||
					!payload.Commands[0].ApprovalRequired {
					t.Fatalf("command flag contract = %#v; command=%#v", flag, payload.Commands[0])
				}
			}
		})
	}
}

func TestListExtensionsErrorResponses(t *testing.T) {
	t.Parallel()

	t.Run("Should return service unavailable when the extension service is not configured", func(t *testing.T) {
		t.Parallel()

		homePaths := testutil.NewTestHomePaths(t)
		cfg := testConfigForTest(homePaths)
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName: "api-core-test",
			HomePaths:     homePaths,
			Config:        cfg,
			Logger:        testutil.DiscardLogger(),
			StartedAt:     time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC),
			Now: func() time.Time {
				return time.Date(2026, 4, 3, 12, 0, 1, 0, time.UTC)
			},
			HTTPPort: cfg.HTTP.Port,
		})

		engine := gin.New()
		engine.Use(gin.Recovery())
		engine.GET("/extensions", handlers.ListExtensions)

		response := performRequest(t, engine, http.MethodGet, "/extensions", nil)
		if response.Code != http.StatusServiceUnavailable {
			t.Fatalf(
				"status = %d, want %d; body=%s",
				response.Code,
				http.StatusServiceUnavailable,
				response.Body.String(),
			)
		}
		if !strings.Contains(response.Body.String(), "extension service is not configured") {
			t.Fatalf("body = %s, want unavailable diagnostic", response.Body.String())
		}
	})

	t.Run("Should mask internal extension errors when handler masking is enabled", func(t *testing.T) {
		// not parallel: gin.SetMode mutates process-global state.
		gin.SetMode(gin.TestMode)

		homePaths := testutil.NewTestHomePaths(t)
		cfg := testConfigForTest(homePaths)
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName:      "api-core-test",
			MaskInternalErrors: true,
			Extensions: extensionServiceStub{
				listFn: func(context.Context) ([]contract.ExtensionPayload, error) {
					return nil, errors.New("extension registry token=super-secret failed")
				},
			},
			HomePaths: homePaths,
			Config:    cfg,
			Logger:    testutil.DiscardLogger(),
			StartedAt: time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC),
			Now: func() time.Time {
				return time.Date(2026, 4, 3, 12, 0, 1, 0, time.UTC)
			},
			HTTPPort: cfg.HTTP.Port,
		})

		engine := gin.New()
		engine.Use(gin.Recovery())
		engine.GET("/extensions", handlers.ListExtensions)

		response := performRequest(t, engine, http.MethodGet, "/extensions", nil)
		if response.Code != http.StatusInternalServerError {
			t.Fatalf(
				"status = %d, want %d; body=%s",
				response.Code,
				http.StatusInternalServerError,
				response.Body.String(),
			)
		}
		if strings.Contains(response.Body.String(), "super-secret") {
			t.Fatalf("response body leaked internal error detail: %s", response.Body.String())
		}
	})
}

func TestInstallExtensionReturnsDiagnosticsOverHTTP(t *testing.T) {
	t.Parallel()
	t.Run("Should return the side-load policy diagnostic over HTTP", func(t *testing.T) {
		t.Parallel()

		homePaths := testutil.NewTestHomePaths(t)
		cfg := testConfigForTest(homePaths)
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName: "http",
			Extensions: extensionServiceStub{installFn: func(
				context.Context,
				contract.InstallExtensionRequest,
				actorpkg.Context,
			) (contract.ExtensionPayload, error) {
				return contract.ExtensionPayload{}, extensionpkg.ValidateUnverifiedSideLoad(
					"acme/blocked", "local", false, true,
				)
			}},
			HomePaths: homePaths,
			Config:    cfg,
			Logger:    testutil.DiscardLogger(),
		})
		engine := gin.New()
		engine.POST("/extensions", handlers.InstallExtension)

		response := performRequest(
			t,
			engine,
			http.MethodPost,
			"/extensions",
			[]byte(`{"source":"local_path","ref":"/tmp/blocked","allow_unverified":true}`),
		)
		if response.Code != http.StatusUnprocessableEntity {
			t.Fatalf(
				"status = %d, want %d; body=%s",
				response.Code,
				http.StatusUnprocessableEntity,
				response.Body.String(),
			)
		}
		for _, want := range []string{
			contract.CodeExtensionUnverifiedPolicyBlocked,
			"Settings › Extensions",
			"extensions.trust.allow_unverified",
		} {
			if !strings.Contains(response.Body.String(), want) {
				t.Fatalf("body = %q, want %q", response.Body.String(), want)
			}
		}
	})

	for _, testCase := range []struct {
		name        string
		installErr  error
		wantCode    string
		wantMessage string
	}{
		{
			name:        "Should return the missing Git dependency diagnostic over HTTP",
			installErr:  registrygit.ErrGitUnavailable,
			wantCode:    diagnosticcontract.CodeExtensionGitUnavailable,
			wantMessage: "Install Git",
		},
		{
			name:        "Should return the unsupported Git version diagnostic over HTTP",
			installErr:  registrygit.ErrGitVersionUnsupported,
			wantCode:    diagnosticcontract.CodeExtensionGitVersionUnsupported,
			wantMessage: "Git 2.37 or newer",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			homePaths := testutil.NewTestHomePaths(t)
			cfg := testConfigForTest(homePaths)
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
				TransportName: "http",
				Extensions: extensionServiceStub{installFn: func(
					context.Context,
					contract.InstallExtensionRequest,
					actorpkg.Context,
				) (contract.ExtensionPayload, error) {
					return contract.ExtensionPayload{}, fmt.Errorf("install extension: %w", testCase.installErr)
				}},
				HomePaths: homePaths,
				Config:    cfg,
				Logger:    testutil.DiscardLogger(),
			})
			engine := gin.New()
			engine.POST("/extensions", handlers.InstallExtension)

			response := performRequest(
				t,
				engine,
				http.MethodPost,
				"/extensions",
				[]byte(`{"source":"git","ref":"https://github.com/acme/example.git"}`),
			)
			if response.Code != http.StatusServiceUnavailable {
				t.Fatalf(
					"status = %d, want %d; body=%s",
					response.Code,
					http.StatusServiceUnavailable,
					response.Body.String(),
				)
			}
			var payload contract.ErrorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatalf("json.Unmarshal(response) error = %v", err)
			}
			if payload.Diagnostic == nil ||
				payload.Diagnostic.Code != testCase.wantCode ||
				payload.Diagnostic.SuggestedCommand != "git --version" ||
				!strings.Contains(payload.Diagnostic.Message, testCase.wantMessage) {
				t.Fatalf("diagnostic = %#v, want registered Git recovery diagnostic", payload.Diagnostic)
			}
		})
	}
}

func TestInstallExtensionEnableOutcome(t *testing.T) {
	t.Parallel()
	for _, failEnable := range []bool{false, true} {
		name := "Should return enabled extension with created status"
		if failEnable {
			name = "Should return enable error with created status"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			service := extensionServiceStub{
				installFn: func(_ context.Context, request contract.InstallExtensionRequest, _ actorpkg.Context) (contract.ExtensionPayload, error) {
					if !request.Enable {
						t.Fatal("enable was not forwarded")
					}
					item := contract.ExtensionPayload{Name: "added", Enabled: !failEnable}
					if failEnable {
						item.InstallEnableError = &contract.ExtensionEnableError{
							Error: "couldn't turn on added",
							Code:  "extension_enable_failed",
						}
					}
					return item, nil
				},
			}
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Extensions: service})
			engine := gin.New()
			engine.POST("/extensions", handlers.InstallExtension)
			response := performRequest(
				t,
				engine,
				http.MethodPost,
				"/extensions",
				[]byte(`{"source":"local_path","ref":"/tmp/added","enable":true}`),
			)
			var payload contract.InstallExtensionResponse
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if response.Code != http.StatusCreated || payload.Extension.Enabled == failEnable ||
				(payload.EnableError != nil) != failEnable {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}
}
