//go:build integration && !windows

package components_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/components"
	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/sse"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/transcriptblock"
)

const (
	liveFixtureVersion = "0.1.0"
	liveFixtureDir     = "live-fixture"
	liveFirstRevision  = "vr_3"
	liveNextRevision   = "vr_4"
	liveFrameEvent     = "component.live.frame"
	liveClosedEvent    = "component.live.closed"
	liveEndpoint       = "/live/"
	liveNotFoundCode   = "component_live_not_found"
	liveClosedCode     = "component_live_closed"
	liveForbiddenCode  = "component_live_forbidden"
	liveNewAction      = "live-task"
	liveSecretEnv      = "TRANSCRIPT_FIXTURE_SECRET"
	liveSecretValue    = "children"
)

func TestTranscriptComponentLive(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should open the global installation from default and non-default workspace sessions [TC-A06 TC-A07]",
		func(t *testing.T) {
			t.Parallel()
			const profileID = "profile-transcript-live"
			const profileName = "transcript-live"
			resolver := componentLiveProfileResolver{
				store.DefaultProfileID: compozyconfig.DefaultProfileDirName, profileID: profileName,
			}
			f := newRenderFixture(t, extensionpkg.WithProfileNameResolver(resolver))
			fixture := e2e.BuildTranscriptComponentLiveFixture(t, t.TempDir(), "0.1.1", f.counter)
			if err := f.registry.Install(fixture.Manifest, fixture.GenerationDir, fixture.GenerationHash,
				extensionpkg.WithInstallReplaceExisting()); err != nil {
				t.Fatal(err)
			}
			if err := f.extension.ReloadForExtensions(t.Context(), []string{e2e.TranscriptFixtureName}); err != nil {
				t.Fatal(err)
			}
			for id, name := range resolver {
				const viewSession = "vs_fixture"
				lens := cmdpalette.ScopedProfileLens(cmdpalette.ProfileLensID(id), name)
				frame, _, err := f.extension.OpenProgram(
					t.Context(),
					e2e.TranscriptFixtureName,
					cmdpalette.ViewOpenRequest{
						ViewSession: viewSession,
						Surface:     cmdpalette.ViewSurfaceTranscript,
						ProfileLens: lens,
						Workspace:   cmdpalette.WorkspaceID(f.owner.WorkspaceID),
						Component:   "issue_card",
						BlockID:     "cb_fixture",
						SessionID:   f.owner.SessionID,
						Props:       json.RawMessage(`{"status":"actions"}`),
					},
				)
				if err != nil || frame.Block == nil || frame.Revision != liveFirstRevision {
					t.Fatalf("open live provider for profile %s = %+v, %v", name, frame, err)
				}
				if err := f.extension.CloseProgram(
					t.Context(), lens, cmdpalette.WorkspaceID(f.owner.WorkspaceID), e2e.TranscriptFixtureName,
					cmdpalette.ViewCloseRequest{ViewSession: viewSession, ProfileLens: lens, Reason: "closed"},
				); err != nil {
					t.Fatal(err)
				}
			}
		},
	)
	t.Run("Should stream handler frames, fence prompt content and close on extension reload [IT-013 IT-027 IT-031]",
		func(t *testing.T) {
			t.Parallel()
			f := newLiveActionHarness(t, "")
			path, opened := openLiveFixture(t, f)
			if opened.FirstFrame.Block == nil || opened.FirstFrame.Revision != liveFirstRevision ||
				!slices.Equal(opened.FirstFrame.AvailableActionIDs, []string{extensionFixAction}) {
				t.Fatalf("invalid live first frame for %q", opened.ViewSession)
			}
			if _, err := transcriptblock.Validate(
				*opened.FirstFrame.Block,
				transcriptblock.Options{AllowHandlers: true},
			); err != nil {
				t.Fatal(err)
			}

			assertWrongLiveOwners(t, f, &opened)
			assertLiveFrameAuthority(t, f, path, &opened)
			assertLiveReload(t, f, path, opened.StreamToken)
			liveComponentRequest(t, f.h, http.MethodGet, path+"/stream?token="+url.QueryEscape(opened.StreamToken),
				"", nil, http.StatusGone, liveClosedCode)
			liveComponentRequest(t, f.h, http.MethodDelete, path, opened.LiveToken, nil, http.StatusOK, `"closed":true`)
			assertLiveLimit(t, f)
		})
	t.Run("Should redact a bound secret that matches a block key on HTTP, UDS and live streams", func(t *testing.T) {
		t.Parallel()
		f := newLiveActionHarness(t, liveSecretValue)
		path, opened := openLiveFixture(t, f)
		assertLiveSecretBlock(t, &opened.FirstFrame, liveFirstRevision, "Initial protected value: ")

		var udsOpened contract.OpenSessionComponentLiveResponse
		base := "/api/sessions/" + f.sessionID + "/components/" + f.blockID + "/live"
		if err := f.h.UDSJSON(t.Context(), http.MethodPost, base, nil, &udsOpened); err != nil {
			t.Fatal(err)
		}
		assertLiveSecretBlock(t, &udsOpened.FirstFrame, liveFirstRevision, "Initial protected value: ")

		stream := path + "/stream?token=" + url.QueryEscape(opened.StreamToken)
		assertLiveSecretStream(t, f.h.HTTPClient, f.h.HTTPURL(stream), func() {
			const event = `{"handler":"handler_1","args":[],"revision":"vr_3","seq":1}`
			liveComponentRequest(t, f.h, http.MethodPost, path+"/events", opened.LiveToken,
				[]byte(event), http.StatusAccepted, `"accepted":true`)
		})
		assertLiveSecretStream(t, f.h.UDSClient, f.h.UDSURL(stream), nil)
	})
}

