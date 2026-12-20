package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/spf13/cobra"
)

func TestProfileReadScopeQueryValues(t *testing.T) {
	t.Parallel()

	t.Run("Should transport only the explicit aggregate profile selection", func(t *testing.T) {
		t.Parallel()
		command := &cobra.Command{Use: "list"}
		recordProfileReadSelection(command, profileReadSelection{AllProfiles: true})
		original := url.Values{"limit": []string{"20"}}
		values := profileQueryValues(command.Context(), original)
		if values.Get("all_profiles") != "true" || values.Get("profile") != "" {
			t.Fatalf("profile query = %v, want aggregate only", values)
		}
		if original.Has("all_profiles") {
			t.Fatalf("profileQueryValues mutated caller query: %v", original)
		}
	})

	t.Run("Should transport the resolved scoped profile", func(t *testing.T) {
		t.Parallel()
		command := &cobra.Command{Use: "list"}
		recordProfileReadSelection(command, profileReadSelection{Profile: "marketing"})
		values := profileQueryValues(command.Context(), nil)
		if values.Get("profile") != "marketing" || values.Get("all_profiles") != "" {
			t.Fatalf("profile query = %v, want marketing only", values)
		}
	})
}

func TestAgentProfileSelectionUsesTheDaemonSessionOwner(t *testing.T) {
	t.Run("Should use the daemon session owner Profile", func(t *testing.T) {
		t.Parallel()

		root := &cobra.Command{Use: "compozy"}
		sessionCommand := &cobra.Command{Use: "session"}
		command := &cobra.Command{Use: "prompt"}
		root.AddCommand(sessionCommand)
		sessionCommand.AddCommand(command)
		command.SetContext(t.Context())
		command.Flags().String(profileFlagName, "", "")
		client := &profileTestDaemonClient{
			DaemonClient: &stubClient{getSessionFn: func(ctx context.Context, id string) (SessionRecord, error) {
				if id != "sess-engineering" {
					t.Fatalf("GetSession() id = %q, want sess-engineering", id)
				}
				if got := profileQueryValues(ctx, nil).Get("all_profiles"); got != "true" {
					t.Fatalf("GetSession() all_profiles = %q, want true", got)
				}
				return SessionRecord{
					ID: "sess-engineering", ProfileID: "profile-engineering", AgentName: "orchestrator",
					WorkspaceID: "ws-1", State: session.StateActive,
				}, nil
			}},
			profileClientAPI: &profileClientStub{profiles: []contract.Profile{
				{ID: "00000000000000000000000000", Name: "default", State: "active"},
				{ID: "profile-engineering", Name: "engineering", State: "active"},
			}},
		}
		deps := newTestDeps(t, client)
		deps.getenv = func(key string) string {
			switch key {
			case agentidentity.EnvSessionID:
				return "sess-engineering"
			case agentidentity.EnvAgent:
				return "orchestrator"
			default:
				return ""
			}
		}

		handled, err := prepareAgentProfileSelection(command, deps, client, client)
		if err != nil {
			t.Fatalf("prepareAgentProfileSelection() error = %v", err)
		}
		if !handled {
			t.Fatal("prepareAgentProfileSelection() handled = false")
		}
		if got := profileQueryValues(command.Context(), nil).Get(profileFlagName); got != "engineering" {
			t.Fatalf("profile query = %q, want engineering", got)
		}
	})
}

