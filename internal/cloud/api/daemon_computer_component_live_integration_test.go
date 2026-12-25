// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"encoding/json/v2"
	"net/http"
	"net/url"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/testutil/remotetest"
	"github.com/compozy/compozy/internal/transcript"
)

const remoteLiveFrame = "component.live.frame"

func remoteLiveComponentJourney(t *testing.T) {
	t.Helper()
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the TypeScript extension fixture requires the Unix runtime lab")
	}
	f := newAuthFixtureWithReplica(t, remotetest.StartLocalReplica)
	host := startLiveComponentComputer(t, f)
	id := linkSessionComputer(t, host)
	sessionID := makeFixtureSession(t, host, "")
	promptFixtureSession(t, host, sessionID, "", "show action fence")

	controller, _ := startConfiguredDaemonAccount(
		t,
		f,
		filepath.Join(t.TempDir(), "live-controller"),
		daemonAccountBoot{},
	)
	progress := controller.stream(t, contract.AccountSignInEventsPath, "")
	device := signInAccountDevice(t, f, controller, progress, registryTestEmail).Device.ID
	progress.cancel()
	scopes := grantLiveComponentScope(t, host, id, remoteproto.DeviceID(device))
	addAccountComputer(t, controller, id)
	waitComputerRoute(t, controller, id, remoteproto.RouteDirect)
	if granted := readControllerComputer(t, controller, id).Scopes; !slices.Equal(granted, scopes) {
		t.Fatalf("remote component credential scopes = %v, want %v", granted, scopes)
	}

	// The agent switch works with the session scope while the agent definitions stay closed.
	controller.uds(t, http.MethodGet, bridgeAPI(id, "/api/sessions/agent-choices"), nil).
		expect(t, http.StatusOK, computerFixtureAgent)
	expectSettingsScopeDenied(t, controller.uds(t, http.MethodGet, bridgeAPI(id, "/api/agents"), nil))

	path := bridgeAPI(id, controllerSessions+"/"+sessionID)
	blockID := resolveRemoteLiveComponent(t, controller, path)
	live := controller.uds(t, http.MethodPost, path+"/components/"+blockID+"/live", nil)
	live.expect(t, http.StatusOK, "stream_token")
	opened := authJSON[contract.OpenSessionComponentLiveResponse](t, live)

	// Panel controls share the session scope, but a transcript component is not a panel.
	panelStream := bridgeAPI(id, "/api/cmd-palette/view-sessions/"+opened.ViewSession+
		"/stream?token="+url.QueryEscape(opened.StreamToken))
	active := controller.uds(t, http.MethodGet, panelStream, nil)
	expectPanelStreamError(t, active, http.StatusForbidden, "session_forbidden")
	assertRemoteLiveEvent(t, controller, path+"/components/"+blockID+"/live/"+opened.ViewSession, &opened)
	closed := controller.uds(t, http.MethodGet, panelStream, nil)
	expectPanelStreamError(t, closed, http.StatusGone, "session_gone")

	palette := bridgeAPI(id, "/api/cmd-palette/views/fixture/open")
	expectSettingsScopeDenied(t,
		controller.uds(t, http.MethodPost, palette, contract.CmdPaletteViewSessionOpenRequest{}))
}

func expectSettingsScopeDenied(t *testing.T, denied authReply) {
	t.Helper()
	problem := authJSON[contract.ErrorPayload](t, denied)
	scope := problem.Details["scope"]
	if denied.StatusCode != http.StatusForbidden || problem.Code != "remote_scope_denied" ||
		scope != string(remoteproto.ScopeSettings) {
		t.Fatalf("settings route returned HTTP %d, code %q, scope %q", denied.StatusCode, problem.Code, scope)
	}
}

func expectPanelStreamError(t *testing.T, reply authReply, status int, code string) {
	t.Helper()
	problem := authJSON[contract.CmdPaletteError](t, reply)
	if reply.StatusCode != status || problem.Error != code {
		t.Fatalf("panel stream returned HTTP %d %q, want HTTP %d %q", reply.StatusCode, problem.Error, status, code)
	}
}

