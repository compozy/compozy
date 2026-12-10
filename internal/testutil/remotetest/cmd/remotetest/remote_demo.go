//go:build integration

package main

import (
	"encoding/json/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/testutil/remotetest"
)

const (
	remoteDemo         = "remote-demo"
	demoControllerName = "Northstar Studio"
	demoBuildName      = "Build Station"
	demoQAName         = "QA Station"
	demoReleaseAgent   = "release-engineer"
	demoQAAgent        = "qa-engineer"
	demoSessionTitle   = "Storefront 2.14 · canary handoff"
	demoPolicyFile     = "canary-policy.json"
	demoPrompt         = "Prepare the checkout canary for the first traffic window."
	demoBuildPrompt    = "Watch the signed package until the build receipt arrives."
	demoQAPrompt       = "Record the mobile recovery replay receipt in the release matrix."
	demoPolicy         = `{
  "release": "2.14",
  "traffic_percent": 0,
  "abort_p95_ms": 450,
  "observation_minutes": 30
}
`
)

type demoComputer struct {
	daemon daemonInstance
	target computerTarget
}

func prepareRemoteDemo(f *fixture, db *remotetest.Database) scenarioManifest {
	f.Helper()
	cloudURL := startCloudWith(f, db, "", nil, moveDirectoryHandler).Server.URL
	mock := remoteDemoAgentFixture(f)
	origin := startMoveOriginWithFiles(f, map[string]string{
		"README.md": "# Northstar Storefront\n\nCheckout release 2.14 introduces asynchronous inventory reservations.\n" +
			"Review the receipt matrix and canary policy before enabling traffic.\n",
		demoPolicyFile: demoPolicy,
		"checkout-receipts.csv": "case,expected,observed\ncard_hold,authorized,authorized\n" +
			"stock_timeout,reservation_released,reservation_released\nmobile_resume,single_order,single_order\n",
		"release-checklist.md": "# Release 2.14\n\n- Build the signed storefront package.\n" +
			"- Verify stock timeout and mobile resume receipts.\n- Review the 5% canary diff.\n" +
			"- Observe checkout p95 for 30 minutes before expansion.\n",
	})

	controller := openDemoComputer(f, db, cloudURL, mock, origin, demoControllerName)
	build := openDemoComputer(f, db, cloudURL, mock, origin, demoBuildName)
	qa := openDemoComputer(f, db, cloudURL, mock, origin, demoQAName)
	for _, peer := range []demoComputer{build, qa} {
		cliJSON[contract.Computer](f, controller.daemon, cloudURL, "computer", "add", "account", string(peer.target.ID))
		awaitComputerConnected(f, controller.daemon, peer.target.ID)
	}
	newSession := func(host demoComputer, agent, title string, args ...string) contract.SessionPayload {
		cmd := []string{"session", "new", "--workspace", host.target.Project, "--name", title, "--agent", agent}
		return cliJSON[contract.SessionPayload](f, host.daemon, cloudURL, append(cmd, args...)...)
	}
	main := newSession(controller, demoReleaseAgent, demoSessionTitle, "--new-worktree", "checkout-canary")
	worktree := moveWorktreePath(f, controller.target.Project)
	writeFile(
		f,
		filepath.Join(worktree, demoPolicyFile),
		strings.Replace(demoPolicy, `"traffic_percent": 0`, `"traffic_percent": 5`, 1),
	)
	cliJSON[any](f, controller.daemon, cloudURL, "session", "prompt", main.ID, demoPrompt)
	buildSession := newSession(build, demoReleaseAgent, "Verify the signed checkout package")
	build.target.WorkspaceID = buildSession.WorkspaceID
	startDemoPrompt(f, build.daemon, cloudURL, buildSession.ID, demoBuildPrompt)
	newSession(build, demoReleaseAgent, "Compare bundle sizes across release candidates")
	qaSession := newSession(qa, demoQAAgent, "Replay mobile checkout after inventory timeout")
	qa.target.WorkspaceID = qaSession.WorkspaceID
	startDemoPrompt(f, qa.daemon, cloudURL, qaSession.ID, demoQAPrompt)
	newSession(qa, demoQAAgent, "Check the 450 ms latency budget")
	newSession(controller, demoQAAgent, "Review the checkout rollout checklist")
	return scenarioManifest{
		Scenario:       remoteDemo,
		CloudURL:       cloudURL,
		Controller:     controller.daemon,
		Email:          fixtureEmail,
		Computers:      []computerTarget{build.target, qa.target},
		SessionID:      main.ID,
		SessionTitle:   demoSessionTitle,
		WorkspaceID:    main.WorkspaceID,
		SourceComputer: demoControllerName,
		SourceWorktree: worktree,
		TargetProject:  build.target.Project,
	}
}

