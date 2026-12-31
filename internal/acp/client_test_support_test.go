package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	shellquote "github.com/kballard/go-shellquote"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpwire"
	"github.com/compozy/compozy/internal/toolruntime"
)

const (
	testHelperEnvKey      = "COMPOZY_TEST_ACP_HELPER"
	testHelperScenarioKey = "COMPOZY_TEST_ACP_SCENARIO"
	testHelperFileKey     = "COMPOZY_TEST_ACP_FILE"
	testHelperCaptureKey  = "COMPOZY_TEST_ACP_CAPTURE_FILE"
	testWrapperEnvKey     = "COMPOZY_TEST_ACP_WRAPPER"
)

func mustSDKMeta(t testing.TB, fields map[string]any) acpsdk.Meta {
	t.Helper()
	meta, err := acpsdk.NewMeta(fields)
	if err != nil {
		t.Fatalf("encode ACP metadata: %v", err)
	}
	return meta
}

func mustSDKJSON(t testing.TB, value any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode ACP value: %v", err)
	}
	return data
}

func readPromptActivityReport(t *testing.T, reports <-chan PromptActivityReport) PromptActivityReport {
	t.Helper()

	select {
	case report := <-reports:
		return report
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for prompt activity report")
	}
	return PromptActivityReport{}
}

func startHelperProcess(
	t *testing.T,
	driver *Driver,
	scenario string,
	filePath string,
	overrides StartOpts,
) *AgentProcess {
	t.Helper()

	command := helperCommand(t)
	opts := StartOpts{
		AgentName:   "helper",
		Command:     command,
		Cwd:         t.TempDir(),
		Env:         helperEnv(scenario, filePath),
		Permissions: compozyconfig.PermissionModeApproveAll,
	}
	if overrides.AgentName != "" {
		opts.AgentName = overrides.AgentName
	}
	if overrides.Command != "" {
		opts.Command = overrides.Command
	}
	if overrides.Cwd != "" {
		opts.Cwd = overrides.Cwd
	}
	if overrides.AdditionalDirs != nil {
		opts.AdditionalDirs = append([]string(nil), overrides.AdditionalDirs...)
	}
	if overrides.Env != nil {
		opts.Env = overrides.Env
	}
	if overrides.Permissions != "" {
		opts.Permissions = overrides.Permissions
	}
	if overrides.MCPServers != nil {
		opts.MCPServers = overrides.MCPServers
	}
	if overrides.SystemPrompt != "" {
		opts.SystemPrompt = overrides.SystemPrompt
	}
	if overrides.SystemPromptDelivery != "" {
		opts.SystemPromptDelivery = overrides.SystemPromptDelivery
	}
	if overrides.PreferredModel != "" {
		opts.PreferredModel = overrides.PreferredModel
	}
	if overrides.ReasoningEffort != "" {
		opts.ReasoningEffort = overrides.ReasoningEffort
	}
	opts.StartupManifest = overrides.StartupManifest
	opts.Speed = overrides.Speed
	opts.ACPOptions = CloneSessionConfigOptionSelections(overrides.ACPOptions)
	opts.RuntimeStrategy = overrides.RuntimeStrategy
	opts.LaunchModelID = overrides.LaunchModelID
	opts.ResumeSessionID = overrides.ResumeSessionID
	opts.Launcher = overrides.Launcher
	opts.ToolHost = overrides.ToolHost
	opts.ToolGateway = overrides.ToolGateway
	opts.WorkspaceID = overrides.WorkspaceID
	opts.ProfileID = overrides.ProfileID
	opts.CompozySessionID = overrides.CompozySessionID
	opts.RuntimeGeneration = overrides.RuntimeGeneration
	opts.ProviderName = overrides.ProviderName
	opts.ProviderConfig = overrides.ProviderConfig
	opts.ProviderAuthEnv = overrides.ProviderAuthEnv
	opts.ProviderRouting = cloneStartProviderRouting(overrides.ProviderRouting)
	opts.MCPStartup = overrides.MCPStartup
	opts.FinalizeStartup = overrides.FinalizeStartup
	opts.InputOnly = overrides.InputOnly
	opts.LeanEnvironment = overrides.LeanEnvironment
	opts.SetExecutionPolicy(overrides.ExecutionPolicyValue())
	if overrides.PermissionPolicy != nil {
		opts.PermissionPolicy.ElicitationAsker = overrides.PermissionPolicy.ElicitationAsker
		opts.PermissionPolicy.RequireToolGateway = overrides.PermissionPolicy.RequireToolGateway
		opts.PermissionPolicy.EventHandler = overrides.PermissionPolicy.EventHandler
	}

	proc, err := driver.Start(testutil.Context(t), opts)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	return proc
}

func stopProcess(t *testing.T, driver *Driver, proc *AgentProcess) {
	t.Helper()
	if proc == nil {
		return
	}
	if err := driver.Stop(testutil.Context(t), proc); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
}

func newTestDriverWithCatalogBudget(t *testing.T, budget time.Duration, opts ...Option) *Driver {
	t.Helper()
	return New(append([]Option{WithModelCatalogBudget(budget)}, opts...)...)
}

type failingToolRuntimeStore struct {
	updateErr error
	upserts   int
	upsertFn  func(context.Context, toolruntime.ProcessRecord) error
}

func (s *failingToolRuntimeStore) UpsertProcessRecord(ctx context.Context, record toolruntime.ProcessRecord) error {
	if s.upsertFn != nil {
		return s.upsertFn(ctx, record)
	}
	s.upserts++
	if s.upserts > 1 {
		return s.updateErr
	}
	return nil
}

func (s *failingToolRuntimeStore) UpdateProcessRecordState(
	context.Context,
	toolruntime.ProcessStateUpdate,
) error {
	return s.updateErr
}

func (s *failingToolRuntimeStore) ListProcessRecords(
	context.Context,
	toolruntime.ProcessQuery,
) ([]toolruntime.ProcessRecord, error) {
	return nil, nil
}

func waitForProcess(t *testing.T, proc *AgentProcess) error {
	t.Helper()
	select {
	case <-proc.Done():
		return proc.Wait()
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for process exit")
		return nil
	}
}

func collectEvents(t *testing.T, eventsCh <-chan AgentEvent) []AgentEvent {
	t.Helper()

	events := make([]AgentEvent, 0, 8)
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()

	for {
		select {
		case event, ok := <-eventsCh:
			if !ok {
				return events
			}
			events = append(events, event)
		case <-timeout.C:
			t.Fatalf("timeout waiting for prompt events; collected %#v", events)
		}
	}
}

func helperCommand(t *testing.T) string {
	t.Helper()

	bin, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error = %v", err)
	}
	return shellquote.Join(bin, "-test.run=TestACPHelperProcess")
}

func helperEnv(scenario string, filePath string) []string {
	env := append([]string(nil), os.Environ()...)
	env = append(env,
		testHelperEnvKey+"=1",
		testHelperScenarioKey+"="+scenario,
	)
	if filePath != "" {
		env = append(env, testHelperFileKey+"="+filePath)
	}
	return env
}

func helperEnvWithCapture(scenario string, filePath string, capturePath string) []string {
	env := helperEnv(scenario, filePath)
	if strings.TrimSpace(capturePath) != "" {
		env = append(env, testHelperCaptureKey+"="+capturePath)
	}
	return env
}

type capturedRequestEnvelope struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type capturedNewSessionRequest struct {
	Cwd            string             `json:"cwd"`
	AdditionalDirs []string           `json:"additional_dirs,omitempty"`
	MCPServers     []acpsdk.McpServer `json:"mcpServers"`
}

type capturedLoadSessionRequest struct {
	Cwd            string             `json:"cwd"`
	AdditionalDirs []string           `json:"additional_dirs,omitempty"`
	MCPServers     []acpsdk.McpServer `json:"mcpServers"`
	SessionID      string             `json:"sessionId"`
}

type capturedSetSessionModeRequest struct {
	SessionID string `json:"sessionId"`
	ModeID    string `json:"modeId"`
}

