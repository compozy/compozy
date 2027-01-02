package daemon

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/contentscan"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/outboundpolicy"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/vault"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const automationReaderUnavailable = "source_kind_unavailable"

func (d *Daemon) automationSourceReader(state *bootState) func(
	context.Context, automation.PrecheckOwner, jsontext.Value, bool,
) (source.Result, error) {
	return func(
		ctx context.Context, owner automation.PrecheckOwner, position jsontext.Value, dry bool,
	) (source.Result, error) {
		active := state.currentConfig()
		cfg := active.Agents.Heartbeat.Sources
		timeout, err := time.ParseDuration(active.Automation.Prechecks.Timeout)
		if err != nil || timeout <= 0 {
			timeout = cfg.Timeout
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		owner.ProfileID = cmp.Or(owner.ProfileID, store.DefaultProfileID)
		req := source.Request{
			Version: 1, SourceID: owner.ID, Kind: owner.Precheck.Kind, Params: owner.Precheck.With,
			State: position, Now: d.now(), DryRun: dry,
			Limits: source.Limits{MaxItems: cfg.MaxItems, MaxOutputBytes: cfg.MaxOutputBytes,
				MaxSummaryBytes: source.SummaryBytes, MaxStateBytes: cfg.MaxStateBytes},
		}
		reader := source.PrecheckReader{ProfileID: owner.ProfileID}
		if strings.Contains(req.Kind, "/") {
			// Automation starts before the extension manager publishes its catalog.
			if !d.serving.Load() {
				return source.Result{}, source.Failure("source_starting", "the extension catalog is not ready")
			}
			if req.Kind == "github/issues" && owner.Kind == "trigger" {
				req.Kind = "forge-github/issues"
			}
			if poller, ok := state.currentExtensionRuntime().(source.ExtensionPoller); ok {
				reader.Extensions = poller
			}
		}
		reader.Scripts = &source.ScriptRunner{
			Agent: owner.Agent, ProfileID: owner.ProfileID, Timeout: timeout, ScriptsEnabled: cfg.ScriptsEnabled,
			MaxOutputBytes: cfg.MaxOutputBytes, EnvAllow: cfg.EnvAllow,
		}
		if err := automationReaderWorkspace(ctx, state, owner, &req, reader.Scripts); err != nil {
			return source.Result{}, err
		}
		if req.Kind == "http" {
			client := outboundpolicy.NewHTTPClient(nil, outboundpolicy.New(false), timeout, 0)
			defer client.CloseIdleConnections()
			get := automationHTTPReader{client: client, secrets: state.providerVault}
			defer get.release()
			reader.Get = get.read
		}
		if req.Kind == "mcp" {
			reader.CallMCP = automationMCPReader(state.toolRegistry, owner)
		}
		result, err := reader.Read(ctx, req)
		if err != nil {
			return source.Result{}, err
		}
		if err := scanAutomationItems(result.Items); err != nil {
			return source.Result{}, err
		}
		if err := source.ValidateResult(result, req.Limits); err != nil {
			return source.Result{}, err
		}
		return result, nil
	}
}

func automationReaderWorkspace(
	ctx context.Context,
	state *bootState,
	owner automation.PrecheckOwner,
	req *source.Request,
	runner *source.ScriptRunner,
) error {
	if owner.WorkspaceID == "" {
		return nil
	}
	if state.workspaceResolver == nil || state.profiles == nil {
		return source.Failure(automationReaderUnavailable, "the project resolver is unavailable")
	}
	definitions := instanceDefinitions{workspaces: state.workspaceResolver, profiles: state.profiles}
	workspace, err := definitions.resolveWorkspace(ctx, owner.ProfileID, owner.WorkspaceID)
	if err != nil {
		return err
	}
	if workspace.ID != owner.WorkspaceID || workspace.ProfileID != owner.ProfileID || workspace.RootDir == "" {
		return source.Failure(automationReaderUnavailable, "the project or profile changed")
	}
	req.Workspace = source.WorkspaceRef{ID: owner.WorkspaceID, RootDir: workspace.RootDir}
	if req.Kind != "script" || owner.Agent == "" {
		return nil
	}
	catalog := agentCatalogDependency(state.agentCatalog)
	artifacts, err := catalog.ResolveAgentArtifacts(owner.Agent, &workspace)
	if err != nil {
		return err
	}
	if artifacts.PackageOwned || artifacts.Agent.SourcePath == "" {
		return source.Failure("source_script_invalid", "the agent cannot supply a local script")
	}
	runner.DefinitionDir = filepath.Dir(artifacts.Agent.SourcePath)
	return nil
}

type automationHTTPReader struct {
	client     *http.Client
	secrets    *vault.Service
	unregister func()
}

func (r *automationHTTPReader) release() {
	if r.unregister != nil {
		r.unregister()
	}
}

func (r *automationHTTPReader) read(req *http.Request, ref string) (*http.Response, error) {
	if ref != "" {
		missing := source.Failure("source_credential_absent", "the precheck requires a Vault secret")
		if r.secrets == nil || vault.ValidateSecretRefNamespace(ref, "automation") != nil {
			return nil, missing
		}
		secret, err := r.secrets.ResolveRef(req.Context(), ref)
		if err != nil || secret == "" {
			return nil, missing
		}
		r.unregister = diagnostics.RegisterRequiredSecret(secret)
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	// #nosec G704 -- outboundpolicy checks the URL, redirects and resolved addresses before dialing.
	response, err := r.client.Do(req)
	if errors.Is(err, outboundpolicy.ErrBlockedDestination) {
		return nil, source.Failure("precheck_private_address", "the precheck requires a public address")
	}
	if err != nil {
		return nil, source.Failure("source_http_failed", "the HTTPS request failed")
	}
	// A server can copy the authorization header into a validator.
	for _, header := range []string{"ETag", "Last-Modified"} {
		value := response.Header.Get(header)
		if diagnostics.RedactExact(value) != value {
			response.Header.Del(header)
		}
	}
	return response, nil
}

func automationMCPReader(registry loopEffectToolCaller, owner automation.PrecheckOwner) func(
	context.Context, string, jsontext.Value,
) (jsontext.Value, error) {
	scope := tools.Scope{
		ProfileID: owner.ProfileID, WorkspaceID: owner.WorkspaceID, Automation: true,
		AgentName: owner.Agent, ActorKind: string(workspaceaccess.ActorDaemon),
	}
	return func(ctx context.Context, name string, arguments jsontext.Value) (jsontext.Value, error) {
		id := tools.ToolID(name)
		if registry == nil {
			return nil, source.Failure(automationReaderUnavailable, "the tool registry is unavailable")
		}
		view, err := registry.Get(ctx, scope, id)
		if err != nil {
			return nil, source.Failure(automationReaderUnavailable, "the MCP tool is unavailable")
		}
		if view.Descriptor.Backend.Kind != tools.BackendMCP || view.Descriptor.Source.Kind != tools.SourceMCP ||
			!view.Decision.Callable || view.Decision.ApprovalRequired ||
			view.Descriptor.Destructive || view.Descriptor.Payment || view.Descriptor.RequiresInteraction {
			return nil, source.Failure("precheck_not_approved", "the MCP tool cannot run as a precheck")
		}
		callID, err := store.NewID("precheck")
		if err != nil {
			return nil, err
		}
		result, err := registry.Call(ctx, scope, tools.CallRequest{
			ToolID:        id,
			ToolCallID:    callID,
			CorrelationID: owner.ID,
			ActorKind:     scope.ActorKind,
			WorkspaceID:   scope.WorkspaceID,
			ProfileID:     scope.ProfileID,
			AgentName:     scope.AgentName,
			Input:         arguments,
		})
		if err != nil || strings.TrimSpace(string(result.Metadata["is_error"])) == boundaryTrueKey {
			return nil, source.Failure("source_mcp_failed", "the MCP call failed")
		}
		if result.Truncated || len(result.Artifacts) > 0 {
			return nil, source.Failure("source_output_too_large", "the MCP response is incomplete")
		}
		if len(result.Structured) > 0 {
			return result.Structured.Clone(), nil
		}
		return jsonv2.Marshal(result.Content)
	}
}

func scanAutomationItems(items []source.Item) error {
	for i := range items {
		item := &items[i]
		var scan contentscan.Result
		if scan.Text(item.Key) != item.Key || scan.Text(item.CaseKey) != item.CaseKey {
			return source.Failure("source_content_held", "the content scan blocked an item key")
		}
		item.Title = diagnostics.Redact(scan.Text(item.Title))
		item.Summary = diagnostics.Redact(scan.Text(item.Summary))
		item.URL = diagnostics.Redact(scan.Text(item.URL))
		if len(item.Attributes) > 0 {
			raw := scan.JSON(item.Attributes)
			redacted, err := diagnostics.RedactJSON(raw)
			if err != nil {
				return source.Failure("source_output_invalid", "invalid item attributes")
			}
			item.Attributes = redacted
		}
		if scan.Rule != "" {
			return source.Failure("source_content_held", "the content scan blocked a precheck item")
		}
	}
	return nil
}

func (d *Daemon) automationTemplateCatalog(
	state *bootState,
) func(context.Context, source.CatalogScope) ([]automation.TriggerTemplate, error) {
	return func(ctx context.Context, scope source.CatalogScope) ([]automation.TriggerTemplate, error) {
		if !d.serving.Load() {
			return nil, source.Failure("source_starting", "the extension catalog is not ready")
		}
		catalog, ok := state.currentExtensionRuntime().(interface {
			AutomationTemplates(context.Context, source.CatalogScope) ([]automation.TriggerTemplate, error)
		})
		if !ok {
			return nil, nil
		}
		return catalog.AutomationTemplates(ctx, scope)
	}
}
