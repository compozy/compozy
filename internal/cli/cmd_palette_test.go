package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cmdpalette"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/windowmanager"
)

type cmdPaletteTestClient struct {
	approvalQuery url.Values
	DaemonClient
	commands           contract.CmdPaletteCommandsResponse
	invokeResult       contract.CmdPaletteInvokeResult
	invokeErr          error
	invokeCommand      string
	invokeRequest      contract.CmdPaletteInvokeRequest
	listWorkspace      string
	listClient         string
	clientsAllProfiles bool
	approvalStatus     contract.ToolApprovalStatusResponse
	approvalProfile    string
	canceledID         string
	resolvedID         string
	approvalDecision   contract.ResolveToolApprovalRequest
	approvalShell      any
	personalization    contract.CmdPalettePersonalizationResponse
	resetResponse      contract.CmdPalettePersonalizationResetResponse
	resetWorkspace     string
	bindings           contract.SettingsWindowManagerResponse
	bindingsResult     contract.SettingsWindowManagerResponse
	bindingsUpdate     contract.UpdateSettingsWindowManagerRequest
	bindingsErr        error
	mutationWorkspace  string
	pinCommand         string
	pinValue           bool
}

func (c *cmdPaletteTestClient) GetCmdPaletteBindings(
	_ context.Context,
	workspace string,
) (contract.SettingsWindowManagerResponse, error) {
	c.mutationWorkspace = workspace
	return c.bindings, nil
}

func (c *cmdPaletteTestClient) UpdateCmdPaletteBindings(
	_ context.Context,
	workspace string,
	request contract.UpdateSettingsWindowManagerRequest,
) (contract.SettingsWindowManagerResponse, error) {
	c.mutationWorkspace = workspace
	c.bindingsUpdate = request
	return c.bindingsResult, c.bindingsErr
}

func (c *cmdPaletteTestClient) SetCmdPalettePin(
	_ context.Context,
	workspace string,
	commandID string,
	pinned bool,
) (contract.CmdPalettePinResponse, error) {
	c.mutationWorkspace = workspace
	c.pinCommand = commandID
	c.pinValue = pinned
	return contract.CmdPalettePinResponse{Pinned: pinned}, nil
}

func (c *cmdPaletteTestClient) GetCmdPalettePersonalization(
	_ context.Context,
	workspace string,
) (contract.CmdPalettePersonalizationResponse, error) {
	c.personalization.Workspace = cmdpalette.WorkspaceID(workspace)
	return c.personalization, nil
}

func (c *cmdPaletteTestClient) ResetCmdPalettePersonalization(
	_ context.Context,
	workspace string,
) (contract.CmdPalettePersonalizationResetResponse, error) {
	c.resetWorkspace = workspace
	return c.resetResponse, nil
}

func (c *cmdPaletteTestClient) ListCmdPaletteCommands(
	_ context.Context,
	workspace string,
	client string,
) (contract.CmdPaletteCommandsResponse, error) {
	c.listWorkspace = workspace
	c.listClient = client
	return c.commands, nil
}

func (c *cmdPaletteTestClient) ListCmdPaletteClients(
	ctx context.Context,
	_ string,
) ([]contract.CmdPaletteClient, error) {
	c.clientsAllProfiles = profileQueryValues(ctx, nil).Get("all_profiles") == "true"
	return nil, nil
}

func (c *cmdPaletteTestClient) InvokeCmdPaletteCommand(
	_ context.Context,
	commandID string,
	request contract.CmdPaletteInvokeRequest,
) (contract.CmdPaletteInvokeResult, error) {
	c.invokeCommand = commandID
	c.invokeRequest = request
	return c.invokeResult, c.invokeErr
}

func (c *cmdPaletteTestClient) ListPendingToolApprovals(
	ctx context.Context,
	query url.Values,
) (contract.ToolApprovalListResponse, error) {
	c.approvalQuery = query
	c.approvalShell = ctx.Value(clientAgentShellContextKey{})
	return contract.ToolApprovalListResponse{Approvals: []contract.ToolApprovalStatusResponse{c.approvalStatus}}, nil
}

func (c *cmdPaletteTestClient) GetPendingToolApproval(
	ctx context.Context,
	_ string,
) (contract.ToolApprovalStatusResponse, error) {
	c.approvalProfile = profileQueryValues(ctx, nil).Get(profileFlagName)
	return c.approvalStatus, nil
}

func (c *cmdPaletteTestClient) CancelPendingToolApproval(
	ctx context.Context,
	approvalID string,
) (contract.ToolApprovalStatusResponse, error) {
	c.approvalProfile = profileQueryValues(ctx, nil).Get(profileFlagName)
	c.canceledID = approvalID
	return c.approvalStatus, nil
}

func (c *cmdPaletteTestClient) ResolvePendingToolApproval(
	ctx context.Context,
	approvalID string,
	request contract.ResolveToolApprovalRequest,
) (contract.ToolApprovalStatusResponse, error) {
	c.approvalProfile = profileQueryValues(ctx, nil).Get(profileFlagName)
	c.resolvedID = approvalID
	c.approvalDecision = request
	c.approvalShell = ctx.Value(clientAgentShellContextKey{})
	return c.approvalStatus, nil
}