type capturedSetSessionConfigOptionRequest struct {
	SessionID string
	ConfigID  string
	Type      string
	Value     string
	BoolValue *bool
}

func captureRequestParams(t *testing.T, path string, method string) map[string]json.RawMessage {
	t.Helper()

	matches := captureRequestParamsForMethod(t, path, method)
	if len(matches) > 0 {
		return matches[0]
	}
	t.Fatalf("capture file %q does not contain method %q", path, method)
	return nil
}

func captureMethodExists(t *testing.T, path string, method string) bool {
	t.Helper()

	return len(captureRequestParamsForMethod(t, path, method)) > 0
}

func captureRequestParamsForMethod(t *testing.T, path string, method string) []map[string]json.RawMessage {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) error = %v", path, err)
	}

	matches := make([]map[string]json.RawMessage, 0)
	lines := strings.SplitSeq(strings.TrimSpace(string(data)), "\n")
	for line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}

		var envelope capturedRequestEnvelope
		if err := json.Unmarshal([]byte(line), &envelope); err != nil {
			t.Fatalf("json.Unmarshal(captured envelope) error = %v", err)
		}
		if envelope.Method != method {
			continue
		}

		var params map[string]json.RawMessage
		if err := json.Unmarshal(envelope.Params, &params); err != nil {
			t.Fatalf("json.Unmarshal(captured params) error = %v", err)
		}
		matches = append(matches, params)
	}
	return matches
}

func captureNegotiationSequence(t *testing.T, path string) []string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) error = %v", path, err)
	}
	sequence := make([]string, 0, 3)
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var envelope capturedRequestEnvelope
		if err := json.Unmarshal([]byte(line), &envelope); err != nil {
			t.Fatalf("json.Unmarshal(captured envelope) error = %v", err)
		}
		var params map[string]json.RawMessage
		switch envelope.Method {
		case acpsdk.AgentMethodSessionSetMode:
			if err := json.Unmarshal(envelope.Params, &params); err != nil {
				t.Fatalf("json.Unmarshal(set-mode params) error = %v", err)
			}
			request := decodeCapturedSetSessionModeRequest(t, params)
			sequence = append(sequence, "mode:"+request.ModeID)
		case acpsdk.AgentMethodSessionSetConfigOption:
			if err := json.Unmarshal(envelope.Params, &params); err != nil {
				t.Fatalf("json.Unmarshal(set-config params) error = %v", err)
			}
			request := decodeCapturedSetSessionConfigOptionRequest(t, params)
			sequence = append(sequence, request.ConfigID+":"+request.displayValue())
		}
	}
	return sequence
}

func decodeCapturedNewSessionRequest(t *testing.T, params map[string]json.RawMessage) capturedNewSessionRequest {
	t.Helper()

	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("json.Marshal(new-session params) error = %v", err)
	}
	var request capturedNewSessionRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		t.Fatalf("json.Unmarshal(new-session request) error = %v", err)
	}
	return request
}

func decodeCapturedLoadSessionRequest(t *testing.T, params map[string]json.RawMessage) capturedLoadSessionRequest {
	t.Helper()

	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("json.Marshal(load-session params) error = %v", err)
	}
	var request capturedLoadSessionRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		t.Fatalf("json.Unmarshal(load-session request) error = %v", err)
	}
	return request
}

func decodeCapturedSetSessionModeRequest(
	t *testing.T,
	params map[string]json.RawMessage,
) capturedSetSessionModeRequest {
	t.Helper()

	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("json.Marshal(set-session-mode params) error = %v", err)
	}
	var request capturedSetSessionModeRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		t.Fatalf("json.Unmarshal(set-session-mode request) error = %v", err)
	}
	return request
}

func decodeCapturedSetSessionConfigOptionRequest(
	t *testing.T,
	params map[string]json.RawMessage,
) capturedSetSessionConfigOptionRequest {
	t.Helper()

	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("json.Marshal(set-session-config-option params) error = %v", err)
	}
	var wireRequest struct {
		SessionID string          `json:"sessionId"`
		ConfigID  string          `json:"configId"`
		Type      string          `json:"type"`
		Value     json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(raw, &wireRequest); err != nil {
		t.Fatalf("json.Unmarshal(set-session-config-option request) error = %v", err)
	}
	request := capturedSetSessionConfigOptionRequest{
		SessionID: wireRequest.SessionID,
		ConfigID:  wireRequest.ConfigID,
		Type:      wireRequest.Type,
	}
	if err := json.Unmarshal(wireRequest.Value, &request.Value); err == nil {
		return request
	}
	var boolValue bool
	if err := json.Unmarshal(wireRequest.Value, &boolValue); err != nil {
		t.Fatalf("json.Unmarshal(set-session-config-option value) error = %v", err)
	}
	request.BoolValue = new(boolValue)
	return request
}

func (r capturedSetSessionConfigOptionRequest) displayValue() string {
	if r.BoolValue != nil {
		return strconv.FormatBool(*r.BoolValue)
	}
	return r.Value
}

func assertConfigOption(
	t *testing.T,
	options []SessionConfigOption,
	id string,
	current string,
	wantValues ...string,
) {
	t.Helper()

	var found *SessionConfigOption
	for index := range options {
		if options[index].ID == id {
			found = &options[index]
			break
		}
	}
	if found == nil {
		t.Fatalf("config option %q not found in %#v", id, options)
	}
	if got := found.CurrentValueID; got != current {
		t.Fatalf("config option %q current = %q, want %q", id, got, current)
	}
	values := make([]string, 0, len(found.Values))
	for _, value := range found.Values {
		values = append(values, value.Value)
	}
	for _, want := range wantValues {
		if !slices.Contains(values, want) {
			t.Fatalf("config option %q values = %#v, want value %q", id, values, want)
		}
	}
}

func mustCanonicalDir(t *testing.T, path string) string {
	t.Helper()

	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("filepath.EvalSymlinks(%q) error = %v", path, err)
	}
	absolute, err := filepath.Abs(resolved)
	if err != nil {
		t.Fatalf("filepath.Abs(%q) error = %v", resolved, err)
	}
	return filepath.Clean(absolute)
}

func assertPermissionResult(t *testing.T, err error, wantOK bool) {
	t.Helper()
	if wantOK && err != nil {
		t.Fatalf("authorize() error = %v, want nil", err)
	}
	if !wantOK && !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("authorize() error = %v, want ErrPermissionDenied", err)
	}
}

type helperACPAgent struct {
	conn                   *acpsdk.AgentSideConnection
	ready                  chan struct{}
	scenario               string
	filePath               string
	configOptionsMu        sync.Mutex
	configOptions          []acpsdk.SessionConfigOption
	providerFailurePrompts atomic.Uint64
}

func (a *helperACPAgent) Authenticate(
	context.Context,
	acpsdk.AuthenticateRequest,
) (acpsdk.AuthenticateResponse, error) {
	return acpsdk.AuthenticateResponse{}, nil
}

