package remotehost

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

// Invariant: a mobile remote session reaches only the operations and request fields in
// MobileOperations, the device kind comes from the applied snapshot with a missing kind read
// as mobile, and a principal of any other kind is never checked (Safety Invariant 3).
// Owning layer: remotehost mobile operation gate (AdmitMobile, snapshotDeviceKind).
func TestAdmitMobile(t *testing.T) {
	t.Parallel()

	phone := Principal{Kind: remoteproto.DeviceKindMobile}
	desktop := Principal{Kind: remoteproto.DeviceKindDesktop}
	const session = "/api/workspaces/:workspace_id/sessions/:session_id"

	t.Run("Should admit every listed operation with its allowlisted fields", func(t *testing.T) {
		t.Parallel()
		// UT-011.
		for _, op := range MobileOperations {
			if err := AdmitMobile(phone, op.Method, op.Route, mobileGateQuery(op), mobileGateBody(op)); err != nil {
				t.Fatalf("AdmitMobile(%s %s) error = %v, want nil", op.Method, op.Route, err)
			}
		}
	})

	t.Run("Should admit all_profiles and limit on day card reads and refuse a named profile", func(t *testing.T) {
		t.Parallel()
		const route = "/api/agent-instances/:id/day-cards"
		query := url.Values{"all_profiles": {"true"}, "limit": {"1"}}
		if err := AdmitMobile(phone, http.MethodGet, route, query, nil); err != nil {
			t.Fatal(err)
		}
		if err := AdmitMobile(phone, http.MethodGet, route, url.Values{"profile": {"work"}}, nil); err == nil {
			t.Fatal("accepted a named profile")
		}
	})

	t.Run("Should admit only a paged subagent roster and refuse subagent changes", func(t *testing.T) {
		t.Parallel()
		const roster = session + "/subagents"
		if err := AdmitMobile(
			phone,
			http.MethodGet,
			roster,
			url.Values{"limit": {"10"}, "cursor": {"next"}},
			nil,
		); err != nil {
			t.Fatal(err)
		}
		if err := AdmitMobile(phone, http.MethodGet, roster, url.Values{"all_profiles": {"true"}}, nil); err == nil {
			t.Fatal("accepted an unlisted query")
		}
		for _, method := range []string{http.MethodPost, http.MethodDelete, http.MethodPatch} {
			if err := AdmitMobile(
				phone,
				method,
				roster,
				nil,
				nil,
			); !errors.Is(
				err,
				ErrOperationNotAllowedForDeviceKind,
			) {
				t.Fatalf("%s: %v", method, err)
			}
		}
	})
	t.Run("Should refuse all_profiles on both mark seen routes", func(t *testing.T) {
		t.Parallel()
		for _, route := range []string{session + "/mark-seen", "/api/sessions/mark-seen"} {
			if err := AdmitMobile(
				phone,
				http.MethodPost,
				route,
				url.Values{"all_profiles": {"true"}},
				nil,
			); err == nil {
				t.Fatal("accepted all_profiles in query")
			}
			if err := AdmitMobile(phone, http.MethodPost, route, nil, []byte(`{"all_profiles":true}`)); err == nil {
				t.Fatal("accepted all_profiles in body")
			}
		}
		for _, body := range []string{`{"all_workspaces":true}`, `{"root_session_id":"root","acknowledge_blockers":true,"dry_run":true}`} {
			if err := AdmitMobile(phone, http.MethodPost, "/api/sessions/mark-seen", nil, []byte(body)); err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Run("Should refuse operations outside the mobile operation set", func(t *testing.T) {
		t.Parallel()
		// UT-011.
		refused := []struct{ method, route string }{
			{http.MethodPost, "/api/tools/:id/invoke"},
			{http.MethodGet, "/api/terminals"},
			{http.MethodGet, "/api/settings"},
			{http.MethodDelete, session + "/attachments/:attachment_id"},
			{http.MethodGet, "/api/agents"},
			// Decision D9 keeps these outside the management operations.
			{http.MethodGet, session + "/files"},
			{http.MethodGet, session + "/files/entries"},
			{http.MethodGet, session + "/files/content"},
			{http.MethodGet, session + "/files/raw/*path"},
			{http.MethodGet, session + "/changes/contents"},
			{http.MethodGet, session + "/changes/bases"},
			{http.MethodPost, session + "/worktree-fork"},
			{http.MethodPut, session + "/worktree"},
			{http.MethodPost, "/api/session-labels/edits"},
			{http.MethodGet, "/api/sessions/search"},
			{http.MethodGet, "/api/sessions/search/preview"},
			{http.MethodGet, "/api/sessions/search/index"},
			{http.MethodPost, "/api/sessions/search/index/rebuild"},
			{http.MethodGet, "/api/model-catalog/*catalog_path"},
			{http.MethodPost, "/api/model-catalog/*catalog_path"},
		}
		for _, tc := range refused {
			err := AdmitMobile(phone, tc.method, tc.route, nil, nil)
			if !errors.Is(err, ErrOperationNotAllowedForDeviceKind) {
				t.Fatalf("AdmitMobile(%s %s) error = %v, want operation_not_allowed_for_device_kind",
					tc.method, tc.route, err)
			}
		}
	})

	t.Run("Should require the current worktree for a phone to unbind a session", func(t *testing.T) {
		t.Parallel()
		const route = session + "/worktree"
		op, ok := MobileOperationFor(http.MethodDelete, route)
		if !ok || !op.Managed {
			t.Fatal("expected a managed operation")
		}
		for _, values := range [][]string{nil, {""}, {" "}, {"old", "new"}} {
			query := url.Values{"expected_worktree_id": values}
			failure := DescribeError(AdmitMobile(phone, http.MethodDelete, route, query, nil))
			if _, hasField := failure.Details["field"]; failure.Status != http.StatusBadRequest ||
				failure.Code != "invalid_remote_request" || hasField {
				t.Fatalf(
					"expected_worktree_id = %q: got %+v, want 400 invalid_remote_request without a field",
					values,
					failure,
				)
			}
		}
		query := url.Values{"expected_worktree_id": {"old"}}
		failure := DescribeError(AdmitMobile(phone, http.MethodDelete, route, query, []byte(`{"force":true}`)))
		if failure.Status != http.StatusForbidden || failure.Code != "field_not_allowed_for_device_kind" ||
			failure.Details["field"] != "force" {
			t.Fatalf("unbind body: got %+v, want 403 field_not_allowed_for_device_kind for force", failure)
		}
	})

	t.Run("Should restrict each grouped answer to the fields of a single answer", func(t *testing.T) {
		t.Parallel()
		for _, body := range []string{
			`{"answers":[{"text":"ok"},{"cancel":true}]}`, `{"answers":[{"answers":[]}]}`,
			`{"answers":[{"text":"one","text":"two"}]}`, `{"answers":[null]}`, `{"answers":null}`, `{"answers":{}}`,
		} {
			if err := AdmitMobile(
				phone,
				http.MethodPost,
				session+"/clarifications/:request_id/answer",
				nil,
				[]byte(body),
			); err == nil {
				t.Fatalf("AdmitMobile(%s) accepted an invalid grouped answer", body)
			}
		}
	})

	t.Run("Should refuse fields outside the operation allowlist", func(t *testing.T) {
		t.Parallel()
		// UT-011.
		cases := []struct {
			name, method, route, body, field string
		}{
			{"prompt runtime", http.MethodPost, session + "/prompt",
				`{"message":"hi","runtime":{"provider":"codex"}}`, "runtime"},
			{
				"prompt supersede",
				http.MethodPost,
				session + "/prompt",
				`{"message":"hi","supersede":true}`,
				"supersede",
			},
			{"prompt file attachment", http.MethodPost, session + "/prompt",
				`{"message":"hi","attachments":[{"id":"att_1","kind":"file"}]}`, "attachments"},
			{"create scope", http.MethodPost, "/api/sessions", `{"workspace":"ws_1","scope":"user"}`, "scope"},
			{"create workspace path", http.MethodPost, "/api/sessions",
				`{"workspace":"ws_1","workspace_path":"/tmp"}`, "workspace_path"},
			{"create worktree", http.MethodPost, "/api/sessions", `{"workspace":"ws_1","worktree":"wt_1"}`, "worktree"},
			{"create parent", http.MethodPost, "/api/sessions",
				`{"workspace":"ws_1","parent_session_id":"sess_1"}`, "parent_session_id"},
			{"unknown approve field", http.MethodPost, session + "/approve",
				`{"request_id":"perm_1","decision":"allow-once","extra":1}`, "extra"},
			{"runtime ACP options", http.MethodPut, session + "/runtime",
				`{"expected_revision":0,"runtime":{"provider":"codex","acp_options":[]}}`, "runtime.acp_options"},
			{"rename folder", http.MethodPatch, session, `{"name":"n","folder_id":"f"}`, "folder_id"},
			{"fork worktree", http.MethodPost, session + "/fork", `{"message_id":"m","worktree":"w"}`, "worktree"},
			{"body on a pin", http.MethodPost, session + "/pin", `{"position":1}`, "position"},
			{"body on a delete", http.MethodDelete, session, `{"force":true}`, "force"},
			{"case variant of an allowed field", http.MethodPost, session + "/approve",
				`{"request_id":"perm_1","Decision":"allow-once"}`, "Decision"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				failure := DescribeError(AdmitMobile(phone, tc.method, tc.route, nil, []byte(tc.body)))
				if failure.Code != "field_not_allowed_for_device_kind" || failure.Details["field"] != tc.field {
					t.Fatalf("AdmitMobile() = %s field %q, want field_not_allowed_for_device_kind field %q",
						failure.Code, failure.Details["field"], tc.field)
				}
				if failure.Status != http.StatusForbidden {
					t.Fatalf("AdmitMobile() status = %d, want 403", failure.Status)
				}
			})
		}
	})

	t.Run("Should limit the query of a management or mutating operation", func(t *testing.T) {
		t.Parallel()
		// UT-011. Another profile, another commit, and a revealed secret stay on the computer.
		for _, tc := range []struct {
			method, route, query, field string
		}{
			{http.MethodPost, session + "/pin", "profile=work", "profile"},
			{http.MethodDelete, session, "all_profiles=true", "all_profiles"},
			{http.MethodDelete, session + "/worktree", "expected_worktree_id=old&profile=work", "profile"},
			{http.MethodGet, "/api/session-labels", "archived=true", "archived"},
			{http.MethodGet, session + "/changes", "scope=session&base=main", "base"},
			{http.MethodGet, session + "/changes/patches", "revision=r&path=a&reveal=true", "reveal"},
			{http.MethodGet, "/api/mobile/runtime-options", "workspace_id=ws_1", "workspace_id"},
			{http.MethodPost, "/api/sessions", "profile=work", "profile"},
			{http.MethodPost, session + "/prompt", "profile=work", "profile"},
			{http.MethodPost, session + "/stop", "profile=work", "profile"},
			{http.MethodPost, session + "/mark-seen", "all_profiles=true", "all_profiles"},
			{http.MethodPost, "/api/sessions/mark-seen", "profile=work", "profile"},
			{http.MethodPost, session + "/attachments", "profile=work", "profile"},
			{http.MethodPost, "/api/notifications/attention/acknowledge", "receipt_profile=work", "receipt_profile"},
		} {
			query, err := url.ParseQuery(tc.query)
			if err != nil {
				t.Fatalf("ParseQuery(%q) error = %v", tc.query, err)
			}
			failure := DescribeError(AdmitMobile(phone, tc.method, tc.route, query, nil))
			if failure.Status != http.StatusForbidden || failure.Code != "field_not_allowed_for_device_kind" ||
				failure.Details["field"] != tc.field {
				t.Fatalf("AdmitMobile(%s %s?%s) = %d %s field %q, want 403 for %q", tc.method, tc.route, tc.query,
					failure.Status, failure.Code, failure.Details["field"], tc.field)
			}
		}
	})

	t.Run("Should keep the query of the reads before the management set", func(t *testing.T) {
		t.Parallel()
		// UT-011. The picker reads the agents of one workspace.
		query := url.Values{"workspace_id": {"ws_1"}}
		if err := AdmitMobile(phone, http.MethodGet, "/api/mobile/session-options", query, nil); err != nil {
			t.Fatalf("AdmitMobile(session-options with a workspace) error = %v, want nil", err)
		}
	})

	t.Run("Should refuse a body that is not one object without repeated names", func(t *testing.T) {
		t.Parallel()
		// UT-011. A duplicate key must not hide a refused value from the gate.
		for _, tc := range []struct{ method, route, body string }{
			{http.MethodPost, session + "/prompt", `{"message":"hi","message":"again"}`},
			{http.MethodPut, session + "/runtime", `{"runtime":{"provider":"codex","provider":"claude"}}`},
			// A nested allowlist accepts an object only.
			{http.MethodPut, session + "/runtime", `{"runtime":null}`},
			{http.MethodPut, session + "/runtime", `{"runtime":["codex"]}`},
		} {
			failure := DescribeError(AdmitMobile(phone, tc.method, tc.route, nil, []byte(tc.body)))
			if failure.Status != http.StatusBadRequest {
				t.Fatalf("AdmitMobile(%s) = %d %s, want 400", tc.body, failure.Status, failure.Code)
			}
		}
	})

	t.Run("Should never check a principal that is not mobile", func(t *testing.T) {
		t.Parallel()
		// UT-011.
		body := []byte(`{"message":"hi","runtime":{"provider":"codex"}}`)
		if err := AdmitMobile(desktop, http.MethodPost, session+"/prompt", nil, body); err != nil {
			t.Fatalf("AdmitMobile(desktop prompt) error = %v, want nil", err)
		}
		if err := AdmitMobile(desktop, http.MethodPost, "/api/tools/:id/invoke", nil, nil); err != nil {
			t.Fatalf("AdmitMobile(desktop tool) error = %v, want nil", err)
		}
	})

	t.Run("Should read a missing or empty snapshot kind as mobile", func(t *testing.T) {
		t.Parallel()
		// UT-011. A released cloud sends no kind; the computer fails closed.
		snapshot := remoteproto.SecuritySnapshot{Devices: []remoteproto.SnapshotDevice{
			{DeviceID: "dev_desktop", Kind: remoteproto.DeviceKindDesktop},
			{DeviceID: "dev_legacy"},
		}}
		cases := map[remoteproto.DeviceID]remoteproto.DeviceKind{
			"dev_desktop": remoteproto.DeviceKindDesktop,
			"dev_legacy":  remoteproto.DeviceKindMobile,
			"dev_missing": remoteproto.DeviceKindMobile,
		}
		for id, want := range cases {
			if got := snapshotDeviceKind(snapshot, id); got != want {
				t.Fatalf("snapshotDeviceKind(%s) = %q, want %q", id, got, want)
			}
		}
	})
}

// Invariant: a mobile principal is admitted only while the last access confirmation is at
// most five minutes old; other kinds ignore the confirmation age (Safety Invariant 7).
// Owning layer: remotehost freshness gate (accessFresh).
func TestMobileAccessFreshness(t *testing.T) {
	t.Parallel()

	confirmed := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		kind remoteproto.DeviceKind
		at   time.Time
		age  time.Duration
		want error
	}{
		{
			"Should admit a phone at 4 min 59 s",
			remoteproto.DeviceKindMobile,
			confirmed,
			4*time.Minute + 59*time.Second,
			nil,
		},
		{"Should refuse a phone at 5 min 1 s", remoteproto.DeviceKindMobile, confirmed,
			5*time.Minute + time.Second, ErrAccessUnconfirmed},
		{
			"Should refuse a phone before any confirmation",
			remoteproto.DeviceKindMobile,
			time.Time{},
			0,
			ErrAccessUnconfirmed,
		},
		{
			"Should admit a phone when the caller read the clock before the confirmation",
			remoteproto.DeviceKindMobile,
			confirmed,
			-time.Second,
			nil,
		},
		{"Should refuse a phone after the clock moved far back", remoteproto.DeviceKindMobile, confirmed,
			-5*time.Minute - time.Second, ErrAccessUnconfirmed},
		{"Should admit a desktop at any age", remoteproto.DeviceKindDesktop, confirmed, 48 * time.Hour, nil},
		{"Should admit a desktop before any confirmation", remoteproto.DeviceKindDesktop, time.Time{}, 0, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// UT-012.
			now := confirmed.Add(tc.age)
			if err := accessFresh(tc.kind, tc.at, now); !errors.Is(err, tc.want) {
				t.Fatalf("accessFresh(%s, age %s) error = %v, want %v", tc.kind, tc.age, err, tc.want)
			}
		})
	}
}

