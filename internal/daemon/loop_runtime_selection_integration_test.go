//go:build integration && !windows

package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestLoopRuntimeSelectionIntegration(t *testing.T) {
	t.Parallel()
	environment := newLoopRuntimeIntegrationEnvironment(t)
	harness := environment.harness
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Second)
	defer cancel()

	definition := loopRuntimeMixedDefinition()
	createLoopViaHTTP(t, ctx, harness, definition)
	createLoopViaHTTP(t, ctx, harness, loopInputDefaultsDefinition())

	if !t.Run("Should separate static and effective validation without starting ACP", func(t *testing.T) {
		invalidDefinition := loopRuntimeMixedDefinition()
		invalidDefinition.Meta.Name = "runtime-static-invalid"
		invalidDefinition.Contract.RuntimeDefaults.Worker.Provider = "flarp"
		validatePath := loopRuntimeEndpoint(
			harness.WorkspaceID,
			"/loops/"+url.PathEscape(invalidDefinition.Meta.Name)+"/validate",
		)
		request := contract.ValidateLoopRequest{Definition: invalidDefinition}
		assertRuntimeValidationRequest(
			t,
			ctx,
			harness.HTTPClient,
			harness.HTTPURL(validatePath),
			request,
			contract.LoopRuntimeValidationItemPayload{Field: "provider", Value: "flarp", Reason: "unknown_provider"},
		)
		assertRuntimeValidationRequest(
			t,
			ctx,
			harness.UDSClient,
			harness.UDSURL(validatePath),
			request,
			contract.LoopRuntimeValidationItemPayload{Field: "provider", Value: "flarp", Reason: "unknown_provider"},
		)

		validPath := loopRuntimeEndpoint(
			harness.WorkspaceID,
			"/loops/"+url.PathEscape(definition.Meta.Name)+"/validate",
		)
		for _, transport := range []struct {
			name   string
			client *http.Client
			target string
		}{
			{name: "HTTP", client: harness.HTTPClient, target: harness.HTTPURL(validPath)},
			{name: "UDS", client: harness.UDSClient, target: harness.UDSURL(validPath)},
		} {
			var response contract.LoopValidationResponse
			status := loopRuntimeRawJSON(
				t, ctx, transport.client, transport.target, http.MethodPost,
				contract.ValidateLoopRequest{Definition: definition}, &response,
			)
			if status != http.StatusOK || !response.Valid || len(response.RuntimeValidation) != 0 {
				t.Fatalf("%s static valid response = status:%d payload:%#v", transport.name, status, response)
			}
		}

		runPath := loopRuntimeEndpoint(
			harness.WorkspaceID,
			"/loops/"+url.PathEscape(definition.Meta.Name)+"/run",
		)
		unknownProvider := contract.RunLoopRequest{ConfigOverrides: &contract.LoopConfig{
			RuntimeDefaults: &contract.LoopRuntimeDefaults{Worker: contract.LoopRuntimeSpec{Provider: "flarp"}},
		}}
		exactCursorModel := contract.RunLoopRequest{ConfigOverrides: &contract.LoopConfig{
			RuntimeDefaults: &contract.LoopRuntimeDefaults{Worker: contract.LoopRuntimeSpec{
				Provider: "cursor",
				Model:    "composer-2.5",
			}},
		}}
		arbitraryModel := contract.RunLoopRequest{ConfigOverrides: &contract.LoopConfig{
			RuntimeDefaults: &contract.LoopRuntimeDefaults{Worker: contract.LoopRuntimeSpec{
				Provider: acpmock.ProviderName,
				Model:    "vendor/model",
			}},
		}}
		for _, transport := range []struct {
			name   string
			client *http.Client
			base   string
		}{
			{name: "HTTP", client: harness.HTTPClient, base: harness.HTTPBaseURL},
			{name: "UDS", client: harness.UDSClient, base: harness.UDSBaseURL},
		} {
			assertRuntimeValidationRequest(
				t,
				ctx,
				transport.client,
				transport.base+runPath+"?dry=true",
				unknownProvider,
				contract.LoopRuntimeValidationItemPayload{
					Field: "provider", Value: "flarp", Reason: "unknown_provider",
				},
			)
			assertRuntimeValidationRequest(
				t,
				ctx,
				transport.client,
				transport.base+runPath,
				unknownProvider,
				contract.LoopRuntimeValidationItemPayload{
					Field: "provider", Value: "flarp", Reason: "unknown_provider",
				},
			)
			var cursorAccepted contract.RunLoopResponse
			status := loopRuntimeRawJSON(
				t,
				ctx,
				transport.client,
				transport.base+runPath+"?dry=true",
				http.MethodPost,
				exactCursorModel,
				&cursorAccepted,
			)
			if status != http.StatusOK || cursorAccepted.DryRun == nil {
				t.Fatalf(
					"%s exact Cursor model response = status:%d payload:%#v",
					transport.name,
					status,
					cursorAccepted,
				)
			}
			cursorWorker := cursorAccepted.DryRun.EffectiveConfig.RuntimeDefaults.Worker
			if cursorWorker.Provider != "cursor" || cursorWorker.Model != "composer-2.5" {
				t.Fatalf(
					"%s exact Cursor effective worker = %#v, want cursor/composer-2.5",
					transport.name,
					cursorWorker,
				)
			}

			var accepted contract.RunLoopResponse
			status = loopRuntimeRawJSON(
				t,
				ctx,
				transport.client,
				transport.base+runPath+"?dry=true",
				http.MethodPost,
				arbitraryModel,
				&accepted,
			)
			if status != http.StatusOK || accepted.DryRun == nil {
				t.Fatalf(
					"%s arbitrary model response = status:%d payload:%#v",
					transport.name,
					status,
					accepted,
				)
			}
		}
		var cursorCLI contract.RunLoopResponse
		if err := harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&cursorCLI,
			"loop", "run",
			"--workspace", harness.WorkspaceRoot,
			"--name", definition.Meta.Name,
			"--runtime", "worker=cursor/composer-2.5",
			"--dry-run",
			"-o", "json",
		); err != nil {
			t.Fatalf("CLI exact Cursor dry-run error = %v", err)
		}
		if cursorCLI.DryRun == nil {
			t.Fatalf("CLI exact Cursor dry-run = %#v, want plan", cursorCLI)
		}
		cursorWorker := cursorCLI.DryRun.EffectiveConfig.RuntimeDefaults.Worker
		if cursorWorker.Provider != "cursor" || cursorWorker.Model != "composer-2.5" {
			t.Fatalf(
				"CLI exact Cursor effective worker = %#v, want cursor/composer-2.5",
				cursorWorker,
			)
		}

		assertLoopRuntimeRunCount(t, ctx, harness, 0)
		assertLoopRuntimeNoDiagnostics(t, environment)
	}) {
		return
	}

	if !t.Run("Should echo identical slash-safe runtime layers through CLI HTTP and UDS dry runs", func(t *testing.T) {
		var cliResponse contract.RunLoopResponse
		if err := harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&cliResponse,
			"loop", "run",
			"--workspace", harness.WorkspaceRoot,
			"--name", loopRuntimeSelectionName,
			"--runtime", "worker=acpmock/vendor/model@high",
			"--runtime", "type=frontend:codex/frontend-model@high",
			"--dry-run",
			"-o", "json",
		); err != nil {
			t.Fatalf("CLI loop run dry-run error = %v", err)
		}

		path := loopRuntimeEndpoint(
			harness.WorkspaceID,
			"/loops/"+url.PathEscape(loopRuntimeSelectionName)+"/run?dry=true",
		)
		request := contract.RunLoopRequest{ConfigOverrides: loopRuntimeDryRunOverrides()}
		var httpResponse contract.RunLoopResponse
		if err := harness.HTTPJSON(ctx, http.MethodPost, path, request, &httpResponse); err != nil {
			t.Fatalf("HTTP loop run dry-run error = %v", err)
		}
		var udsResponse contract.RunLoopResponse
		if err := harness.UDSJSON(ctx, http.MethodPost, path, request, &udsResponse); err != nil {
			t.Fatalf("UDS loop run dry-run error = %v", err)
		}
		if cliResponse.DryRun == nil || httpResponse.DryRun == nil || udsResponse.DryRun == nil {
			t.Fatalf("dry-run responses = CLI:%#v HTTP:%#v UDS:%#v", cliResponse, httpResponse, udsResponse)
		}
		loopRuntimeAssertJSONEqual(
			t, "HTTP dry-run effective config", httpResponse.DryRun.EffectiveConfig, cliResponse.DryRun.EffectiveConfig,
		)
		loopRuntimeAssertJSONEqual(
			t, "UDS dry-run effective config", udsResponse.DryRun.EffectiveConfig, cliResponse.DryRun.EffectiveConfig,
		)
		loopRuntimeAssertJSONEqual(
			t, "HTTP dry-run materialized contract",
			httpResponse.DryRun.MaterializedContract,
			cliResponse.DryRun.MaterializedContract,
		)
		loopRuntimeAssertJSONEqual(
			t, "UDS dry-run materialized contract",
			udsResponse.DryRun.MaterializedContract,
			cliResponse.DryRun.MaterializedContract,
		)
		if got := cliResponse.DryRun.EffectiveConfig.RuntimeDefaults.Worker.Model; got != "vendor/model" {
			t.Fatalf("slash-safe worker model = %q, want vendor/model", got)
		}
		assertLoopRuntimeRunCount(t, ctx, harness, 0)
		assertLoopRuntimeNoDiagnostics(t, environment)
	}) {
		return
	}

	if !t.Run("Should resolve scoped input defaults identically through CLI HTTP and UDS", func(t *testing.T) {
		inputDefaultsPath := loopRuntimeEndpoint(
			harness.WorkspaceID,
			"/loops/"+url.PathEscape(loopInputDefaultsName)+"/input-defaults/auto_commit",
		)
		if err := harness.HTTPJSON(
			ctx,
			http.MethodPut,
			inputDefaultsPath,
			contract.PutLoopInputDefaultRequest{
				Scope: contract.LoopInputDefaultsScopeUser,
				Value: false,
			},
			new(contract.LoopInputDefaultResponse),
		); err != nil {
			t.Fatalf("HTTP set global Loop input default error = %v", err)
		}
		if err := harness.UDSJSON(
			ctx,
			http.MethodPut,
			inputDefaultsPath,
			contract.PutLoopInputDefaultRequest{
				Scope: contract.LoopInputDefaultsScopeWorkspace,
				Value: true,
			},
			new(contract.LoopInputDefaultResponse),
		); err != nil {
			t.Fatalf("UDS set workspace Loop input default error = %v", err)
		}

		var cliResponse contract.RunLoopResponse
		if err := harness.CLI.RunJSONInDir(
			ctx,
			harness.WorkspaceRoot,
			&cliResponse,
			"loop", "run",
			"--workspace", harness.WorkspaceRoot,
			"--name", loopInputDefaultsName,
			"--input", "task_name=task_09",
			"--dry-run",
			"-o", "json",
		); err != nil {
			t.Fatalf("CLI Loop input-default dry-run error = %v", err)
		}

		runPath := loopRuntimeEndpoint(
			harness.WorkspaceID,
			"/loops/"+url.PathEscape(loopInputDefaultsName)+"/run?dry=true",
		)
		request := contract.RunLoopRequest{Inputs: map[string]any{"task_name": "task_09"}}
		var httpResponse contract.RunLoopResponse
		if err := harness.HTTPJSON(ctx, http.MethodPost, runPath, request, &httpResponse); err != nil {
			t.Fatalf("HTTP Loop input-default dry-run error = %v", err)
		}
		var udsResponse contract.RunLoopResponse
		if err := harness.UDSJSON(ctx, http.MethodPost, runPath, request, &udsResponse); err != nil {
			t.Fatalf("UDS Loop input-default dry-run error = %v", err)
		}
		for _, response := range []struct {
			name string
			body contract.RunLoopResponse
		}{
			{name: "CLI", body: cliResponse},
			{name: "HTTP", body: httpResponse},
			{name: "UDS", body: udsResponse},
		} {
			if response.body.DryRun == nil {
				t.Fatalf("%s Loop input-default dry-run = %#v, want plan", response.name, response.body)
			}
			plan := response.body.DryRun
			if plan.ResolvedInputs["task_name"] != "task_09" ||
				plan.InputOrigins["task_name"] != contract.LoopInputOriginRun {
				t.Fatalf(
					"%s task_name = %#v/%q, want task_09/run",
					response.name,
					plan.ResolvedInputs,
					plan.InputOrigins["task_name"],
				)
			}
			if plan.ResolvedInputs["auto_commit"] != true ||
				plan.InputOrigins["auto_commit"] != contract.LoopInputOriginWorkspace {
				t.Fatalf(
					"%s auto_commit = %#v/%q, want true/workspace",
					response.name,
					plan.ResolvedInputs,
					plan.InputOrigins["auto_commit"],
				)
			}
			if plan.ResolvedInputs["reviewer"] != "definition-reviewer" ||
				plan.InputOrigins["reviewer"] != contract.LoopInputOriginDefinition {
				t.Fatalf(
					"%s reviewer = %#v/%q, want definition origin",
					response.name,
					plan.ResolvedInputs,
					plan.InputOrigins["reviewer"],
				)
			}
			if response.body.WebURL != "" {
				t.Fatalf("%s dry-run web_url = %q, want omitted", response.name, response.body.WebURL)
			}
		}
		loopRuntimeAssertJSONEqual(t, "HTTP input-default plan", httpResponse.DryRun, cliResponse.DryRun)
		loopRuntimeAssertJSONEqual(t, "UDS input-default plan", udsResponse.DryRun, cliResponse.DryRun)

		var foreignWorkspace contract.WorkspaceResponse
		if err := harness.UDSJSON(
			ctx,
			http.MethodPost,
			"/api/workspaces/resolve",
			contract.ResolveWorkspaceRequest{Path: t.TempDir()},
			&foreignWorkspace,
		); err != nil {
			t.Fatalf("UDS resolve foreign input-default workspace error = %v", err)
		}
		foreignDefinition := loopInputDefaultsDefinition()
		var foreignCreated contract.LoopResponse
		if err := harness.HTTPJSON(
			ctx,
			http.MethodPost,
			loopRuntimeEndpoint(foreignWorkspace.Workspace.ID, "/loops"),
			contract.CreateLoopRequest{Definition: &foreignDefinition},
			&foreignCreated,
		); err != nil {
			t.Fatalf("HTTP create foreign input-default Loop error = %v", err)
		}
		foreignRunPath := loopRuntimeEndpoint(
			foreignWorkspace.Workspace.ID,
			"/loops/"+url.PathEscape(loopInputDefaultsName)+"/run?dry=true",
		)
		var foreignResponse contract.RunLoopResponse
		if err := harness.HTTPJSON(ctx, http.MethodPost, foreignRunPath, request, &foreignResponse); err != nil {
			t.Fatalf("HTTP foreign input-default dry-run error = %v", err)
		}
		if foreignResponse.DryRun == nil || foreignResponse.DryRun.ResolvedInputs["auto_commit"] != false ||
			foreignResponse.DryRun.InputOrigins["auto_commit"] != contract.LoopInputOriginGlobal {
			t.Fatalf("foreign auto_commit = %#v, want false/global without workspace leak", foreignResponse)
		}

		overrideRequest := contract.RunLoopRequest{Inputs: map[string]any{
			"task_name":   "task_09",
			"auto_commit": false,
		}}
		var override contract.RunLoopResponse
		if err := harness.HTTPJSON(ctx, http.MethodPost, runPath, overrideRequest, &override); err != nil {
			t.Fatalf("HTTP explicit Loop input override dry-run error = %v", err)
		}
		if override.DryRun == nil || override.DryRun.ResolvedInputs["auto_commit"] != false ||
			override.DryRun.InputOrigins["auto_commit"] != contract.LoopInputOriginRun {
			t.Fatalf("explicit Loop input override = %#v, want false/run", override)
		}

		assertInputDefaultFailure := func(
			name string,
			client *http.Client,
			target string,
			failedRequest contract.RunLoopRequest,
			wantKey string,
		) {
			t.Helper()
			var validation contract.LoopValidationResponse
			status := loopRuntimeRawJSON(
				t, ctx, client, target, http.MethodPost, failedRequest, &validation,
			)
			if status != http.StatusUnprocessableEntity || validation.InputValidation == nil {
				t.Fatalf("%s input-default failure = status:%d payload:%#v", name, status, validation)
			}
			if validation.InputValidation.Loop != loopInputDefaultsName ||
				validation.InputValidation.Field != wantKey ||
				validation.InputValidation.Reason != string(looppkg.InputValidationReasonUnknownInput) {
				t.Fatalf("%s input-default item = %#v", name, validation.InputValidation)
			}
		}
		for _, transport := range []struct {
			name   string
			client *http.Client
			base   string
		}{
			{name: "HTTP", client: harness.HTTPClient, base: harness.HTTPBaseURL},
			{name: "UDS", client: harness.UDSClient, base: harness.UDSBaseURL},
		} {
			assertInputDefaultFailure(
				transport.name+" run unknown",
				transport.client,
				transport.base+runPath,
				contract.RunLoopRequest{Inputs: map[string]any{"task_name": "task_09", "unknown_run": true}},
				"unknown_run",
			)
		}

		unknownConfigPath := loopRuntimeEndpoint(
			harness.WorkspaceID,
			"/loops/"+url.PathEscape(loopInputDefaultsName)+"/input-defaults/unknown_configured",
		)
		for _, transport := range []struct {
			name   string
			client *http.Client
			base   string
		}{
			{name: "HTTP", client: harness.HTTPClient, base: harness.HTTPBaseURL},
			{name: "UDS", client: harness.UDSClient, base: harness.UDSBaseURL},
		} {
			var validation contract.LoopValidationResponse
			status := loopRuntimeRawJSON(
				t,
				ctx,
				transport.client,
				transport.base+unknownConfigPath,
				http.MethodPut,
				contract.PutLoopInputDefaultRequest{
					Scope: contract.LoopInputDefaultsScopeWorkspace,
					Value: true,
				},
				&validation,
			)
			if status != http.StatusUnprocessableEntity || validation.InputValidation == nil ||
				validation.InputValidation.Loop != loopInputDefaultsName ||
				validation.InputValidation.Field != "unknown_configured" ||
				validation.InputValidation.Origin != string(contract.LoopInputOriginWorkspace) ||
				validation.InputValidation.Reason != string(looppkg.InputValidationReasonUnknownInput) {
				t.Fatalf(
					"%s configured unknown input = status:%d payload:%#v",
					transport.name,
					status,
					validation,
				)
			}
		}
		var absent contract.LoopInputDefaultResponse
		if err := harness.UDSJSON(
			ctx,
			http.MethodGet,
			unknownConfigPath+"?scope=workspace",
			nil,
			&absent,
		); err != nil {
			t.Fatalf("UDS read rejected Loop input default error = %v", err)
		}
		if absent.Present {
			t.Fatalf("rejected Loop input default = %#v, want absent", absent)
		}
		assertLoopRuntimeRunCount(t, ctx, harness, 0)
	}) {
		return
	}

	var mixedRun contract.LoopRunPayload
	var mixedDetail contract.LoopRunResponse
	if !t.Run("Should apply mixed runtime sources to distinct ACP sessions and persist provenance", func(t *testing.T) {
		path := loopRuntimeEndpoint(
			harness.WorkspaceID,
			"/loops/"+url.PathEscape(loopRuntimeSelectionName)+"/run",
		)
		var started contract.RunLoopResponse
		if err := harness.HTTPJSON(
			ctx,
			http.MethodPost,
			path,
			contract.RunLoopRequest{ConfigOverrides: loopRuntimeRunOverrides()},
			&started,
		); err != nil {
			t.Fatalf("HTTP start mixed runtime loop error = %v", err)
		}
		if started.Run == nil {
			t.Fatalf("mixed runtime response = %#v, want run", started)
		}
		mixedRun = *started.Run
		waitForLoopRunStatus(t, ctx, harness, mixedRun.ID, contract.LoopRunStatusDone)
		statusPath := loopRuntimeEndpoint(
			harness.WorkspaceID,
			"/loop-runs/"+url.PathEscape(mixedRun.ID),
		)
		if err := harness.HTTPJSON(ctx, http.MethodGet, statusPath, nil, &mixedDetail); err != nil {
			t.Fatalf("HTTP get mixed runtime loop error = %v", err)
		}
		assertMixedRuntimeOutputs(t, mixedDetail)
		assertMixedRuntimeDiagnostics(t, environment)
	}) {
		return
	}

	if !t.Run("Should print a resolvable random-port run URL as the final CLI line", func(t *testing.T) {
		stdout, stderr, err := harness.CLI.RunInDir(
			ctx,
			harness.WorkspaceRoot,
			"loop", "run",
			"--workspace", harness.WorkspaceRoot,
			"--name", loopInputDefaultsName,
			"--input", "task_name=task_09",
		)
		if err != nil {
			t.Fatalf("CLI start Loop error = %v; stderr=%s", err, strings.TrimSpace(stderr))
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) < 2 {
			t.Fatalf("CLI Loop output = %q, want summary and final URL", stdout)
		}
		webURL := strings.TrimSpace(lines[len(lines)-1])
		parsed, err := url.Parse(webURL)
		if err != nil {
			t.Fatalf("parse CLI Loop URL %q error = %v", webURL, err)
		}
		if got := parsed.Scheme + "://" + parsed.Host; got != harness.HTTPBaseURL {
			t.Fatalf("CLI Loop URL base = %q, want random-port daemon %q", got, harness.HTTPBaseURL)
		}
		runID, err := url.PathUnescape(strings.TrimPrefix(parsed.EscapedPath(), "/loop-runs/"))
		if err != nil {
			t.Fatalf("unescape CLI Loop run ID error = %v", err)
		}
		if runID == "" || parsed.Path != fmt.Sprintf(contract.LoopRunWebRoute, runID) {
			t.Fatalf("CLI Loop URL path = %q, want pinned route for run %q", parsed.Path, runID)
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, webURL, nil)
		if err != nil {
			t.Fatalf("create CLI Loop URL request error = %v", err)
		}
		response, err := harness.HTTPClient.Do(request)
		if err != nil {
			t.Fatalf("resolve CLI Loop URL error = %v", err)
		}
		defer func() {
			if closeErr := response.Body.Close(); closeErr != nil {
				t.Errorf("CLI Loop response body Close() error = %v", closeErr)
			}
		}()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("CLI Loop URL status = %d, want %d", response.StatusCode, http.StatusOK)
		}
		waitForLoopRunStatus(t, ctx, harness, runID, contract.LoopRunStatusDone)
	}) {
		return
	}

	if !t.Run("Should block a missing bound secret before an ACP process starts", func(t *testing.T) {
		definition := loopRuntimeSingleAgentDefinition("runtime-bound-secret-integration", "securemock")
		createLoopViaHTTP(t, ctx, harness, definition)
		run := runLoopViaHTTP(t, ctx, harness, definition.Meta.Name)
		path := loopRuntimeEndpoint(
			harness.WorkspaceID,
			"/loop-runs/"+url.PathEscape(run.ID),
		)
		var detail contract.LoopRunResponse
		waitForRuntimeCondition(t, "missing bound secret blocks the run", 20*time.Second, func() bool {
			if err := harness.HTTPJSON(ctx, http.MethodGet, path, nil, &detail); err != nil {
				return false
			}
			return detail.Run.Status == contract.LoopRunStatusBlocked
		})
		if len(detail.Generations) != 1 || len(detail.Generations[0].Outputs) != 1 {
			t.Fatalf("blocked run generations = %#v, want one failed credential attempt", detail.Generations)
		}
		output := detail.Generations[0].Outputs[0]
		if output.FailureClass != "target_unavailable" ||
			!strings.Contains(output.OutputRef, `"code":"credential_missing"`) {
			t.Fatalf("missing credential output = %#v, want classified credential failure", output)
		}
		if records := loopRuntimeDiagnostics(t, environment.secureDiagnostics); len(records) != 0 {
			t.Fatalf("secure provider diagnostics = %#v, want no ACP process", records)
		}
	}) {
		return
	}

	if !t.Run("Should apply the criterion runtime model to the real judge session", func(t *testing.T) {
		definition := loopRuntimeJudgeDefinition()
		createLoopViaHTTP(t, ctx, harness, definition)
		run := runLoopViaHTTP(t, ctx, harness, definition.Meta.Name)
		waitForLoopRunStatus(t, ctx, harness, run.ID, contract.LoopRunStatusDone)
		records := loopRuntimeDiagnostics(t, environment.judgeDiagnostics)
		judgeSession := loopRuntimeSessionForOption(t, records, "model", "criterion-judge")
		loopRuntimeRequireSessionOption(t, records, judgeSession, "speed", "fast")
		if len(acpmock.PromptDiagnostics(acpmock.DiagnosticsForCompozySession(records, judgeSession))) != 1 {
			t.Fatalf("judge session diagnostics = %#v, want one real prompt", records)
		}
	}) {
		return
	}

	if !t.Run("Should select matrix and exact-ID runtime rules", func(t *testing.T) {
		testLoopRuntimeSelectionMatrixIntegration(t, harness)
	}) {
		return
	}

	t.Run("Should preserve one workspace runtime projection across restart and every read surface", func(t *testing.T) {
		originalWorkspaceID := harness.WorkspaceID
		stopCtx, stopCancel := context.WithTimeout(t.Context(), 10*time.Second)
		if err := harness.Stop(stopCtx); err != nil {
			stopCancel()
			t.Fatalf("Stop runtime harness error = %v", err)
		}
		stopCancel()

		restarted := e2etest.StartRuntimeHarness(t, &environment.options)
		if restarted.WorkspaceID != originalWorkspaceID {
			t.Fatalf("restarted workspace ID = %q, want %q", restarted.WorkspaceID, originalWorkspaceID)
		}
		statusPath := loopRuntimeEndpoint(
			originalWorkspaceID,
			"/loop-runs/"+url.PathEscape(mixedRun.ID),
		)
		var httpStatus contract.LoopRunResponse
		if err := restarted.HTTPJSON(ctx, http.MethodGet, statusPath, nil, &httpStatus); err != nil {
			t.Fatalf("HTTP status after restart error = %v", err)
		}
		var udsStatus contract.LoopRunResponse
		if err := restarted.UDSJSON(ctx, http.MethodGet, statusPath, nil, &udsStatus); err != nil {
			t.Fatalf("UDS status after restart error = %v", err)
		}
		var cliStatus contract.LoopRunResponse
		if err := restarted.CLI.RunJSONInDir(
			ctx,
			restarted.WorkspaceRoot,
			&cliStatus,
			"loop", "status",
			"--workspace", originalWorkspaceID,
			"--run-id", mixedRun.ID,
			"-o", "json",
		); err != nil {
			t.Fatalf("CLI status after restart error = %v", err)
		}
		loopRuntimeAssertJSONEqual(t, "HTTP generations after restart", httpStatus.Generations, mixedDetail.Generations)
		loopRuntimeAssertJSONEqual(t, "UDS generations after restart", udsStatus.Generations, mixedDetail.Generations)
		loopRuntimeAssertJSONEqual(t, "CLI generations after restart", cliStatus.Generations, mixedDetail.Generations)

		nativeStatus := invokeLoopRuntimeNativeStatus(t, ctx, restarted, originalWorkspaceID, mixedRun.ID)
		loopRuntimeAssertJSONEqual(
			t, "native generations after restart", nativeStatus.Generations, mixedDetail.Generations,
		)
		assertLoopRuntimeSSEProjection(t, ctx, restarted, originalWorkspaceID, mixedRun.ID, mixedDetail)

		foreignWorkspace, err := restarted.ResolveWorkspace(ctx, t.TempDir())
		if err != nil {
			t.Fatalf("ResolveWorkspace(foreign) error = %v", err)
		}
		assertLoopRuntimeForeignIsolation(t, ctx, restarted, foreignWorkspace.ID, mixedRun.ID)
	})
}