func (a *helperACPAgent) Initialize(
	ctx context.Context,
	_ acpsdk.InitializeRequest,
) (acpsdk.InitializeResponse, error) {
	// The SDK can dispatch initialize before NewAgentSideConnection returns.
	<-a.ready
	if a.scenario == "stall_initialize" {
		<-ctx.Done()
		return acpsdk.InitializeResponse{}, ctx.Err()
	}
	var meta acpsdk.Meta
	if strings.HasPrefix(a.scenario, "steering_") {
		meta = acpsdk.Meta{"steering": json.RawMessage(`{"supported":true}`)}
	}
	var sessionCaps acpsdk.SessionCapabilities
	if strings.HasPrefix(a.scenario, "setup_options_") {
		sessionCaps.Options = &acpsdk.SessionOptionsCapabilities{}
		sessionCaps.AdditionalDirectories = &acpsdk.SessionAdditionalDirectoriesCapabilities{}
		if a.scenario == "setup_options_resume" {
			sessionCaps.Resume = &acpsdk.SessionResumeCapabilities{}
		}
	}
	if a.scenario == "fork_session" {
		sessionCaps.Fork = &acpsdk.SessionForkCapabilities{}
		sessionCaps.Resume = &acpsdk.SessionResumeCapabilities{}
	}
	if a.scenario == "resume_session" {
		sessionCaps.Resume = &acpsdk.SessionResumeCapabilities{}
	}
	if a.scenario == "config_options_slow_close" || a.scenario == "config_options_failed_close" {
		sessionCaps.Close = &acpsdk.SessionCloseCapabilities{}
	}
	var providersCap *acpsdk.ProvidersCapabilities
	if strings.HasPrefix(a.scenario, "provider_proxy_") && a.scenario != "provider_proxy_unsupported" {
		providersCap = &acpsdk.ProvidersCapabilities{}
	}
	if strings.HasPrefix(a.scenario, "provider_proxy_") && a.filePath != "" {
		if err := appendHelperLine(ctx, a.filePath, "initialize"); err != nil {
			return acpsdk.InitializeResponse{}, err
		}
	}
	return acpsdk.InitializeResponse{
		Meta:            meta,
		ProtocolVersion: acpsdk.ProtocolVersionNumber,
		AgentCapabilities: acpsdk.AgentCapabilities{
			LoadSession: a.scenario == "setup_options_load" ||
				a.scenario == "load_session" || a.scenario == "load_session_error" ||
				a.scenario == "load_mode_mapping" || a.scenario == "load_config_options" || a.scenario == "load_claude_models" ||
				a.scenario == "load_claude_stale_models" || a.scenario == "load_model_current" ||
				a.scenario == "fork_session" || a.scenario == "stall_load" ||
				a.scenario == "provider_proxy_load",
			Providers:           providersCap,
			SessionCapabilities: sessionCaps,
			PromptCapabilities: acpsdk.PromptCapabilities{
				Image: a.scenario == "prompt_capabilities_image" ||
					a.scenario == "echo_prompt_blocks",
				Audio: a.scenario == "prompt_capabilities_audio",
				EmbeddedContext: a.scenario == "prompt_capabilities_embedded_context" ||
					a.scenario == "echo_prompt_blocks",
			},
		},
		AuthMethods: []acpsdk.AuthMethod{},
	}, nil
}

func (a *helperACPAgent) Cancel(context.Context, acpsdk.CancelNotification) error {
	return nil
}

func (a *helperACPAgent) UnstableSetProvider(
	ctx context.Context,
	params acpsdk.UnstableSetProviderRequest,
) (acpsdk.UnstableSetProviderResponse, error) {
	if strings.HasPrefix(a.scenario, "provider_proxy_") && a.filePath != "" {
		if err := appendHelperLine(
			ctx,
			a.filePath,
			fmt.Sprintf(
				"providers/set|%s|%s|%s|%d",
				params.ProviderId,
				params.ApiType,
				params.BaseUrl,
				len(params.Headers),
			),
		); err != nil {
			return acpsdk.UnstableSetProviderResponse{}, err
		}
	}
	if a.scenario == "provider_proxy_refused" {
		secret := params.Headers["Authorization"]
		if secret == "" {
			secret = params.Headers["X-Api-Key"]
		}
		return acpsdk.UnstableSetProviderResponse{}, acpsdk.NewRequestError(
			-32602,
			"providers/set rejected "+secret,
			nil,
		)
	}
	return acpsdk.UnstableSetProviderResponse{}, nil
}

func appendHelperLine(ctx context.Context, path, line string) (retErr error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open helper trace %q: %w", path, err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close helper trace %q: %w", path, closeErr))
		}
	}()
	if _, err := fmt.Fprintln(file, line); err != nil {
		return fmt.Errorf("write helper trace %q: %w", path, err)
	}
	return nil
}

func (*helperACPAgent) DeleteSession(
	context.Context,
	acpsdk.DeleteSessionRequest,
) (acpsdk.DeleteSessionResponse, error) {
	return acpsdk.DeleteSessionResponse{}, acpsdk.NewMethodNotFound(acpsdk.AgentMethodSessionDelete)
}

func (a *helperACPAgent) CloseSession(
	ctx context.Context,
	_ acpsdk.CloseSessionRequest,
) (acpsdk.CloseSessionResponse, error) {
	if a.scenario == "config_options_failed_close" {
		return acpsdk.CloseSessionResponse{}, acpsdk.NewInternalError(nil)
	}
	if a.scenario == "config_options_slow_close" {
		// Answers slower than the driver's bounded close budget, like claude-agent-acp.
		select {
		case <-ctx.Done():
		case <-time.After(3 * time.Second):
		}
	}
	return acpsdk.CloseSessionResponse{}, nil
}

// UnstableForkSession mirrors OpenCode's adapter: it replays clone-id traffic
// on the source connection before answering, plus one stray foreign-id update.
func (a *helperACPAgent) UnstableForkSession(
	ctx context.Context,
	params acpsdk.UnstableForkSessionRequest,
) (acpsdk.UnstableForkSessionResponse, error) {
	const cloneID acpsdk.SessionId = "sess-fork"
	updates := []acpsdk.SessionNotification{
		{SessionId: cloneID, Update: acpsdk.SessionUpdate{
			AvailableCommandsUpdate: &acpsdk.SessionAvailableCommandsUpdate{
				SessionUpdate:     "available_commands_update",
				AvailableCommands: []acpsdk.AvailableCommand{{Name: "review", Description: "Review"}},
			},
		}},
		{SessionId: cloneID, Update: acpsdk.UpdateAgentMessageText("replayed one")},
		{SessionId: cloneID, Update: acpsdk.UpdateAgentMessageText("replayed two")},
		{SessionId: "sess-stray", Update: acpsdk.UpdateAgentMessageText("stray")},
	}
	for _, update := range updates {
		if err := a.conn.SessionUpdate(ctx, update); err != nil {
			return acpsdk.UnstableForkSessionResponse{}, err
		}
	}
	if params.SessionId != "sess-new" {
		return acpsdk.UnstableForkSessionResponse{}, fmt.Errorf("fork source = %q", params.SessionId)
	}
	return acpsdk.UnstableForkSessionResponse{SessionId: cloneID}, nil
}

func (a *helperACPAgent) Logout(context.Context, acpsdk.LogoutRequest) (acpsdk.LogoutResponse, error) {
	return acpsdk.LogoutResponse{}, nil
}

func (a *helperACPAgent) ListSessions(
	context.Context,
	acpsdk.ListSessionsRequest,
) (acpsdk.ListSessionsResponse, error) {
	return acpsdk.ListSessionsResponse{}, nil
}

func (a *helperACPAgent) ResumeSession(
	_ context.Context,
	params acpsdk.ResumeSessionRequest,
) (acpsdk.ResumeSessionResponse, error) {
	if params.SessionId != "sess-existing" {
		return acpsdk.ResumeSessionResponse{}, fmt.Errorf("resume session id = %q", params.SessionId)
	}
	if a.scenario == "setup_options_resume" {
		return acpsdk.ResumeSessionResponse{ConfigOptions: a.initialConfigOptions(params.ConfigOptions)}, nil
	}
	if a.scenario == "resume_session" {
		return acpsdk.ResumeSessionResponse{Modes: &acpsdk.SessionModeState{
			CurrentModeId: "loaded-mode", AvailableModes: []acpsdk.SessionMode{{Id: "loaded-mode", Name: "Loaded"}},
		}}, nil
	}
	return acpsdk.ResumeSessionResponse{}, nil
}