// mobileGateQuery sets every allowlisted query parameter of one operation.
func mobileGateQuery(op MobileOperation) url.Values {
	query := url.Values{}
	for _, name := range op.Query {
		query.Set(name, "value")
	}
	switch op.Route {
	case mobileApprovals:
		query.Set("state", "pending")
	case mobileOperationsByOwner:
		query.Set("state", "uncertain")
	}
	return query
}

// mobileGateBody builds a request body that sets every allowlisted field of one operation.
func mobileGateBody(op MobileOperation) []byte {
	if op.Fields == nil || op.Upload {
		return nil
	}
	members := make([]string, 0, len(op.Fields))
	for _, field := range op.Fields {
		value := `"value"`
		if op.Route == "/api/credentials/approvers/challenges" && field == "kind" {
			value = `"mobile"`
		}
		if nested := op.Nested[field]; len(nested) > 0 {
			value = `{"` + strings.Join(nested, `":"value","`) + `":"value"}`
		}
		if field == "answers" {
			value = `[{"choice_index":0},{"text":"release"},{"choice_indices":[0,2]}]`
		}
		if field == "attachments" {
			value = `[{"id":"att_1","kind":"image"}]`
		}
		members = append(members, `"`+field+`":`+value)
	}
	return []byte("{" + strings.Join(members, ",") + "}")
}

