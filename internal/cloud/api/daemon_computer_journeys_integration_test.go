// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"bytes"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	shellquote "github.com/kballard/go-shellquote"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cli"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/sse"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/testutil/remotetest"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	computerFixtureAgent  = "remote-computer-fixture"
	computerFixtureText   = "Per job. The retry budget caps attempts across a job's requests."
	computerFixturePrompt = "What is the retry budget?"
)

func TestDaemonComputerJourneys(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	t.Run("Should operate a live remote component with only sessions:operate [IT-032]", remoteLiveComponentJourney)
	t.Run("Should keep one local child after a failed automatic transfer [IT-010]", automaticSubagentFallback)
	t.Run("Should switch the CLI and resume a session stream when direct connectivity drops", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixtureWithReplica(t, remotetest.StartLocalReplica)
		host, _ := startSessionComputer(t, f, filepath.Join(root, "route-host"), true)
		id := linkSessionComputer(t, host)
		forward := fixedFixtureForward(readRemoteDaemonStatus(t, host).Listener)
		home := filepath.Join(root, "route-controller")
		controller, registry := startComputerController(t, f, home, registryTestEmail, forward)
		addAccountComputer(t, controller, id)
		addFixtureForward(t, registry, id)
		controller.uds(t, http.MethodPatch, computerAPI(id), contract.PatchComputerRequest{Name: new(controllerTestName)}).
			expect(t, http.StatusOK, controllerTestName)
		waitComputerRoute(t, controller, id, remoteproto.RouteDirect)
		// E2E-005. This command uses the controller's actual Unix socket and route state.
		assertCLIComputerRoute(t, controller.home, remoteproto.RouteDirect)
		session := makeFixtureSession(t, host, "")
		path := controllerSessions + "/" + session + "/stream?frames=raw&limit=100"
		original := controller.stream(t, bridgeAPI(id, path), "")
		last := awaitNumberedComputerEvent(t, original)

		// IT-034. Safety Invariants 1, 2, 15 and 18. The target and Last-Event-ID survive a route change.
		host.uds(t, http.MethodPatch, contract.RemotePath, contract.RemotePatchRequest{Direct: new(false)}).
			expect(t, http.StatusOK, `"enabled":false`)
		testutil.Eventually(t, "CLI reports SSH within ten seconds", 10*time.Second, func() bool {
			row := cliComputerStatus(t, controller.home)
			return row.RouteInUse != nil && row.RouteInUse.Kind == remoteproto.RouteSSH &&
				hasCurrentComputerRoute(row.Routes, remoteproto.RouteSSH)
		})
		original.cancel()
		promptFixtureSession(t, host, session, "", computerFixturePrompt)
		resumed := controller.stream(t, bridgeAPI(id, path), last.ID)
		t.Cleanup(resumed.cancel)
		canonical := host.stream(t, path, last.ID)
		t.Cleanup(canonical.cancel)
		for {
			want := awaitNumberedComputerEvent(t, canonical)
			got := awaitNumberedComputerEvent(t, resumed)
			if want.ID != got.ID || want.Event != got.Event || !bytes.Equal(want.Data, got.Data) {
				t.Fatalf("replayed event %s/%s differs from target %s/%s", got.Event, got.ID, want.Event, want.ID)
			}
			if bytes.Contains(want.Data, []byte("Per job.")) {
				break
			}
		}
		assertTargetedSessionCLI(t, controller, id, session)
	})

	t.Run("Should finish a session turn while the controller is stopped", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixtureWithReplica(t, remotetest.StartLocalReplica)
		host, _ := startSessionComputer(t, f, filepath.Join(root, "turn-host"), true)
		id := linkSessionComputer(t, host)
		home := filepath.Join(root, "turn-controller")
		controller, ring := startConfiguredDaemonAccount(t, f, home, daemonAccountBoot{})
		progress := controller.stream(t, contract.AccountSignInEventsPath, "")
		signInAccountDevice(t, f, controller, progress, registryTestEmail)
		progress.cancel()
		addAccountComputer(t, controller, id)
		waitComputerRoute(t, controller, id, remoteproto.RouteDirect)
		base := "/c/" + string(id)
		// IT-037. Safety Invariants 1, 11 and 16. Controller shutdown ends transport while host work continues.
		session := makeFixtureSession(t, controller, base)
		startFixturePrompt(t, controller, session, base, computerFixturePrompt)
		controller.stop()
		transcript := controllerSessions + "/" + session + "/transcript"
		testutil.Eventually(t, "the host completes the admitted turn", 10*time.Second, func() bool {
			reply := host.uds(t, http.MethodGet, transcript, nil)
			return reply.StatusCode == http.StatusOK && bytes.Contains(reply.body, []byte(computerFixtureText))
		})
		restarted, _ := startConfiguredDaemonAccount(t, f, home, daemonAccountBoot{keyring: ring})
		waitComputerRoute(t, restarted, id, remoteproto.RouteDirect)
		reply := restarted.uds(t, http.MethodGet, base+transcript, nil)
		reply.expect(t, http.StatusOK, computerFixtureText)
		if !bytes.Contains(reply.body, []byte(computerFixturePrompt)) {
			t.Fatalf("the host transcript lost the admitted prompt: %s", reply.body)
		}
	})

	// IT-090. Rule 14 blocks new sessions while preserving durable history.
	t.Run("Should keep local sessions readable when this computer becomes a controller", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixtureWithReplica(t, remotetest.StartLocalReplica)
		host, _ := startSessionComputer(t, f, filepath.Join(root, "settings-host"), false)
		id := linkSessionComputer(t, host)
		controller, _ := startComputerController(
			t,
			f,
			filepath.Join(root, "settings-controller"),
			registryTestEmail,
			nil,
		)
		old := makeSessionIDs(t, controller, "Controller history")
		patch := contract.PatchLocalComputerRequest{RunAgents: new(false)}
		local := contract.ComputersPath + "/local"
		controller.uds(t, http.MethodPatch, local, patch).expect(t, http.StatusBadRequest, "config_invalid")
		addAccountComputer(t, controller, id)
		controller.request(t, http.MethodGet, contract.ComputersPath, nil).
			expect(t, http.StatusOK, `"distribute_subagents":false`)
		controller.uds(t, http.MethodPatch, local, patch).expect(t, http.StatusOK, `"run_agents":false`)
		controller.request(t, http.MethodPatch, local, contract.PatchLocalComputerRequest{
			DistributeSubagents: new(true),
		}).expect(t, http.StatusOK, `"run_agents":false`)
		controller.uds(t, http.MethodPatch, local, map[string]any{"distribute_subagents": "false"}).
			expect(t, http.StatusBadRequest, "invalid_computer_request")
		controller.request(t, http.MethodPatch, local, map[string]any{"distribute_subagents": false, "unknown": true}).
			expect(t, http.StatusBadRequest, "invalid_computer_request")
		controller.uds(t, http.MethodGet, contract.ComputersPath, nil).
			expect(t, http.StatusOK, `"distribute_subagents":true`)
		controller.uds(t, http.MethodPatch, local, contract.PatchLocalComputerRequest{
			DistributeSubagents: new(false),
		}).expect(t, http.StatusOK, `"distribute_subagents":false`)
		controller.uds(t, http.MethodPost, controllerSessions, contract.CreateSessionRequest{
			Scope: "user", AgentName: config.DefaultAgentName, Name: "Rejected controller session",
		}).expect(t, http.StatusConflict, "local_execution_disabled")
		expectComputerSessions(
			t,
			controller.uds(t, http.MethodGet, controllerSessions+"?all_workspaces=true", nil),
			old,
		)
	})
}

