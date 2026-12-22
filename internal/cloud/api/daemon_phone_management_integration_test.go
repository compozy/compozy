// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration && (darwin || linux)

package api_test

import (
	"bytes"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
)

const (
	sessionLabelsPath        = "/api/session-labels"
	mobileRuntimeOptionsPath = "/api/mobile/runtime-options"
)

// assertPhoneManagement covers IT-036. Business Rule 18c, Decision D9.
func assertPhoneManagement(t *testing.T, phone *hostedPhone, host daemonAccountFixture, home string) {
	t.Helper()
	project := prepareOperatorProject(t, t.TempDir())
	workspace := registerNamedWorkspace(t, host, project, "Phone management project")
	path := phone.createSession(t, workspace, "Phone management")
	phone.startTurn(t, path, phoneReplyPrompt, "phone_manage")
	phone.awaitTranscript(t, path, phoneReplyText)

	assertPhoneRuntime(t, phone, path, home, project)
	assertPhoneChanges(t, phone, path)
	assertPhoneLabels(t, phone, host, path)
	assertPhoneManagementRefusals(t, phone, workspace, path)
	assertPhoneForkAndDelete(t, phone, path)
	assertPhoneQueue(t, phone, workspace)
	assertPhoneSessionState(t, phone, path)
	assertPhoneProfileBoundary(t, phone, host, workspace)
}

// manage runs one session action and returns the session that it answers with.
func (p *hostedPhone) manage(t *testing.T, method, path string, input any) contract.SessionPayload {
	t.Helper()
	reply := p.request(t, method, path, input)
	reply.expect(t, http.StatusOK, "session")
	return authJSON[contract.SessionResponse](t, reply).Session
}

func assertPhoneSessionState(t *testing.T, phone *hostedPhone, path string) {
	t.Helper()
	if got := phone.manage(t, http.MethodPatch, path, map[string]any{"name": "Renamed"}); got.Name != "Renamed" {
		t.Fatalf("renamed session name = %q, want Renamed", got.Name)
	}
	if got := phone.manage(t, http.MethodPost, path+"/pin", nil); got.PinnedAt == nil {
		t.Fatal("the pinned session has no pin time")
	}
	if got := phone.manage(t, http.MethodDelete, path+"/pin", nil); got.PinnedAt != nil {
		t.Fatalf("the unpinned session keeps the pin time %v", got.PinnedAt)
	}
	parked := phone.manage(t, http.MethodPost, path+"/later", map[string]any{"reason": "After the review"})
	if parked.Later == nil || parked.Later.Reason != "After the review" {
		t.Fatalf("parked session = %+v, want the reason of the phone", parked.Later)
	}
	if got := phone.manage(t, http.MethodPost, path+"/resume-later", map[string]any{}); got.Later != nil {
		t.Fatalf("the resumed session is still in Later: %+v", got.Later)
	}
	if got := phone.manage(t, http.MethodPost, path+"/archive?stop=true", nil); got.ArchivedAt == nil {
		t.Fatal("the archived session has no archive time")
	}
	if got := phone.manage(t, http.MethodPost, path+"/unarchive", nil); got.ArchivedAt != nil {
		t.Fatalf("the unarchived session keeps the archive time %v", got.ArchivedAt)
	}
}

func assertPhoneRuntime(t *testing.T, phone *hostedPhone, path, home, project string) {
	t.Helper()
	options := phone.request(t, http.MethodGet, mobileRuntimeOptionsPath, nil)
	options.expect(t, http.StatusOK, "providers")
	for _, private := range []string{home, project, "auth_mode", "api_key"} {
		if bytes.Contains(options.body, []byte(private)) {
			t.Fatalf("the runtime options of a phone contain %q", private)
		}
	}

	revision := phone.manage(t, http.MethodGet, path, nil).Runtime.SelectionRevision
	selected := phone.manage(t, http.MethodPut, path+"/runtime", map[string]any{
		"expected_revision": revision, "runtime": map[string]any{"provider": acpmock.ProviderName},
	}).Runtime
	if selected.Selected == nil || selected.Selected.Provider != acpmock.ProviderName ||
		selected.SelectionRevision <= revision {
		t.Fatalf("selected runtime = %+v, want %s after revision %d", selected, acpmock.ProviderName, revision)
	}
	stale := phone.request(t, http.MethodDelete,
		path+"/runtime?expected_revision="+strconv.FormatInt(revision, 10), nil)
	stale.expect(t, http.StatusConflict, "")
	cleared := phone.manage(t, http.MethodDelete,
		path+"/runtime?expected_revision="+strconv.FormatInt(selected.SelectionRevision, 10), nil)
	if cleared.Runtime.Selected != nil {
		t.Fatalf("the cleared runtime is still selected: %+v", cleared.Runtime.Selected)
	}
	phone.request(t, http.MethodGet, path+"/usage", nil).expect(t, http.StatusOK, "usage")
}