func testLoopRuntimeSelectionMatrixIntegration(t *testing.T, harness *e2etest.RuntimeHarness) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Second)
	defer cancel()

	definition := loopRuntimeMixedDefinition()
	definition.Meta.Name = "runtime-selection-matrix-integration"
	definition.Contract.RuntimeRules = nil
	definition.Graph.Nodes[0].Params["map"] = map[string]any{
		"tasks": map[string]any{"value": []any{
			map[string]any{
				"id": "task_frontend_high", "path": ".compozy/tasks/runtime/task_frontend_high.md",
				"title": "Frontend high runtime task", "type": "frontend", "complexity": "high",
				"body": "Frontend high fixture",
			},
			map[string]any{
				"id": "task_frontend_low", "path": ".compozy/tasks/runtime/task_frontend_low.md",
				"title": "Frontend low runtime task", "type": "frontend", "complexity": "low",
				"body": "Frontend low fixture",
			},
			map[string]any{
				"id": "task_backend_high", "path": ".compozy/tasks/runtime/task_backend_high.md",
				"title": "Backend high runtime task", "type": "backend", "complexity": "high",
				"body": "Backend high fixture",
			},
			map[string]any{
				"id": "task_frontend_high_exact", "path": ".compozy/tasks/runtime/task_frontend_high_exact.md",
				"title": "Exact frontend high runtime task", "type": "frontend", "complexity": "high",
				"body": "Exact frontend high fixture",
			},
		}},
	}
	definition.Graph.Nodes[1].MaxFanOut = 4
	createLoopViaHTTP(t, ctx, harness, definition)

	path := loopRuntimeEndpoint(
		harness.WorkspaceID,
		"/loops/"+url.PathEscape(definition.Meta.Name)+"/run",
	)
	var started contract.RunLoopResponse
	if err := harness.HTTPJSON(
		ctx,
		http.MethodPost,
		path,
		contract.RunLoopRequest{ConfigOverrides: &contract.LoopConfig{RuntimeRules: []contract.LoopRuntimeRule{
			{
				Match: contract.LoopRuntimeMatch{Complexity: "high"},
				Runtime: contract.LoopRuntimeSpec{
					Provider: acpmock.ProviderName, Model: "docs-model", Reasoning: "high", Speed: contract.SpeedFast,
				},
			},
			{
				Match: contract.LoopRuntimeMatch{Type: "frontend"},
				Runtime: contract.LoopRuntimeSpec{
					Provider: acpmock.ProviderName, Model: "base-model", Reasoning: "low", Speed: contract.SpeedFast,
				},
			},
			{
				Match: contract.LoopRuntimeMatch{Type: "frontend", Complexity: "high"},
				Runtime: contract.LoopRuntimeSpec{
					Provider: "codex", Model: "frontend-model", Reasoning: "high", Speed: contract.SpeedNormal,
				},
			},
			{
				Match: contract.LoopRuntimeMatch{ID: "task_frontend_high_exact"},
				Runtime: contract.LoopRuntimeSpec{
					Provider: acpmock.ProviderName, Model: "vendor/model", Reasoning: "low", Speed: contract.SpeedFast,
				},
			},
		}}},
		&started,
	); err != nil {
		t.Fatalf("HTTP start matrix runtime loop error = %v", err)
	}
	if started.Run == nil {
		t.Fatalf("matrix runtime response = %#v, want run", started)
	}
	waitForLoopRunStatus(t, ctx, harness, started.Run.ID, contract.LoopRunStatusDone)

	statusPath := loopRuntimeEndpoint(
		harness.WorkspaceID,
		"/loop-runs/"+url.PathEscape(started.Run.ID),
	)
	var detail contract.LoopRunResponse
	if err := harness.HTTPJSON(ctx, http.MethodGet, statusPath, nil, &detail); err != nil {
		t.Fatalf("HTTP get matrix runtime loop error = %v", err)
	}
	assertMatrixRuntimeOutputs(t, detail)
}