// TestDaemonComputerLiveResourcePlacement exercises IT-091 and AST-002 with injected fixed
// host load snapshots so auto placement, winner selection, and resource saturation checks are
// deterministic regardless of ambient CI runner load.
func TestDaemonComputerLiveResourcePlacement(t *testing.T) {
	t.Parallel()
	t.Run("Should preview and start with the agent of the selected checkout [IT-001]", func(t *testing.T) {
		t.Parallel()
		roots := []string{prepareOperatorProject(t, t.TempDir()), prepareOperatorProject(t, t.TempDir())}
		const origin = "https://github.com/compozy/two-checkouts.git"
		options := placementLabOptions()
		options.targetUnregistered = true
		lab := newMoveDaemonLab(t, t.TempDir(), nil, options)
		preferPlacementTarget(t, &lab)
		var selected, agent string
		for i, root := range roots {
			runMoveGit(t, root, "remote", "add", "origin", origin)
			name := "checkout-" + strconv.Itoa(i)
			dir := filepath.Join(root, ".compozy", "agents", name)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			def := "---\nname: " + name + "\nprovider: " + acpmock.ProviderName + "\n---\nReview this project.\n"
			if err := os.WriteFile(filepath.Join(dir, "AGENT.md"), []byte(def), 0o600); err != nil {
				t.Fatal(err)
			}
			if id := registerNamedWorkspace(t, lab.source, root, name); id > selected {
				selected, agent = id, name
			}
		}
		// Origin lookup alone selects the first ID, which does not contain this agent.
		preview := lab.source.uds(t, http.MethodPost, contract.ComputersPath+"/placement",
			contract.ComputerPlacementRequest{Workspace: selected, AgentName: agent})
		preview.expect(t, http.StatusOK, selected)
		if got := authJSON[contract.ComputerPlacementResponse](t, preview); got.ComputerID != computers.LocalID ||
			got.WorkspaceID != selected {
			t.Fatalf("preview for %s: %+v", selected, got)
		}
		create := lab.source.uds(t, http.MethodPost, controllerSessions,
			contract.CreateSessionRequest{Workspace: selected, AgentName: agent, Computer: "auto"})
		create.expect(t, http.StatusCreated, selected)
		if got := authJSON[contract.SessionResponse](t, create); got.ComputerID != computers.LocalID ||
			got.Session.WorkspaceID != selected || got.Session.AgentName != agent {
			t.Fatalf("session for %s: %+v", selected, got)
		}
	})
	// IT-091. Rules 13 and 16, Safety Invariants 5, 11 and 16. Auto operates on
	// the winning computer in the workspace that owns the project there.
	t.Run("Should place a session using live resources and the matching repository", func(t *testing.T) {
		t.Parallel()
		reserveDaemonLab(t)
		// This subtest owns both the project directories and the daemons that watch them.
		// Register the directory cleanup before either daemon starts.
		root := t.TempDir()
		const memGiB uint64 = 1 << 30
		f := newAuthFixtureWithReplica(t, remotetest.StartLocalReplica)
		localHealthy := fixedHostLoadSnapshot(8, 0.25, 16*memGiB, 12*memGiB)
		remoteHealthy := fixedHostLoadSnapshot(8, 0.20, 16*memGiB, 12*memGiB)
		localLoad := newFixedHostLoadSource(f.clock.Now, localHealthy)
		remoteLoad := newFixedHostLoadSource(f.clock.Now, remoteHealthy)

		host, _ := startSessionComputer(
			t, f, filepath.Join(root, "placement-host"), true,
			daemon.WithHostLoadSnapshotSource(remoteLoad),
		)
		id := linkSessionComputer(t, host)
		home := filepath.Join(root, "placement-controller")
		configureComputerACP(t, home)
		forward := fixedFixtureForward(readRemoteDaemonStatus(t, host).Listener)
		controller, registry := startComputerController(
			t, f, home, registryTestEmail, forward,
			daemon.WithHostLoadSnapshotSource(localLoad),
		)
		addAccountComputer(t, controller, id)
		waitComputerRoute(t, controller, id, remoteproto.RouteDirect)
		localWorkspace := registerPlacementProject(t, controller, "https://github.com/compozy/placement-fixture.git")
		remoteWorkspace := registerPlacementProject(t, host, "git@github.com:compozy/placement-fixture.git")
		controller.uds(t, http.MethodPatch, contract.ComputersPath+"/local", contract.PatchLocalComputerRequest{
			LoadBalancing: new(true), LoadBalancingWeight: new(50),
		}).expect(t, http.StatusOK, `"load_balancing_weight":50`)
		controller.uds(t, http.MethodPatch, computerAPI(id), contract.PatchComputerRequest{
			Weight: new(50),
		}).expect(t, http.StatusOK, `"load_balancing_weight":50`)

		assertFixedHostResources(t, controller, contract.HostResourcesPath, f.clock.Now(), localHealthy)
		assertFixedHostResources(t, controller, bridgeAPI(id, contract.HostResourcesPath), f.clock.Now(), remoteHealthy)

		// IT-001. The two computers have equal preference, but only B has a free slot after the first create.
		controller.uds(t, http.MethodPatch, contract.HostLimitsPath, contract.PatchHostLimitsRequest{AutomaticLimit: new(1)}).
			expect(t, 200, `"effective":1`)
		host.uds(t, http.MethodPatch, contract.HostLimitsPath, contract.PatchHostLimitsRequest{AutomaticLimit: new(2)}).
			expect(t, 200, `"effective":2`)
		assertAutoComputerSession(
			t,
			controller,
			controller,
			localWorkspace,
			localWorkspace,
			computers.LocalID,
			"local_available",
		)
		remoteSession := assertAutoComputerSession(
			t,
			controller,
			host,
			localWorkspace,
			remoteWorkspace,
			id,
			"local_full",
		)
		preview := controller.uds(
			t,
			http.MethodPost,
			contract.ComputersPath+"/placement",
			contract.ComputerPlacementRequest{Workspace: localWorkspace, AgentName: computerFixtureAgent},
		)
		preview.expect(t, http.StatusOK, "local_full")
		// An idle direct session occupies no slot. A second automatic start holds the last slot of B.
		assertAutoComputerSession(t, controller, host, localWorkspace, remoteWorkspace, id, "local_full")
		queued := controller.uds(
			t,
			http.MethodPost,
			controllerSessions,
			contract.CreateSessionRequest{Workspace: localWorkspace, AgentName: computerFixtureAgent, Computer: "auto"},
		)
		queued.expect(t, http.StatusCreated, "all_full")
		if got := authJSON[contract.SessionResponse](t, queued); got.ComputerID != computers.LocalID {
			t.Fatalf("queue = %+v", got)
		}
		for _, computer := range []daemonAccountFixture{controller, host} {
			computer.uds(t, http.MethodPatch, contract.HostLimitsPath, contract.PatchHostLimitsRequest{AutomaticLimit: new(5)}).
				expect(t, 200, "configured")
		}

		// AST-002: Auto considers live connectivity independently of a service warning.
		remoteLoad.set(remoteHealthy)
		if err := registry.AddSSHRoute(t.Context(), id, store.ComputerRoute{
			Kind: remoteproto.RouteSSH, Address: "fixture@testhost",
			SSH: &store.ComputerSSHTarget{User: "fixture", Port: 22, ServiceWarning: "linger_off"},
		}); err != nil {
			t.Fatal(err)
		}
		host.uds(t, http.MethodPatch, contract.RemotePath, contract.RemotePatchRequest{Direct: new(false)}).
			expect(t, http.StatusOK, `"enabled":false`)
		testutil.Eventually(t, "connected SSH computer shows a service warning", 9*time.Second, func() bool {
			view := readControllerComputer(t, controller, id)
			return view.Status == string(computers.NeedsAttention) &&
				view.RouteInUse != nil && view.RouteInUse.Kind == remoteproto.RouteSSH
		})
		controller.uds(t, http.MethodPatch, contract.ComputersPath+"/local", contract.PatchLocalComputerRequest{
			RunAgents: new(false),
		}).expect(t, http.StatusOK, `"run_agents":false`)

		reply := controller.uds(t, http.MethodPost, contract.ComputersPath+"/placement",
			contract.ComputerPlacementRequest{Workspace: localWorkspace, AgentName: computerFixtureAgent})
		reply.expect(t, http.StatusOK, string(id))
		if placement := authJSON[contract.ComputerPlacementResponse](t, reply); placement.ComputerID != id ||
			placement.WorkspaceID != remoteWorkspace {
			t.Fatalf("Auto selected the wrong SSH computer/workspace: %+v", placement)
		}

		// Saturated SSH resources fail placement with explicit resource reasons rather than service warnings.
		remoteLoad.set(fixedHostLoadSnapshot(8, 0.98, 16*memGiB, 12*memGiB))
		assertPlacementRejected(t, controller, localWorkspace, id, "cpu_busy")
		remoteLoad.set(fixedHostLoadSnapshot(8, 0.20, 16*memGiB, 512<<20))
		assertPlacementRejected(t, controller, localWorkspace, id, "memory_busy")
		controller.stop()
		stored := host.uds(t, http.MethodGet, controllerSessions+"/"+remoteSession, nil)
		stored.expect(t, 200, "local_full")
		reason := authJSON[contract.SessionResponse](t, stored).Session.Placement
		if reason == nil || reason.Limit != 1 || reason.Occupied != 1 || reason.FromComputerID != "" {
			t.Fatalf("stored placement = %+v", reason)
		}
	})
}

