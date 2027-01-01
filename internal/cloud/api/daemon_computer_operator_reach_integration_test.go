// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/testutil/remotetest"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// Both computers have signing keys. Only A (controller) adds B (host).
type reachBridge struct {
	operatorBridge
	cloud                  authFixture
	sourceID               remoteproto.ComputerID
	source, target         string
	sourceRing, targetRing *daemonAccountKeyring
	targetOptions          []daemon.Option
	arrivals, inFlight     atomic.Int64
	legacyProbes           atomic.Int64
}

func newReachBridge(
	t *testing.T,
	sourceLevel, targetLevel config.PermissionMode,
	legacyTarget bool,
	observe ...func(*http.Request),
) *reachBridge {
	t.Helper()
	return reachSetup{}.start(t, sourceLevel, targetLevel, legacyTarget, observe...)
}

type reachSetup struct {
	placement    bool
	sourceTools  []string
	holdReplies  *atomic.Bool
	toolFamilies bool
	longWait     bool
}

func (setup reachSetup) start(
	t *testing.T,
	sourceLevel, targetLevel config.PermissionMode,
	legacyTarget bool,
	observe ...func(*http.Request),
) *reachBridge {
	t.Helper()
	// IT-009 spends over 45 seconds waiting. Other journeys must be able to use the shared lab slot.
	if !setup.longWait {
		reserveDaemonLab(t)
	}
	b := &reachBridge{
		t:     t,
		cloud: newAuthFixtureWithReplica(t, remotetest.StartLocalReplica),
	}
	root := t.TempDir()
	sourceHome, targetHome := filepath.Join(root, "source"), filepath.Join(root, "target")
	fixture := filepath.Join(root, "agent.json")
	if setup.placement {
		writeOperatorAgentFixture(t, fixture, placementReviewTurns()...)
	} else {
		writeOperatorAgentFixture(t, fixture)
	}
	for _, level := range []config.PermissionMode{
		config.PermissionModeApproveAll, config.PermissionModeApproveEdits, config.PermissionModeAuto,
		config.PermissionModeApproveReads, config.PermissionModeDenyAll,
	} {
		var tools []string
		if level == sourceLevel {
			tools = setup.sourceTools
		}
		registerReachAgent(t, sourceHome, fixture, reachAgent(level), level, tools...)
	}
	registerReachAlwaysOn(t, sourceHome, config.PermissionModeApproveAll)
	registerReachAgent(t, targetHome, fixture, reachAgent(targetLevel), targetLevel)
	if setup.toolFamilies {
		registerReachAlwaysOn(t, targetHome, targetLevel)
	}
	b.targetOptions = []daemon.Option{daemon.WithRemoteTunnelMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == contract.RemoteReplyPollPath && setup.holdReplies != nil && setup.holdReplies.Load() {
				http.Error(w, "reply poll unavailable", http.StatusServiceUnavailable)
				return
			}
			if legacyTarget && r.URL.Path == contract.RemoteAgentReachPath {
				b.legacyProbes.Add(1)
				http.NotFound(w, r)
				return
			}
			if strings.HasPrefix(r.URL.Path, "/api/tools/") && strings.HasSuffix(r.URL.Path, "/invoke") {
				b.inFlight.Add(1)
				defer b.inFlight.Add(-1)
				b.arrivals.Add(1)
				for _, inspect := range observe {
					inspect(r)
				}
			}
			next.ServeHTTP(w, r)
		})
	})}
	b.controller, b.sourceRing = setup.startComputer(t, b.cloud, sourceHome)
	b.host, b.targetRing = setup.startComputer(t, b.cloud, targetHome, b.targetOptions...)
	provisionRegistryPro(t, b.cloud)
	b.sourceID = linkSessionComputer(t, b.controller)
	b.computer = linkSessionComputer(t, b.host)
	addAccountComputer(t, b.controller, b.computer)
	waitComputerRoute(t, b.controller, b.computer, remoteproto.RouteDirect)
	b.source = makeForwardingSource(t, b.controller, reachAgent(sourceLevel))
	b.target = makeForwardingSource(t, b.host, reachAgent(targetLevel))
	return b
}