// assertMatrixRuntimeOutputs verifies that conjunctive rules preserve each matrix item's applied runtime.
func assertMatrixRuntimeOutputs(t testing.TB, detail contract.LoopRunResponse) {
	t.Helper()
	outputs := loopRuntimeResolvedOutputs(detail)
	if len(outputs) != 4 {
		t.Fatalf("matrix resolved runtime outputs = %#v, want four", outputs)
	}
	codex := matrixResolvedRuntime("codex", "frontend-model", "high", contract.SpeedNormal)
	codex.ACPOptions = []contract.AgentACPOptionSelection{{ID: "mode", ValueID: "agent-full-access"}}
	codex.Source.ACPOptions = map[string]string{"mode": "agent"}
	want := []contract.LoopResolvedRuntime{
		codex,
		matrixResolvedRuntime(acpmock.ProviderName, "base-model", "low", contract.SpeedFast),
		matrixResolvedRuntime(acpmock.ProviderName, "docs-model", "high", contract.SpeedFast),
		matrixResolvedRuntime(acpmock.ProviderName, "vendor/model", "low", contract.SpeedFast),
	}
	for index := range want {
		if outputs[index].ResolvedRuntime == nil {
			t.Fatalf("matrix outputs[%d] runtime = nil", index)
		}
		loopRuntimeAssertJSONEqual(t, "matrix runtime output", *outputs[index].ResolvedRuntime, want[index])
	}
}