func TestMobileCredentials(t *testing.T) {
	t.Parallel()
	t.Run("Should advertise credential approval with existing phone operations (IT-014)", func(t *testing.T) {
		t.Parallel()
		if !slices.Contains(controlCapabilities(), remoteproto.CapabilityMobileCredentials) {
			t.Fatal("missing mobile capability")
		}
		for _, path := range []string{"/approve", "/clarifications/:request_id/answer"} {
			if _, ok := MobileOperationFor("POST", "/api/workspaces/:workspace_id/sessions/:session_id"+path); !ok {
				t.Error(path)
			}
		}
	})
	t.Run("Should admit only phone operations and phone proofs (IT-004)", func(t *testing.T) {
		t.Parallel()
		phone := Principal{Kind: remoteproto.DeviceKindMobile}
		for _, op := range mobileCredentialOperations {
			if err := AdmitMobile(phone, op.Method, op.Route, mobileGateQuery(op), mobileGateBody(op)); err != nil {
				t.Error(op.Route, err)
			}
			if AdmitMobile(phone, op.Method, op.Route, url.Values{"profile": {"other"}}, nil) == nil ||
				AdmitMobile(phone, op.Method, op.Route, nil, []byte(`{"extra":true}`)) == nil {
				t.Error(op.Route)
			}
		}
		for _, tc := range []struct{ method, path, body string }{
			{"GET", "/uses", ""}, {"GET", "/source", ""}, {"GET", "/items", ""}, {"POST", "/requests/:id/cancel", ""}, {"POST", "/approvers/challenges", `{"kind":"desktop"}`}, {"POST", "/requests/:id/approve", `{"proof":{"webauthn":{}}}`}, {"POST", "/approvers/:id/confirm", `{"proof":{"webauthn":{}}}`}, {"POST", "/requests/:id/deny", `{"code":"x"}`},
		} {
			if AdmitMobile(phone, tc.method, "/api/credentials"+tc.path, nil, []byte(tc.body)) == nil {
				t.Error(tc.path)
			}
		}
	})
}