// Invariant: every executable session command inherits the calling agent's session profile.
// The canonical profile scope suite owns command-tree profile selection.
func TestSessionCommandUsesTheDaemonSessionOwnerProfile(t *testing.T) {
	t.Parallel()

	t.Run("Should inherit the caller Profile for session status", func(t *testing.T) {
		t.Parallel()

		client := &profileTestDaemonClient{
			DaemonClient: &stubClient{
				getSessionFn: func(ctx context.Context, id string) (SessionRecord, error) {
					if id != "sess-engineering" {
						t.Fatalf("GetSession() id = %q, want sess-engineering", id)
					}
					if got := profileQueryValues(ctx, nil).Get("all_profiles"); got != "true" {
						t.Fatalf("GetSession() all_profiles = %q, want true", got)
					}
					return SessionRecord{
						ID: "sess-engineering", ProfileID: "profile-engineering", AgentName: "orchestrator",
						WorkspaceID: "ws-1", State: session.StateActive,
					}, nil
				},
				getSessionStatusFn: func(ctx context.Context, id string) (SessionStatusRecord, error) {
					if got := profileQueryValues(ctx, nil).Get(profileFlagName); got != "engineering" {
						t.Fatalf("GetSessionStatus() profile = %q, want engineering", got)
					}
					return SessionStatusRecord{SessionID: id, State: contract.SessionHealthStatePrompting}, nil
				},
			},
			profileClientAPI: &profileClientStub{profiles: []contract.Profile{
				{ID: store.DefaultProfileID, Name: configDefaultKey, State: "active"},
				{ID: "profile-engineering", Name: "engineering", State: "active"},
			}},
		}
		deps := newTestDeps(t, client)
		deps.getenv = func(key string) string {
			switch key {
			case agentidentity.EnvSessionID:
				return "sess-engineering"
			case agentidentity.EnvAgent:
				return "orchestrator"
			default:
				return ""
			}
		}

		if _, _, err := executeRootCommand(t, deps, "session", "status", "sess-engineering", "-o", "json"); err != nil {
			t.Fatalf("session status error = %v", err)
		}
	})
}

func TestAgentCatalogCommandUsesSessionProfile(t *testing.T) {
	t.Parallel()
	t.Run("Should inherit the session profile without an environment profile", func(t *testing.T) {
		t.Parallel()
		called := false
		client := &profileTestDaemonClient{
			DaemonClient: &stubClient{
				getSessionFn: func(context.Context, string) (SessionRecord, error) {
					return SessionRecord{
						ID:          "sess-design",
						ProfileID:   "profile-design",
						AgentName:   "general",
						WorkspaceID: "ws-design",
						State:       session.StateActive,
					}, nil
				},
				getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
					return WorkspaceDetailRecord{
						Workspace: WorkspaceRecord{ID: "ws-design", RootDir: "/workspace"},
					}, nil
				},
				listAgentsFn: func(ctx context.Context, _ AgentQuery) ([]AgentRecord, error) {
					called = true
					if got := profileQueryValues(ctx, nil).Get("profile"); got != "design" {
						t.Fatalf("profile = %q", got)
					}
					return []AgentRecord{}, nil
				},
			},
			profileClientAPI: &profileClientStub{profiles: []contract.Profile{
				{ID: store.DefaultProfileID, Name: "default", State: "active"},
				{ID: "profile-design", Name: "design", State: "active"},
			}},
		}
		deps := newTestDeps(t, client)
		deps.getenv = func(key string) string {
			switch key {
			case agentidentity.EnvSessionID:
				return "sess-design"
			case agentidentity.EnvAgent:
				return "general"
			default:
				return ""
			}
		}
		if _, _, err := executeRootCommand(t, deps, "agent", "list", "-o", "json"); err != nil {
			t.Fatal(err)
		}
		if !called {
			t.Fatal("agent list was not called")
		}
	})
}