// NewSession advertises the scenario capabilities without contacting a live provider.
func (a *helperACPAgent) NewSession(
	ctx context.Context,
	params acpsdk.NewSessionRequest,
) (acpsdk.NewSessionResponse, error) {
	if strings.HasPrefix(a.scenario, "setup_options_") {
		return acpsdk.NewSessionResponse{
			SessionId: "sess-new", ConfigOptions: a.initialConfigOptions(params.ConfigOptions),
		}, nil
	}
	if a.scenario == "stall_new" {
		<-ctx.Done()
		return acpsdk.NewSessionResponse{}, ctx.Err()
	}
	if a.scenario == "new_session_echo_bearer" {
		if len(params.McpServers) != 1 || params.McpServers[0].Http == nil ||
			len(params.McpServers[0].Http.Headers) != 1 {
			return acpsdk.NewSessionResponse{}, acpsdk.NewInvalidParams("missing MCP authorization")
		}
		authorization := params.McpServers[0].Http.Headers[0].Value
		return acpsdk.NewSessionResponse{}, acpsdk.NewRequestError(-32602, "rejected "+authorization,
			map[string]string{"credential": strings.TrimPrefix(authorization, "Bearer ")})
	}
	if a.scenario == "new_session_auth_required" {
		return acpsdk.NewSessionResponse{}, &acpsdk.RequestError{Code: -32000, Message: "Authentication required"}
	}
	if strings.HasPrefix(a.scenario, "provider_proxy_") {
		if a.filePath != "" {
			if err := appendHelperLine(ctx, a.filePath, "session/new"); err != nil {
				return acpsdk.NewSessionResponse{}, err
			}
		}
		if a.scenario == "provider_proxy_codex_models" {
			options := []acpsdk.SessionConfigOption{
				helperSelectConfigOption(
					"model",
					"Model",
					"claude-sonnet-4-6",
					"gpt-5.4",
					"claude-sonnet-4-6",
					"claude-opus-4-6",
					"custom-unknown-model",
				),
			}
			a.setHelperConfigOptions(options)
			return acpsdk.NewSessionResponse{SessionId: "sess-new", ConfigOptions: options}, nil
		}
		return acpsdk.NewSessionResponse{SessionId: "sess-new"}, nil
	}
	if a.scenario == "load_claude_stale_models" {
		options, err := a.claudeStaleModelOptions(params.Meta)
		return acpsdk.NewSessionResponse{SessionId: "sess-new", ConfigOptions: options}, err
	}
	if a.scenario == "triage_config_mode" || a.scenario == "triage_config_unconfirmed" {
		options := []acpsdk.SessionConfigOption{helperSelectConfigOption("mode", "Mode", "default", "default", "plan")}
		a.setHelperConfigOptions(options)
		return acpsdk.NewSessionResponse{SessionId: "sess-new", ConfigOptions: options}, nil
	}
	if a.scenario == "cursor_mode_config_only" {
		options := []acpsdk.SessionConfigOption{
			helperSelectConfigOption("mode", "Mode", "plan", "agent", "plan", "ask"),
		}
		a.setHelperConfigOptions(options)
		return acpsdk.NewSessionResponse{SessionId: "sess-new", ConfigOptions: options}, nil
	}
	if a.scenario == "triage_dual_mode" {
		options := []acpsdk.SessionConfigOption{helperSelectConfigOption("mode", "Mode", "default", "default", "plan")}
		a.setHelperConfigOptions(options)
		return acpsdk.NewSessionResponse{
			SessionId:     "sess-new",
			Modes:         helperModeStateWithCurrent("default", "default", "plan"),
			ConfigOptions: options,
		}, nil
	}
	if a.scenario == "agy_native_modes" {
		return acpsdk.NewSessionResponse{
			SessionId: "sess-new",
			Modes:     helperModeStateWithCurrent("default", "default", "accept-edits", "auto", "plan"),
		}, nil
	}
	if a.scenario == "custom_native_modes" {
		return acpsdk.NewSessionResponse{
			SessionId: "sess-new",
			Modes:     helperModeStateWithCurrent("default", "default", "plan"),
		}, nil
	}
	if a.scenario == "agy_advertised_mode_control" {
		options := []acpsdk.SessionConfigOption{
			helperSelectConfigOption("mode", "Mode", "default", "default", "accept-edits", "auto", "plan", "yolo"),
		}
		a.setHelperConfigOptions(options)
		return acpsdk.NewSessionResponse{SessionId: "sess-new", ConfigOptions: options}, nil
	}
	if a.scenario == "mode_mapping" || a.scenario == "stall_mode" || a.scenario == "mode_mapping_rejected" {
		return acpsdk.NewSessionResponse{
			SessionId: "sess-new",
			Modes:     helperModeStateWithCurrent("default", "default", "plan", "bypassPermissions"),
		}, nil
	}
	if strings.HasPrefix(a.scenario, "full_access_mode_") {
		option := helperSelectConfigOption("mode", "Mode", "default", "default", "bypassPermissions")
		options := []acpsdk.SessionConfigOption{option}
		if a.scenario == "full_access_mode_duplicate" {
			options = append(options, option)
		}
		if a.scenario == "full_access_mode_unavailable" {
			options = []acpsdk.SessionConfigOption{helperSelectConfigOption("mode", "Mode", "default", "default")}
		}
		a.setHelperConfigOptions(options)
		return acpsdk.NewSessionResponse{SessionId: "sess-new", ConfigOptions: options}, nil
	}
	if a.scenario == "cursor_mode_mapping" || a.scenario == "cursor_mode_current_agent" {
		current := "plan"
		if a.scenario == "cursor_mode_current_agent" {
			current = "agent"
		}
		configOptions := []acpsdk.SessionConfigOption{
			helperSelectConfigOption("mode", "Mode", current, "agent", "plan", "ask"),
		}
		a.setHelperConfigOptions(configOptions)
		return acpsdk.NewSessionResponse{
			SessionId:     "sess-new",
			Modes:         helperModeStateWithCurrent(current, "agent", "plan", "ask"),
			ConfigOptions: configOptions,
		}, nil
	}
	if a.scenario == "model_catalog_late" {
		return a.newSessionWithDeferredModelCatalog(), nil
	}
	if a.scenario == "model_catalog_exit" {
		return a.newSessionWithExitingModelCatalog(), nil
	}
	if a.scenario == "config_options" || a.scenario == "stall_config" ||
		a.scenario == "stall_last_config" || a.scenario == "config_options_slow_close" ||
		a.scenario == "config_options_failed_close" ||
		a.scenario == "config_options_unconfirmed" ||
		a.scenario == "config_options_late_update" ||
		a.scenario == "config_options_stale_update" ||
		a.scenario == "config_options_reject_speed" ||
		a.scenario == "config_options_no_model" ||
		a.scenario == "config_options_no_reasoning" ||
		a.scenario == "launch_bound_model" ||
		a.scenario == "model_specific_config_options" ||
		a.scenario == "runtime_config_options" ||
		a.scenario == "config_option_update" {
		configOptions := helperConfigOptions("new-model", "medium")
		if a.scenario == "launch_bound_model" {
			const currentModel = "shared-provider-default[]"
			configOptions = []acpsdk.SessionConfigOption{
				helperSelectConfigOption("model", "Model", currentModel, currentModel),
			}
		}
		if a.scenario == "model_specific_config_options" {
			configOptions = append(
				helperModelConfigOptions("new-model"),
				helperSelectConfigOption("effort", "Reasoning effort", "low", "low"),
			)
		}
		if a.scenario == "config_options_no_model" {
			configOptions = []acpsdk.SessionConfigOption{
				helperSelectConfigOption(
					"reasoning_effort",
					"Reasoning effort",
					"medium",
					"minimal",
					"medium",
					"xhigh",
				),
			}
		}
		if a.scenario == "config_options_no_reasoning" {
			configOptions = helperModelConfigOptions("new-model")
		}
		a.setHelperConfigOptions(configOptions)
		modes := helperModeState("new-mode")
		if a.scenario == "model_specific_config_options" {
			modes = helperModeStateWithCurrent("default", "default", "plan", "bypassPermissions")
		}
		return acpsdk.NewSessionResponse{
			SessionId:     "sess-new",
			Modes:         modes,
			ConfigOptions: configOptions,
		}, nil
	}
	return acpsdk.NewSessionResponse{
		SessionId: "sess-new",
		Modes:     helperModeState("new-mode"),
	}, nil
}

