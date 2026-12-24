package spec

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/browser"
	extension "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/tools/builtin"
)

// UT-042 owns the exact browser surface matrix, including intentional exclusions.
func TestCrossSurfaceParityAudit(t *testing.T) {
	t.Parallel()
	t.Run("Should accept a chooser cancellation without multipart file parts", func(t *testing.T) {
		t.Parallel()
		upload := sharedSpecDocument(t).Paths.Value(browserTabPath + "/uploads").Post
		form := upload.RequestBody.Value.Content.Get(RequestUploadForm).Schema.Value
		if err := form.VisitJSON(map[string]any{"chooser_id": "fc_test"}); err != nil {
			t.Fatalf("The chooser rejected a cancellation: %v", err)
		}
		if err := form.VisitJSON(map[string]any{"chooser_id": "fc_test", "files": []any{}}); err != nil {
			t.Fatalf("The chooser rejected an empty file list: %v", err)
		}
		if err := form.VisitJSON(map[string]any{}); err == nil {
			t.Fatal("The chooser accepted a cancellation without a chooser ID.")
		}
	})
	t.Run("Should require a true selector for every All Projects browser read", func(t *testing.T) {
		t.Parallel()
		doc := sharedSpecDocument(t)
		for _, path := range []string{
			"/api/browsers", "/api/browser-servers", "/api/browser-journal", "/api/browser-journal/facets",
		} {
			op := doc.Paths.Value(path).Get
			assertParameter(t, op, "all_workspaces", specParameterInQuery, true)
			schema := parameterSchema(t, op, "all_workspaces", specParameterInQuery)
			if schema.VisitJSON(true) != nil || schema.VisitJSON(false) == nil || schema.VisitJSON("true") == nil {
				t.Fatalf("%s must accept only the boolean true", path)
			}
		}
	})
	t.Run("Should use closed browser values across snapshots and journal filters", func(t *testing.T) {
		t.Parallel()
		doc := sharedSpecDocument(t)
		actors := []string{"agent", "human", "app", "extension", "system"}
		tab := jsonResponseSchema(t, doc.Paths.Value(browserTabPath).Get, 200)
		assertEnumValues(t, propertySchema(t, propertySchema(t, tab, "origin"), "creator_kind"), actors...)
		assertEnumValues(t, propertySchema(t, tab, "runtime_reason"),
			"requested", "remote", "unattended", "visible_desktop", "desktop_unavailable",
			"attach_failed", "profile_lease", "runtime_switch")
		assertEnumValues(
			t,
			propertySchema(t, propertySchema(t, tab, "load_error"), "code"),
			browser.NavigationErrorCodes()...)
		navigation := jsonRequestSchema(t, doc.Paths.Value(browserTabPath+"/navigate").Post)
		assertEnumValues(t, propertySchema(t, navigation, "direction"), "", "back", "forward", "stop")
		assertParameter(t, doc.Paths.Value(browserTabPath+"/stream").Get, "paused", "query", false)
		logs := jsonResponseSchema(t, doc.Paths.Value(browserTabPath+"/logs").Get, 200)
		if !slices.Contains(logs.Required, "has_more") {
			t.Fatal("Browser logs must report whether the next page has entries.")
		}
		files := jsonResponseSchema(t, doc.Paths.Value(browserTabPath+"/downloads").Get, 200)
		assertEnumValues(t, propertySchema(t, propertySchema(t, files, "downloads").Items.Value, "state"), "ready")
		journal := browserWorkspacePath + "/browser-journal"
		page := jsonResponseSchema(t, doc.Paths.Value(journal).Get, 200)
		assertEnumValues(t, propertySchema(t, propertySchema(t, page, "entries").Items.Value, "actor_kind"), actors...)
		for _, suffix := range []string{"", "/facets", "/export"} {
			op := doc.Paths.Value(journal + suffix).Get
			assertParameterEnumValues(t, op, "actor_kind", actors...)
			assertParameterEnumValues(t, op, "outcome", "ok", "failed", "interrupted", "applied_unrecorded")
		}
	})
	t.Run("Should bind every native browser tool to its remote scope", func(t *testing.T) {
		t.Parallel()
		want := map[string]remoteproto.Scope{}
		for key := range strings.FieldsSeq("status list get snapshot wait logs journal profiles") {
			want[key] = remoteproto.ScopeBrowserR
		}
		for key := range strings.FieldsSeq("open close reopen navigate control save_screenshot act evaluate request_login") {
			want[key] = remoteproto.ScopeBrowserW
		}
		got := map[string]remoteproto.Scope{}
		for _, d := range builtin.NativeDescriptors() {
			id := d.ID.String()
			name, ok := strings.CutPrefix(id, "compozy__browser_")
			if !ok {
				continue
			}
			scope, ok := builtin.RemoteToolScope(id)
			if _, duplicate := got[name]; duplicate || !ok {
				t.Fatalf("Invalid tool registration for %s", name)
			}
			got[name] = scope
		}
		if !maps.Equal(want, got) {
			t.Fatalf("Browser tools = %v, want %v", got, want)
		}
	})
	t.Run("Should expose only consented browser methods to extensions", func(t *testing.T) {
		t.Parallel()
		want := map[string]string{}
		for key := range strings.FieldsSeq("list get snapshot logs wait profiles/list journal/list journal/export") {
			want[key] = "browser.read"
		}
		for key := range strings.FieldsSeq("open close reopen navigate save_screenshot act request_login") {
			want[key] = "browser.write"
		}
		got := map[string]string{}
		for _, c := range extension.PermissionContracts() {
			if k, ok := strings.CutPrefix(c.Method, "browser/"); ok {
				if _, duplicate := got[k]; duplicate {
					t.Fatal(k)
				}
				got[k] = c.Capability
			}
		}
		if !maps.Equal(want, got) {
			t.Fatalf("Browser methods = %v, want %v", got, want)
		}
	})
	t.Run("Should restrict desktop relay to the local socket and match app permissions", func(t *testing.T) {
		t.Parallel()
		allowed := strings.Fields(
			"Status Open List Get Close Update BulkClose Reopen ReopenLatest Navigate AttachTicket Stream Snapshot SaveScreenshot Artifact Act Wait Logs Profiles ProfilesForProfile Servers Uploads Download Pdf JournalList JournalExport",
		)
		denied := strings.Fields(
			"TrustCertificate CatalogStream LoginList Find JournalFacets RecentVisits Downloads DownloadDismiss " +
				"ListAll ServersAll JournalListAll JournalFacetsAll RecentVisitsForProfile " +
				"ProfileCreateForProfile ProfileDeleteForProfile ProfileClearForProfile ProfileClearPreviewForProfile " +
				"LoginImportStatus LoginImportSourceProfiles LoginImportSites LoginImportStart " +
				"LoginImportOperation LoginImportUpdate LoginImportRemove " +
				"CookieBatchForProfile ProfileImportForProfile VaultPoliciesForProfile VaultPutForProfile VaultDeleteForProfile " +
				"Install Evaluate Control RelayTicket DesktopRelay Runtime ProfileCreate ProfileClear ProfileClearPreview ProfileDelete ImportSources ProfileImport CookieBatch AnnotationStart Pick StylePreview AnnotationCommit AnnotationCancel RequestLogin LoginGet LoginResolve LoginAck VaultPolicies VaultPut VaultDelete",
		)
		seen := map[string]bool{}
		for _, op := range browserOperations() {
			id := strings.TrimPrefix(op.OperationID, "browser")
			if seen[id] {
				t.Fatalf("Duplicate operation %s", id)
			}
			seen[id] = true
			want := AppAccessDenied
			if slices.Contains(allowed, id) {
				want = AppAccessAllowed
			} else if !slices.Contains(denied, id) {
				t.Fatalf("Unexpected browser operation %s", id)
			}
			if op.AppAccess != want {
				t.Errorf("App access for %s = %s, want %s", id, op.AppAccess, want)
			}
			if id == "RelayTicket" || id == "DesktopRelay" {
				if !slices.Equal(op.Transports, []Transport{TransportUDS}) ||
					op.Auth[TransportUDS] != OperationAuthLocalSocket {
					t.Errorf("Unsafe transport for %s", id)
				}
			} else if !slices.Contains(op.Transports, TransportHTTP) || !slices.Contains(op.Transports, TransportUDS) {
				t.Errorf("Missing transport for %s", id)
			}
		}
		if len(seen) != len(allowed)+len(denied) {
			t.Fatalf("Found %d browser operations", len(seen))
		}
		for op := range strings.FieldsSeq(
			"certificate-trust find journal-facets recent-visits downloads download-dismiss " +
				"control evaluate runtime request-login login-resolve vault-put vault-policies " +
				"profile-create profile-delete relay-ticket desktop-relay annotation-start",
		) {
			if browser.AllowsApp(op) {
				t.Errorf("App can call %s", op)
			}
		}
	})
}