func TestLoopExecutionCommandProfileSelection(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the selected profile when listing loop executions", func(t *testing.T) {
		t.Parallel()
		called := false
		client := &profileAwareStubClient{
			stubClient: withWorkspaceResolution(&stubClient{
				listLoopExecutionsFn: func(
					ctx context.Context,
					_ string,
					_ LoopExecutionsQuery,
				) (execution.List, error) {
					called = true
					if got := profileQueryValues(ctx, nil).Get(profileFlagName); got != "marketing" {
						t.Fatalf("loop executions profile = %q, want marketing", got)
					}
					return execution.List{Executions: []execution.Record{}}, nil
				},
			}),
			profileClientStub: &profileClientStub{profiles: []contract.Profile{
				{ID: store.DefaultProfileID, Name: configDefaultKey, State: "active"},
				{ID: "profile-marketing", Name: "marketing", State: "active"},
			}},
		}
		_, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"loop", "executions", "--profile", "marketing", "-o", "json",
		)
		if err != nil {
			t.Fatalf("loop executions error = %v", err)
		}
		if !called {
			t.Fatal("loop executions did not reach the client")
		}
	})

	t.Run("Should render archived task records in profile delete preview", func(t *testing.T) {
		t.Parallel()
		preview := renderProfileDeletePreview("marketing", contract.ProfileRemovalSummary{
			Loops:               2,
			ArchivedTaskRecords: 14,
		})
		if !strings.Contains(preview, "archived task records: 14") {
			t.Fatalf("preview = %q, want archived task records count", preview)
		}
	})
}

func TestProfileOutputLanguage(t *testing.T) {
	t.Run("Should localize the archive notice without changing names or TOON", func(t *testing.T) {
		result := contract.ArchiveProfileResponse{FrozenQueuedRuns: 1234, PausedAutomations: []string{"default"}}
		t.Setenv("COMPOZY_LANG", "")
		original, err := profileArchiveBundle("active", result).toon()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		archived := profileArchiveBundle("active", result)
		human, err := archived.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Perfil active arquivado", "Automações pausadas (1): default", "1.234 execuções"} {
			if !strings.Contains(human, want) {
				t.Fatalf("profile archive = %q, want %q", human, want)
			}
		}
		if got, err := archived.toon(); err != nil || got != original {
			t.Fatalf("TOON = %q, %v, want %q", got, err, original)
		}
	})
}