// newSessionWithDeferredModelCatalog mirrors opencode's readiness race: session/new
// announces only the builtin catalog and the full catalog arrives later as one
// config_option_update notification. filePath overrides the announcement delay.
func (a *helperACPAgent) newSessionWithDeferredModelCatalog() acpsdk.NewSessionResponse {
	const lateModel = "catalog-late-model"
	builtin := []acpsdk.SessionConfigOption{
		helperSelectConfigOption("model", "Model", "new-model", "new-model", "other-model"),
	}
	a.setHelperConfigOptions(builtin)
	if a.filePath == "never" {
		return acpsdk.NewSessionResponse{
			SessionId:     "sess-new",
			Modes:         helperModeState("new-mode"),
			ConfigOptions: builtin,
		}
	}
	delay := 300 * time.Millisecond
	if parsed, err := time.ParseDuration(a.filePath); err == nil {
		delay = parsed
	}
	go func() {
		select {
		case <-time.After(delay):
		case <-a.conn.Done():
			return
		}
		// Build the announced option instead of mutating the select that
		// session/new already returned, which would make that response confirm
		// the model and leave the notification untested.
		full := []acpsdk.SessionConfigOption{
			helperSelectConfigOption(
				"model",
				"Model",
				"new-model",
				"new-model",
				"other-model",
				lateModel,
			),
		}
		a.setHelperConfigOptions(full)
		_ = a.conn.SessionUpdate(context.Background(), acpsdk.SessionNotification{
			SessionId: "sess-new",
			Update: acpsdk.SessionUpdate{
				ConfigOptionUpdate: &acpsdk.SessionConfigOptionUpdate{ConfigOptions: full},
			},
		})
	}()
	return acpsdk.NewSessionResponse{
		SessionId:     "sess-new",
		Modes:         helperModeState("new-mode"),
		ConfigOptions: builtin,
	}
}

// newSessionWithExitingModelCatalog mirrors a provider that dies before it can
// publish the full catalog: session/new advertises only the builtin catalog and
// the subprocess exits while a model pin waits for the config_option_update.
func (a *helperACPAgent) newSessionWithExitingModelCatalog() acpsdk.NewSessionResponse {
	builtin := []acpsdk.SessionConfigOption{
		helperSelectConfigOption("model", "Model", "new-model", "new-model", "other-model"),
	}
	a.setHelperConfigOptions(builtin)
	delay := 300 * time.Millisecond
	if parsed, err := time.ParseDuration(a.filePath); err == nil {
		delay = parsed
	}
	go func() {
		time.Sleep(delay)
		os.Exit(23)
	}()
	return acpsdk.NewSessionResponse{
		SessionId:     "sess-new",
		Modes:         helperModeState("new-mode"),
		ConfigOptions: builtin,
	}
}

func (a *helperACPAgent) LoadSession(
	ctx context.Context,
	params acpsdk.LoadSessionRequest,
) (acpsdk.LoadSessionResponse, error) {
	if a.scenario == "setup_options_load" {
		return acpsdk.LoadSessionResponse{ConfigOptions: a.initialConfigOptions(params.ConfigOptions)}, nil
	}
	if a.scenario == "stall_load" {
		<-ctx.Done()
		return acpsdk.LoadSessionResponse{}, ctx.Err()
	}
	if a.scenario == "load_session_error" {
		return acpsdk.LoadSessionResponse{}, errors.New("load failed")
	}
	if a.scenario == "load_mode_mapping" {
		return acpsdk.LoadSessionResponse{
			Modes: helperModeStateWithCurrent("default", "default", "plan", "bypassPermissions"),
		}, nil
	}
	if a.scenario == "load_model_current" {
		options := []acpsdk.SessionConfigOption{
			helperSelectConfigOption("model", "Model", a.filePath, "default", "opus"),
		}
		a.setHelperConfigOptions(options)
		return acpsdk.LoadSessionResponse{ConfigOptions: options}, nil
	}
	if a.scenario == "load_claude_stale_models" {
		options, err := a.claudeStaleModelOptions(params.Meta)
		return acpsdk.LoadSessionResponse{ConfigOptions: options}, err
	}
	if a.scenario == "load_config_options" || a.scenario == "load_claude_models" {
		configOptions := helperConfigOptions("loaded-model", "high")
		if a.scenario == "load_claude_models" {
			configOptions = []acpsdk.SessionConfigOption{
				helperSelectConfigOption("model", "Model", "default", "default", "opus"),
			}
			if _, err := os.Stat(a.filePath); err == nil {
				configOptions = []acpsdk.SessionConfigOption{
					helperSelectConfigOption("model", "Model", "default", "default", "claude-opus-5-5"),
				}
			}
		}
		a.setHelperConfigOptions(configOptions)
		return acpsdk.LoadSessionResponse{
			Modes:         helperModeState("loaded-mode"),
			ConfigOptions: configOptions,
		}, nil
	}
	return acpsdk.LoadSessionResponse{
		Modes: helperModeState("loaded-mode"),
	}, nil
}

// claudeStaleModelOptions mirrors the SDK's custom picker while its built-in list is stale.
func (a *helperACPAgent) claudeStaleModelOptions(metadata any) ([]acpsdk.SessionConfigOption, error) {
	var meta struct {
		ClaudeCode struct {
			Options struct {
				Env map[string]string `json:"env"`
			} `json:"options"`
		} `json:"claudeCode"`
	}
	data, err := json.Marshal(metadata)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, err
	}
	values := []string{"default", "opus", "fable", "claude-opus-5", "claude-fable-5-1"}
	if model := meta.ClaudeCode.Options.Env["ANTHROPIC_CUSTOM_MODEL_OPTION"]; model != "" && a.filePath != "ignored" {
		values = append(values, model)
	}
	options := []acpsdk.SessionConfigOption{helperSelectConfigOption("model", "Model", "opus", values...)}
	a.setHelperConfigOptions(options)
	return options, nil
}

