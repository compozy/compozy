//go:build integration

package main

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/testutil/remotetest"
)

const (
	remoteDemo       = "remote-demo"
	demoLaptop       = "Laptop"
	demoVM           = "Cloud VM"
	demoAgent        = "developer"
	demoApp          = "sidecar"
	demoIndexer      = "docs-indexer"
	demoSessionTitle = "Add prefix search to Sidecar"
	demoSource       = "search.js"
	demoPrepare      = "Make term find Terminal sessions without matching the middle of a word."
	demoBaseline     = "Build the first search index from the guides on this VM."
)

//go:embed testdata/remote-demo
var demoSources embed.FS

//go:embed testdata/sidecar-agent.json
var demoAgentFixture string

func demoProjectFiles(f *fixture, name string) fs.FS {
	f.Helper()
	files, err := fs.Sub(demoSources, "testdata/remote-demo/"+name)
	if err != nil {
		f.Fatal(err)
	}
	return files
}

func prepareRemoteDemo(f *fixture, db *remotetest.Database) scenarioManifest {
	f.Helper()
	cloudURL := startCloudWith(f, db, "", nil, moveDirectoryHandler).Server.URL
	mock := filepath.Join(f.TempDir(), "sidecar-agent.json")
	writeFile(f, mock, demoAgentFixture)
	origin := startMoveOriginWithFiles(f, demoApp, demoProjectFiles(f, demoApp))
	laptop, _ := openDemoComputer(f, db, cloudURL, mock, demoLaptop)
	vm, link := openDemoComputer(f, db, cloudURL, mock, demoVM)
	cliJSON[contract.Computer](f, laptop, cloudURL, "computer", "add", "account", string(link.ComputerID))
	awaitComputerConnected(f, laptop, link.ComputerID)
	registerApp := func(host daemonInstance) contract.WorkspacePayload {
		project := cloneMoveProjectAs(f, origin, host.OperatorHome, demoApp)
		return cliJSON[contract.WorkspacePayload](f, host, cloudURL,
			"workspace", "add", project, "--default-agent", demoAgent)
	}
	localProject, vmProject := registerApp(laptop), registerApp(vm)
	localSession := cliJSON[contract.SessionPayload](f, laptop, cloudURL,
		"session", "new", "--workspace", localProject.RootDir,
		"--name", demoSessionTitle, "--agent", demoAgent, "--new-worktree", "prefix-search")
	worktree := moveWorktreePath(f, localProject.RootDir)
	source := filepath.Join(worktree, demoSource)
	base, err := os.ReadFile(source)
	if err != nil {
		f.Fatal(err)
	}
	writeFile(f, source, strings.Replace(string(base), "word === query", "word.startsWith(query)", 1))
	cliJSON[any](f, laptop, cloudURL, "session", "prompt", localSession.ID, demoPrepare)
	indexer := filepath.Join(vm.OperatorHome, demoIndexer)
	if err := os.CopyFS(indexer, demoProjectFiles(f, demoIndexer)); err != nil {
		f.Fatal(err)
	}
	runMoveFixtureGit(f, indexer, "init", "-q", "-b", "main")
	runMoveFixtureGit(f, indexer, "add", ".")
	runMoveFixtureGit(f, indexer, "commit", "-qm", "Add guides and search index builder")
	cliJSON[contract.WorkspacePayload](f, vm, cloudURL, "workspace", "add", indexer, "--default-agent", demoAgent)
	remoteSession := cliJSON[contract.SessionPayload](f, vm, cloudURL, "session", "new", "--workspace", indexer,
		"--name", "Rebuild the docs search index", "--agent", demoAgent)
	cliJSON[any](f, vm, cloudURL, "session", "prompt", remoteSession.ID, demoBaseline)
	return scenarioManifest{
		Scenario:   remoteDemo,
		CloudURL:   cloudURL,
		Controller: laptop,
		Email:      fixtureEmail,
		Computers: []computerTarget{{
			ID:          link.ComputerID,
			Name:        demoVM,
			Socket:      vm.Socket,
			Project:     vmProject.RootDir,
			WorkspaceID: vmProject.ID,
		}},
		SessionID:         localSession.ID,
		SessionTitle:      demoSessionTitle,
		WorkspaceID:       localSession.WorkspaceID,
		SourceComputer:    demoLaptop,
		SourceWorktree:    worktree,
		TargetProject:     vmProject.RootDir,
		RemoteProject:     indexer,
		RemoteSessionID:   remoteSession.ID,
		RemoteWorkspaceID: remoteSession.WorkspaceID,
	}
}

func openDemoComputer(
	f *fixture, db *remotetest.Database, cloudURL, mock, name string,
) (daemonInstance, contract.RemoteLinkResponse) {
	f.Helper()
	d := prepareDaemon(f, true)
	configureLabAgent(f, d, mock, demoAgent)
	startDaemon(f, d, cloudURL, moveLoopbackEnv+"=1", demoKeyringEnv+"=1")
	d.DeviceID = signIn(f, d)
	if name == demoLaptop {
		grantMovePro(f, db)
	}
	cliJSON[contract.OnboardingStatusResponse](f, d, cloudURL, "onboarding", "complete")
	link := cliJSON[contract.RemoteLinkResponse](f, d, cloudURL, "remote", "link")
	cliJSON[contract.RemoteStatusResponse](f, d, cloudURL, "computer", "rename", "local", name)
	awaitDirectLease(f, d)
	return d, link
}