func TestProfileCommandOutputContract(t *testing.T) {
	t.Parallel()

	t.Run("Should report an archived remembered selection as a default fallback", func(t *testing.T) {
		t.Parallel()
		deps := profileTestDeps(t, contract.ProfileSelection{
			Scope: contract.ProfileSelectionScopeGlobal, Profile: "default", Note: "archived_remembered_fallback",
		})

		output, _, err := executeRootCommand(t, deps, "profile", "current", "-o", "json")
		if err != nil {
			t.Fatalf("profile current error = %v", err)
		}
		var current profileCurrentRecord
		if err := json.Unmarshal([]byte(output), &current); err != nil {
			t.Fatalf("json.Unmarshal(profile current) error = %v", err)
		}
		want := profileCurrentRecord{
			Profile: "default", Source: "default", Workspace: "my-saas", Note: "archived_remembered_fallback",
		}
		if current != want {
			t.Fatalf("profile current = %#v, want %#v", current, want)
		}
	})

	t.Run("Should honor a legacy workspace selection with a deprecation warning", func(t *testing.T) {
		t.Parallel()
		deps := profileTestDeps(t,
			contract.ProfileSelection{
				Scope: contract.ProfileSelectionScopeWorkspace, WorkspaceID: "ws-1", Profile: "default",
			},
			contract.ProfileSelection{Scope: contract.ProfileSelectionScopeGlobal, Profile: "marketing"},
		)

		output, stderr, err := executeRootCommand(t, deps, "profile", "current", "-o", "json")
		if err != nil {
			t.Fatalf("profile current error = %v", err)
		}
		var current profileCurrentRecord
		if err := json.Unmarshal([]byte(output), &current); err != nil {
			t.Fatalf("json.Unmarshal(profile current) error = %v", err)
		}
		want := profileCurrentRecord{Profile: "default", Source: "remembered", Workspace: "my-saas"}
		if current != want {
			t.Fatalf("profile current = %#v, want legacy workspace selection %#v", current, want)
		}
		if !strings.Contains(stderr, "deprecated and stop applying in v0.5.0") ||
			!strings.Contains(stderr, "compozy profile use <name>") {
			t.Fatalf("profile current stderr = %q, want the legacy selection deprecation warning", stderr)
		}
	})

	t.Run("Should resolve and remember the global selection without a legacy workspace slot", func(t *testing.T) {
		t.Parallel()
		deps := profileTestDeps(t,
			contract.ProfileSelection{
				Scope: contract.ProfileSelectionScopeWorkspace, WorkspaceID: "ws-other", Profile: "default",
			},
			contract.ProfileSelection{Scope: contract.ProfileSelectionScopeGlobal, Profile: "marketing"},
		)

		output, stderr, err := executeRootCommand(t, deps, "profile", "current", "-o", "json")
		if err != nil {
			t.Fatalf("profile current error = %v", err)
		}
		var current profileCurrentRecord
		if err := json.Unmarshal([]byte(output), &current); err != nil {
			t.Fatalf("json.Unmarshal(profile current) error = %v", err)
		}
		want := profileCurrentRecord{Profile: "marketing", Source: "remembered", Workspace: "my-saas"}
		if current != want || strings.Contains(stderr, "deprecated") {
			t.Fatalf(
				"profile current = %#v stderr %q, want global selection %#v without warning",
				current,
				stderr,
				want,
			)
		}

		output, _, err = executeRootCommand(t, deps, "profile", "use", "default", "-o", "json")
		if err != nil {
			t.Fatalf("profile use error = %v", err)
		}
		var remembered contract.ProfileSelection
		if err := json.Unmarshal([]byte(output), &remembered); err != nil {
			t.Fatalf("json.Unmarshal(profile use) error = %v", err)
		}
		if remembered.Scope != contract.ProfileSelectionScopeGlobal || remembered.WorkspaceID != "" {
			t.Fatalf("profile use selection = %#v, want the global slot", remembered)
		}
	})

	t.Run("Should render list and current JSON exactly [UT-076]", func(t *testing.T) {
		t.Parallel()
		deps := profileTestDeps(t)

		listOutput, _, err := executeRootCommand(t, deps, "profile", "list", "--profile", "marketing", "-o", "json")
		if err != nil {
			t.Fatalf("profile list error = %v", err)
		}
		var list []map[string]any
		if err := json.Unmarshal([]byte(listOutput), &list); err != nil {
			t.Fatalf("json.Unmarshal(profile list) error = %v", err)
		}
		if len(list) != 2 || list[1]["name"] != "marketing" || list[1]["current"] != true {
			t.Fatalf("profile list = %#v, want marketing current", list)
		}
		for _, forbidden := range []string{"id", "created_at", "archived_at", "resolution_source"} {
			if _, exists := list[0][forbidden]; exists {
				t.Fatalf("profile list contains non-contract field %q: %#v", forbidden, list[0])
			}
		}

		currentOutput, _, err := executeRootCommand(
			t,
			deps,
			"profile",
			"current",
			"--profile",
			"marketing",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("profile current error = %v", err)
		}
		var current profileCurrentRecord
		if err := json.Unmarshal([]byte(currentOutput), &current); err != nil {
			t.Fatalf("json.Unmarshal(profile current) error = %v", err)
		}
		if current != (profileCurrentRecord{Profile: "marketing", Source: "flag", Workspace: "my-saas"}) {
			t.Fatalf("profile current = %#v", current)
		}
	})

	t.Run("Should record root profile resolution on command context [UT-022]", func(t *testing.T) {
		t.Parallel()
		root := newRootCommand(profileTestDeps(t))
		root.SetArgs([]string{"profile", "current", "--profile", "marketing", "-o", "json"})
		root.SetOut(&bytes.Buffer{})
		root.SetErr(&bytes.Buffer{})
		if err := root.Execute(); err != nil {
			t.Fatalf("Execute() error = %v", err)
		}
		command, _, err := root.Find([]string{"profile", "current"})
		if err != nil {
			t.Fatalf("Find(profile current) error = %v", err)
		}
		resolution, ok := commandProfileResolution(command)
		if !ok || resolution.Source != profileResolutionFlag || resolution.Profile.Name != "marketing" {
			t.Fatalf("profile resolution = %#v, %v", resolution, ok)
		}
	})

	t.Run("Should emit a profile resolution frame for an empty JSONL list [UT-078]", func(t *testing.T) {
		t.Parallel()
		cmd := &cobra.Command{}
		cmd.Flags().String(outputFlagName, string(OutputJSONL), "")
		var output bytes.Buffer
		cmd.SetOut(&output)
		recordProfileResolution(cmd, profileResolution{
			Profile: contract.Profile{Name: "marketing"}, Source: profileResolutionRemembered, WorkspaceName: "my-saas",
		})
		if err := writeCommandOutput(cmd, profileListBundle(nil, "marketing")); err != nil {
			t.Fatalf("writeCommandOutput() error = %v", err)
		}
		if got := strings.TrimSpace(
			output.String(),
		); got != `{"kind":"profile_resolution","profile":"marketing","source":"remembered","workspace":"my-saas"}` {
			t.Fatalf("JSONL frame = %s", got)
		}
	})

	t.Run("Should resolve the profile at the shared workspace boundary [UT-022]", func(t *testing.T) {
		t.Parallel()
		deps := profileTestDeps(t)
		client, err := clientFromDeps(deps)
		if err != nil {
			t.Fatalf("clientFromDeps() error = %v", err)
		}
		root := &cobra.Command{Use: "compozy"}
		session := &cobra.Command{Use: "session"}
		list := &cobra.Command{Use: "list"}
		list.Flags().String(profileFlagName, "", "")
		session.AddCommand(list)
		root.AddCommand(session)
		if err := list.Flags().Set(profileFlagName, "marketing"); err != nil {
			t.Fatalf("set --profile error = %v", err)
		}

		if _, err := resolveCommandWorkspace(
			t.Context(), list, deps, client, workspaceResolutionRequest{},
		); err != nil {
			t.Fatalf("resolveCommandWorkspace() error = %v", err)
		}
		resolution, ok := commandProfileResolution(list)
		if !ok || resolution.Profile.Name != "marketing" || resolution.Source != profileResolutionFlag {
			t.Fatalf("profile resolution = %#v, %v", resolution, ok)
		}
	})

	t.Run("Should keep machine commands immune to profile selection [E2E-012]", func(t *testing.T) {
		t.Parallel()
		deps := profileTestDeps(t)
		deps.getenv = func(name string) string {
			if name == profileEnvName {
				return "missing"
			}
			return ""
		}
		client, err := clientFromDeps(deps)
		if err != nil {
			t.Fatalf("clientFromDeps() error = %v", err)
		}
		root := &cobra.Command{Use: "compozy"}
		doctor := &cobra.Command{Use: "doctor"}
		root.AddCommand(doctor)

		if _, err := resolveCommandWorkspace(
			t.Context(), doctor, deps, client, workspaceResolutionRequest{},
		); err != nil {
			t.Fatalf("resolveCommandWorkspace() error = %v", err)
		}
		if resolution, ok := commandProfileResolution(doctor); ok {
			t.Fatalf("machine command profile resolution = %#v", resolution)
		}
	})
}