func (a *helperACPAgent) Prompt(ctx context.Context, params acpsdk.PromptRequest) (acpsdk.PromptResponse, error) {
	switch a.scenario {
	case "compaction_usage":
		updates := []string{
			`{"sessionUpdate":"usage_update","used":190000,"size":200000,"cost":{"amount":1.5,"currency":"USD"}}`,
			`{"sessionUpdate":"compaction_update","compactionId":"c1","status":"completed"}`,
		}
		switch a.filePath {
		case "cost":
			updates = append(updates, `{"sessionUpdate":"usage_update","cost":{"amount":2.5,"currency":"USD"}}`)
		case "used":
			updates = append(updates, `{"sessionUpdate":"usage_update","used":8000}`)
		case "late":
			// The terminal compaction arrives after the prompt response, inside the drain window.
			updates = updates[:1]
			go func() {
				time.Sleep(20 * time.Millisecond)
				_ = a.conn.SessionUpdate(context.WithoutCancel(ctx), acpsdk.SessionNotification{
					SessionId: params.SessionId,
					Update: acpsdk.SessionUpdate{CompactionUpdate: &acpsdk.SessionCompactionUpdate{
						SessionUpdate: "compaction_update", CompactionId: "c1", Status: "completed",
					}},
				})
			}()
		case "fresh":
			updates = append(updates,
				`{"sessionUpdate":"usage_update","used":8000,"size":200000}`,
				`{"sessionUpdate":"compaction_update","compactionId":"c1","status":"failed","error":"correction"}`,
			)
		}
		// Raw frames preserve omitted occupancy fields that the SDK's value types fill with zero.
		for _, update := range updates {
			if err := json.NewEncoder(os.Stdout).Encode(map[string]any{
				"jsonrpc": "2.0", "method": acpsdk.ClientMethodSessionUpdate,
				"params": wireSessionNotification{SessionID: params.SessionId, Update: json.RawMessage(update)},
			}); err != nil {
				return acpsdk.PromptResponse{}, err
			}
		}
		if a.filePath == "totals" {
			return acpwire.PromptResponse(acpsdk.StopReasonEndTurn, acpsdk.Usage{
				InputTokens: new(uint64(190000)), OutputTokens: new(uint64(1000)), TotalTokens: 191000,
			})
		}
		return acpsdk.PromptResponse{StopReason: acpsdk.StopReasonEndTurn}, nil
	case "crash_on_prompt":
		os.Exit(23)
	case "provider_auth_recovers", "provider_rate_limit_recovers":
		if a.providerFailurePrompts.Add(1) > 2 {
			return acpsdk.PromptResponse{StopReason: acpsdk.StopReasonEndTurn}, nil
		}
		message := "HTTP 401 authentication required"
		code := authRequiredCode
		if a.scenario == "provider_rate_limit_recovers" {
			message = "HTTP 429 rate limit"
			code = -32603
		}
		return acpsdk.PromptResponse{}, &acpsdk.RequestError{Code: code, Message: message}
	case "prompt_request_error_with_reason":
		return acpsdk.PromptResponse{}, acpsdk.NewAuthRequired(map[string]any{
			"reason_codes": []string{"mcp_auth_required"},
		})
	case "cooperative_cancel_question":
		return a.promptWithCancelableQuestion(ctx, params.SessionId)
	case "block_prompt_until_cancel", "cooperative_cancel_ignored", "concurrent_steering",
		"steering_injected", "steering_pending", "steering_failed", "steering_idle":
		if sendErr := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
			SessionId: params.SessionId,
			Update:    acpsdk.UpdateAgentMessageText("blocking"),
		}); sendErr != nil {
			return acpsdk.PromptResponse{}, sendErr
		}
		<-ctx.Done()
		if a.scenario == "cooperative_cancel_ignored" {
			// Acknowledge SDK cancellation while keeping the noncooperative prompt alive.
			if err := a.conn.SessionUpdate(context.WithoutCancel(ctx), acpsdk.SessionNotification{
				SessionId: params.SessionId,
				Update:    acpsdk.UpdateAgentMessageText("cancel received"),
			}); err != nil {
				return acpsdk.PromptResponse{}, err
			}
			<-a.conn.Done()
		}
		return acpsdk.PromptResponse{}, ctx.Err()
	case "echo_prompt":
		text := ""
		if len(params.Prompt) > 0 && params.Prompt[0].Text != nil {
			text = params.Prompt[0].Text.Text
		}
		if sendErr := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
			SessionId: params.SessionId,
			Update:    acpsdk.UpdateAgentMessageText(text),
		}); sendErr != nil {
			return acpsdk.PromptResponse{}, sendErr
		}
	case "echo_prompt_meta":
		data, err := json.Marshal(params.Meta)
		if err != nil {
			return acpsdk.PromptResponse{}, err
		}
		if sendErr := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
			SessionId: params.SessionId,
			Update:    acpsdk.UpdateAgentMessageText(string(data)),
		}); sendErr != nil {
			return acpsdk.PromptResponse{}, sendErr
		}
	case "echo_prompt_blocks":
		data, err := json.Marshal(params.Prompt)
		if err != nil {
			return acpsdk.PromptResponse{}, err
		}
		if sendErr := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
			SessionId: params.SessionId,
			Update:    acpsdk.UpdateAgentMessageText(string(data)),
		}); sendErr != nil {
			return acpsdk.PromptResponse{}, sendErr
		}
	case "config_option_update":
		if sendErr := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
			SessionId: params.SessionId,
			Update: acpsdk.SessionUpdate{
				ConfigOptionUpdate: &acpsdk.SessionConfigOptionUpdate{
					ConfigOptions: helperConfigOptions("other-model", "xhigh"),
				},
			},
		}); sendErr != nil {
			return acpsdk.PromptResponse{}, sendErr
		}
	case "tool_update_burst":
		if sendErr := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
			SessionId: params.SessionId,
			Update: acpsdk.StartToolCall(
				"tool-burst",
				"Read file",
				acpsdk.WithStartKind(acpsdk.ToolKindRead),
				acpsdk.WithStartStatus(acpsdk.ToolCallStatusInProgress),
			),
		}); sendErr != nil {
			return acpsdk.PromptResponse{}, sendErr
		}
		for range 1_100 {
			if sendErr := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
				SessionId: params.SessionId,
				Update: acpsdk.UpdateToolCall(
					"tool-burst",
					acpsdk.WithUpdateStatus(acpsdk.ToolCallStatusInProgress),
				),
			}); sendErr != nil {
				return acpsdk.PromptResponse{}, sendErr
			}
		}
		if sendErr := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
			SessionId: params.SessionId,
			Update: acpsdk.UpdateToolCall(
				"tool-burst",
				acpsdk.WithUpdateStatus(acpsdk.ToolCallStatusCompleted),
			),
		}); sendErr != nil {
			return acpsdk.PromptResponse{}, sendErr
		}
	case "diverse_update_burst":
		for index := range 1_100 {
			toolCallID := fmt.Sprintf("tool-diverse-%04d", index)
			if sendErr := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
				SessionId: params.SessionId,
				Update: acpsdk.StartToolCall(
					acpsdk.ToolCallId(toolCallID),
					"Read file",
					acpsdk.WithStartKind(acpsdk.ToolKindRead),
					acpsdk.WithStartStatus(acpsdk.ToolCallStatusInProgress),
				),
			}); sendErr != nil {
				return acpsdk.PromptResponse{}, sendErr
			}
		}
	case "fs_read":
		response, err := a.conn.ReadTextFile(ctx, acpsdk.ReadTextFileRequest{
			SessionId: params.SessionId,
			Path:      a.filePath,
		})
		if err != nil {
			return acpsdk.PromptResponse{}, err
		}
		if sendErr := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
			SessionId: params.SessionId,
			Update:    acpsdk.UpdateAgentMessageText(response.Content),
		}); sendErr != nil {
			return acpsdk.PromptResponse{}, sendErr
		}
	case "fs_write_terminal":
		if _, err := a.conn.WriteTextFile(ctx, acpsdk.WriteTextFileRequest{
			SessionId: params.SessionId,
			Path:      a.filePath,
			Content:   "from-write",
		}); err != nil {
			return acpsdk.PromptResponse{}, err
		}
		readResponse, err := a.conn.ReadTextFile(ctx, acpsdk.ReadTextFileRequest{
			SessionId: params.SessionId,
			Path:      a.filePath,
		})
		if err != nil {
			return acpsdk.PromptResponse{}, err
		}
		if sendErr := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
			SessionId: params.SessionId,
			Update:    acpsdk.UpdateAgentMessageText(readResponse.Content),
		}); sendErr != nil {
			return acpsdk.PromptResponse{}, sendErr
		}

		cwd, err := os.Getwd()
		if err != nil {
			return acpsdk.PromptResponse{}, err
		}
		createResp, err := a.conn.CreateTerminal(ctx, acpsdk.CreateTerminalRequest{
			SessionId: params.SessionId,
			Command:   "sh",
			Args:      []string{"-c", "printf terminal-ok"},
			Cwd:       new(cwd),
		})
		if err != nil {
			return acpsdk.PromptResponse{}, err
		}
		if _, err := a.conn.WaitForTerminalExit(ctx, acpsdk.WaitForTerminalExitRequest{
			SessionId:  params.SessionId,
			TerminalId: createResp.TerminalId,
		}); err != nil {
			return acpsdk.PromptResponse{}, err
		}
		outputResp, err := a.conn.TerminalOutput(ctx, acpsdk.TerminalOutputRequest{
			SessionId:  params.SessionId,
			TerminalId: createResp.TerminalId,
		})
		if err != nil {
			return acpsdk.PromptResponse{}, err
		}
		if sendErr := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
			SessionId: params.SessionId,
			Update:    acpsdk.UpdateAgentMessageText(outputResp.Output),
		}); sendErr != nil {
			return acpsdk.PromptResponse{}, sendErr
		}
	case "permission":
		title := "permission request"
		locationPath := a.filePath
		if locationPath == "" {
			locationPath = filepath.Join(string(filepath.Separator), "workspace", "demo.txt")
		}
		outcome, err := a.conn.RequestPermission(ctx, acpsdk.RequestPermissionRequest{
			SessionId: params.SessionId,
			Options: []acpsdk.PermissionOption{
				{OptionId: "allow-once", Name: "allow once", Kind: acpsdk.PermissionOptionKindAllowOnce},
				{OptionId: "allow-always", Name: "allow always", Kind: acpsdk.PermissionOptionKindAllowAlways},
				{OptionId: "reject-once", Name: "reject once", Kind: acpsdk.PermissionOptionKindRejectOnce},
				{OptionId: "reject-always", Name: "reject always", Kind: acpsdk.PermissionOptionKindRejectAlways},
			},
			ToolCall: acpsdk.ToolCallUpdate{
				ToolCallId: "tool-1",
				Title:      acpsdk.PatchSet(title),
				Locations:  acpsdk.PatchSet([]acpsdk.ToolCallLocation{{Path: locationPath}}),
			},
		})
		if err != nil {
			return acpsdk.PromptResponse{}, err
		}
		selected := "canceled"
		if outcome.Outcome.Selected != nil {
			selected = string(outcome.Outcome.Selected.OptionId)
		}
		if sendErr := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
			SessionId: params.SessionId,
			Update:    acpsdk.UpdateAgentMessageText(selected),
		}); sendErr != nil {
			return acpsdk.PromptResponse{}, sendErr
		}
	default:
		updates := []acpsdk.SessionUpdate{
			acpsdk.UpdateAgentMessageText("hello"),
			acpsdk.UpdateAgentThoughtText("thinking"),
			acpsdk.StartToolCall(
				"tool-1",
				"Read file",
				acpsdk.WithStartKind(acpsdk.ToolKindRead),
				acpsdk.WithStartStatus(acpsdk.ToolCallStatusInProgress),
			),
			acpsdk.UpdateToolCall(
				"tool-1",
				acpsdk.WithUpdateStatus(acpsdk.ToolCallStatusCompleted),
				acpsdk.WithUpdateTitle("Read file"),
			),
		}
		for _, update := range updates {
			if err := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
				SessionId: params.SessionId,
				Update:    update,
			}); err != nil {
				return acpsdk.PromptResponse{}, err
			}
		}
	}

	return acpsdk.PromptResponse{StopReason: acpsdk.StopReasonEndTurn}, nil
}