func TestPendingApprovalLanguage(t *testing.T) {
	t.Run(
		"Should keep decision identifiers in Portuguese validation and preserve the approval status JSON",
		func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			client := &cmdPaletteTestClient{DaemonClient: withWorkspaceResolution(&stubClient{})}
			deps := newTestDeps(t, client)
			for _, tc := range []struct {
				args    []string
				message string
			}{
				{[]string{"show", " "}, "informe o ID da aprovação"},
				{[]string{"resolve", "approval-1", "--decision", "allow"}, "a decisão deve ser approved ou denied"},
			} {
				exit, _, stderr := executeRootCommandWithExit(t, deps, append([]string{"approvals"}, tc.args...)...)
				if exit != 2 || !strings.Contains(stderr, tc.message) || client.resolvedID != "" {
					t.Fatalf("approval %q: exit %d, stderr %q, resolved %q", tc.args, exit, stderr, client.resolvedID)
				}
			}
			client.approvalStatus.ApprovalStatus = "approved"
			stdout, _, err := executeRootCommand(
				t,
				deps,
				"approvals",
				"resolve",
				"approval-1",
				"--decision",
				"approved",
			)
			if err != nil {
				t.Fatal(err)
			}
			var status contract.ToolApprovalStatusResponse
			if err := json.Unmarshal([]byte(stdout), &status); err != nil || status.ApprovalStatus != "approved" {
				t.Fatalf("approval status = %q, error = %v", stdout, err)
			}
		},
	)
}

func TestCmdPaletteLanguage(t *testing.T) {
	t.Run("Should translate only core titles and availability in human output", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		commands := []contract.CmdPaletteCommand{
			{ID: "session.new", Title: "New session", Source: "core", Available: true},
			{ID: "ext.demo.new", Title: "New session", Source: "ext.demo"},
			{ID: "window.tab.jump.3", Title: "Go to tab 3", Source: "core", Reason: "requires an attached shell"},
		}
		list := cmdPaletteListOutput("pending", commands)
		human, err := list.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"COMANDOS (workspace: pending)", //nolint:misspell // pt-BR catalog text
			"Nova sessão",
			"New session",
			"Ir para a aba 3",
			"não",
			"sim",
		} {
			if !strings.Contains(human, want) {
				t.Fatalf("missing %q in %q", want, human)
			}
		}
		toon, err := list.toon()
		if err != nil || !strings.Contains(toon, "session.new,New session,core,true") ||
			!strings.Contains(toon, "window.tab.jump.3,Go to tab 3,core,false") {
			t.Fatalf("TOON = %q, error = %v", toon, err)
		}
		detail, err := cmdPaletteInspectOutput(commands[2]).human()
		if err != nil || !strings.Contains(detail, "requer um shell conectado") {
			t.Fatalf("detail = %q, error = %v", detail, err)
		}
	})
	t.Run("Should format attachment dates and personalization counts only in human output", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		clients := cmdPaletteClientsOutput([]contract.CmdPaletteClient{{ClientID: "pending", AttachedAt: fixedTestNow}})
		human, err := clients.human()
		if err != nil || !strings.Contains(human, "03/04/2026 12:00:00 +00:00") {
			t.Fatalf("clients = %q, error = %v", human, err)
		}
		prefs := cmdPalettePersonalizationOutput(contract.CmdPalettePersonalizationResponse{Recents: 1234})
		summary, err := prefs.human()
		if err != nil || !strings.Contains(summary, "1.234") {
			t.Fatalf("personalization = %q, error = %v", summary, err)
		}
		toon, err := prefs.toon()
		if err != nil || !strings.Contains(toon, "1234") {
			t.Fatalf("TOON = %q, error = %v", toon, err)
		}
	})
}

func TestCmdPaletteInvocationLanguage(t *testing.T) {
	t.Run("Should translate alias validation", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		client := &cmdPaletteTestClient{DaemonClient: withWorkspaceResolution(&stubClient{})}
		client.commands.Commands = []contract.CmdPaletteCommand{{ID: "app.open.automations", Source: "core"}}
		deps := newTestDeps(t, client)
		exit, _, stderr := executeRootCommandWithExit(
			t, deps, "cmd-palette", "alias", "set", "app.open.automations", " bad ", "--workspace", "workspace-1",
		)
		if exit != 2 || !strings.Contains(stderr, "de 1 a 32 caracteres sem espaços em branco") {
			t.Fatalf("alias exit = %d, error = %q", exit, stderr)
		}
	})
	t.Run("Should keep field IDs, unknown details and the structured invocation error intact", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		failure := &cmdPaletteAPIError{
			statusCode: 422,
			payload: contract.CmdPaletteError{
				Error: "invalid_arguments", Fields: map[string]string{"pending": "required", "title": "waiting"},
			},
		}
		err := cmdPaletteInvokeError(failure)
		got, ok := renderHumanExecutionError(err)
		const want = "erro: argumentos inválidos — " + //nolint:misspell // pt-BR catalog text
			"pending: obrigatório, title: waiting"
		if !ok || got != want || cliExitCodeForError(err) != 2 {
			t.Fatalf("rendered = %q, exit = %d", got, cliExitCodeForError(err))
		}
		payload := failure.errorPayload()
		if payload.Details["pending"] != "required" ||
			failure.Error() != "invalid arguments — pending: required, title: waiting" {
			t.Fatalf("error = %v, payload = %#v", failure, payload)
		}
	})
}