type componentLiveProfileResolver map[string]string

func (r componentLiveProfileResolver) ProfileName(_ context.Context, id string) (string, error) {
	if name, ok := r[id]; ok {
		return name, nil
	}
	return "", fmt.Errorf("unknown profile %q", id)
}

func newLiveActionHarness(t *testing.T, secret string) *actionHarness {
	t.Helper()
	return newComponentActionHarness(
		t,
		compozyconfig.ToolsExternalDefaultEnabled,
		func(h *e2e.RuntimeHarness, counter string) {
			origin := filepath.Join(h.WorkspaceRoot, liveFixtureDir)
			var requiredEnv []string
			if secret != "" {
				requiredEnv = []string{liveSecretEnv}
			}
			generation := e2e.BuildTranscriptComponentLiveFixture(
				t,
				origin,
				liveFixtureVersion,
				counter,
				requiredEnv...)
			var response contract.ExtensionResponse
			if err := h.UDSJSON(
				t.Context(),
				http.MethodPost,
				"/api/extensions/dev?workspace="+url.QueryEscape(h.WorkspaceID),
				contract.DevLinkExtensionRequest{OriginPath: origin, GenerationHash: generation.GenerationHash},
				&response,
			); err != nil ||
				response.Extension.Name != e2e.TranscriptFixtureName {
				t.Fatalf("dev link live fixture: %v", err)
			}
			if secret != "" {
				var bindings contract.ExtensionSecretsPayload
				endpoint := "/api/extensions/" + e2e.TranscriptFixtureName + "/secrets?workspace=" + url.QueryEscape(
					h.WorkspaceID,
				)
				request := contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
					{EnvName: liveSecretEnv, Value: &secret},
				}}
				if err := h.UDSJSON(t.Context(), http.MethodPut, endpoint, request, &bindings); err != nil ||
					!slices.Contains(bindings.BoundEnvKeys, liveSecretEnv) {
					t.Fatalf("bind live fixture secret: %v", err)
				}
				// The default-profile dev process reads its bound environment at launch.
				reloadLiveFixture(t, h, generation.GenerationHash)
			}
		},
	)
}

func assertLiveSecretBlock(t *testing.T, frame *contract.SessionComponentLiveFrame, revision, prefix string) {
	t.Helper()
	if frame.Revision != revision || frame.Patch != nil || frame.Block == nil || len(frame.Block.Root.Children) != 2 {
		t.Fatalf("expected complete redacted block at %s, got revision %s", revision, frame.Revision)
	}
	if _, err := transcriptblock.Validate(*frame.Block, transcriptblock.Options{AllowHandlers: true}); err != nil {
		t.Fatal(err)
	}
	var props struct{ Content string }
	if err := json.Unmarshal(frame.Block.Root.Children[1].Props, &props); err != nil {
		t.Fatal(err)
	}
	if props.Content != prefix+redact.Marker {
		t.Fatalf("block at %s does not contain the expected redacted text", revision)
	}
}