func TestProfileStructuredErrorsCoverPublicCodes(t *testing.T) {
	t.Parallel()
	t.Run("Should reject explicit profile selection on machine-wide commands", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{
			{"daemon", "start", "--profile", "marketing"},
			{"doctor", "--profile", "marketing"},
			{"update", "--profile", "marketing"},
		} {
			_, _, err := executeRootCommand(t, newTestDeps(t, nil), args...)
			profileErr, profileErrOK := errors.AsType[*profileCommandError](err)
			if err == nil || !profileErrOK ||
				profileErr.payload.Error.Code != profileSelectionUnsupportedCode {
				t.Fatalf("command %v error = %v, want %s", args, err, profileSelectionUnsupportedCode)
			}
		}
	})

	codes := []string{"profile_not_found"}
	for _, code := range codes {
		t.Run("Should marshal "+code+" [UT-079]", func(t *testing.T) {
			t.Parallel()
			err := newProfileSelectionError(code, "message", "action")
			payload, ok := marshalStructuredExecutionError([]string{"profile", "-o", "json"}, err)
			if !ok {
				t.Fatal("marshalStructuredExecutionError() ok = false")
			}
			var decoded contract.ProfileErrorPayload
			if err := json.Unmarshal(payload, &decoded); err != nil {
				t.Fatalf("json.Unmarshal() error = %v", err)
			}
			if decoded.Error.Code != code || decoded.Error.Message != "message" || decoded.Error.Action != "action" {
				t.Fatalf("payload = %#v", decoded)
			}
		})
	}
}

