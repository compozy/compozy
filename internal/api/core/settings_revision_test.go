package core_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/testutil"
	compozyconfig "github.com/compozy/compozy/internal/config"
	settingspkg "github.com/compozy/compozy/internal/settings"
)

// Invariant: HTTP settings endpoints expose section revision on GET, forward expected_revision on
// PATCH, return structured 409 settings_stale conflicts, and warn when expected_revision is omitted.
func TestSettingsSectionRevisionHTTPContract(t *testing.T) {
	t.Parallel()

	t.Run("Should return revision on GET and 409 settings_stale on mismatch", func(t *testing.T) {
		t.Parallel()
		svc := &stubSettingsService{
			GetSectionFn: func(_ context.Context, req settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
				return settingspkg.SectionEnvelope{
					Section:         req.Section,
					Scope:           settingspkg.ScopeUser,
					Revision:        "sha256:rev-current",
					AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser},
					Automation: &settingspkg.AutomationSection{
						Config: settingspkg.AutomationSettings{
							Enabled:           true,
							Timezone:          "UTC",
							TimezoneInherited: true,
							MaxConcurrentJobs: 4,
						},
					},
				}, nil
			},
			ApplySectionFn: func(_ context.Context, req settingspkg.SectionUpdateRequest) (settingspkg.ApplyResult, error) {
				if req.ExpectedRevision == "sha256:rev-stale" {
					return settingspkg.ApplyResult{}, &settingspkg.StaleRevisionError{
						Section:          req.Section,
						ExpectedRevision: req.ExpectedRevision,
						CurrentRevision:  "sha256:rev-current",
					}
				}
				return settingspkg.ApplyResult{
					Section:  req.Section,
					Scope:    settingspkg.ScopeUser,
					Revision: "sha256:rev-next",
					Applied:  true,
				}, nil
			},
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.Settings = svc
		fixture.Engine.GET("/api/settings/automation", fixture.Handlers.GetSettingsAutomation)
		fixture.Engine.PATCH("/api/settings/automation", fixture.Handlers.UpdateSettingsAutomation)

		getResp := performRequest(t, fixture.Engine, http.MethodGet, "/api/settings/automation", nil)
		if getResp.Code != http.StatusOK {
			t.Fatalf("GET status = %d, want 200", getResp.Code)
		}
		var section contract.SettingsAutomationResponse
		decodeJSON(t, getResp.Body.Bytes(), &section)
		if section.Revision != "sha256:rev-current" {
			t.Fatalf("GET revision = %q, want sha256:rev-current", section.Revision)
		}

		// Stale update must return 409 with code=settings_stale and current_revision.
		staleResp := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/automation",
			mustJSON(t, map[string]any{
				"expected_revision": "sha256:rev-stale",
				"config": map[string]any{
					"enabled":             true,
					"timezone":            "UTC",
					"timezone_inherited":  true,
					"max_concurrent_jobs": 6,
					"default_fire_limit":  map[string]any{"max": 10, "window": "1m"},
				},
			}),
		)
		if staleResp.Code != http.StatusConflict {
			t.Fatalf("PATCH stale status = %d, want 409; body=%s", staleResp.Code, staleResp.Body.String())
		}
		var errPayload contract.ErrorPayload
		decodeJSON(t, staleResp.Body.Bytes(), &errPayload)
		if errPayload.Code != contract.SettingsErrorCodeStale {
			t.Fatalf("error code = %q, want %q", errPayload.Code, contract.SettingsErrorCodeStale)
		}
		if errPayload.CurrentRevision != "sha256:rev-current" {
			t.Fatalf("current_revision = %q, want sha256:rev-current", errPayload.CurrentRevision)
		}

		// Update with matching expected_revision succeeds without deprecation Warning header.
		okResp := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/automation",
			mustJSON(t, map[string]any{
				"expected_revision": "sha256:rev-current",
				"config": map[string]any{
					"enabled":             true,
					"timezone":            "UTC",
					"timezone_inherited":  true,
					"max_concurrent_jobs": 6,
					"default_fire_limit":  map[string]any{"max": 10, "window": "1m"},
				},
			}),
		)
		if okResp.Code != http.StatusOK {
			t.Fatalf("PATCH current status = %d, want 200; body=%s", okResp.Code, okResp.Body.String())
		}
		if warn := okResp.Header().Get("Warning"); strings.Contains(warn, "expected_revision") {
			t.Fatalf("unexpected deprecation Warning header when expected_revision provided: %q", warn)
		}
		var applyPayload contract.SettingsApplyResponse
		decodeJSON(t, okResp.Body.Bytes(), &applyPayload)
		if applyPayload.Revision != "sha256:rev-next" {
			t.Fatalf("apply revision = %q, want sha256:rev-next", applyPayload.Revision)
		}

		// Omitting expected_revision succeeds and emits deprecation Warning header.
		legacyResp := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/automation",
			mustJSON(t, map[string]any{
				"config": map[string]any{
					"enabled":             true,
					"timezone":            "UTC",
					"timezone_inherited":  true,
					"max_concurrent_jobs": 6,
					"default_fire_limit":  map[string]any{"max": 10, "window": "1m"},
				},
			}),
		)
		if legacyResp.Code != http.StatusOK {
			t.Fatalf("PATCH legacy status = %d, want 200; body=%s", legacyResp.Code, legacyResp.Body.String())
		}
		if warn := legacyResp.Header().Get("Warning"); !strings.Contains(warn, "expected_revision") {
			t.Fatalf("Warning header = %q, want expected_revision deprecation warning", warn)
		}
	})

	t.Run("Should accept expected_revision on skills config and workspace override updates", func(t *testing.T) {
		t.Parallel()
		svc := &stubSettingsService{
			GetSectionFn: func(_ context.Context, req settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
				return settingspkg.SectionEnvelope{
					Section:         settingspkg.SectionSkills,
					Scope:           req.Scope,
					WorkspaceID:     req.WorkspaceID,
					Revision:        "sha256:skills-rev-2",
					AvailableScopes: []settingspkg.ScopeKind{settingspkg.ScopeUser, settingspkg.ScopeWorkspace},
					Skills: &settingspkg.SkillsSection{
						Config: compozyconfig.SkillsConfig{},
					},
				}, nil
			},
			ApplySectionFn: func(_ context.Context, req settingspkg.SectionUpdateRequest) (settingspkg.ApplyResult, error) {
				return settingspkg.ApplyResult{
					Section:  settingspkg.SectionSkills,
					Scope:    req.Scope,
					Revision: "sha256:skills-rev-2",
					Applied:  true,
				}, nil
			},
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.Settings = svc
		fixture.Engine.PATCH("/api/settings/skills", fixture.Handlers.UpdateSettingsSkills)

		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/api/settings/skills?scope=workspace&workspace_id=ws-1",
			mustJSON(t, map[string]any{
				"expected_revision": "sha256:skills-rev-1",
				"override": map[string]any{
					"sources": []string{"claude"},
				},
			}),
		)
		if resp.Code != http.StatusOK {
			t.Fatalf("PATCH skills workspace override status = %d, want 200; body=%s", resp.Code, resp.Body.String())
		}
		if svc.LastUpdateSectionRequest.ExpectedRevision != "sha256:skills-rev-1" {
			t.Fatalf("ExpectedRevision = %q, want sha256:skills-rev-1", svc.LastUpdateSectionRequest.ExpectedRevision)
		}
	})
}