func matrixResolvedRuntime(
	provider string,
	model string,
	reasoning string,
	speed contract.Speed,
) contract.LoopResolvedRuntime {
	return contract.LoopResolvedRuntime{
		Provider: provider, Model: model, Reasoning: reasoning, Speed: speed,
		SpeedResolution: &contract.SpeedResolution{
			Requested: speed, Status: contract.SpeedResolutionApplied,
		},
		Source: contract.LoopRuntimeProvenance{
			Provider: "run", Model: "run", Reasoning: "run", Speed: "run",
		},
	}
}

func loopRuntimeValidationBody(
	t testing.TB,
	ctx context.Context,
	client *http.Client,
	target string,
	body any,
) contract.LoopValidationResponse {
	t.Helper()
	var response contract.LoopValidationResponse
	status := loopRuntimeRawJSON(t, ctx, client, target, http.MethodPost, body, &response)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf(
			"runtime validation status = %d, want %d; payload=%#v",
			status,
			http.StatusUnprocessableEntity,
			response,
		)
	}
	return response
}

func assertRuntimeValidationRequest(
	t testing.TB,
	ctx context.Context,
	client *http.Client,
	target string,
	body any,
	want contract.LoopRuntimeValidationItemPayload,
) {
	t.Helper()
	response := loopRuntimeValidationBody(t, ctx, client, target, body)
	assertRuntimeValidationResponse(t, http.StatusUnprocessableEntity, response, want)
}