func assertTargetedSessionCLI(
	t *testing.T,
	controller daemonAccountFixture,
	id remoteproto.ComputerID,
	session string,
) {
	t.Helper()
	// IT-092. Safety Invariant 11. The CLI selects through the same account-scoped UDS bridge.
	var list, stderr bytes.Buffer
	code := cli.ExecuteContextInHome(t.Context(), controller.home, []string{
		"session", "list", "--computer", controllerTestName, "--json",
	}, &list, &stderr)
	var sessions []struct {
		contract.SessionPayload
		ComputerID remoteproto.ComputerID `json:"computer_id"`
	}
	path := controllerSessions + "?all_workspaces=true&state=active"
	reply := controller.uds(t, http.MethodGet, bridgeAPI(id, path), nil)
	reply.expect(t, http.StatusOK, session)
	want := authJSON[contract.SessionCatalogResponse](t, reply).Sessions
	if code != 0 || json.Unmarshal(list.Bytes(), &sessions) != nil || len(sessions) != 1 || len(want) != 1 ||
		sessions[0].ComputerID != id || !reflect.DeepEqual(sessions[0].SessionPayload, want[0]) {
		t.Fatalf(
			"targeted CLI list exit %d, stdout %s, stderr %s, bridge %s",
			code,
			list.Bytes(),
			stderr.Bytes(),
			reply.body,
		)
	}
	list.Reset()
	stderr.Reset()
	code = cli.ExecuteContextInHome(t.Context(), controller.home, []string{
		"daemon", "start", "--computer", controllerTestName, "--json",
	}, &list, &stderr)
	if code != 2 || !bytes.Contains(append(list.Bytes(), stderr.Bytes()...), []byte(`"flag_not_applicable"`)) {
		t.Fatalf("daemon start exit %d, stdout %s, stderr %s", code, list.Bytes(), stderr.Bytes())
	}
}

func registerPlacementProject(t *testing.T, computer daemonAccountFixture, origin string) string {
	t.Helper()
	project := prepareOperatorProject(t, t.TempDir())
	command := exec.CommandContext(t.Context(), "git", "remote", "add", "origin", origin)
	command.Dir = project
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("configure the project origin: %v: %s", err, out)
	}
	return registerOperatorWorkspace(t, computer, project)
}

type fixedHostLoadSource struct {
	mu       sync.RWMutex
	snapshot admission.LoadSnapshot
	now      func() time.Time
}

func newFixedHostLoadSource(now func() time.Time, snapshot admission.LoadSnapshot) *fixedHostLoadSource {
	return &fixedHostLoadSource{snapshot: snapshot, now: now}
}