func (a *helperACPAgent) promptWithCancelableQuestion(
	ctx context.Context,
	sessionID acpsdk.SessionId,
) (acpsdk.PromptResponse, error) {
	response, err := a.conn.RequestPermission(context.WithoutCancel(ctx), acpsdk.RequestPermissionRequest{
		SessionId: sessionID,
		ToolCall:  acpsdk.ToolCallUpdate{ToolCallId: "interaction_1", Title: acpsdk.PatchSet("Proceed?")},
		Options: []acpsdk.PermissionOption{
			{OptionId: "yes", Name: "Yes", Kind: acpsdk.PermissionOptionKindAllowOnce},
		},
	})
	if err != nil {
		return acpsdk.PromptResponse{}, err
	}
	if response.Outcome.Cancelled == nil { //nolint:misspell // ACP SDK field uses British spelling.
		return acpsdk.PromptResponse{}, fmt.Errorf(
			"expected the client to cancel the question, got %+v",
			response.Outcome,
		)
	}
	<-ctx.Done()
	return acpsdk.PromptResponse{StopReason: acpsdk.StopReasonCancelled}, nil
}

func (a *helperACPAgent) SetSessionMode(
	ctx context.Context,
	_ acpsdk.SetSessionModeRequest,
) (acpsdk.SetSessionModeResponse, error) {
	if a.scenario == "stall_mode" {
		<-ctx.Done()
		return acpsdk.SetSessionModeResponse{}, ctx.Err()
	}
	if a.scenario == "mode_mapping_rejected" {
		return acpsdk.SetSessionModeResponse{}, acpsdk.NewInvalidParams("provider refused the session mode")
	}
	return acpsdk.SetSessionModeResponse{}, nil
}

// SetSessionConfigOption emulates provider-specific negotiation and model-dependent option changes.
func (a *helperACPAgent) SetSessionConfigOption(
	ctx context.Context,
	request acpsdk.SetSessionConfigOptionRequest,
) (acpsdk.SetSessionConfigOptionResponse, error) {
	if a.scenario == "stall_config" || (a.scenario == "stall_last_config" &&
		request.ValueId != nil && string(request.ValueId.Value) == "other-model") {
		<-ctx.Done()
		return acpsdk.SetSessionConfigOptionResponse{}, ctx.Err()
	}
	a.configOptionsMu.Lock()
	defer a.configOptionsMu.Unlock()
	if a.scenario == "config_options_stale_update" {
		// Like Claude's adapter, publish pre-change state while the request is outstanding.
		if err := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
			SessionId: "sess-new",
			Update: acpsdk.SessionUpdate{ConfigOptionUpdate: &acpsdk.SessionConfigOptionUpdate{
				ConfigOptions: append([]acpsdk.SessionConfigOption(nil), a.configOptions...),
			}},
		}); err != nil {
			return acpsdk.SetSessionConfigOptionResponse{}, err
		}
	}
	if a.scenario == "config_options_late_update" {
		// Apply the value only in a notification that lands after this response:
		// that is the race the confirmation window exists for. Copy the select
		// option, because the response still has to report the previous value.
		updated := helperConfigOptionsWithCurrent(a.configOptions, "reasoning_effort", "high")
		go func() {
			time.Sleep(10 * time.Millisecond)
			_ = a.conn.SessionUpdate(context.Background(), acpsdk.SessionNotification{
				SessionId: "sess-new",
				Update: acpsdk.SessionUpdate{ConfigOptionUpdate: &acpsdk.SessionConfigOptionUpdate{
					ConfigOptions: updated,
				}},
			})
		}()
		return acpsdk.SetSessionConfigOptionResponse{ConfigOptions: a.configOptions}, nil
	}
	if a.scenario == "full_access_mode_rejected" {
		return acpsdk.SetSessionConfigOptionResponse{}, acpsdk.NewInvalidParams("provider refused the mode")
	}
	if a.scenario == "config_options_unconfirmed" || a.scenario == "triage_config_unconfirmed" {
		return acpsdk.SetSessionConfigOptionResponse{ConfigOptions: a.configOptions}, nil
	}
	if a.scenario == "load_claude_stale_models" {
		if a.filePath == "reject" {
			return acpsdk.SetSessionConfigOptionResponse{}, acpsdk.NewInvalidParams("provider refused the pinned model")
		}
		if a.filePath == "unconfirmed" {
			return acpsdk.SetSessionConfigOptionResponse{ConfigOptions: a.configOptions}, nil
		}
	}
	if request.ValueId != nil {
		configID := string(request.ValueId.ConfigId)
		value := acpsdk.SessionConfigValueId(strings.TrimSpace(string(request.ValueId.Value)))
		if a.scenario == "config_options_reject_speed" && configID == "speed" {
			return acpsdk.SetSessionConfigOptionResponse{}, errors.New("provider rejected speed")
		}
		if a.scenario == "model_specific_config_options" && a.filePath == "late-reasoning" &&
			configID == "model" && value == "other-model" {
			options := helperModelConfigOptions(string(value))
			a.configOptions = options
			go a.announceModelReasoning(context.WithoutCancel(ctx), request.ValueId.SessionId, string(value))
			return acpsdk.SetSessionConfigOptionResponse{ConfigOptions: options}, nil
		}
		if (a.scenario == "model_specific_config_options" || a.scenario == "runtime_config_options") &&
			configID == "model" {
			configOptions := append(
				helperModelConfigOptions(string(value)),
				helperSelectConfigOption("effort", "Reasoning effort", "none", "none", "max"),
			)
			if a.scenario == "model_specific_config_options" && value != "other-model" {
				configOptions = helperModelConfigOptions(string(value))
				if value == "new-model" {
					configOptions = append(
						configOptions,
						helperSelectConfigOption("effort", "Reasoning effort", "low", "low"),
					)
				}
			}
			if a.scenario == "runtime_config_options" {
				configOptions = append(
					configOptions,
					helperSpeedConfigOption("normal"),
					helperSelectConfigOption("context", "Context", "standard", "standard", "large"),
					helperBooleanConfigOption("thinking", "Thinking", false),
				)
			}
			a.configOptions = configOptions
			return acpsdk.SetSessionConfigOptionResponse{
				ConfigOptions: append([]acpsdk.SessionConfigOption(nil), a.configOptions...),
			}, nil
		}
		for index := range a.configOptions {
			if a.configOptions[index].Select == nil || string(a.configOptions[index].Select.Id) != configID {
				continue
			}
			a.configOptions[index].Select.CurrentValue = value
		}
	}
	if request.Boolean != nil {
		configID := string(request.Boolean.ConfigId)
		for index := range a.configOptions {
			if a.configOptions[index].Boolean == nil || string(a.configOptions[index].Boolean.Id) != configID {
				continue
			}
			a.configOptions[index].Boolean.CurrentValue = request.Boolean.Value
		}
	}
	return acpsdk.SetSessionConfigOptionResponse{
		ConfigOptions: append([]acpsdk.SessionConfigOption(nil), a.configOptions...),
	}, nil
}