func assertLiveSecretStream(t *testing.T, client *http.Client, stream string, afterConnect func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, stream, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("live SSE status = %d", res.StatusCode)
	}
	if afterConnect != nil {
		afterConnect()
	}
	var frame contract.SessionComponentLiveFrame
	err = sse.Decode(ctx, res.Body, func(event sse.Event) error {
		if event.Event != liveFrameEvent {
			return nil
		}
		withoutBlockKeys := bytes.ReplaceAll(event.Data, []byte(`"`+liveSecretValue+`":`), nil)
		if bytes.Contains(withoutBlockKeys, []byte(liveSecretValue)) {
			return errors.New("live frame exposed the bound secret")
		}
		frame = contract.SessionComponentLiveFrame{}
		if err := json.Unmarshal(event.Data, &frame); err != nil {
			return err
		}
		if frame.Revision == liveNextRevision {
			return sse.ErrStop
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	assertLiveSecretBlock(t, &frame, liveNextRevision, "Updated protected value: ")
	if len(frame.Effects) != 1 || frame.Effects[0].Copy == nil ||
		frame.Effects[0].Copy.Content != "Copied value: "+redact.Marker {
		t.Fatal("stream did not publish the expected redacted effect")
	}
}

func reloadLiveFixture(t *testing.T, h *e2e.RuntimeHarness, generationHash string) {
	t.Helper()
	var response contract.ExtensionResponse
	endpoint := "/api/extensions/" + e2e.TranscriptFixtureName + "/reload?workspace=" + url.QueryEscape(h.WorkspaceID)
	if err := h.UDSJSON(t.Context(), http.MethodPost, endpoint,
		contract.ReloadExtensionRequest{GenerationHash: generationHash}, &response,
	); err != nil || response.Extension.GenerationHash != generationHash {
		t.Fatalf("reload live fixture: %v", err)
	}
}

func assertLiveReload(t *testing.T, f *actionHarness, path, token string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		f.h.HTTPURL(path+"/stream?token="+url.QueryEscape(token)), nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.h.HTTPClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("reconnect live SSE status = %d", res.StatusCode)
	}
	origin := filepath.Join(f.h.WorkspaceRoot, liveFixtureDir)
	generation := e2e.BuildTranscriptComponentLiveFixture(t, origin, "0.1.1", f.counter)
	reloadLiveFixture(t, f.h, generation.GenerationHash)
	var replay contract.SessionComponentLiveFrame
	var closure contract.SessionComponentLiveClosedEvent
	err = sse.Decode(ctx, res.Body, func(event sse.Event) error {
		switch event.Event {
		case liveFrameEvent:
			return json.Unmarshal(event.Data, &replay)
		case liveClosedEvent:
			if err := json.Unmarshal(event.Data, &closure); err != nil {
				return err
			}
			return sse.ErrStop
		default:
			return nil
		}
	})
	if err != nil || closure.Reason != "extension_reloaded" {
		t.Fatalf("live reload terminal event = %q, %v", closure.Reason, err)
	}
	if replay.Revision != liveNextRevision || replay.Block == nil || replay.Patch != nil ||
		!slices.Equal(replay.AvailableActionIDs, []string{extensionFixAction, liveNewAction}) ||
		transcriptblock.Actions(*replay.Block)[extensionFixAction].Content != "Live revision 4" {
		t.Fatalf("live reconnect did not replay a complete block at %s", liveNextRevision)
	}
}

func assertLiveLimit(t *testing.T, f *actionHarness) {
	t.Helper()
	const perSessionLimit = 16
	var firstPath, firstToken string
	for index := range perSessionLimit {
		live, opened := openLiveFixture(t, f)
		if index == 0 {
			firstPath, firstToken = live, opened.LiveToken
		}
	}
	base := "/api/sessions/" + f.sessionID + "/components/" + f.blockID + "/live"
	liveComponentRequest(t, f.h, http.MethodPost, base, "", nil, http.StatusTooManyRequests, "component_live_limit")
	liveComponentRequest(t, f.h, http.MethodDelete, firstPath, firstToken, nil, http.StatusOK, `"closed":true`)
	liveComponentRequest(t, f.h, http.MethodDelete, firstPath, firstToken, nil, http.StatusOK, `"closed":true`)
	openLiveFixture(t, f)
}

func openLiveFixture(t *testing.T, f *actionHarness) (string, contract.OpenSessionComponentLiveResponse) {
	t.Helper()
	var opened contract.OpenSessionComponentLiveResponse
	base := "/api/sessions/" + f.sessionID + "/components/" + f.blockID + "/live"
	componentJSON(t, f.h, http.MethodPost, base, nil, http.StatusOK, &opened)
	if opened.ViewSession == "" || opened.LiveToken == "" || opened.StreamToken == "" {
		t.Fatal("live open did not return all credentials")
	}
	return base + "/" + opened.ViewSession, opened
}

func assertWrongLiveOwners(t *testing.T, f *actionHarness, opened *contract.OpenSessionComponentLiveResponse) {
	t.Helper()
	other := f.createSession(t)
	for _, path := range []string{
		"/api/sessions/" + other + "/components/" + f.blockID + liveEndpoint + opened.ViewSession,
		"/api/sessions/" + f.sessionID + "/components/cb_other" + liveEndpoint + opened.ViewSession,
	} {
		liveComponentRequest(t, f.h, http.MethodGet, path+"/stream?token="+opened.StreamToken,
			"", nil, http.StatusNotFound, liveNotFoundCode)
		liveComponentRequest(t, f.h, http.MethodPost, path+"/events", opened.LiveToken,
			[]byte("{}"), http.StatusNotFound, liveNotFoundCode)
		liveComponentRequest(
			t,
			f.h,
			http.MethodDelete,
			path,
			opened.LiveToken,
			nil,
			http.StatusNotFound,
			liveNotFoundCode,
		)
	}
	palette := "/api/cmd-palette/view-sessions/" + opened.ViewSession
	liveComponentRequest(t, f.h, http.MethodGet, palette+"/stream?token="+opened.StreamToken,
		"", nil, http.StatusForbidden, "session_forbidden")
	liveComponentRequest(
		t,
		f.h,
		http.MethodPost,
		palette+"/events",
		"",
		[]byte(
			`{"handler":"handler_1","args":[],"revision":"vr_3","seq":4}`,
		),
		http.StatusForbidden,
		"session_forbidden",
	)
	liveComponentRequest(t, f.h, http.MethodDelete, palette, "", nil, http.StatusForbidden, "session_forbidden")
	another := f.resolveRequest()
	another.FenceIndex++
	var resolved contract.ResolveSessionComponentResponse
	componentJSON(t, f.h, http.MethodPost, componentResolvePath(f.sessionID), another, http.StatusOK, &resolved)
	var failure contract.ErrorPayload
	componentJSON(t, f.h, http.MethodPost, actionPath(f.sessionID, resolved.Record.BlockID)+"/"+extensionFixAction,
		contract.RunSessionComponentActionRequest{ViewSession: opened.ViewSession, Revision: liveFirstRevision},
		http.StatusNotFound, &failure)
	if failure.Code != liveNotFoundCode {
		t.Fatalf("cross-block frame authority = %+v", failure)
	}
}

func assertLiveFrameAuthority(
	t *testing.T, f *actionHarness, path string, opened *contract.OpenSessionComponentLiveResponse,
) {
	t.Helper()
	stream := path + "/stream?token=" + url.QueryEscape(opened.StreamToken)
	liveComponentRequest(t, f.h, http.MethodGet, path+"/stream?token=wrong",
		"", nil, http.StatusForbidden, liveForbiddenCode)
	liveComponentRequest(t, f.h, http.MethodPost, path+"/events", "wrong",
		[]byte("{}"), http.StatusForbidden, liveForbiddenCode)
	liveComponentRequest(t, f.h, http.MethodDelete, path, "wrong", nil, http.StatusForbidden, liveForbiddenCode)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if _, err := f.h.PromptSessionHTTPUntil(ctx, f.sessionID, "hold the action session", func(event e2e.SSEEvent) bool {
		return bytes.Contains(event.Data, []byte("Action session is busy."))
	}); err != nil {
		t.Fatal(err)
	}
	authority := contract.RunSessionComponentActionRequest{ViewSession: opened.ViewSession, Revision: liveFirstRevision}
	actionURL := actionPath(f.sessionID, f.blockID) + "/" + extensionFixAction
	var action contract.RunSessionComponentActionResponse
	componentJSON(t, f.h, http.MethodPost, actionURL, authority, http.StatusOK, &action)
	if ids := f.available(t); slices.Contains(ids, liveNewAction) {
		t.Fatalf("snapshot availability contains live action: %v", ids)
	}
	assertLiveReply(t, f, stream, path, opened.LiveToken)
	var stale contract.ErrorPayload
	componentJSON(t, f.h, http.MethodPost, actionURL, authority, http.StatusConflict, &stale)
	if stale.Code != components.ErrActionStale.Error() {
		t.Fatalf("stale component POST = %+v", stale)
	}
	authority.Revision = liveNextRevision
	var navigation contract.RunSessionComponentActionResponse
	componentJSON(t, f.h, http.MethodPost, actionPath(f.sessionID, f.blockID)+"/"+liveNewAction,
		authority, http.StatusOK, &navigation)
	if navigation.Result.Kind != transcriptblock.ActionNavigate || navigation.Result.App != "tasks" {
		t.Fatalf("live navigation = %+v", navigation)
	}
	snapshot := f.run(t, extensionFixAction, http.StatusOK)
	assertLiveInputQueue(t, f, action.Result.InputID, snapshot.InputID)
}

func assertLiveReply(t *testing.T, f *actionHarness, stream, path, token string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.h.HTTPURL(stream), nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.h.HTTPClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("live SSE status = %d", res.StatusCode)
	}
	const event = `{"handler":"handler_1","args":[],"revision":"vr_3","seq":4}`
	liveComponentRequest(t, f.h, http.MethodPost, path+"/events", token,
		[]byte(`{"handler":"handler_1","args":{},"revision":"vr_3","seq":4}`), http.StatusBadRequest, "invalid_request")
	liveComponentRequest(t, f.h, http.MethodPost, path+"/events", token,
		[]byte(event), http.StatusAccepted, `"accepted":true`)
	var first, next contract.SessionComponentLiveFrame
	err = sse.Decode(ctx, res.Body, func(event sse.Event) error {
		if event.Event != liveFrameEvent {
			return nil
		}
		if first.Revision == "" {
			return json.Unmarshal(event.Data, &first)
		}
		if err := json.Unmarshal(event.Data, &next); err != nil {
			return err
		}
		return sse.ErrStop
	})
	if err != nil || first.Block == nil || first.Revision != liveFirstRevision ||
		next.Revision != liveNextRevision || next.InReplyTo != 4 || next.Patch == nil ||
		!slices.Equal(first.AvailableActionIDs, []string{extensionFixAction}) ||
		!slices.Equal(next.AvailableActionIDs, []string{extensionFixAction, liveNewAction}) {
		t.Fatalf("live SSE replay/reply = %s/%s, %v", first.Revision, next.Revision, err)
	}
}

