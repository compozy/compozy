//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cloud"
	"github.com/compozy/compozy/internal/cloud/auth"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/testutil/remotetest"
)

const (
	fixtureEmail    = "pedro@example.com"
	cliName         = "Linux CLI"
	testHostName    = "testhost"
	testHost2Name   = "testhost2"
	searchTitle     = "Remote release handoff"
	sshAdd          = "ssh-add"
	accountAdd      = "account-add"
	revokeDevice    = "revoke-device"
	remoteSession   = "remote-session"
	browserPurchase = "browser-purchase"
	hostedPurchase  = "hosted-purchase"
	projectFileName = "remote-notes.txt"
	projectFileBody = "hello from remote computer project\n"
	freeUpgrade     = "free-upgrade"
)

const echoFixture = `{
  "version":2,
  "agents":[{"name":"ssh-fixture-agent","provider":"acpmock","permissions":"approve-all",
  "turns":[{"name":"echo","match":{"user_text":"echo"},"steps":[{"kind":"assistant","text":"echo from testhost"}]}]}]
}`

type scenarioManifest struct {
	Scenario           string           `json:"scenario"`
	CloudURL           string           `json:"cloud_url"`
	Controller         daemonInstance   `json:"controller"`
	CLIController      *daemonInstance  `json:"cli_controller,omitempty"`
	Computers          []computerTarget `json:"computers"`
	Email              string           `json:"email"`
	SessionID          string           `json:"session_id,omitempty"`
	SessionTitle       string           `json:"session_title,omitempty"`
	WorkspaceID        string           `json:"workspace_id,omitempty"`
	Hostname           string           `json:"hostname,omitempty"`
	ProjectFile        string           `json:"project_file,omitempty"`
	ProjectFileContent string           `json:"project_file_content,omitempty"`
	EdgePort           int              `json:"edge_port,omitempty"`
	HostedURL          string           `json:"hosted_url,omitempty"`
	StripeURL          string           `json:"stripe_url,omitempty"`
	// Session move fixtures: the source session's managed worktree and its project on the target.
	SourceComputer     string `json:"source_computer,omitempty"`
	SourceWorktree     string `json:"source_worktree,omitempty"`
	TargetProject      string `json:"target_project,omitempty"`
	RemoteProject      string `json:"remote_project,omitempty"`
	RemoteSessionID    string `json:"remote_session_id,omitempty"`
	RemoteSessionTitle string `json:"remote_session_title,omitempty"`
	RemoteWorkspaceID  string `json:"remote_workspace_id,omitempty"`
	// BarrierDir holds the session move fixture barriers: the E2E test creates their files.
	BarrierDir string `json:"barrier_dir,omitempty"`
}

type computerTarget struct {
	ID          remoteproto.ComputerID `json:"id,omitempty"`
	Name        string                 `json:"name"`
	Socket      string                 `json:"socket"`
	Container   string                 `json:"container,omitempty"`
	WorkspaceID string                 `json:"workspace_id,omitempty"`
	Project     string                 `json:"project,omitempty"`
}