func openDemoComputer(f *fixture, db *remotetest.Database, cloudURL, mock, origin, name string) demoComputer {
	f.Helper()
	d := prepareDaemon(f, true)
	configureLabAgents(f, d, mock, demoReleaseAgent, demoQAAgent)
	startDaemon(f, d, cloudURL, moveLoopbackEnv+"=1", demoKeyringEnv+"=1")
	d.DeviceID = signIn(f, d)
	if name == demoControllerName {
		grantMovePro(f, db)
	}
	cliJSON[contract.OnboardingStatusResponse](f, d, cloudURL, "onboarding", "complete")
	link := cliJSON[contract.RemoteLinkResponse](f, d, cloudURL, "remote", "link")
	cliJSON[contract.RemoteStatusResponse](f, d, cloudURL, "computer", "rename", "local", name)
	awaitDirectLease(f, d)
	project := cloneMoveProject(f, origin, d.OperatorHome)
	cliJSON[map[string]any](f, d, cloudURL, "workspace", "add", project)
	return demoComputer{
		daemon: d,
		target: computerTarget{ID: link.ComputerID, Name: name, Socket: d.Socket, Project: project},
	}
}

func startDemoPrompt(f *fixture, host daemonInstance, cloudURL, sessionID, prompt string) {
	f.Helper()
	cmd := exec.CommandContext(f.Context(), os.Getenv(daemonBinaryEnv), "session", "prompt", sessionID, prompt)
	cmd.Env, cmd.Dir = host.env(cloudURL), host.OperatorHome
	cmd.Stderr = os.Stderr
	done, err := procutil.StartParentOwnedCommand(cmd)
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() {
		if err := procutil.StopParentOwnedCommand(cmd, done); err != nil {
			f.Error(err)
		}
	})
}

func remoteDemoAgentFixture(f *fixture) string {
	f.Helper()
	turn := func(name string, match acpmock.TurnMatch, reply string) acpmock.TurnFixture {
		return acpmock.TurnFixture{
			Name:  name,
			Match: match,
			Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: reply}},
		}
	}
	turns := []acpmock.TurnFixture{
		turn("prepare", acpmock.TurnMatch{UserText: demoPrompt},
			"The working tree sets the initial traffic weight to 5%. The rollback threshold stays at 450 ms. "+
				"The receipt matrix covers card holds, stock timeouts and mobile resume. "+
				"Continue on Build Station to review the signed package."),
		turn("arrival", acpmock.TurnMatch{RawUserTextContains: "<compozy-environment-change>"},
			"I have the canary handoff. The release candidate uses 5% traffic for 30 minutes. "+
				"I will compare the signed package with the checkout receipts before widening the rollout."),
		{Name: "build", Match: acpmock.TurnMatch{UserText: demoBuildPrompt}, Steps: []acpmock.Step{
			{
				Kind: acpmock.StepKindAssistant,
				Text: "The release package is in the build queue. I am watching for its signing receipt.",
			},
			{
				Kind:          acpmock.StepKindDriverControl,
				DriverControl: &acpmock.DriverControlStep{Action: acpmock.DriverControlBlockUntilCancel},
			},
		}},
		{Name: "qa", Match: acpmock.TurnMatch{UserText: demoQAPrompt}, Steps: []acpmock.Step{
			{
				Kind:         acpmock.StepKindPermission,
				ToolCallID:   "record-recovery-receipt",
				Title:        "Record the mobile recovery receipt",
				ToolKind:     "edit",
				Path:         "checkout-receipts.csv",
				Status:       "pending",
				EmitDecision: true,
			},
			{Kind: acpmock.StepKindAssistant, Text: "The approval decision is available in the release transcript."},
		}},
		turn("review", acpmock.TurnMatch{TurnSource: "user"},
			"The release checklist covers the signed package, inventory timeout and mobile resume. "+
				"Keep the canary at 5% until all three checks pass."),
	}
	buildAgent := func(name string) acpmock.AgentFixture {
		return acpmock.AgentFixture{
			Name:        name,
			Provider:    acpmock.ProviderName,
			Permissions: "approve-reads",
			Turns:       turns,
		}
	}
	data, err := json.Marshal(acpmock.Fixture{Version: acpmock.FixtureVersion, Agents: []acpmock.AgentFixture{
		buildAgent(demoReleaseAgent), buildAgent(demoQAAgent),
	}})
	if err != nil {
		f.Fatal(err)
	}
	path := filepath.Join(f.TempDir(), "storefront-release.json")
	writeFile(f, path, string(data))
	return path
}