func assertRuntimeValidationResponse(
	t testing.TB,
	status int,
	response contract.LoopValidationResponse,
	want contract.LoopRuntimeValidationItemPayload,
) {
	t.Helper()
	if status != http.StatusUnprocessableEntity || response.Valid || len(response.RuntimeValidation) != 1 {
		t.Fatalf("runtime validation response = status:%d payload:%#v", status, response)
	}
	got := response.RuntimeValidation[0]
	if got.TaskID != want.TaskID || got.Field != want.Field || got.Value != want.Value || got.Reason != want.Reason {
		t.Fatalf("runtime validation item = %#v, want %#v", got, want)
	}
}

func assertLoopRuntimeRunCount(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	want int,
) {
	t.Helper()
	path := loopRuntimeEndpoint(harness.WorkspaceID, "/loop-runs")
	var response contract.LoopRunsResponse
	if err := harness.HTTPJSON(ctx, http.MethodGet, path, nil, &response); err != nil {
		t.Fatalf("HTTP list loop runs error = %v", err)
	}
	if len(response.Runs) != want {
		t.Fatalf("loop run count = %d, want %d: %#v", len(response.Runs), want, response.Runs)
	}
}

func assertLoopRuntimeNoDiagnostics(t testing.TB, environment loopRuntimeIntegrationEnvironment) {
	t.Helper()
	for name, path := range map[string]string{
		"worker": environment.workerDiagnostics,
		"judge":  environment.judgeDiagnostics,
		"codex":  environment.codexDiagnostics,
		"secure": environment.secureDiagnostics,
	} {
		if records := loopRuntimeDiagnostics(t, path); len(records) != 0 {
			t.Fatalf("%s diagnostics = %#v, want no ACP process", name, records)
		}
	}
}