func (s *fixedHostLoadSource) set(snapshot admission.LoadSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshot = snapshot
}

func (s *fixedHostLoadSource) Snapshot() admission.LoadSnapshot {
	s.mu.RLock()
	snapshot := s.snapshot
	s.mu.RUnlock()
	if snapshot.SampledAt.IsZero() && s.now != nil {
		snapshot.SampledAt = s.now().UTC()
	}
	return snapshot
}

func fixedHostLoadSnapshot(cpus int, normalizedLoad float64, memTotal, memAvailable uint64) admission.LoadSnapshot {
	return admission.LoadSnapshot{
		Enabled:        true,
		Supported:      true,
		LogicalCPUs:    cpus,
		Load1:          normalizedLoad * float64(cpus),
		NormalizedLoad: normalizedLoad,
		Memory:         admission.MemorySnapshot{Total: memTotal, Available: memAvailable},
	}
}

func assertFixedHostResources(
	t *testing.T,
	controller daemonAccountFixture,
	path string,
	now time.Time,
	want admission.LoadSnapshot,
) {
	t.Helper()
	reply := controller.uds(t, http.MethodGet, path, nil)
	reply.expect(t, http.StatusOK, "sampled_at")
	sample := authJSON[contract.HostResourcesResponse](t, reply)
	if sample.CPUUtil == nil || sample.MemTotal == nil || sample.MemAvailable == nil {
		t.Fatalf("%s returned incomplete host resources: %s", path, reply.body)
	}
	if sample.CPUCount != want.LogicalCPUs || *sample.CPUUtil != want.NormalizedLoad ||
		*sample.MemTotal != want.Memory.Total || *sample.MemAvailable != want.Memory.Available ||
		!sample.SampledAt.Equal(now.UTC()) {
		t.Fatalf("%s = %+v, want cpus=%d cpu=%.2f mem=%d/%d at %s",
			path, sample, want.LogicalCPUs, want.NormalizedLoad,
			want.Memory.Available, want.Memory.Total, now.UTC())
	}
}

func assertPlacementRejected(
	t *testing.T,
	controller daemonAccountFixture,
	workspace string,
	id remoteproto.ComputerID,
	wantReason string,
) {
	t.Helper()
	reply := controller.uds(t, http.MethodPost, contract.ComputersPath+"/placement",
		contract.ComputerPlacementRequest{Workspace: workspace, AgentName: computerFixtureAgent})
	reply.expect(t, http.StatusConflict, "no_eligible_computer")
	failure := authJSON[contract.ErrorPayload](t, reply)
	if got := failure.Details[string(computers.LocalID)]; got != "local_execution_disabled" {
		t.Fatalf("local placement reason = %q, want local_execution_disabled (%s)", got, reply.body)
	}
	if got := failure.Details[string(id)]; got != wantReason {
		t.Fatalf("remote placement reason = %q, want %q (%s)", got, wantReason, reply.body)
	}
}

func assertAutoComputerSession(
	t *testing.T,
	controller, target daemonAccountFixture,
	source, workspace string,
	id remoteproto.ComputerID,
	reason string,
) string {
	t.Helper()
	preview := controller.uds(
		t,
		http.MethodPost,
		contract.ComputersPath+"/placement",
		contract.ComputerPlacementRequest{
			Workspace: source, AgentName: computerFixtureAgent,
		},
	)
	preview.expect(t, http.StatusOK, string(id))
	placement := authJSON[contract.ComputerPlacementResponse](t, preview)
	if placement.ComputerID != id || placement.WorkspaceID != workspace || placement.Reason != reason {
		t.Fatalf("Auto preview = %+v, want %s in %s", placement, id, workspace)
	}
	created := controller.uds(t, http.MethodPost, controllerSessions, contract.CreateSessionRequest{
		Scope:     "workspace",
		Workspace: source,
		AgentName: computerFixtureAgent,
		Computer:  "auto",
		Name:      "Auto placement",
	})
	created.expect(t, http.StatusCreated, "Auto placement")
	result := authJSON[contract.SessionResponse](t, created)
	if result.ComputerID != id || result.Session.WorkspaceID != workspace || result.Session.Placement == nil ||
		result.Session.Placement.Reason != reason {
		t.Fatalf("Auto session = %+v, want %s in %s", result, id, workspace)
	}
	target.uds(t, http.MethodGet, controllerSessions+"/"+result.Session.ID, nil).
		expect(t, http.StatusOK, "Auto placement")
	return result.Session.ID
}

func configureComputerACP(t *testing.T, home string) {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate the remote computer integration fixture")
	}
	fixture := filepath.Join(
		filepath.Dir(file),
		"../../testutil/acpmock/testdata/browser_session_messages_fixture.json",
	)
	registerComputerACP(t, home, acpmock.RegisterOptions{
		FixturePath: fixture, FixtureAgent: "session-message-receiver", AgentName: computerFixtureAgent,
		ProviderName: acpmock.ProviderName,
	})
}

func registerComputerACP(t *testing.T, home string, options acpmock.RegisterOptions) {
	t.Helper()
	paths, err := config.ResolveHomePathsFrom(home)
	if err != nil {
		t.Fatal(err)
	}
	registration, err := acpmock.Register(paths, options)
	if err != nil {
		t.Fatal(err)
	}
	target, err := config.ResolveConfigWriteTarget(paths, "", config.WriteScopeUser, "")
	if err != nil {
		t.Fatal(err)
	}
	provider := acpmock.ProviderConfig(registration.DriverPath)
	if _, err := config.EditConfigOverlay(paths, "", target, func(editor *config.OverlayEditor) error {
		return editor.SetTable([]string{"providers", acpmock.ProviderName}, map[string]any{
			"command":       provider.Command,
			"display_name":  provider.DisplayName,
			"harness":       string(provider.Harness),
			"auth_mode":     string(provider.AuthMode),
			"none_security": string(provider.NoneSecurity),
		})
	}); err != nil {
		t.Fatalf("configure the session fixture provider: %v", err)
	}
}

func makeFixtureSession(t *testing.T, controller daemonAccountFixture, prefix string) string {
	t.Helper()
	reply := controller.uds(t, http.MethodPost, prefix+controllerSessions, contract.CreateSessionRequest{
		Scope: "user", AgentName: computerFixtureAgent, Name: "Remote session",
	})
	reply.expect(t, http.StatusCreated, "session")
	id := authJSON[contract.SessionResponse](t, reply).Session.ID
	testutil.Eventually(t, "the host session is available", 6*time.Second, func() bool {
		status := controller.uds(t, http.MethodGet, prefix+controllerSessions+"/"+id+"/status", nil)
		return status.StatusCode == http.StatusOK &&
			!bytes.Contains(status.body, []byte(`"state":"pending"`))
	})
	return id
}