func assertPhoneChanges(t *testing.T, phone *hostedPhone, path string) {
	t.Helper()
	reply := phone.request(t, http.MethodGet, path+"/changes", nil)
	reply.expect(t, http.StatusOK, "notes.txt")
	changed := authJSON[contract.SessionChangesResponse](t, reply)
	patch := func(name string) authReply {
		query := url.Values{"revision": {changed.Revision}, "path": {name}}
		return phone.request(t, http.MethodGet, path+"/changes/patches?"+query.Encode(), nil)
	}
	patch("notes.txt").expect(t, http.StatusOK, "remote project bytes")
	// A phone reads the changed files only, so a patch cannot serve as a file read.
	patch("unlisted.txt").expect(t, http.StatusConflict, "")
}

func assertPhoneLabels(t *testing.T, phone *hostedPhone, host daemonAccountFixture, path string) {
	t.Helper()
	catalog := func() store.SessionLabelCatalog {
		reply := phone.request(t, http.MethodGet, sessionLabelsPath, nil)
		reply.expect(t, http.StatusOK, "labels")
		return authJSON[store.SessionLabelCatalog](t, reply)
	}
	definition := store.SessionLabelEdit{
		Op: "create_label", ExpectedRevision: catalog().Revision, Name: new("Phone review"), Color: new("#3366FF"),
	}
	phone.request(t, http.MethodPost, sessionLabelsPath+"/edits", definition).
		expect(t, http.StatusForbidden, operationNotAllowedCode)
	host.uds(t, http.MethodPost, sessionLabelsPath+"/edits", definition).
		expect(t, http.StatusOK, "Phone review")
	defined := catalog()
	index := slices.IndexFunc(defined.Labels, func(label store.SessionLabel) bool {
		return label.Name == "Phone review"
	})
	if index < 0 {
		t.Fatalf("the phone catalog lacks the new label: %+v", defined.Labels)
	}
	label := defined.Labels[index].ID

	read := phone.request(t, http.MethodGet, path+"/labels", nil)
	read.expect(t, http.StatusOK, "revision")
	reply := phone.request(t, http.MethodPatch, path+"/labels", store.RootLabelChange{
		ExpectedRevision: authJSON[store.RootLabels](t, read).Revision,
		CatalogRevision:  defined.Revision, Add: []string{label},
	})
	reply.expect(t, http.StatusOK, label)
	if assigned := authJSON[store.RootLabels](t, reply); !slices.Equal(assigned.LabelIDs, []string{label}) {
		t.Fatalf("assigned labels = %v, want %s", assigned.LabelIDs, label)
	}
}

func assertPhoneManagementRefusals(t *testing.T, phone *hostedPhone, workspace, path string) {
	t.Helper()
	runtime := map[string]any{
		"provider": acpmock.ProviderName, "acp_options": []any{map[string]any{"id": "mode", "value_id": "plan"}},
	}
	phone.request(t, http.MethodPut, path+"/runtime", map[string]any{"expected_revision": 0, "runtime": runtime}).
		expect(t, http.StatusForbidden, fieldNotAllowedCode)
	phone.request(t, http.MethodGet, path+"/changes?reveal=true", nil).
		expect(t, http.StatusForbidden, fieldNotAllowedCode)
	for _, refused := range []struct{ method, path string }{
		{http.MethodPost, path + "/worktree-fork"},
		{http.MethodGet, "/api/workspaces/" + workspace + "/files/content?path=notes.txt"},
		{http.MethodGet, "/api/model-catalog/models"},
	} {
		phone.request(t, refused.method, refused.path, nil).
			expect(t, http.StatusForbidden, operationNotAllowedCode)
	}
}