func profileTestDeps(t *testing.T, selections ...contract.ProfileSelection) commandDeps {
	t.Helper()
	workspaceClient := &stubClient{getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
		return WorkspaceDetailRecord{
			Workspace: WorkspaceRecord{ID: "ws-1", Name: "my-saas", RootDir: "/workspace"},
		}, nil
	}}
	profiles := &profileClientStub{
		selections: selections,
		profiles: []contract.Profile{
			{Name: "default", Color: "#8E8EB5", Icon: new("circle"), State: "active", WorkItems: 12},
			{Name: "marketing", Color: "#FF7F3A", Icon: new("megaphone"), State: "active", WorkItems: 3},
		},
	}
	client := &profileTestDaemonClient{DaemonClient: workspaceClient, profileClientAPI: profiles}
	deps := newTestDeps(t, client)
	deps.getwd = func() (string, error) { return "/workspace", nil }
	deps.getenv = func(string) string { return "" }
	return deps
}

func TestUserWorkspaceReference(t *testing.T) {
	t.Parallel()
	t.Run("Should forward User without a workspace lookup", func(t *testing.T) {
		t.Parallel()
		client := &stubClient{getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
			t.Fatal("User must not query the workspace registry")
			return WorkspaceDetailRecord{}, nil
		}}
		command := &cobra.Command{Use: "list"}
		got, err := resolveWorkspaceCandidate(
			t.Context(),
			command,
			client,
			workspaceaccess.UserSelector,
			workspaceResolutionFlag,
		)
		if err != nil || got.ID != workspaceaccess.UserSelector || got.Source != workspaceResolutionFlag {
			t.Fatalf("User reference = %#v, %v", got, err)
		}
	})
}

func TestProfileSelectionLanguage(t *testing.T) {
	t.Run("Should keep the repository flag and selection keywords", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := profileRepoSelection(" , ")
		assertErrorContains(t, err, "--repos requires all, none, or workspace IDs")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "use all, none ou IDs de workspaces com --repos") {
			t.Fatalf("repository selection = %q", got)
		}
	})

	t.Run("Should accept a Portuguese refusal without deleting the profile", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cmd := &cobra.Command{Use: "delete"}
		cmd.PersistentFlags().String(outputFlagName, string(OutputHuman), "")
		cmd.SetIn(strings.NewReader("não\n"))
		var prompt bytes.Buffer
		cmd.SetErr(&prompt)
		deps := commandDeps{inputIsTerminal: func(io.Reader) bool { return true }}
		err := confirmProfileDelete(cmd, deps, "active", contract.DeleteProfilePlan{}, false)
		assertErrorContains(t, err, "profile deletion declined")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "exclusão do perfil recusada") ||
			!strings.Contains(prompt.String(), "active") {
			t.Fatalf("profile refusal = %q, prompt = %q", got, prompt.String())
		}
	})

	t.Run("Should keep the invalid shell name in a completion error", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cmd := &cobra.Command{Use: "active"}
		cmd.Flags().Bool("no-descriptions", false, "")
		configureCompletionOutput(cmd)
		err := cmd.RunE(cmd, nil)
		assertErrorContains(t, err, "unsupported completion shell \"active\"")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "não está disponível para o shell \"active\"") {
			t.Fatalf("completion error = %q", got)
		}
	})
}