func TestCmdPaletteCommands(t *testing.T) {
	t.Parallel()

	newClient := func() *cmdPaletteTestClient {
		return &cmdPaletteTestClient{
			DaemonClient: withWorkspaceResolution(&stubClient{}),
			commands: contract.CmdPaletteCommandsResponse{Commands: []contract.CmdPaletteCommand{
				{ID: "ext.demo.hidden", Source: "ext.demo", Available: false},
				{ID: "core.sessions.new", Source: "core", Available: true},
				{ID: "core.sessions.stop", Source: "core", Available: false},
			}},
		}
	}

	t.Run("Should opt into the aggregate client directory", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		if _, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"cmd-palette",
			"clients",
			"--workspace",
			"workspace-1",
			"--all-profiles",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("cmd-palette clients error = %v", err)
		}
		if !client.clientsAllProfiles {
			t.Fatal("client query omitted all_profiles=true")
		}
	})

	t.Run("Should resolve workspace and apply catalog filters", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"cmd-palette", "list", "--workspace", "workspace-1", "--source", "core", "--available=true", "-o", "json",
		)
		if err != nil {
			t.Fatalf("cmd-palette list error = %v", err)
		}
		var commands []contract.CmdPaletteCommand
		if err := json.Unmarshal([]byte(stdout), &commands); err != nil {
			t.Fatalf("json.Unmarshal(list output) error = %v", err)
		}
		if len(commands) != 1 || commands[0].ID != "core.sessions.new" {
			t.Fatalf("commands = %#v, want only core.sessions.new", commands)
		}
	})

	t.Run("Should list available and unavailable commands when --available is omitted", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"cmd-palette", "list", "--workspace", "workspace-1", "-o", "json",
		)
		if err != nil {
			t.Fatalf("cmd-palette list error = %v", err)
		}
		var commands []contract.CmdPaletteCommand
		if err := json.Unmarshal([]byte(stdout), &commands); err != nil {
			t.Fatalf("json.Unmarshal(list output) error = %v", err)
		}
		if len(commands) != 3 {
			t.Fatalf("commands = %#v, want the full catalog when --available is omitted", commands)
		}
	})

	t.Run("Should parse typed arguments and return pending approval", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.commands.Commands = []contract.CmdPaletteCommand{
			{
				ID:        "core.tools.run",
				Arguments: []cmdpalette.Argument{{Name: "force", Type: cmdpalette.ArgumentTypeCheckbox}},
			},
		}
		client.invokeResult = contract.CmdPaletteInvokeResult{
			Status: cmdpalette.InvokeStatusApprovalPending, ApprovalID: "approval-1",
		}
		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"cmd-palette",
			"invoke",
			"core.tools.run",
			"--workspace",
			"workspace-1",
			"--arg",
			"force=true",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("cmd-palette invoke error = %v", err)
		}
		if client.invokeCommand != "core.tools.run" || client.invokeRequest.Workspace != "workspace-1" {
			t.Fatalf("invoke command/request = %q/%#v", client.invokeCommand, client.invokeRequest)
		}
		if force, ok := client.invokeRequest.Args["force"].(bool); !ok || !force {
			t.Fatalf("invoke force = %#v, want true", client.invokeRequest.Args["force"])
		}
		var output cmdPaletteInvokeOutputRecord
		if err := json.Unmarshal([]byte(stdout), &output); err != nil {
			t.Fatalf("json.Unmarshal(invoke output) error = %v", err)
		}
		if output.Status != cmdpalette.InvokeStatusApprovalPending || output.ApprovalID != "approval-1" {
			t.Fatalf("invoke output = %#v", output)
		}
	})

	t.Run("Should map invocation validation failures to exit code two", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.commands.Commands = []contract.CmdPaletteCommand{{ID: "core.invalid"}}
		client.invokeErr = &daemonAPIError{
			statusCode: http.StatusUnprocessableEntity,
			status:     "422 Unprocessable Entity",
		}
		exitCode, _, _ := executeRootCommandWithExit(
			t,
			newTestDeps(t, client),
			"cmd-palette", "invoke", "core.invalid", "--workspace", "workspace-1", "-o", "json",
		)
		if exitCode != 2 {
			t.Fatalf("invoke exit code = %d, want 2", exitCode)
		}
	})

	t.Run("Should reject invalid checkbox arguments before invocation", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.commands.Commands = []contract.CmdPaletteCommand{
			{
				ID:        "core.tools.run",
				Arguments: []cmdpalette.Argument{{Name: "force", Type: cmdpalette.ArgumentTypeCheckbox}},
			},
		}
		exitCode, _, _ := executeRootCommandWithExit(
			t,
			newTestDeps(t, client),
			"cmd-palette", "invoke", "core.tools.run", "--workspace", "workspace-1", "--arg", "force=maybe",
		)
		if exitCode != 2 || client.invokeCommand != "" {
			t.Fatalf("invalid argument exit/invocation = %d/%q, want 2/no invocation", exitCode, client.invokeCommand)
		}
	})

	t.Run("Should cancel the exact approval ID", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.approvalStatus.ApprovalStatus = "denied"
		if _, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"approvals", "cancel", "approval-1", "-o", "json",
		); err != nil {
			t.Fatalf("approvals cancel error = %v", err)
		}
		if client.canceledID != "approval-1" {
			t.Fatalf("canceled approval = %q, want approval-1", client.canceledID)
		}
	})

	t.Run("Should forward approval filters and the caller session", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.approvalStatus.ApprovalID = "apr_one"
		deps := newTestDeps(t, client)
		deps.getenv = func(key string) string {
			if key == agentidentity.EnvSessionID {
				return "sess-agent"
			}
			return ""
		}
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"approvals",
			"list",
			"--session-id",
			"sess-agent",
			"--instance-id",
			"ainst-one",
			"--state",
			"pending",
			"-o",
			"json",
		)
		if err != nil || client.approvalQuery.Get("instance_id") != "ainst-one" ||
			client.approvalQuery.Get("session_id") != "sess-agent" ||
			client.approvalQuery.Get("state") != "pending" ||
			client.approvalShell != "sess-agent" ||
			!strings.Contains(stdout, "apr_one") {
			t.Fatalf("list %q %v query %v caller %q", stdout, err, client.approvalQuery, client.approvalShell)
		}
	})
	t.Run("Should preserve commas and equals signs in approval edits", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		_, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"approvals",
			"resolve",
			"apr_one",
			"--decision",
			"approved",
			"--set",
			"/subject=a=b,c",
			"--set",
			"/body=hello",
		)
		got := client.approvalDecision
		if err != nil || string(got.Edits["/subject"]) != `"a=b,c"` || string(got.Edits["/body"]) != `"hello"` ||
			got.Note != "" {
			t.Fatalf("decision %#v %v", got, err)
		}
	})
	t.Run("Should send the operator note with a denial", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		_, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"approvals",
			"resolve",
			"apr_one",
			"--decision",
			"denied",
			"--note",
			"Wait for review",
		)
		if err != nil || client.approvalDecision.Note != "Wait for review" {
			t.Fatalf("decision %#v %v", client.approvalDecision, err)
		}
	})
	t.Run("Should preserve a JSON example and encode a declared address list", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.approvalStatus.Editable = []toolspkg.EditableField{
			{Path: "/to", Label: "To", Kind: "email_list"},
			{Path: "/body", Label: "Body", Kind: "multiline"},
		}
		const text = `["jo@example.org","ana@example.org"]`
		_, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"approvals",
			"resolve",
			"apr_one",
			"--decision",
			"approved",
			"--set",
			"/to="+text,
			"--set",
			"/body="+text,
		)
		got := client.approvalDecision
		var body string
		if err != nil || string(got.Edits["/to"]) != text || json.Unmarshal(got.Edits["/body"], &body) != nil ||
			body != text {
			t.Fatalf("decision = %+v, %v", got, err)
		}
	})
	t.Run("Should reject duplicate edit paths before a decision", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		exit, _, _ := executeRootCommandWithExit(
			t,
			newTestDeps(t, client),
			"approvals",
			"resolve",
			"apr_one",
			"--decision",
			"approved",
			"--set",
			"/body=one",
			"--set",
			"/body=two",
		)
		if exit != 2 || client.resolvedID != "" {
			t.Fatalf("exit %d, decision %q", exit, client.resolvedID)
		}
	})
	t.Run("Should resolve the exact approval with an explicit decision", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.approvalStatus.ApprovalStatus = "approved"
		stdout, _, err := executeRootCommand(t, newTestDeps(t, client),
			"approvals", "resolve", "approval-1", "--decision", "approved", "-o", "json")
		if err != nil {
			t.Fatalf("approvals resolve error = %v", err)
		}
		var status contract.ToolApprovalStatusResponse
		if err := json.Unmarshal([]byte(stdout), &status); err != nil {
			t.Fatalf("decode approval status: %v", err)
		}
		if client.resolvedID != "approval-1" || client.approvalDecision.Decision != "approved" ||
			status.ApprovalStatus != "approved" {
			t.Fatalf("resolved approval = %q %#v; status = %#v", client.resolvedID, client.approvalDecision, status)
		}
	})

	for _, action := range []string{"show", "cancel", "resolve"} {
		for _, selection := range []string{"flag", "env", "remembered"} {
			t.Run("Should use the "+selection+" profile for approval "+action, func(t *testing.T) {
				t.Parallel()
				remembered, envProfile := "other", ""
				args := []string{"approvals", action, "approval-1", "-o", "json"}
				if action == "resolve" {
					args = append(args, "--decision", "denied")
				}
				switch selection {
				case "flag":
					args = append(args, "--profile", "owner")
					envProfile = "other"
				case "env":
					envProfile = "owner"
				case "remembered":
					remembered = "owner"
				}
				client := &struct {
					*cmdPaletteTestClient
					profileClientAPI
				}{
					cmdPaletteTestClient: newClient(),
					profileClientAPI: &profileClientStub{
						profiles: []contract.Profile{
							{ID: "profile-default", Name: configDefaultKey, State: "active"},
							{ID: "profile-owner", Name: "owner", State: "active"},
							{ID: "profile-other", Name: "other", State: "active"},
						},
						selections: []contract.ProfileSelection{{
							Scope: contract.ProfileSelectionScopeGlobal, Profile: remembered,
						}},
					},
				}
				client.approvalStatus.ApprovalStatus = "denied"
				deps := newTestDeps(t, client)
				deps.getenv = func(key string) string {
					if key == profileEnvName {
						return envProfile
					}
					return ""
				}
				stdout, _, err := executeRootCommand(t, deps, args...)
				if err != nil {
					t.Fatalf("approvals %s error = %v", action, err)
				}
				if client.approvalProfile != "owner" {
					t.Fatalf("approval profile = %q, want owner", client.approvalProfile)
				}
				var status contract.ToolApprovalStatusResponse
				if err := json.Unmarshal([]byte(stdout), &status); err != nil {
					t.Fatalf("decode approval status: %v", err)
				}
				if status.ApprovalStatus != "denied" {
					t.Fatalf("approval status = %q, want denied", status.ApprovalStatus)
				}
			})
		}
	}

	t.Run("Should show and reset workspace personalization", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.personalization = contract.CmdPalettePersonalizationResponse{
			Pins: []cmdpalette.CommandID{"session.new"}, Recents: 18,
			FrecencyEntries: 64, QueryAssociations: 21,
		}
		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"cmd-palette", "personalization", "show", "--workspace", "workspace-1", "-o", "json",
		)
		if err != nil {
			t.Fatalf("cmd-palette personalization show error = %v", err)
		}
		var summary contract.CmdPalettePersonalizationResponse
		if err := json.Unmarshal([]byte(stdout), &summary); err != nil {
			t.Fatalf("json.Unmarshal(personalization) error = %v", err)
		}
		if summary.Workspace != "workspace-1" || len(summary.Pins) != 1 ||
			summary.FrecencyEntries != 64 || summary.QueryAssociations != 21 {
			t.Fatalf("personalization summary = %#v", summary)
		}

		client.resetResponse.Status = "reset"
		stdout, _, err = executeRootCommand(
			t,
			newTestDeps(t, client),
			"cmd-palette", "personalization", "reset", "--workspace", "workspace-1",
		)
		if err != nil {
			t.Fatalf("cmd-palette personalization reset error = %v", err)
		}
		want := "Reset palette personalization for workspace workspace-1 (pins, recents, frecency, query learning)."
		if strings.TrimSpace(stdout) != want || client.resetWorkspace != "workspace-1" {
			t.Fatalf("reset output/workspace = %q/%q, want %q/workspace-1", stdout, client.resetWorkspace, want)
		}
	})

	t.Run("Should bind with explicit overwrite and name the owner despite modifier order", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.bindings = contract.SettingsWindowManagerResponse{
			Config: contract.SettingsWindowManagerConfigPayload{
				Shortcuts: map[string]windowmanager.ShortcutBinding{},
			},
			EffectiveShortcuts: map[string]windowmanager.ShortcutBinding{
				"session.new": {"shift+meta+KeyN"},
			},
		}
		client.bindingsResult = contract.SettingsWindowManagerResponse{
			EffectiveShortcuts: map[string]windowmanager.ShortcutBinding{
				"ext.notes.capture": {"meta+shift+KeyN"},
			},
		}

		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"cmd-palette", "bind", "ext.notes.capture", "meta+shift+KeyN",
			"--overwrite", "--workspace", "workspace-1", "-o", "json",
		)
		if err != nil {
			t.Fatalf("cmd-palette bind error = %v", err)
		}
		var result cmdPaletteBindingMutationResult
		if err := json.Unmarshal([]byte(stdout), &result); err != nil {
			t.Fatalf("json.Unmarshal(bind output) error = %v", err)
		}
		if result.Status != "ok" || result.UnboundOwner != "session.new" ||
			!reflect.DeepEqual(result.Bound, []string{"meta+shift+KeyN"}) {
			t.Fatalf("bind output = %#v, want transferred session.new binding", result)
		}
		if !client.bindingsUpdate.Overwrite || client.bindingsUpdate.Shortcuts == nil ||
			!reflect.DeepEqual(
				(*client.bindingsUpdate.Shortcuts)["ext.notes.capture"],
				windowmanager.ShortcutBinding{"meta+shift+KeyN"},
			) {
			t.Fatalf("bind request = %#v, want explicit overwrite", client.bindingsUpdate)
		}
	})

	t.Run("Should bind and unbind a desktop-global hotkey through whole-map patches", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.bindings.Config.GlobalShortcuts = map[string]string{
			windowmanager.DefaultGlobalSummonCommandID: windowmanager.DefaultGlobalSummonChord,
		}
		client.bindingsResult.Config.GlobalShortcuts = map[string]string{
			windowmanager.DefaultGlobalSummonCommandID: windowmanager.DefaultGlobalSummonChord,
			"session.new": "meta+shift+KeyN",
		}

		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"cmd-palette", "bind", "session.new", "meta+shift+KeyN",
			"--global", "--workspace", "workspace-1", "-o", "json",
		)
		if err != nil {
			t.Fatalf("cmd-palette bind --global error = %v", err)
		}
		var result cmdPaletteBindingMutationResult
		if err := json.Unmarshal([]byte(stdout), &result); err != nil {
			t.Fatalf("json.Unmarshal(global bind output) error = %v", err)
		}
		if !reflect.DeepEqual(result.Bound, []string{"meta+shift+KeyN"}) ||
			client.bindingsUpdate.GlobalShortcuts == nil ||
			len(*client.bindingsUpdate.GlobalShortcuts) != 2 {
			t.Fatalf("global bind output/request = %#v / %#v", result, client.bindingsUpdate)
		}

		client.bindings.Config.GlobalShortcuts = *client.bindingsUpdate.GlobalShortcuts
		client.bindingsUpdate = contract.UpdateSettingsWindowManagerRequest{}
		stdout, _, err = executeRootCommand(
			t,
			newTestDeps(t, client),
			"cmd-palette", "unbind", "session.new", "--global",
			"--workspace", "workspace-1", "-o", "json",
		)
		if err != nil {
			t.Fatalf("cmd-palette unbind --global error = %v", err)
		}
		var unbound cmdPaletteStatusResult
		if err := json.Unmarshal([]byte(stdout), &unbound); err != nil {
			t.Fatalf("json.Unmarshal(global unbind output) error = %v", err)
		}
		if unbound.Status != "ok" || client.bindingsUpdate.GlobalShortcuts == nil {
			t.Fatalf("global unbind output/request = %q / %#v", stdout, client.bindingsUpdate)
		}
		if _, exists := (*client.bindingsUpdate.GlobalShortcuts)["session.new"]; exists {
			t.Fatal("global unbind request retained session.new")
		}
	})

	t.Run("Should serialize bind and invoke failures as structured JSON errors", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.bindings.Config.Shortcuts = map[string]windowmanager.ShortcutBinding{}
		client.bindingsErr = &cmdPaletteMutationAPIError{
			statusCode: http.StatusConflict,
			payload: contract.SettingsWindowManagerMutationError{
				Error: "shortcut_conflict", Owner: "session.new", Chord: "meta+shift+KeyN",
			},
		}
		exitCode, _, stderr := executeRootCommandWithExit(
			t,
			newTestDeps(t, client),
			"cmd-palette", "bind", "ext.notes.capture", "meta+shift+KeyN",
			"--workspace", "workspace-1", "-o", "json",
		)
		if exitCode != 1 {
			t.Fatalf("bind JSON error exit = %d, want 1", exitCode)
		}
		var bindPayload contract.ErrorPayload
		if err := json.Unmarshal([]byte(strings.TrimSpace(stderr)), &bindPayload); err != nil {
			t.Fatalf("json.Unmarshal(bind error) error = %v stderr=%q", err, stderr)
		}
		if bindPayload.Code != "shortcut_conflict" || bindPayload.Details["owner"] != "session.new" {
			t.Fatalf("bind error payload = %#v, want shortcut_conflict owner", bindPayload)
		}

		invokeClient := newClient()
		invokeClient.commands.Commands = []contract.CmdPaletteCommand{{
			ID:        "ext.notes.capture",
			Arguments: []cmdpalette.Argument{{Name: "title", Type: cmdpalette.ArgumentTypeText, Required: true}},
		}}
		invokeClient.invokeErr = &cmdPaletteAPIError{
			statusCode: http.StatusUnprocessableEntity,
			status:     "422 Unprocessable Entity",
			payload: contract.CmdPaletteError{
				Error: "invalid_arguments", Fields: map[string]string{"title": "required"},
			},
		}
		exitCode, _, stderr = executeRootCommandWithExit(
			t,
			newTestDeps(t, invokeClient),
			"cmd-palette", "invoke", "ext.notes.capture", "--workspace", "workspace-1", "-o", "json",
		)
		if exitCode != 2 {
			t.Fatalf("invoke JSON error exit = %d, want 2", exitCode)
		}
		var invokePayload contract.ErrorPayload
		if err := json.Unmarshal([]byte(strings.TrimSpace(stderr)), &invokePayload); err != nil {
			t.Fatalf("json.Unmarshal(invoke error) error = %v stderr=%q", err, stderr)
		}
		if invokePayload.Code != "invalid_arguments" || invokePayload.Details["title"] != "required" {
			t.Fatalf("invoke error payload = %#v, want invalid_arguments title", invokePayload)
		}
	})

	t.Run("Should reject an alias that contains surrounding whitespace", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		exitCode, _, stderr := executeRootCommandWithExit(
			t,
			newTestDeps(t, client),
			"cmd-palette", "alias", "set", "ext.notes.capture", " cap ",
			"--workspace", "workspace-1", "-o", "json",
		)
		if exitCode != 2 || client.bindingsUpdate.Aliases != nil {
			t.Fatalf(
				"whitespace alias = exit %d request %#v stderr %q, want exit 2 and no store",
				exitCode, client.bindingsUpdate, stderr,
			)
		}
		if !strings.Contains(stderr, "no whitespace") {
			t.Fatalf("whitespace alias stderr = %q, want no whitespace", stderr)
		}
	})

	t.Run("Should preserve the structured shortcut conflict and exit one", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.bindings.Config.Shortcuts = map[string]windowmanager.ShortcutBinding{}
		client.bindingsErr = &cmdPaletteMutationAPIError{
			statusCode: http.StatusConflict,
			payload: contract.SettingsWindowManagerMutationError{
				Error: "shortcut_conflict", Owner: "session.new", Chord: "meta+shift+KeyN",
			},
		}

		exitCode, _, stderr := executeRootCommandWithExit(
			t,
			newTestDeps(t, client),
			"cmd-palette", "bind", "ext.notes.capture", "meta+shift+KeyN", "--workspace", "workspace-1",
		)
		if exitCode != 1 || !strings.Contains(
			stderr,
			`shortcut conflict — meta+shift+KeyN is used by "session.new". Re-run with --overwrite to take it.`,
		) {
			t.Fatalf("bind conflict = exit %d stderr %q", exitCode, stderr)
		}
	})

	t.Run("Should set and clear aliases through the settings patch", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.bindings.Aliases = map[string]string{"session.new": "new"}

		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"cmd-palette", "alias", "set", "ext.notes.capture", "cap",
			"--workspace", "workspace-1", "-o", "json",
		)
		if err != nil {
			t.Fatalf("cmd-palette alias set error = %v", err)
		}
		var result cmdPaletteAliasMutationResult
		if err := json.Unmarshal([]byte(stdout), &result); err != nil {
			t.Fatalf("json.Unmarshal(alias output) error = %v", err)
		}
		if result.Status != "ok" || result.Alias != "cap" || client.bindingsUpdate.Aliases == nil ||
			(*client.bindingsUpdate.Aliases)["ext.notes.capture"] != "cap" ||
			(*client.bindingsUpdate.Aliases)["session.new"] != "new" {
			t.Fatalf("alias result/request = %#v / %#v", result, client.bindingsUpdate)
		}

		client.bindings.Aliases = map[string]string{"ext.notes.capture": "cap"}
		stdout, _, err = executeRootCommand(
			t,
			newTestDeps(t, client),
			"cmd-palette", "alias", "clear", "ext.notes.capture", "--workspace", "workspace-1",
		)
		if err != nil {
			t.Fatalf("cmd-palette alias clear error = %v", err)
		}
		if strings.TrimSpace(stdout) != `{"status":"ok"}` || client.bindingsUpdate.Aliases == nil ||
			len(*client.bindingsUpdate.Aliases) != 0 {
			t.Fatalf("alias clear output/request = %q / %#v", stdout, client.bindingsUpdate)
		}
	})

	t.Run("Should list binding truth and mutate pins", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.bindings = contract.SettingsWindowManagerResponse{
			EffectiveShortcuts: map[string]windowmanager.ShortcutBinding{
				"ext.notes.capture": {"alt+shift+KeyN"},
			},
			Aliases: map[string]string{"ext.notes.capture": "cap"},
			ExtensionDefaults: []contract.SettingsWindowManagerDefaultPayload{{
				CommandID: "ext.other.jump", Binding: windowmanager.ShortcutBinding{"meta+KeyJ"},
				Dormant: true, ConflictWith: "window.tab.jump.1",
			}},
		}
		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"cmd-palette", "bindings", "--workspace", "workspace-1", "-o", "json",
		)
		if err != nil {
			t.Fatalf("cmd-palette bindings error = %v", err)
		}
		var result cmdPaletteBindingsResult
		if err := json.Unmarshal([]byte(stdout), &result); err != nil {
			t.Fatalf("json.Unmarshal(bindings output) error = %v", err)
		}
		if result.Aliases["ext.notes.capture"] != "cap" || len(result.DormantDefaults) != 1 ||
			result.Conflicts == nil {
			t.Fatalf("bindings output = %#v, want aliases, dormant defaults, and empty conflicts", result)
		}

		stdout, _, err = executeRootCommand(
			t,
			newTestDeps(t, client),
			"cmd-palette", "pin", "session.new", "--workspace", "workspace-1",
		)
		if err != nil {
			t.Fatalf("cmd-palette pin error = %v", err)
		}
		if strings.TrimSpace(stdout) != `{"status":"ok","pinned":true}` ||
			client.pinCommand != "session.new" || !client.pinValue {
			t.Fatalf("pin output/request = %q / %q %t", stdout, client.pinCommand, client.pinValue)
		}
	})

	t.Run("Should stream every filtered command as one JSONL record [IT-001][E2E-022]", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.commands.Commands = make([]contract.CmdPaletteCommand, 0, 512)
		for index := range 512 {
			client.commands.Commands = append(client.commands.Commands, contract.CmdPaletteCommand{
				ID:     cmdpalette.CommandID(fmt.Sprintf("ext.notes.command.%03d", index)),
				Source: "ext.notes", Available: false,
			})
		}
		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"cmd-palette", "list", "--workspace", "workspace-1", "--source", "ext.notes",
			"--available=false", "-o", "jsonl",
		)
		if err != nil {
			t.Fatalf("cmd-palette list JSONL error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 512 {
			t.Fatalf("JSONL records = %d, want 512", len(lines))
		}
		for index, line := range lines {
			var command contract.CmdPaletteCommand
			if err := json.Unmarshal([]byte(line), &command); err != nil {
				t.Fatalf("json.Unmarshal(line %d) error = %v", index, err)
			}
			if command.Source != "ext.notes" || command.Available {
				t.Fatalf("line %d command = %#v", index, command)
			}
		}
	})

	t.Run("Should forward explicit and inferred references to workspace resolution [IT-032]", func(t *testing.T) {
		t.Parallel()
		client := newClient()
		client.DaemonClient = &stubClient{
			getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
				switch ref {
				case "acme", "/repo/acme/nested":
					return WorkspaceDetailRecord{Workspace: WorkspaceRecord{
						ID: "workspace-acme", Name: "acme", RootDir: "/repo/acme",
					}}, nil
				default:
					return WorkspaceDetailRecord{}, errors.New("workspace not found")
				}
			},
		}
		if _, _, err := executeRootCommand(
			t, newTestDeps(t, client), "cmd-palette", "list", "--workspace", "acme", "-o", "json",
		); err != nil {
			t.Fatalf("cmd-palette list --workspace acme error = %v", err)
		}
		if client.listWorkspace != "workspace-acme" {
			t.Fatalf("resolved workspace = %q, want workspace-acme", client.listWorkspace)
		}
		deps := newTestDeps(t, client)
		deps.getwd = func() (string, error) { return "/repo/acme/nested", nil }
		if _, _, err := executeRootCommand(t, deps, "cmd-palette", "list", "-o", "json"); err != nil {
			t.Fatalf("cmd-palette list from nested cwd error = %v", err)
		}
		if client.listWorkspace != "workspace-acme" {
			t.Fatalf("nested cwd resolved workspace = %q, want workspace-acme", client.listWorkspace)
		}
	})

	t.Run("Should preserve invocation results errors and exit codes [E2E-023]", func(t *testing.T) {
		t.Parallel()

		t.Run("Should return the inline tool result", func(t *testing.T) {
			t.Parallel()
			client := newClient()
			client.commands.Commands = []contract.CmdPaletteCommand{{
				ID:        "ext.notes.capture",
				Arguments: []cmdpalette.Argument{{Name: "title", Type: cmdpalette.ArgumentTypeText, Required: true}},
			}}
			client.invokeResult = contract.CmdPaletteInvokeResult{
				Status: cmdpalette.InvokeStatusOK, InvocationID: "inv_cli",
				Result: json.RawMessage(`{"note_id":"note-a"}`),
			}
			stdout, _, err := executeRootCommand(
				t,
				newTestDeps(t, client),
				"cmd-palette", "invoke", "ext.notes.capture", "--workspace", "workspace-1",
				"--arg", "title=Standup follow-ups", "-o", "json",
			)
			if err != nil {
				t.Fatalf("cmd-palette invoke error = %v", err)
			}
			var output cmdPaletteInvokeOutputRecord
			if err := json.Unmarshal([]byte(stdout), &output); err != nil {
				t.Fatalf("json.Unmarshal(output) error = %v", err)
			}
			var result map[string]string
			if err := json.Unmarshal(output.Result, &result); err != nil {
				t.Fatalf("json.Unmarshal(result) error = %v", err)
			}
			if output.Status != cmdpalette.InvokeStatusOK || output.InvocationID != "inv_cli" ||
				result["note_id"] != "note-a" ||
				client.invokeRequest.Args["title"] != "Standup follow-ups" {
				t.Fatalf("invoke output/request = %#v / %#v", output, client.invokeRequest)
			}
		})

		t.Run("Should render missing arguments with exit two", func(t *testing.T) {
			t.Parallel()
			client := newClient()
			client.commands.Commands = []contract.CmdPaletteCommand{{
				ID:        "ext.notes.capture",
				Arguments: []cmdpalette.Argument{{Name: "title", Type: cmdpalette.ArgumentTypeText, Required: true}},
			}}
			client.invokeErr = &cmdPaletteAPIError{
				statusCode: http.StatusUnprocessableEntity,
				status:     "422 Unprocessable Entity",
				payload: contract.CmdPaletteError{
					Error: "invalid_arguments", Fields: map[string]string{"title": "required"},
				},
			}
			exitCode, _, stderr := executeRootCommandWithExit(
				t,
				newTestDeps(t, client),
				"cmd-palette", "invoke", "ext.notes.capture", "--workspace", "workspace-1",
			)
			if exitCode != 2 || !strings.Contains(stderr, `invalid arguments — missing required "title"`) {
				t.Fatalf("missing argument = exit %d stderr %q", exitCode, stderr)
			}
		})

		t.Run("Should return exit one for unknown commands and missing shells", func(t *testing.T) {
			t.Parallel()
			unknownClient := newClient()
			exitCode, _, _ := executeRootCommandWithExit(
				t,
				newTestDeps(t, unknownClient),
				"cmd-palette", "invoke", "ext.notes.missing", "--workspace", "workspace-1",
			)
			if exitCode != 1 {
				t.Fatalf("unknown command exit = %d, want 1", exitCode)
			}

			shellClient := newClient()
			shellClient.commands.Commands = []contract.CmdPaletteCommand{{ID: "window.close"}}
			shellClient.invokeErr = &cmdPaletteAPIError{
				statusCode: http.StatusPreconditionFailed,
				status:     "412 Precondition Failed",
				payload: contract.CmdPaletteError{
					Error:   "no_attached_shell",
					Message: "command changes UI state and needs an open CompozyOS shell",
				},
			}
			exitCode, _, stderr := executeRootCommandWithExit(
				t,
				newTestDeps(t, shellClient),
				"cmd-palette", "invoke", "window.close", "--workspace", "workspace-1",
			)
			if exitCode != 1 || !strings.Contains(stderr, "no attached shell client") {
				t.Fatalf("missing shell = exit %d stderr %q", exitCode, stderr)
			}
		})
	})
}

func TestCmdPaletteInvokeError(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the transport error exit code", func(t *testing.T) {
		t.Parallel()
		err := errors.New("transport failed")
		commandErr, commandErrOK := errors.AsType[*commandExitError](cmdPaletteInvokeError(err))
		if !commandErrOK || commandErr.cliExitCode() != 1 {
			t.Fatal("transport invocation error must preserve exit code one")
		}
	})
}