func assertLiveInputQueue(t *testing.T, f *actionHarness, liveID, snapshotID string) {
	t.Helper()
	var queue contract.SessionInputListResponse
	path := "/api/workspaces/" + f.h.WorkspaceID + "/sessions/" + f.sessionID + "/prompt/queue"
	componentJSON(t, f.h, http.MethodGet, path, nil, http.StatusOK, &queue)
	inputs := make(map[string]string)
	for i := range queue.Inputs {
		item := &queue.Inputs[i]
		inputs[item.ID] = item.Text
	}
	if len(inputs) != 2 || inputs[liveID] != "Live revision 3" || inputs[snapshotID] != componentFixText {
		t.Fatalf("component action input queue = %v", inputs)
	}
}

func liveComponentRequest(
	t *testing.T, h *e2e.RuntimeHarness, method, path, token string, data []byte, status int, want string,
) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, h.HTTPURL(path), bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(contract.SessionComponentLiveTokenHeader, token)
	res, err := h.HTTPClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, readErr := io.ReadAll(res.Body)
	if err := errors.Join(readErr, res.Body.Close()); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != status || !bytes.Contains(body, []byte(want)) {
		t.Fatalf("live %s = %d: %s, want %d with %q", method, res.StatusCode, body, status, want)
	}
}