// assertMixedRuntimeOutputs verifies per-item precedence and binder observations in a mixed batch.
func assertMixedRuntimeOutputs(t testing.TB, detail contract.LoopRunResponse) {
	t.Helper()
	outputs := loopRuntimeResolvedOutputs(detail)
	if len(outputs) != 3 {
		t.Fatalf("resolved runtime outputs = %#v, want three", outputs)
	}
	want := []contract.LoopResolvedRuntime{
		{
			Provider: "codex", Model: "frontend-model", Reasoning: "high", Speed: contract.SpeedNormal,
			ACPOptions: []contract.AgentACPOptionSelection{{ID: "mode", ValueID: "agent-full-access"}},
			SpeedResolution: &contract.SpeedResolution{
				Requested: contract.SpeedNormal, Status: contract.SpeedResolutionApplied,
			},
			Source: contract.LoopRuntimeProvenance{
				Provider: "run", Model: "run", Reasoning: "run", Speed: "run",
				ACPOptions: map[string]string{"mode": "agent"},
			},
		},
		{
			Provider: acpmock.ProviderName, Model: "docs-model", Reasoning: "high", Speed: contract.SpeedFast,
			SpeedResolution: &contract.SpeedResolution{
				Requested: contract.SpeedFast, Status: contract.SpeedResolutionApplied,
			},
			Source: contract.LoopRuntimeProvenance{
				Provider: "default", Model: "frontmatter", Reasoning: "config", Speed: "config",
			},
		},
		{
			Provider: acpmock.ProviderName, Model: "node-model", Reasoning: "low", Speed: contract.SpeedNormal,
			SpeedResolution: &contract.SpeedResolution{
				Requested: contract.SpeedNormal, Status: contract.SpeedResolutionApplied,
			},
			Source: contract.LoopRuntimeProvenance{
				Provider: "default", Model: "node", Reasoning: "default", Speed: "node",
			},
		},
	}
	for index := range want {
		if outputs[index].ResolvedRuntime == nil {
			t.Fatalf("outputs[%d] runtime = nil", index)
		}
		loopRuntimeAssertJSONEqual(t, "mixed runtime output", *outputs[index].ResolvedRuntime, want[index])
	}
}