func prepareScenario(f *fixture, repo, name string) scenarioManifest {
	f.Helper()
	if name != sshAdd && name != accountAdd && name != revokeDevice && name != remoteSession &&
		name != browserPurchase && name != hostedPurchase && name != hostedBrowser && name != freeUpgrade &&
		name != signInFirstRun && name != signInSignOut && name != remoteLinkSignedOut && name != accountDeletePro && name != gatewayUpgrade &&
		name != sessionMove && name != remoteDemo && name != agentReach {
		f.Fatalf("unknown remotetest scenario %q", name)
	}
	const pgEnv = "COMPOZY_CLOUD_TEST_POSTGRES"
	dsn := os.Getenv(pgEnv)
	if dsn == "" {
		f.Fatalf("set %s to a disposable Postgres database", pgEnv)
	}
	if os.Getenv(daemonBinaryEnv) == "" {
		f.Fatalf("set %s to the CompozyOS CLI binary", daemonBinaryEnv)
	}
	if name == hostedBrowser {
		db := remotetest.OpenDatabase(f, dsn)
		db.Migrate(f)
		mock := filepath.Join(f.TempDir(), "echo.json")
		writeFile(f, mock, echoFixture)
		return prepareHostedBrowser(f, repo, db, mock)
	}
	listenHost := ""
	var assets remotetest.SSHAssets
	if name == sshAdd || name == freeUpgrade {
		assets = remotetest.PrepareSSHAssets(f, repo)
		listenHost = assets.Gateway
	}
	db := remotetest.OpenDatabase(f, dsn)
	db.Migrate(f)
	if name == browserPurchase || name == hostedPurchase {
		return preparePurchase(f, db, name)
	}
	if name == gatewayUpgrade {
		return prepareGatewayUpgrade(f, db)
	}
	if name == freeUpgrade {
		return prepareFreeUpgrade(f, db, assets)
	}
	if name == signInFirstRun || name == remoteLinkSignedOut {
		return prepareSignInFirstRun(f, db, name)
	}
	if name == signInSignOut {
		return prepareSignInSignOut(f, db)
	}
	if name == accountDeletePro {
		return prepareAccountDeletePro(f, db)
	}
	if name == remoteDemo {
		return prepareRemoteDemo(f, db)
	}
	if name == sessionMove {
		return prepareSessionMove(f, db)
	}
	if name == agentReach {
		return prepareAgentReach(f, db)
	}
	cloudURL := startCloud(f, db, listenHost, nil).Server.URL
	controller := prepareDaemon(f, false)
	mock := filepath.Join(f.TempDir(), "echo.json")
	writeFile(f, mock, echoFixture)
	result := scenarioManifest{Scenario: name, CloudURL: cloudURL, Controller: controller, Email: fixtureEmail}

	if name == sshAdd {
		host, releaseEnv := prepareSSH(f, controller, assets, cloudURL, mock, testHostName)
		result.Computers = []computerTarget{host}
		startDaemon(f, controller, cloudURL, releaseEnv...)
	} else {
		startDaemon(f, controller, cloudURL)
	}
	// The first device becomes the account admin. Remote sessions use the host to edit device scopes.
	if name != remoteSession {
		signInScenarioController(f, &result)
	}
	if name != sshAdd {
		prepareAccountHost(f, db, cloudURL, mock, &result)
	}
	return result
}

func signInScenarioController(f *fixture, m *scenarioManifest) {
	f.Helper()
	m.Controller.DeviceID = signIn(f, m.Controller)
	cliJSON[contract.OnboardingStatusResponse](f, m.Controller, m.CloudURL, "onboarding", "complete")
}

func startCloud(
	f *fixture, db *remotetest.Database, host string, configure func(*cloud.Config, *remotetest.IdentityProvider),
) *remotetest.Replica {
	f.Helper()
	return startCloudWith(f, db, host, configure, nil)
}

// startCloudWith wraps selected cloud endpoints, such as the account computer directory.
func startCloudWith(
	f *fixture, db *remotetest.Database, host string, configure func(*cloud.Config, *remotetest.IdentityProvider),
	wrap func(*cloud.App) http.Handler,
) *remotetest.Replica {
	f.Helper()
	hostname := host
	if hostname == "" {
		hostname = "127.0.0.1"
	}
	profile := &remotetest.ProviderProfile{Subject: "remote-e2e", Name: "Pedro", Email: fixtureEmail, Verified: true}
	idp, endpoints := remotetest.StartIdentityProvider(f, time.Now, profile, hostname)
	oauth, err := auth.NewOAuth(
		auth.OAuthClient{ID: remotetest.GoogleClient, Secret: "google-secret"},
		auth.OAuthClient{ID: "github-client", Secret: "github-secret"}, auth.WithOAuthEndpoints(endpoints),
	)
	if err != nil {
		f.Fatal(err)
	}
	check, err := idp.Turnstile()
	if err != nil {
		f.Fatal(err)
	}
	cfg := cloud.Config{
		Postgres: db.Config(f, "web"),
		Auth: &auth.Config{
			OAuth: oauth, EncryptionKey: bytes.Repeat([]byte{7}, 32), Turnstile: check,
			TurnstileSiteKey: "test-site-key", HostedDomain: "compozy.run",
		},
	}
	if configure != nil {
		configure(&cfg, idp)
	}
	if wrap != nil {
		return remotetest.StartLocalReplicaOnWithHandler(f, host, cfg, nil, wrap)
	}
	return remotetest.StartLocalReplicaOn(f, host, cfg, nil)
}