func (setup reachSetup) startComputer(
	t *testing.T,
	cloud authFixture,
	home string,
	opts ...daemon.Option,
) (daemonAccountFixture, *daemonAccountKeyring) {
	t.Helper()
	if setup.placement {
		binary := e2e.BuildCompozyBinary(t)
		opts = append(opts, daemon.WithCompozyExecutableResolver(func() (string, error) { return binary, nil }))
		sample := fixedHostLoadSnapshot(8, 0.2, 16<<30, 12<<30)
		opts = append(opts, daemon.WithHostLoadSnapshotSource(newFixedHostLoadSource(cloud.clock.Now, sample)))
	}
	if setup.longWait {
		// Measure the session wait in real time. Keep the tunnel on the account fixture clock.
		opts = append(opts, daemon.WithMoveFixtureClocks(time.Now, cloud.clock.Now))
	}
	if !setup.toolFamilies {
		return startSessionComputer(t, cloud, home, false, opts...)
	}
	d, ring := startConfiguredDaemonAccount(t, cloud, home, daemonAccountBoot{
		direct: true, automation: true, options: opts,
		edit: func(editor *config.OverlayEditor) error {
			return editor.UpsertArrayTableItem([]string{"mcp_servers"}, "name", "reach-fixture", map[string]any{
				"command": "unused", "disabled": true,
			})
		},
	})
	progress := d.stream(t, contract.AccountSignInEventsPath, "")
	signInAccountDevice(t, cloud, d, progress, registryTestEmail)
	progress.cancel()
	return d, ring
}

func reachAgent(level config.PermissionMode) string { return "reach-" + string(level) }

const reachAlwaysOn = "reach-always-on"

func registerReachAlwaysOn(t *testing.T, home string, level config.PermissionMode) {
	t.Helper()
	paths, err := config.ResolveHomePathsFrom(home)
	if err != nil {
		t.Fatal(err)
	}
	source, err := config.LoadAgentDefFile(
		filepath.Join(paths.AgentsDir, reachAgent(level), config.AgentDefinitionFileName),
	)
	if err != nil {
		t.Fatal(err)
	}
	draft := config.AgentDefinitionDraftFromDef(source)
	draft.Name, draft.Kind = reachAlwaysOn, config.AgentKindAlwaysOn
	draft.Prompt = "You are " + reachAlwaysOn + "."
	draft.Permissions, draft.Tools = string(config.PermissionModeApproveAll), nil
	if _, err := config.DuplicateAgentDefinition(
		source,
		filepath.Join(paths.AgentsDir, reachAlwaysOn),
		draft,
	); err != nil {
		t.Fatal(err)
	}
}