func assertPhoneForkAndDelete(t *testing.T, phone *hostedPhone, path string) {
	t.Helper()
	reply := phone.request(t, http.MethodPost, path+"/fork", map[string]any{
		"idempotency_key": "k_phone_fork", "name": "Phone fork",
	})
	reply.expect(t, http.StatusCreated, "derived")
	derived := authJSON[contract.SessionDeriveResponse](t, reply).Derived
	if derived.SourceSessionID != filepath.Base(path) || derived.ChildSessionID == "" {
		t.Fatalf("phone fork = %+v, want a child of %s", derived, filepath.Base(path))
	}
	child := filepath.Dir(path) + "/" + derived.ChildSessionID
	phone.request(t, http.MethodGet, child, nil).expect(t, http.StatusOK, "Phone fork")
	phone.request(t, http.MethodDelete, child, nil).expect(t, http.StatusNoContent, "")
	phone.request(t, http.MethodGet, child, nil).expect(t, http.StatusNotFound, "")
}

func assertPhoneQueue(t *testing.T, phone *hostedPhone, workspace string) {
	t.Helper()
	path := phone.createSession(t, workspace, "Phone queue")
	phone.startTurn(t, path, phoneHoldPrompt, "phone_queue_hold")
	phone.awaitTranscript(t, path, phoneHoldText)
	queued := phone.prompt(t, path, map[string]any{
		"message": "First text", "message_id": "m_queued", "idempotency_key": "k_queued", "mode": "queue",
	})
	queued.expect(t, http.StatusAccepted, "queue_entry_id")
	entry := path + "/prompt/queue/" + authJSON[contract.SendPromptResultResponse](t, queued).Prompt.QueueEntryID

	edited := phone.request(t, http.MethodPut, entry, contract.ReplaceSessionInputRequest{
		Text: "Edited text", MessageID: "m_edited", IdempotencyKey: "k_edited",
	})
	edited.expect(t, http.StatusOK, "Edited text")
	replaced := authJSON[contract.SessionInputResponse](t, edited).Input
	phone.request(t, http.MethodDelete, path+"/prompt/queue/"+replaced.ID, nil).expect(t, http.StatusOK, "")
	queue := phone.request(t, http.MethodGet, path+"/prompt/queue", nil)
	if queue.expect(t, http.StatusOK, ""); bytes.Contains(queue.body, []byte("Edited text")) {
		t.Fatal("the removed message is still in the queue")
	}
	phone.request(t, http.MethodPost, path+"/stop", map[string]any{"wait": false}).
		expect(t, http.StatusAccepted, "stopping")
}

// assertPhoneProfileBoundary keeps the management of a phone inside the default profile.
func assertPhoneProfileBoundary(t *testing.T, phone *hostedPhone, host daemonAccountFixture, workspace string) {
	t.Helper()
	const profile = "phone-other"
	host.uds(t, http.MethodPost, "/api/profiles", contract.CreateProfileRequest{Name: profile}).
		expect(t, http.StatusCreated, profile)
	reply := host.uds(t, http.MethodPost, controllerSessions+"?profile="+profile, contract.CreateSessionRequest{
		Workspace: workspace, AgentName: phoneFixtureAgent, Name: "Other profile",
	})
	reply.expect(t, http.StatusCreated, "Other profile")
	path := "/api/workspaces/" + workspace + "/sessions/" + authJSON[contract.SessionResponse](t, reply).Session.ID
	testutil.Eventually(t, "the session of the other profile is available", 6*time.Second, func() bool {
		return host.uds(t, http.MethodGet, path+"?profile="+profile, nil).StatusCode == http.StatusOK
	})
	for _, action := range []struct {
		method, path string
		input        any
	}{
		{http.MethodPatch, path, map[string]any{"name": "Taken"}},
		{http.MethodPost, path + "/pin", nil},
		{http.MethodGet, path + "/changes", nil},
		{http.MethodGet, path + "/usage", nil},
		{http.MethodDelete, path, nil},
	} {
		phone.request(t, action.method, action.path, action.input).expect(t, http.StatusNotFound, "")
	}
	phone.request(t, http.MethodPatch, path+"?profile="+profile, map[string]any{"name": "Taken"}).
		expect(t, http.StatusForbidden, fieldNotAllowedCode)
	host.uds(t, http.MethodGet, path+"?profile="+profile, nil).expect(t, http.StatusOK, "Other profile")
}