// moveDirectoryHandler adds each account computer's public link key to `GET /v1/computers`. The
// Cloud rollout of signing keys is external, as in the S4 multi-daemon suite.
func moveDirectoryHandler(app *cloud.App) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet || req.URL.Path != "/v1/computers" {
			app.ServeHTTP(w, req)
			return
		}
		response := httptest.NewRecorder()
		app.ServeHTTP(response, req)
		for name, values := range response.Header() {
			for _, value := range values {
				w.Header().Add(name, value)
			}
		}
		if response.Code != http.StatusOK {
			w.WriteHeader(response.Code)
			_, _ = io.Copy(w, response.Body)
			return
		}
		var list struct {
			Computers []remoteproto.AccountComputer `json:"computers"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &list); err != nil {
			http.Error(w, "decode account computers", http.StatusInternalServerError)
			return
		}
		for i := range list.Computers {
			computer := &list.Computers[i]
			pc, err := app.Store.ControlComputer(req.Context(), computer.ID)
			if err != nil {
				http.Error(w, "load account computer", http.StatusInternalServerError)
				return
			}
			kid, err := pc.Key.Thumbprint()
			if err != nil {
				http.Error(w, "read signing key id", http.StatusInternalServerError)
				return
			}
			computer.SigningJWK, computer.SigningKID = &pc.Key, kid
		}
		w.Header().Del("Content-Length")
		_ = json.MarshalWrite(w, list)
	})
}

func prepareSSH(
	f *fixture, controller daemonInstance, assets remotetest.SSHAssets, cloudURL, mock, hostName string,
) (computerTarget, []string) {
	f.Helper()
	release := remotetest.StartReleaseOn(
		f, assets.Gateway, assets.ArchiveName, remotetest.SSHFixtureVersion, assets.Archive,
	)
	trust := filepath.Join(controller.Home, "trusted-root.json")
	writeFile(f, trust, string(release.TrustRoot))
	key := filepath.Join(controller.OperatorHome, ".ssh", "id_ed25519")
	ctx, cancel := context.WithTimeout(f.Context(), 5*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).
		CombinedOutput(); err != nil {
		f.Fatalf("generate fixture SSH key: %v\n%s", err, out)
	}
	public, err := os.ReadFile(key + ".pub")
	if err != nil {
		f.Fatal(err)
	}
	host := remotetest.StartSSHHost(f, assets, cloudURL, string(public), "")
	remotetest.ConfigureSSHACP(f, host, mock)
	writeFile(f, filepath.Join(controller.OperatorHome, ".ssh", "config"), fmt.Sprintf(
		"Host %s\n HostName 127.0.0.1\n User %s\n Port %d\n IdentityFile %s\n IdentitiesOnly yes\n",
		hostName, remotetest.SSHUser, host.Port, key,
	))
	return computerTarget{Name: hostName, Container: host.Container,
			Socket: remotetest.SSHHome + "/.compozy/daemon.sock"},
		[]string{releaseEnv + "=" + release.Server.URL, trustEnv + "=" + trust}
}

func prepareAccountHost(f *fixture, db *remotetest.Database, cloudURL, mock string, m *scenarioManifest) {
	f.Helper()
	host := prepareDaemon(f, true)
	configureLocalAgent(f, host, mock)
	if m.Scenario == remoteSession {
		paths, err := config.ResolveHomePathsFrom(host.Home)
		if err != nil {
			f.Fatal(err)
		}
		if _, err := acpmock.Register(paths, acpmock.RegisterOptions{
			FixturePath: mock, FixtureAgent: remotetest.SSHAgent, AgentName: "remote-reviewer",
		}); err != nil {
			f.Fatal(err)
		}
	}
	startDaemon(f, host, cloudURL)
	signIn(f, host)
	linked := cliJSON[contract.RemoteLinkResponse](f, host, cloudURL, "remote", "link")
	statusClient := httpClientFor(host)
	defer statusClient.CloseIdleConnections()
	remotetest.Await(f, "linked computer's direct route and lease", 20*time.Second, func(ctx context.Context) bool {
		var status contract.RemoteStatusResponse
		return requestJSON(ctx, statusClient, http.MethodGet, "/api/remote", nil, &status) == nil &&
			status.Entitlement != nil && len(status.Direct.Addresses) > 0
	})
	target := computerTarget{ID: linked.ComputerID, Name: linked.Name, Socket: host.Socket}
	if m.Scenario == revokeDevice {
		target.Name = testHostName
		m.CLIController = prepareSecondController(f, db, cloudURL, target)
	} else {
		workspace := filepath.Join(host.OperatorHome, "project")
		if err := os.Mkdir(workspace, 0o700); err != nil {
			f.Fatal(err)
		}
		if m.Scenario == remoteSession {
			writeFile(f, filepath.Join(workspace, projectFileName), projectFileBody)
			hostname, err := os.Hostname()
			if err != nil {
				f.Fatal(err)
			}
			m.Hostname = hostname
			m.ProjectFile = projectFileName
			m.ProjectFileContent = strings.TrimSpace(projectFileBody)
		}
		session := cliJSON[contract.SessionPayload](f, host, cloudURL, "session", "new",
			"--cwd", workspace, "--agent", remotetest.SSHAgent, "--name", searchTitle)
		if session.ID == "" {
			f.Fatal("session fixture returned no ID")
		}
		m.SessionID, m.SessionTitle, m.WorkspaceID = session.ID, searchTitle, session.WorkspaceID
		if m.Scenario == remoteSession {
			signInScenarioController(f, m)
			cliJSON[contract.Computer](
				f,
				m.Controller,
				cloudURL,
				"computer",
				"add",
				"account",
				string(linked.ComputerID),
			)
			controllerClient := httpClientFor(m.Controller)
			defer controllerClient.CloseIdleConnections()
			path := contract.ComputersPath + "/" + string(linked.ComputerID)
			remotetest.Await(
				f,
				"controller's direct connection to remote host",
				20*time.Second,
				func(ctx context.Context) bool {
					var view contract.Computer
					return requestJSON(ctx, controllerClient, http.MethodGet, path, nil, &view) == nil &&
						view.Status == "connected"
				},
			)
		}
	}
	m.Computers = []computerTarget{target}
}

func configureLocalAgent(f *fixture, host daemonInstance, mock string) {
	f.Helper()
	configureLabAgent(f, host, mock, remotetest.SSHAgent)
}

func configureLabAgent(f *fixture, host daemonInstance, mock, name string) {
	f.Helper()
	paths, err := config.ResolveHomePathsFrom(host.Home)
	if err != nil {
		f.Fatal(err)
	}
	registered, err := acpmock.Register(paths, acpmock.RegisterOptions{FixturePath: mock, FixtureAgent: name})
	if err != nil {
		f.Fatal(err)
	}
	provider := acpmock.ProviderConfig(registered.DriverPath)
	path := filepath.Join(host.Home, "config.toml")
	original, err := os.ReadFile(path)
	if err != nil {
		f.Fatal(err)
	}
	// The browser can request fresh models. Keep those reads on the fixture provider,
	// without starting a local CLI or installing an adapter in a temporary home.
	var providers strings.Builder
	for _, id := range slices.Sorted(maps.Keys(config.BuiltinProviders())) {
		fmt.Fprintf(&providers, "\n[providers.%q.models.discovery]\nenabled = false\n", id)
	}
	writeFile(f, path, string(original)+providers.String()+fmt.Sprintf(`
[providers.acpmock]
command = %q
display_name = %q
harness = %q
auth_mode = %q
none_security = %q
`, provider.Command, provider.DisplayName, provider.Harness, provider.AuthMode, provider.NoneSecurity))
}

func prepareSecondController(
	f *fixture,
	db *remotetest.Database,
	cloudURL string,
	host computerTarget,
) *daemonInstance {
	f.Helper()
	d := prepareDaemon(f, false)
	startDaemon(f, d, cloudURL)
	d.DeviceID = signIn(f, d)
	// CLI and desktop currently share daemon enrollment. Give the seeded CLI device its own kind and label.
	db.Exec(f, "UPDATE %s.devices SET name = $1, kind = 'cli' WHERE id = $2", cliName, d.DeviceID)
	cliJSON[contract.Computer](f, d, cloudURL, "computer", "add", "account", string(host.ID))
	client := httpClientFor(d)
	defer client.CloseIdleConnections()
	path := contract.ComputersPath + "/" + string(host.ID)
	if err := requestJSON(
		f.Context(),
		client,
		http.MethodPatch,
		path,
		map[string]string{"name": host.Name},
		nil,
	); err != nil {
		f.Fatal(err)
	}
	remotetest.Await(f, "second controller's direct connection", 20*time.Second, func(ctx context.Context) bool {
		var view contract.Computer
		return requestJSON(ctx, client, http.MethodGet, path, nil, &view) == nil && view.Status == "connected" &&
			view.RouteInUse != nil && view.RouteInUse.Kind == remoteproto.RouteDirect
	})
	return &d
}