func assertMixedRuntimeDiagnostics(t testing.TB, environment loopRuntimeIntegrationEnvironment) {
	t.Helper()
	codexRecords := loopRuntimeDiagnostics(t, environment.codexDiagnostics)
	codexSession := loopRuntimeSessionForOption(t, codexRecords, "model", "frontend-model")
	loopRuntimeRequireSessionOption(t, codexRecords, codexSession, "reasoning_effort", "high")

	workerRecords := loopRuntimeDiagnostics(t, environment.workerDiagnostics)
	docsSession := loopRuntimeSessionForOption(t, workerRecords, "model", "docs-model")
	loopRuntimeRequireSessionOption(t, workerRecords, docsSession, "reasoning_effort", "high")
	loopRuntimeRequireSessionOption(t, workerRecords, docsSession, "speed", "fast")
	nodeSession := loopRuntimeSessionForOption(t, workerRecords, "model", "node-model")
	if codexSession == docsSession || codexSession == nodeSession || docsSession == nodeSession {
		t.Fatalf(
			"runtime sessions = codex:%q docs:%q node:%q, want isolated session identities",
			codexSession,
			docsSession,
			nodeSession,
		)
	}
	if got := len(acpmock.PromptDiagnostics(codexRecords)); got != 1 {
		t.Fatalf("codex prompt count = %d, want 1", got)
	}
	if got := len(acpmock.PromptDiagnostics(workerRecords)); got != 2 {
		t.Fatalf("worker prompt count = %d, want 2", got)
	}
}