func promptFixtureSession(t *testing.T, controller daemonAccountFixture, id, prefix, message string) {
	t.Helper()
	reply := controller.uds(t, http.MethodPost, fixturePromptPath(prefix, id), fixturePrompt(message))
	reply.expect(t, http.StatusOK, "finish")
}

func startFixturePrompt(t *testing.T, controller daemonAccountFixture, id, prefix, message string) {
	t.Helper()
	body, err := json.Marshal(fixturePrompt(message))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost,
		controller.httpBase+fixturePromptPath(prefix, id), bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := controller.httpClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("remote prompt response = HTTP %d %s", response.StatusCode, response.Header.Get("Content-Type"))
	}
}

func fixturePromptPath(prefix, id string) string {
	return prefix + "/api/workspaces/" + workspaceaccess.UserSelector + "/sessions/" + id + "/prompt"
}

func fixturePrompt(message string) contract.SendPromptRequest {
	return contract.SendPromptRequest{
		Message:        message,
		MessageID:      "m_remote_fixture",
		IdempotencyKey: "k_remote_fixture",
		Runtime:        &contract.PromptRuntimeSelectionPayload{Provider: acpmock.ProviderName},
	}
}

func awaitNumberedComputerEvent(t *testing.T, stream accountIntegrationStream) sse.Event {
	t.Helper()
	return stream.until(t, func(event sse.Event) bool {
		_, err := strconv.ParseUint(event.ID, 10, 64)
		return err == nil
	})
}

func assertCLIComputerRoute(t *testing.T, home string, expected remoteproto.RouteKind) {
	t.Helper()
	status := cliComputerStatus(t, home)
	if status.RouteInUse == nil || status.RouteInUse.Kind != expected ||
		!hasCurrentComputerRoute(status.Routes, expected) {
		t.Fatalf("CLI computer status = %+v, want in_use on %s", status, expected)
	}
}

func hasCurrentComputerRoute(routes []contract.ComputerRoute, expected remoteproto.RouteKind) bool {
	for _, route := range routes {
		if route.Kind == expected && route.InUse {
			return true
		}
	}
	return false
}

func cliComputerStatus(t *testing.T, home string) contract.Computer {
	t.Helper()
	var output, stderr bytes.Buffer
	if code := cli.ExecuteContextInHome(t.Context(), home, []string{"computer", "status", controllerTestName, "--json"},
		&output, &stderr); code != 0 {
		t.Fatalf("computer status exit %d: %s", code, stderr.Bytes())
	}
	var status contract.Computer
	if err := json.Unmarshal(output.Bytes(), &status); err != nil {
		t.Fatalf("computer status returned invalid JSON: %v", err)
	}
	return status
}

func TestHostSlotOwnership(t *testing.T) {
	t.Parallel()
	t.Run("Should apply host limits and bind a reservation to the verified controller (IT-022)", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixtureWithReplica(t, remotetest.StartLocalReplica)
		root := t.TempDir()
		host, _ := startSessionComputer(t, f, filepath.Join(root, "host"), true)
		id := linkSessionComputer(t, host)
		first, _ := startComputerController(t, f, filepath.Join(root, "first"), registryTestEmail, nil)
		addAccountComputer(t, first, id)
		waitComputerRoute(t, first, id, remoteproto.RouteDirect)
		limits := bridgeAPI(id, contract.HostLimitsPath)
		patch := contract.PatchHostLimitsRequest{AutomaticLimit: new(1)}
		first.uds(t, http.MethodPatch, limits, patch).expect(t, http.StatusOK, `"effective":1`)
		host.uds(t, http.MethodGet, contract.HostLimitsPath, nil).expect(t, http.StatusOK, `"configured":1`)
		paths, err := config.ResolveHomePathsFrom(host.home)
		if err != nil {
			t.Fatal(err)
		}
		var saved config.Config
		if err := config.ApplyConfigOverlayFile(
			paths.ConfigFile,
			&saved,
		); err != nil ||
			saved.Computers.AutomaticLimit != 1 {
			t.Fatalf("saved automatic limit = %d, error = %v", saved.Computers.AutomaticLimit, err)
		}
		first.uds(t, http.MethodGet, bridgeAPI(id, contract.ComputersPath), nil).
			expect(t, http.StatusNotFound, "route_not_remote")
		second, _ := startConfiguredDaemonAccount(t, f, filepath.Join(root, "second"), daemonAccountBoot{})
		progress := second.stream(t, contract.AccountSignInEventsPath, "")
		device := signInAccountDevice(t, f, second, progress, registryTestEmail).Device.ID
		progress.cancel()
		grantLiveComponentScope(t, host, id, remoteproto.DeviceID(device))
		addAccountComputer(t, second, id)
		waitComputerRoute(t, second, id, remoteproto.RouteDirect)
		expectSettingsScopeDenied(
			t,
			second.uds(t, http.MethodPatch, limits, contract.PatchHostLimitsRequest{AutomaticLimit: new(2)}),
		)
		second.uds(t, http.MethodGet, limits, nil).expect(t, http.StatusOK, `"effective":1`)
		capacity := bridgeAPI(id, contract.HostCapacityPath)
		second.uds(t, http.MethodPost, capacity, contract.HostCapacityRequest{RepositoryKey: "missing"}).
			expect(t, http.StatusOK, "project_not_found")
		reserve := bridgeAPI(id, contract.HostReservationsPath)
		unused := first.uds(t, http.MethodPost, reserve, contract.HostReservationRequest{RequestID: "unused"})
		unused.expect(t, http.StatusCreated, "reservation_id")
		unusedID := authJSON[contract.HostReservationResponse](t, unused).ReservationID
		first.uds(t, http.MethodDelete, reserve+"/"+unusedID, nil).expect(t, http.StatusNoContent, "")
		request := contract.HostReservationRequest{RequestID: "one"}
		reply := first.uds(t, http.MethodPost, reserve, request)
		reply.expect(t, http.StatusCreated, "reservation_id")
		grant := authJSON[contract.HostReservationResponse](t, reply)
		first.uds(t, http.MethodPost, reserve, request).expect(t, http.StatusCreated, grant.ReservationID)
		second.uds(t, http.MethodPost, reserve, request).expect(t, http.StatusConflict, "automatic_limit_reached")
		release := reserve + "/" + grant.ReservationID
		second.uds(t, http.MethodDelete, release, nil).expect(t, http.StatusForbidden, "invalid_reservation")
		create := contract.CreateSessionRequest{
			Scope:          "user",
			AgentName:      computerFixtureAgent,
			ReservationID:  grant.ReservationID,
			IdempotencyKey: "placed-once",
			Placed:         &contract.SessionPlacementInput{Reason: "local_unavailable", FromComputer: "controller"},
		}
		sessions := bridgeAPI(id, controllerSessions)
		second.uds(t, http.MethodPost, sessions, create).expect(t, http.StatusForbidden, "invalid_reservation")
		created := first.uds(t, http.MethodPost, sessions, create)
		created.expect(t, http.StatusCreated, "local_unavailable")
		sessionID := authJSON[contract.SessionResponse](t, created).Session.ID
		second.uds(t, http.MethodPost, sessions, create).expect(t, http.StatusForbidden, "invalid_reservation")
		create.ReservationID = ""
		create.Placed = &contract.SessionPlacementInput{Reason: "all_full", Occupied: 1, Limit: 1}
		first.uds(t, http.MethodPost, sessions, create).expect(t, http.StatusCreated, sessionID)
		create.Placed.Cause = "memory_busy"
		first.uds(t, http.MethodPost, sessions, create).expect(t, http.StatusBadRequest, "invalid_request")
		create.Placed.Cause = ""
		host.uds(t, http.MethodGet, contract.HostResourcesPath, nil).expect(t, http.StatusOK, `"occupied":1`)
		first.uds(t, http.MethodDelete, release, nil).expect(t, http.StatusForbidden, "invalid_reservation")
		// IT-002. Two verified controllers may use the same key independently.
		other := second.uds(t, http.MethodPost, sessions, create)
		other.expect(t, http.StatusCreated, "session")
		if authJSON[contract.SessionResponse](t, other).Session.ID == sessionID {
			t.Fatal("two devices shared a session key")
		}
		create.IdempotencyKey = "all-full"
		first.uds(t, http.MethodPost, sessions, create).expect(t, http.StatusCreated, "session")
		host.uds(t, http.MethodGet, contract.HostResourcesPath, nil).expect(t, http.StatusOK, `"occupied":3`)
	})
}