func startLiveComponentComputer(t *testing.T, f authFixture) daemonAccountFixture {
	t.Helper()
	hostHome := filepath.Join(t.TempDir(), "live-host")
	registerComputerACP(t, hostHome, acpmock.RegisterOptions{
		FixturePath: filepath.Join(
			"..",
			"..",
			"testutil",
			"acpmock",
			"testdata",
			"browser_transcript_components_fixture.json",
		),
		FixtureAgent: "transcript-components-agent",
		AgentName:    computerFixtureAgent,
		ProviderName: acpmock.ProviderName,
	})
	// acpmock connects to hosted MCP at session creation when any fixture turn uses native tools.
	binary := e2e.BuildCompozyBinary(t)
	host, _ := startSessionComputer(t, f, hostHome, false,
		daemon.WithCompozyExecutableResolver(func() (string, error) { return binary, nil }))
	fixture := e2e.BuildTranscriptComponentLiveFixture(
		t,
		t.TempDir(),
		"0.1.0",
		filepath.Join(t.TempDir(), "renders.log"),
	)
	reply := host.uds(t, http.MethodPost, "/api/extensions", contract.InstallExtensionRequest{
		Source:          contract.InstallExtensionSourceLocalPath,
		Ref:             fixture.GenerationDir,
		Enable:          true,
		AllowUnverified: true,
	})
	reply.expect(t, http.StatusCreated, e2e.TranscriptFixtureName)
	if install := authJSON[contract.InstallExtensionResponse](t, reply); !install.Extension.Enabled {
		t.Fatalf("live fixture is inactive: %+v", install.EnableError)
	}
	return host
}

func grantLiveComponentScope(
	t *testing.T, host daemonAccountFixture, id remoteproto.ComputerID, device remoteproto.DeviceID,
) []remoteproto.Scope {
	t.Helper()
	scopes := []remoteproto.Scope{remoteproto.ScopeSessions}
	host.uds(t, http.MethodPatch, contract.AccountPath+"/devices/"+string(device), remoteproto.AccountDevicePatch{
		Scopes: map[remoteproto.ComputerID][]remoteproto.Scope{id: scopes},
	}).expect(t, http.StatusOK, string(device))
	testutil.Eventually(t, "host applies sessions-only device grant", 6*time.Second, func() bool {
		return slices.Equal(snapshotScopes(readRemoteHostSnapshot(t, host), device), scopes)
	})
	return scopes
}

func resolveRemoteLiveComponent(t *testing.T, controller daemonAccountFixture, path string) string {
	t.Helper()
	var entryKey string
	testutil.Eventually(t, "remote assistant's component fence", 10*time.Second, func() bool {
		reply := controller.uds(t, http.MethodGet, path+"/transcript", nil)
		if reply.StatusCode != http.StatusOK {
			return false
		}
		page := authJSON[contract.SessionTranscriptResponse](t, reply)
		for i := range page.Entries {
			entry := &page.Entries[i]
			if slices.ContainsFunc(entry.Message.Parts, func(part transcript.UIMessagePart) bool {
				return strings.Contains(part.Text, "Ext_Fixture_IssueCard")
			}) {
				entryKey = entry.Message.ID
				return true
			}
		}
		return false
	})
	reply := controller.uds(t, http.MethodPost, path+"/components/resolve", contract.ResolveSessionComponentRequest{
		EntryKey: entryKey, NodePath: "root", Component: e2e.TranscriptFixtureID,
		Props: []byte(`{"id":"ENG-142","status":"actions"}`),
	})
	reply.expect(t, http.StatusOK, "block_id")
	return authJSON[contract.ResolveSessionComponentResponse](t, reply).Record.BlockID
}

func assertRemoteLiveEvent(
	t *testing.T, controller daemonAccountFixture, path string, opened *contract.OpenSessionComponentLiveResponse,
) {
	t.Helper()
	stream := controller.stream(t, path+"/stream?token="+url.QueryEscape(opened.StreamToken), "")
	defer stream.cancel()
	replay := stream.next(t)
	if replay.Event != remoteLiveFrame || decodeRemoteLiveFrame(t, replay.Data).Block == nil {
		t.Fatalf("first remote live event = %q", replay.Event)
	}
	headers := map[string]string{contract.SessionComponentLiveTokenHeader: opened.LiveToken}
	target := "http://localhost" + path
	body := contract.SessionComponentLiveEventRequest{
		Handler: "handler_1", Args: []any{}, Revision: opened.FirstFrame.Revision, Seq: 4,
	}
	accountDaemonRequest(t, controller.udsClient, http.MethodPost, target+"/events", body, headers).
		expect(t, http.StatusAccepted, `"accepted":true`)
	next := stream.next(t)
	if frame := decodeRemoteLiveFrame(
		t,
		next.Data,
	); next.Event != remoteLiveFrame || frame.InReplyTo != 4 ||
		frame.Patch == nil {
		t.Fatalf("remote live handler reply = %q revision %q reply %d", next.Event, frame.Revision, frame.InReplyTo)
	}
	accountDaemonRequest(t, controller.udsClient, http.MethodDelete, target, nil, headers).
		expect(t, http.StatusOK, `"closed":true`)
	closed := stream.next(t)
	if closed.Event != "component.live.closed" {
		t.Fatalf("remote live close event = %q", closed.Event)
	}
}

func decodeRemoteLiveFrame(t *testing.T, raw []byte) cmdpalette.ViewFrame {
	t.Helper()
	var frame cmdpalette.ViewFrame
	if err := json.Unmarshal(raw, &frame); err != nil {
		t.Fatal(err)
	}
	return frame
}