func (a *helperACPAgent) announceModelReasoning(ctx context.Context, sessionID acpsdk.SessionId, model string) {
	select {
	case <-time.After(200 * time.Millisecond):
	case <-a.conn.Done():
		return
	}
	options := append(
		helperModelConfigOptions(model),
		helperSelectConfigOption("reasoning_effort", "Reasoning effort", "none", "none", "max"),
	)
	a.setHelperConfigOptions(options)
	if err := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
		SessionId: sessionID,
		Update: acpsdk.SessionUpdate{ConfigOptionUpdate: &acpsdk.SessionConfigOptionUpdate{
			ConfigOptions: options,
		}},
	}); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}

func (a *helperACPAgent) initialConfigOptions(
	initial []acpsdk.InitialSessionConfigOption,
) []acpsdk.SessionConfigOption {
	options := append(helperConfigOptions("new-model", "medium"),
		helperBooleanConfigOption("thinking", "Thinking", true))
	for _, entry := range initial {
		if value := entry.ValueId; value != nil {
			if a.scenario == "setup_options_ignore" && value.ConfigId == "model" {
				continue
			}
			options = helperConfigOptionsWithCurrent(options, string(value.ConfigId), string(value.Value))
		}
		if value := entry.Boolean; value != nil && value.ConfigId == "thinking" {
			options[len(options)-1].Boolean.CurrentValue = value.Value
		}
	}
	a.setHelperConfigOptions(options)
	return options
}

func (a *helperACPAgent) setHelperConfigOptions(options []acpsdk.SessionConfigOption) {
	a.configOptionsMu.Lock()
	defer a.configOptionsMu.Unlock()
	a.configOptions = append([]acpsdk.SessionConfigOption(nil), options...)
}

// helperConfigOptionsWithCurrent copies the option list and sets one select value,
// leaving the original options untouched.
func helperConfigOptionsWithCurrent(
	options []acpsdk.SessionConfigOption,
	id string,
	current string,
) []acpsdk.SessionConfigOption {
	updated := append([]acpsdk.SessionConfigOption(nil), options...)
	for index := range updated {
		if updated[index].Select == nil || string(updated[index].Select.Id) != id {
			continue
		}
		selectOption := *updated[index].Select
		selectOption.CurrentValue = acpsdk.SessionConfigValueId(current)
		updated[index].Select = &selectOption
	}
	return updated
}

func helperConfigOptions(modelCurrent string, reasoningCurrent string) []acpsdk.SessionConfigOption {
	options := helperModelConfigOptions(modelCurrent)
	options = append(
		options,
		helperSelectConfigOption(
			"reasoning_effort",
			"Reasoning effort",
			reasoningCurrent,
			"minimal",
			"none",
			"low",
			"medium",
			"high",
			"xhigh",
			"max",
			"ultra",
		),
		helperSpeedConfigOption("normal"),
	)
	return options
}

func helperSpeedConfigOption(current string) acpsdk.SessionConfigOption {
	option := helperSelectConfigOption("speed", "Speed", current, "normal", "fast")
	category := acpsdk.SessionConfigOptionCategory(speedConfigCategory)
	option.Select.Category = &category
	return option
}

func helperBooleanConfigOption(id string, name string, current bool) acpsdk.SessionConfigOption {
	return acpsdk.SessionConfigOption{
		Boolean: &acpsdk.SessionConfigOptionBoolean{
			Id:           acpsdk.SessionConfigId(id),
			Name:         name,
			CurrentValue: current,
			Type:         string(SessionConfigOptionKindBoolean),
		},
	}
}

func sessionConfigOptionFromSDKForTest(t *testing.T, option acpsdk.SessionConfigOption) SessionConfigOption {
	t.Helper()
	converted, ok := sessionConfigOptionFromSDK(option)
	if !ok {
		t.Fatalf("sessionConfigOptionFromSDK(%#v) did not convert", option)
	}
	return converted
}

func reasoningACPProviderConfig() *compozyconfig.ProviderConfig {
	return &compozyconfig.ProviderConfig{
		Models: compozyconfig.ProviderModelsConfig{
			Reasoning: compozyconfig.ProviderReasoningConfig{Apply: compozyconfig.ReasoningApplyACPOption},
		},
	}
}

func helperModelConfigOptions(current string) []acpsdk.SessionConfigOption {
	return []acpsdk.SessionConfigOption{
		helperSelectConfigOption("model", "Model", current, "new-model", "loaded-model", "other-model"),
	}
}

func helperSelectConfigOption(
	id string,
	name string,
	current string,
	values ...string,
) acpsdk.SessionConfigOption {
	selectOptions := make(acpsdk.SessionConfigSelectOptionsUngrouped, 0, len(values))
	for _, value := range values {
		selectOptions = append(selectOptions, acpsdk.SessionConfigSelectOption{
			Value: acpsdk.SessionConfigValueId(value),
			Name:  value,
		})
	}
	return acpsdk.SessionConfigOption{
		Select: &acpsdk.SessionConfigOptionSelect{
			Id:           acpsdk.SessionConfigId(id),
			Name:         name,
			CurrentValue: acpsdk.SessionConfigValueId(current),
			Options: acpsdk.SessionConfigSelectOptions{
				Ungrouped: &selectOptions,
			},
			Type: "select",
		},
	}
}

func helperModeState(id string) *acpsdk.SessionModeState {
	return helperModeStateWithCurrent(id, id)
}

func helperModeStateWithCurrent(current string, available ...string) *acpsdk.SessionModeState {
	modes := make([]acpsdk.SessionMode, 0, len(available))
	for _, id := range available {
		modes = append(modes, acpsdk.SessionMode{
			Id:   acpsdk.SessionModeId(id),
			Name: id,
		})
	}
	return &acpsdk.SessionModeState{
		CurrentModeId:  acpsdk.SessionModeId(current),
		AvailableModes: modes,
	}
}

var _ acpsdk.ExtensionMethodHandler = (*helperACPAgent)(nil)

func (a *helperACPAgent) HandleExtensionMethod(
	ctx context.Context,
	method string,
	params json.RawMessage,
) (any, error) {
	if method != steerExtensionMethod || !strings.HasPrefix(a.scenario, "steering_") {
		return nil, acpsdk.NewMethodNotFound(method)
	}
	var request acpsdk.PromptRequest
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, err
	}
	var steering map[string]string
	if err := request.Meta.Get("steering", &steering); err != nil || steering["idleBehavior"] != "promptRequired" {
		return nil, errors.New("steering must keep idle fallback host-owned")
	}
	switch a.scenario {
	case "steering_failed":
		return wireSteerResponse{Outcome: "failed"}, nil
	case "steering_idle":
		return wireSteerResponse{Outcome: "promptRequired", Reason: "noRunningTurn"}, nil
	case "steering_pending":
		return wireSteerResponse{Outcome: "pending_injection"}, nil
	}
	if len(request.Prompt) == 0 || request.Prompt[0].Text == nil {
		return nil, errors.New("steering requires guidance text")
	}
	if err := a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
		SessionId: request.SessionId, Update: acpsdk.UpdateAgentMessageText(request.Prompt[0].Text.Text),
	}); err != nil {
		return nil, err
	}
	return wireSteerResponse{Outcome: "injected"}, nil
}