func registerReachAgent(t *testing.T, home, fixture, name string, level config.PermissionMode, tools ...string) {
	t.Helper()
	registerComputerACP(t, home, acpmock.RegisterOptions{
		FixturePath: fixture, FixtureAgent: operatorTaskAgent, AgentName: name, ProviderName: acpmock.ProviderName,
		DiagnosticsPath: filepath.Join(home, "reach.jsonl"),
	})
	paths, err := config.ResolveHomePathsFrom(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.EditAgentDefFile(
		filepath.Join(paths.AgentsDir, name, "AGENT.md"),
		func(agent *config.AgentDef) error {
			agent.Permissions = string(level)
			if tools != nil {
				agent.Tools = tools
			}
			return nil
		},
	); err != nil {
		t.Fatal(err)
	}
}

// Use a distinct message that contains "ok" for each turn of the operator fixture.
func reachPrompt(t *testing.T, d daemonAccountFixture, sessionID, message string) acpmock.DiagnosticsRecord {
	t.Helper()
	var found acpmock.DiagnosticsRecord
	testutil.Eventually(t, "ACP receives "+message, 8*time.Second, func() bool {
		records, err := acpmock.ReadDiagnostics(filepath.Join(d.home, "reach.jsonl"))
		if err != nil {
			return false
		}
		for _, record := range acpmock.PromptDiagnostics(acpmock.DiagnosticsForCompozySession(records, sessionID)) {
			if strings.Contains(record.Prompt, message) {
				found = record
				return true
			}
		}
		return false
	})
	return found
}

// The callback runs while A is offline. The same home and keyring retain its identity.
func (b *reachBridge) restartSource(offline func()) {
	t := b.t
	t.Helper()
	// An operator stop keeps the sender stopped, so its answer would wait for the operator.
	b.controller.daemon.StopAsRestart()
	b.controller.stop()
	offline()
	b.controller, _ = startConfiguredDaemonAccount(
		t,
		b.cloud,
		b.controller.home,
		daemonAccountBoot{direct: true, keyring: b.sourceRing, options: []daemon.Option{
			// The recovery of a stopped sender reports its steps as information.
			daemon.WithLogger(slog.New(slog.NewTextHandler(t.Output(), nil))),
		}},
	)
	waitForHostLease(t, b.controller)
	waitComputerRoute(t, b.controller, b.computer, remoteproto.RouteDirect)
}

// The callback runs while B is offline. The same home and keyring retain its identity.
func (b *reachBridge) restartTarget(offline func()) {
	t := b.t
	t.Helper()
	b.host.stop()
	if offline != nil {
		offline()
	}
	b.host, _ = startConfiguredDaemonAccount(
		t,
		b.cloud,
		b.host.home,
		daemonAccountBoot{direct: true, keyring: b.targetRing, options: b.targetOptions},
	)
	waitForHostLease(t, b.host)
	b.setConnected(false)
	b.setConnected(true)
}

// Disconnect the tunnel without stopping either daemon or its active sessions.
func (b *reachBridge) setConnected(enabled bool) {
	t := b.t
	t.Helper()
	b.controller.uds(t, http.MethodPatch, computerAPI(b.computer), contract.PatchComputerRequest{Enabled: new(enabled)}).
		expect(t, http.StatusOK, string(b.computer))
	if enabled {
		waitComputerRoute(t, b.controller, b.computer, remoteproto.RouteDirect)
	}
}

// The source signed in first, so it is the admin. The host needs that trust to remove another device.
// This change writes the security snapshot on the host, so make it before a test holds the SQLite writer.
func (b *reachBridge) trustHost() {
	t := b.t
	t.Helper()
	b.controller.uds(t, http.MethodPatch, contract.AccountPath+"/devices/"+b.accountDevice(b.host),
		remoteproto.AccountDevicePatch{Admin: new(true)}).expect(t, http.StatusOK, `"admin":true`)
}

func (b *reachBridge) revokeSource() {
	t := b.t
	t.Helper()
	b.host.uds(t, http.MethodDelete, contract.RemoteDevicesPath+"/"+b.accountDevice(b.controller), nil).
		expect(t, http.StatusNoContent, "")
}

func (b *reachBridge) accountDevice(d daemonAccountFixture) string {
	t := b.t
	t.Helper()
	status := d.uds(t, http.MethodGet, contract.AccountPath, nil)
	status.expect(t, http.StatusOK, "signed_in")
	device := authJSON[contract.AccountStatusResponse](t, status).Device
	if device == nil {
		t.Fatal("computer has no account device")
	}
	return device.ID
}

func (b *reachBridge) call(caller string, id toolspkg.ToolID, input map[string]any) authReply {
	b.t.Helper()
	return b.beginCall(caller, id, input, 10*time.Second)()
}

// Start a real UDS call so the test can answer an approval or revoke the device.
// The caller specifies the deadline because session_wait can exceed the normal UDS timeout.
func (b *reachBridge) beginCall(
	caller string,
	id toolspkg.ToolID,
	input map[string]any,
	timeout time.Duration,
) func() authReply {
	t := b.t
	t.Helper()
	fields := map[string]any{"computer": string(b.computer)}
	maps.Copy(fields, input)
	payload, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(contract.ToolInvokeRequest{SessionID: caller, Input: payload})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"http://localhost"+computerInvokePath(id),
		bytes.NewReader(wire),
	)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Transport: b.controller.udsClient.Transport, Timeout: timeout}
	done := make(chan struct{})
	var reply authReply
	go func() {
		defer close(done)
		reply.Response, err = client.Do(req)
		if err == nil {
			reply.body, err = io.ReadAll(reply.Body)
			err = errors.Join(err, reply.Body.Close())
		}
	}()
	return func() authReply {
		t.Helper()
		testutil.Receive(t, id.String(), timeout, done)
		if err != nil {
			t.Fatal(err)
		}
		return reply
	}
}