func TestAutomaticSessionDelivery(t *testing.T) {
	t.Parallel()
	t.Run("Should stop offline retries before an expired target key can create twice [IT-002]", func(t *testing.T) {
		t.Parallel()
		options := placementLabOptions()
		options.independentClock = true
		var offline atomic.Bool
		var sends atomic.Int32
		lab := newMoveDaemonLab(t, t.TempDir(), func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != controllerSessions {
					next.ServeHTTP(w, r)
					return
				}
				sends.Add(1)
				if offline.Load() {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				rec := httptest.NewRecorder()
				next.ServeHTTP(rec, r)
				var created contract.SessionResponse
				if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || rec.Code != http.StatusCreated ||
					created.Session.Placement == nil || (created.Session.Placement.Reason == "all_full") != (sends.Load() == 2) {
					t.Errorf("target create %d = %d, %s", sends.Load(), rec.Code, rec.Body)
				}
				w.WriteHeader(http.StatusCreated) // Lose the answer after acceptance.
			})
		}, options)
		preferPlacementTarget(t, &lab)
		lab.source.uds(t, http.MethodPatch, contract.ComputersPath+"/local",
			contract.PatchLocalComputerRequest{RunAgents: new(false)}).expect(t, 200, "run_agents")
		lab.target.uds(t, http.MethodPatch, contract.HostLimitsPath,
			contract.PatchHostLimitsRequest{AutomaticLimit: new(1)}).expect(t, 200, "configured")
		requests := []contract.CreateSessionRequest{
			{
				Workspace:      lab.sourceWorkspace,
				AgentName:      computerFixtureAgent,
				Computer:       "auto",
				IdempotencyKey: "reserved",
			},
			{Workspace: lab.sourceWorkspace, AgentName: computerFixtureAgent, Computer: "auto", IdempotencyKey: "full"},
		}
		start := lab.clock.Now()
		ages := []time.Duration{
			0, 8 * time.Minute, 16 * time.Minute, 24 * time.Minute,
			32*time.Minute - time.Second, 33 * time.Minute,
		}
		for _, age := range ages {
			lab.clock.Advance(start.Add(age).Sub(lab.clock.Now()))
			disconnected := age > 0 && age <= 24*time.Minute
			offline.Store(disconnected)
			for _, req := range requests {
				reply := lab.source.uds(t, http.MethodPost, controllerSessions, req)
				reply.expect(t, http.StatusServiceUnavailable, "session_create_unconfirmed")
				if got := authJSON[contract.ErrorPayload](t, reply); got.Retryable != (age == 0 || disconnected) {
					t.Fatalf("retry after %v: %+v", age, got)
				}
			}
		}
		if sends.Load() != 8 {
			t.Fatalf("got %d sends, want two creates and six disconnected attempts", sends.Load())
		}
	})
	t.Run("Should recover one target session with the CLI retry command [IT-002]", func(t *testing.T) {
		t.Parallel()
		var sends atomic.Int32
		first := make(chan string, 1)
		lab := newMoveDaemonLab(t, t.TempDir(), func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != controllerSessions || sends.Add(1) != 1 {
					next.ServeHTTP(w, r)
					return
				}
				rec := httptest.NewRecorder()
				next.ServeHTTP(rec, r)
				var created contract.SessionResponse
				if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || rec.Code != http.StatusCreated {
					t.Errorf("target status %d, %v", rec.Code, err)
				}
				first <- created.Session.ID
				w.WriteHeader(http.StatusCreated)
			})
		}, placementLabOptions())
		preferPlacementTarget(t, &lab)
		lab.source.uds(t, http.MethodPatch, contract.ComputersPath+"/local",
			contract.PatchLocalComputerRequest{RunAgents: new(false)}).expect(t, 200, "run_agents")
		var out, stderr bytes.Buffer
		args := []string{"session", "new", "--computer", "auto", "--workspace", lab.sourceWorkspace,
			"--agent", computerFixtureAgent, "--name", "Ada's session", "-o", "json"}
		code := cli.ExecuteContextInHome(t.Context(), lab.source.home, args, &out, &stderr)
		var failure contract.ErrorPayload
		if err := json.Unmarshal(stderr.Bytes(), &failure); err != nil || code == 0 || out.Len() != 0 ||
			failure.Code != "session_create_unconfirmed" || failure.Details["idempotency_key"] == "" {
			t.Fatalf("first CLI call: exit %d, %s, %s", code, out.String(), stderr.String())
		}
		retry, err := shellquote.Split(failure.Details["retry_command"])
		if err != nil || len(retry) < 2 || retry[0] != "compozy" ||
			retry[len(retry)-1] != failure.Details["idempotency_key"] {
			t.Fatalf("retry: %v, %v", retry, err)
		}
		stderr.Reset()
		code = cli.ExecuteContextInHome(t.Context(), lab.source.home, retry[1:], &out, &stderr)
		var got cli.SessionRecord
		if err := json.Unmarshal(
			out.Bytes(),
			&got,
		); err != nil || code != 0 || got.ID == "" ||
			got.Name != "Ada's session" {
			t.Fatalf("second CLI call: exit %d, %s, %s", code, out.String(), stderr.String())
		}
		select {
		case id := <-first:
			if got.ID != id || sends.Load() != 2 {
				t.Fatalf("first session %q, retry %q, sends %d", id, got.ID, sends.Load())
			}
		default:
			t.Fatal("target did not accept the first request")
		}
		lab.target.uds(t, http.MethodGet, contract.HostResourcesPath, nil).expect(t, 200, `"occupied":1`)
	})
	t.Run("Should keep the target across lost replies and a change of transport [IT-002]", func(t *testing.T) {
		t.Parallel()
		var drop, offline, reject atomic.Bool
		var sends atomic.Int32
		first := make(chan string, 2)
		lab := newMoveDaemonLab(t, t.TempDir(), func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != controllerSessions {
					next.ServeHTTP(w, r)
					return
				}
				sends.Add(1)
				if offline.Load() {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				if reject.Swap(false) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusUnprocessableEntity)
					if err := json.MarshalWrite(
						w,
						contract.ErrorPayload{Code: "invalid_request", Error: "Rejected"},
					); err != nil {
						t.Error(err)
					}
					return
				}
				if !drop.Swap(false) {
					next.ServeHTTP(w, r)
					return
				}
				rec := httptest.NewRecorder()
				next.ServeHTTP(rec, r)
				var created contract.SessionResponse
				if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || rec.Code != http.StatusCreated {
					t.Errorf("target status %d, %v", rec.Code, err)
				}
				first <- created.Session.ID
				w.WriteHeader(http.StatusCreated)
			})
		}, placementLabOptions())
		preferPlacementTarget(t, &lab)
		lab.target.uds(t, http.MethodPatch, contract.HostLimitsPath, contract.PatchHostLimitsRequest{AutomaticLimit: new(1)}).
			expect(t, 200, "effective")
		req := contract.CreateSessionRequest{
			Workspace:      lab.sourceWorkspace,
			AgentName:      computerFixtureAgent,
			Computer:       "auto",
			IdempotencyKey: "lost",
			Name:           "Only once",
		}
		drop.Store(true)
		lab.source.uds(t, http.MethodPost, controllerSessions, req).expect(t, 503, "session_create_unconfirmed")
		var id string
		select {
		case id = <-first:
		case <-time.After(time.Second):
			t.Fatal("target did not receive the create")
		}
		if id == "" {
			t.Fatal("target did not accept the create")
		}
		offline.Store(true)
		lab.source.request(t, http.MethodPost, controllerSessions, req).expect(t, 503, "session_create_unconfirmed")
		offline.Store(false)
		// Discard one client response. The next retry must still resolve the original ID on B.
		lab.source.request(t, http.MethodPost, controllerSessions, req).expect(t, 201, id)
		lab.source.uds(t, http.MethodPost, controllerSessions, req).expect(t, 201, id)
		lab.target.uds(t, http.MethodGet, contract.HostResourcesPath, nil).expect(t, 200, `"occupied":1`)
		lab.target.uds(t, http.MethodPatch, contract.HostLimitsPath, contract.PatchHostLimitsRequest{AutomaticLimit: new(3)}).
			expect(t, 200, "effective")

		// IT-002. The target never saw the first create, and its unused grant was released.
		req.IdempotencyKey = "lost-before-delivery"
		req.Name = "Delivered after retry"
		offline.Store(true)
		lab.source.uds(t, http.MethodPost, controllerSessions, req).expect(t, 503, "session_create_unconfirmed")
		offline.Store(false)
		lab.target.uds(t, http.MethodGet, contract.HostResourcesPath, nil).expect(t, 200, `"occupied":1`)
		retried := lab.source.uds(t, http.MethodPost, controllerSessions, req)
		retried.expect(t, http.StatusCreated, string(lab.targetID))
		recovered := authJSON[contract.SessionResponse](t, retried).Session.ID
		if recovered == "" || recovered == id {
			t.Fatalf("session after lost request = %q", recovered)
		}
		lab.source.request(t, http.MethodPost, controllerSessions, req).expect(t, 201, recovered)
		lab.target.uds(t, http.MethodGet, contract.HostResourcesPath, nil).expect(t, 200, `"occupied":2`)

		// A definite refusal frees the key. The next attempt does not replay the released grant.
		req.IdempotencyKey = "refused"
		reject.Store(true)
		lab.source.uds(t, http.MethodPost, controllerSessions, req).expect(t, 422, "invalid_request")
		beforeRetry := sends.Load()
		lab.source.uds(t, http.MethodPost, controllerSessions, req).expect(t, 201, string(lab.targetID))
		if sends.Load() != beforeRetry+1 {
			t.Fatal("retried a released grant after a definite refusal")
		}
		lab.target.uds(t, http.MethodPatch, contract.HostLimitsPath, contract.PatchHostLimitsRequest{AutomaticLimit: new(4)}).
			expect(t, 200, "effective")
		req.IdempotencyKey = ""
		req.Name = "No replay"
		before := sends.Load()
		drop.Store(true)
		reply := lab.source.uds(t, http.MethodPost, controllerSessions, req)
		reply.expect(t, 503, "session_create_unconfirmed")
		if sends.Load() != before+1 || !bytes.Contains(reply.body, []byte("sessions")) {
			t.Fatalf("unkeyed sends = %d, reply = %s", sends.Load()-before, reply.body)
		}
	})
	t.Run("Should offer a transport retry only for a supplied native tool call ID [IT-004]", func(t *testing.T) {
		t.Parallel()
		path := computerInvokePath(toolspkg.ToolIDSessionCreate)
		lab := newMoveDaemonLab(t, t.TempDir(), func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != path {
					next.ServeHTTP(w, r)
					return
				}
				// Lose the response only after the destination accepts the session.
				rec := httptest.NewRecorder()
				next.ServeHTTP(rec, r)
				if rec.Code != http.StatusOK {
					t.Errorf("native create on target returned %d: %s", rec.Code, rec.Body)
				}
				w.WriteHeader(http.StatusServiceUnavailable)
			})
		}, placementLabOptions())
		preferPlacementTarget(t, &lab)
		name := readControllerComputer(t, lab.source, lab.targetID).Name
		want := name + " did not confirm the new session. It can exist. Look at the sessions of " +
			name + " before you try again."
		input, err := json.Marshal(map[string]string{
			"agent": computerFixtureAgent, "workspace": lab.sourceWorkspace, "computer": "auto",
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"", "transport-call"} {
			call := contract.ToolInvokeRequest{ToolCallID: id, Input: input}
			reply := lab.source.uds(t, http.MethodPost, path, call)
			reply.expect(t, http.StatusServiceUnavailable, "session_create_unconfirmed")
			failure := authJSON[contract.ToolErrorResponse](t, reply).Error
			if failure.Message != want || failure.Retryable != (id != "") {
				t.Fatalf("tool call ID %q: message=%q retryable=%t", id, failure.Message, failure.Retryable)
			}
		}
	})
	t.Run("Should release the key after a definite local failure [IT-001]", func(t *testing.T) {
		t.Parallel()
		options := placementLabOptions()
		options.targetUnregistered = true
		lab := newMoveDaemonLab(t, t.TempDir(), nil, options)
		preferPlacementTarget(t, &lab)
		req := contract.CreateSessionRequest{
			Workspace: lab.sourceWorkspace, AgentName: computerFixtureAgent, Computer: "auto",
			IdempotencyKey: "retry-local", NewWorktree: &contract.NewSessionWorktreeRequest{Name: "retry-local"},
		}
		// Fetch cannot repair this broken remote HEAD. The failure comes after the start consumes the grant.
		lab.origin.Close()
		const head = "refs/remotes/origin/HEAD"
		runMoveGit(t, lab.sourceProject, "symbolic-ref", head, "refs/remotes/origin/absent")
		lab.source.uds(t, http.MethodPost, controllerSessions, req).expect(t, 409, "base_ref_not_found")
		lab.source.uds(t, http.MethodGet, contract.HostResourcesPath, nil).expect(t, 200, `"occupied":0`)
		runMoveGit(t, lab.sourceProject, "symbolic-ref", head, "refs/remotes/origin/main")
		reply := lab.source.uds(t, http.MethodPost, controllerSessions, req)
		reply.expect(t, http.StatusCreated, "local_available")
		created := authJSON[contract.SessionResponse](t, reply)
		if created.ComputerID != computers.LocalID || created.Session.ID == "" {
			t.Fatalf("local retry = %+v", created)
		}
		lab.source.uds(t, http.MethodPost, controllerSessions, req).expect(t, 201, created.Session.ID)
		lab.source.uds(t, http.MethodGet, contract.HostResourcesPath, nil).expect(t, 200, `"occupied":1`)
	})
	t.Run(
		"Should wait for origin on the target and report the last fetched commit offline [IT-003]",
		func(t *testing.T) {
			t.Parallel()
			lab := newMoveDaemonLab(t, t.TempDir(), nil, placementLabOptions())
			preferPlacementTarget(t, &lab)
			runMoveGit(
				t,
				lab.sourceProject,
				"-c",
				"user.name=Test",
				"-c",
				"user.email=test@example.test",
				"commit",
				"--allow-empty",
				"-m",
				"new default",
			)
			runMoveGit(t, lab.sourceProject, "push", lab.originRepo, "HEAD:refs/heads/main")
			head := strings.TrimSpace(runMoveGit(t, lab.sourceProject, "rev-parse", "HEAD"))
			var delayed atomic.Bool
			slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !delayed.Swap(true) {
					select {
					case <-r.Context().Done():
						return
					case <-time.After(40 * time.Second):
					}
				}
				lab.origin.Config.Handler.ServeHTTP(w, r)
			}))
			t.Cleanup(slow.Close)
			runMoveGit(t, lab.targetProject, "remote", "set-url", "origin", slow.URL+fixtureMoveOriginPath)
			client := *lab.source.udsClient
			client.Timeout = 90 * time.Second
			for _, name := range []string{"slow-fetch", "offline-fetch"} {
				offline := name == "offline-fetch"
				if offline {
					slow.Close()
				}
				runtime := &contract.PlacementRuntime{Provider: acpmock.ProviderName}
				checkout := &contract.NewSessionWorktreeRequest{Name: name}
				preview := contract.ComputerPlacementRequest{
					Workspace:        lab.sourceWorkspace,
					AgentName:        computerFixtureAgent,
					PlacementRuntime: runtime,
					NewWorktree:      checkout,
				}
				lab.source.uds(t, http.MethodPost, contract.ComputersPath+"/placement", preview).
					expect(t, 200, string(lab.targetID))
				req := contract.CreateSessionRequest{
					Workspace:        preview.Workspace,
					AgentName:        preview.AgentName,
					PlacementRuntime: runtime,
					NewWorktree:      checkout,
					Computer:         "auto",
					IdempotencyKey:   name,
				}
				reply := accountDaemonRequest(t, &client, http.MethodPost, "http://localhost"+controllerSessions, req)
				reply.expect(t, http.StatusCreated, head)
				created := authJSON[contract.SessionResponse](t, reply)
				p := created.Session.Placement
				if !delayed.Load() || created.ComputerID != lab.targetID || p == nil || p.StartingCommit != head ||
					(p.FetchWarning != "") != offline {
					t.Fatalf("session placement = %+v", p)
				}
				lab.source.uds(t, http.MethodPost, controllerSessions, req).expect(t, 201, created.Session.ID)
			}
		},
	)
}

func placementLabOptions() moveLabOptions {
	sample := fixedHostLoadSnapshot(8, 0.20, 16<<30, 12<<30)
	return moveLabOptions{
		daemonOptions: []daemon.Option{daemon.WithHostLoadSnapshotSource(newFixedHostLoadSource(time.Now, sample))},
	}
}

func preferPlacementTarget(t *testing.T, lab *moveDaemonLab) {
	t.Helper()
	local := contract.PatchLocalComputerRequest{LoadBalancing: new(true), LoadBalancingWeight: new(50)}
	lab.source.uds(t, http.MethodPatch, contract.ComputersPath+"/local", local).
		expect(t, 200, "load_balancing")
	lab.source.uds(t, http.MethodPatch, computerAPI(lab.targetID), contract.PatchComputerRequest{Weight: new(100)}).
		expect(t, 200, "load_balancing_weight")
	lab.target.uds(t, http.MethodPatch, contract.HostLimitsPath, contract.PatchHostLimitsRequest{AutomaticLimit: new(3)}).
		expect(t, 200, "configured")
}