func invokeLoopRuntimeNativeStatus(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	workspaceID string,
	runID string,
) contract.LoopRunResponse {
	t.Helper()
	input, err := json.Marshal(map[string]string{"run_id": runID, "result_view": "full"})
	if err != nil {
		t.Fatalf("json.Marshal(native loop status input) error = %v", err)
	}
	var invoked contract.ToolInvokeResponse
	path := "/api/tools/" + url.PathEscape(string(toolspkg.ToolIDLoopStatus)) + "/invoke"
	if err := harness.HTTPJSON(ctx, http.MethodPost, path, contract.ToolInvokeRequest{
		WorkspaceID: workspaceID,
		Input:       input,
	}, &invoked); err != nil {
		t.Fatalf("HTTP native loop status invoke error = %v", err)
	}
	var response contract.LoopRunResponse
	if err := json.Unmarshal(invoked.Result.Structured, &response); err != nil {
		t.Fatalf("json.Unmarshal(native loop status result) error = %v; result=%s", err, invoked.Result.Structured)
	}
	return response
}

func assertLoopRuntimeSSEProjection(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	workspaceID string,
	runID string,
	detail contract.LoopRunResponse,
) {
	t.Helper()
	events := readLoopRunSSEUntil(
		t,
		ctx,
		harness,
		loopRunEventsPath(workspaceID, runID, 0),
		func(events []loopRunSSEEvent) bool {
			count := 0
			for _, event := range events {
				if event.Kind == contract.LoopRunEventRuntimeApplied {
					count++
				}
			}
			return count == 3
		},
	)
	wantOutputs := loopRuntimeResolvedOutputs(detail)
	seen := make(map[int]contract.LoopResolvedRuntime, 3)
	for _, event := range events {
		if event.Kind != contract.LoopRunEventRuntimeApplied {
			continue
		}
		var payload struct {
			ItemIndex       int                          `json:"item_index"`
			ResolvedRuntime contract.LoopResolvedRuntime `json:"resolved_runtime"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			t.Fatalf("json.Unmarshal(runtime_applied event) error = %v", err)
		}
		seen[payload.ItemIndex] = payload.ResolvedRuntime
	}
	if len(seen) != len(wantOutputs) {
		t.Fatalf("runtime_applied projections = %#v, want %d", seen, len(wantOutputs))
	}
	for _, output := range wantOutputs {
		loopRuntimeAssertJSONEqual(
			t,
			"runtime_applied event",
			seen[output.ItemIndex],
			*output.ResolvedRuntime,
		)
	}
}

func assertLoopRuntimeForeignIsolation(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	foreignWorkspaceID string,
	runID string,
) {
	t.Helper()
	statusPath := loopRuntimeEndpoint(foreignWorkspaceID, "/loop-runs/"+url.PathEscape(runID))
	for _, transport := range []struct {
		name   string
		client *http.Client
		target string
	}{
		{name: "HTTP", client: harness.HTTPClient, target: harness.HTTPURL(statusPath)},
		{name: "UDS", client: harness.UDSClient, target: harness.UDSURL(statusPath)},
	} {
		var response map[string]any
		status := loopRuntimeRawJSON(t, ctx, transport.client, transport.target, http.MethodGet, nil, &response)
		if status != http.StatusNotFound {
			t.Fatalf("foreign %s status = %d payload=%#v, want 404", transport.name, status, response)
		}
	}

	listPath := loopRuntimeEndpoint(foreignWorkspaceID, "/loop-runs")
	for _, transport := range []struct {
		name   string
		client *http.Client
		target string
	}{
		{name: "HTTP", client: harness.HTTPClient, target: harness.HTTPURL(listPath)},
		{name: "UDS", client: harness.UDSClient, target: harness.UDSURL(listPath)},
	} {
		var response contract.LoopRunsResponse
		status := loopRuntimeRawJSON(t, ctx, transport.client, transport.target, http.MethodGet, nil, &response)
		if status != http.StatusOK || len(response.Runs) != 0 {
			t.Fatalf("foreign %s list = status:%d payload:%#v, want empty", transport.name, status, response)
		}
	}

	assertLoopRunSSEStatus(
		t, ctx, harness, loopRunEventsPath(foreignWorkspaceID, runID, 0), http.StatusNotFound,
	)

	input, err := json.Marshal(map[string]string{"run_id": runID, "result_view": "full"})
	if err != nil {
		t.Fatalf("json.Marshal(foreign native loop status input) error = %v", err)
	}
	path := "/api/tools/" + url.PathEscape(string(toolspkg.ToolIDLoopStatus)) + "/invoke"
	var response map[string]any
	status := loopRuntimeRawJSON(
		t,
		ctx,
		harness.HTTPClient,
		harness.HTTPURL(path),
		http.MethodPost,
		contract.ToolInvokeRequest{WorkspaceID: foreignWorkspaceID, Input: input},
		&response,
	)
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatalf("json.Marshal(foreign native response) error = %v", err)
	}
	if status < http.StatusBadRequest || strings.Contains(string(encoded), "resolved_runtime") {
		t.Fatalf("foreign native status = %d payload=%s, want isolated error", status, encoded)
	}
}