func TestMobileHeldActions(t *testing.T) {
	t.Parallel()
	phone := Principal{Kind: remoteproto.DeviceKindMobile}
	for _, tc := range []struct {
		method, route, params, body string
		allow                       bool
	}{
		{"GET", mobileApprovals, "", "", true},
		{"GET", mobileApprovals, "state=pending&session_id=s&instance_id=i", "", true},
		{"GET", mobileApprovals, "all_profiles=true", "", false},
		{"GET", mobileApprovals, "state=all", "", false},
		{"GET", mobileApprovals, "state=pending&state=approved", "", false},
		{"GET", mobileApprovals + "/:id", "profile=work", "", false},
		{"POST", mobileApprovals + "/:id/resolve", "", `{"decision":"approved","edits":{"/to":["ana@example.org"]}}`, true},
		{"POST", mobileApprovals + "/:id/resolve", "", `{"decision":"denied","note":"Later"}`, true},
		{"POST", mobileApprovals + "/:id/resolve", "", `{"decision":"approved","allow_always":true}`, false},
		{"POST", mobileApprovals + "/:id/resolve", "", `{"decision":"approved","edits":{"/to":"a","/to":"b"}}`, false},
		{"POST", mobileApprovals + "/:id/cancel", "", "", false},
		{"GET", mobileOperationsByOwner, "state=uncertain", "", true},
		{"GET", mobileOperationsByOwner, "", "", false},
		{"GET", mobileOperationsByOwner, "state=confirmed", "", false},
		{"GET", mobileOperationsByOwner, "state=uncertain&state=sent", "", false},
		{"GET", mobileOperationsByOwner, "state=uncertain&profile=other", "", false},
		{"POST", mobileOperationsByOwner + "/:operation_id/resolve", "", `{"sent":false}`, true},
		{"POST", mobileOperationsByOwner + "/:operation_id/resolve", "", `{"sent":true,"person":true}`, false},
		{"GET", "/api/agent-instances", "", "", false},
	} {
		params, err := url.ParseQuery(tc.params)
		if err != nil {
			t.Fatal(err)
		}
		if err := AdmitMobile(phone, tc.method, tc.route, params, []byte(tc.body)); (err == nil) != tc.allow {
			t.Errorf("%s %s?%s %s: error = %v, want allowed %t", tc.method, tc.route, tc.params, tc.body, err, tc.allow)
		}
	}
}
