package swarm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/config"
	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

type sessionHost interface {
	AnnotateSession(context.Context, contracts.SessionsAnnotateParams) (contracts.SessionsAnnotateResult, error)
	CreateChildSession(
		context.Context,
		contracts.SessionsChildCreateParams,
	) (contracts.SessionsChildCreateResult, error)
	PromptSession(context.Context, contracts.SessionsPromptParams) (contracts.SessionPromptResult, error)
	SessionPromptStatus(
		context.Context,
		contracts.SessionPromptStatusParams,
	) (contracts.SessionPromptStatusResult, error)
	ListAnnotatedSessions(context.Context, contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error)
	Request(context.Context, sdk.HostAPIMethod, any, any) error
}

type provider struct {
	stores              *stores
	intents             swarmLocks
	background          backgroundWork
	panelViews          sync.Map
	panelBadges         map[string]contracts.PanelsBadgeParams
	quiescentMu         sync.Mutex
	quiescentWorkspaces map[string]time.Time
	nowFunc             func() time.Time
}

type call struct {
	db            *swarmStore
	host          sessionHost
	workspace     string
	workspaceRoot string
	invocation    string
	caller        sdk.ToolCaller
	subject       string
	sessionID     string
}

func newProvider(p *provider, options ...sdk.Option) (*sdk.Extension, error) {
	ext := sdk.NewExtension(sdk.ExtensionDefinition{
		Name: Name, Version: "0.1.0",
		Description: "Coordinate named member sessions around one objective.",
		Resources: sdk.DescribeResources{
			Skills:        []sdk.DescribeResourcePath{{Path: "skills/swarm/SKILL.md"}},
			Agents:        []sdk.DescribeResourcePath{{Path: "agents"}},
			SessionPanels: []contracts.SessionPanelManifest{swarmPanelManifest()},
		},
		Subprocess: sdk.DescribeSubprocess{
			Command: "{{compozy_executable}}",
			Args:    []string{"__internal", "extension-provider", Name},
		},
		Permissions: sdk.PermissionsConfig{Requires: []sdk.HostAPIMethod{
			sdk.HostAPIMethodAssetsRegister,
			sdk.HostAPIMethodSessionsAnnotate,
			sdk.HostAPIMethodSessionsList,
			sdk.HostAPIMethodSessionsStatus,
			sdk.HostAPIMethodSessionsEvents,
			sdk.HostAPIMethod(contracts.HostAPIMethodPanelsBadge),
			sdk.HostAPIMethod(contracts.HostAPIMethodViewPatch),
			sdk.HostAPIMethodSessionsUsage,
			sdk.HostAPIMethodSessionsUsageSummary,
			sdk.HostAPIMethodSessionsChildrenCreate,
			sdk.HostAPIMethodSessionsPrompt,
			sdk.HostAPIMethodSessionsPromptStatus,
			sdk.HostAPIMethodSessionsStop,
			sdk.HostAPIMethodSessionsArchive,
			sdk.HostAPIMethodWorktreesGet,
			sdk.HostAPIMethodWorktreesRemove,
			cancelInputMethod,
			sdk.HostAPIMethod(contracts.HostAPIMethodSessionsRuntimeSet),
		}},
	}, options...)
	if err := registerTools(ext, p); err != nil {
		return nil, err
	}
	if err := sdk.SessionSubscriber(ext, func(
		_ context.Context, _ sdk.ExtensionContext, frame sdk.SessionChangedNotification,
	) error {
		p.queueSessionChange(&frame)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := ext.SessionPanel(Name, p.panelHandlers()); err != nil {
		return nil, err
	}
	return ext, nil
}

func Describe() (contracts.DescribePayload, error) {
	ext, err := newProvider(nil)
	if err != nil {
		return contracts.DescribePayload{}, err
	}
	return ext.Describe()
}

func RunProvider(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer) error {
	return runProviderWithOptions(ctx, stdin, stdout, stderr, runtimeOptions{})
}

func runProviderWithOptions(
	ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, options runtimeOptions,
) (err error) {
	options = options.resolved()
	root, profile := os.Getenv("COMPOZY_EXTENSION_DATA_ROOT"), os.Getenv("COMPOZY_EXTENSION_PROFILE_ID")
	if root == "" || profile == "" {
		return errors.New("swarm: daemon extension data root and profile are required")
	}
	p := &provider{
		stores: &stores{
			options: &options,
			paths:   config.HomePaths{ExtensionDataRoot: root}, profile: profile, opened: make(map[string]*swarmStore),
		},
	}
	defer func() { err = errors.Join(err, p.stores.close()) }()
	ext, err := newProvider(p, sdk.WithStdio(stdin, stdout), sdk.WithStderr(stderr))
	if err != nil {
		return err
	}
	ext.OnReady(func(ctx context.Context, host *sdk.HostAPI, _ sdk.ExtensionSession) error {
		return p.runReconciliation(ctx, host)
	})
	return ext.Run(ctx)
}

func register[I, O any](
	ext *sdk.Extension, p *provider, name, description string, schema json.RawMessage, readOnly bool,
	handle func(context.Context, call, I) (O, error),
) error {
	risk := sdk.RiskMutating
	if readOnly {
		risk = sdk.RiskRead
	}
	switch name {
	case "finish", "retire", "stop":
		risk = sdk.RiskDestructive
	}
	opts := sdk.ToolOptions{
		ID: sdk.ToolID("ext__swarm__" + name), Description: description,
		ReadOnly: readOnly, Risk: risk, InputSchema: schema,
	}
	return sdk.Tool(ext, name, opts, func(ctx context.Context, req sdk.ToolRequest[I]) (sdk.ToolResult, error) {
		if req.TrustedWorkspace == nil || req.TrustedWorkspace.ID == "" {
			return sdk.EmptyResult(), forbidden("a daemon-authenticated workspace")
		}
		workspace := req.TrustedWorkspace.ID
		db, err := p.stores.open(ctx, workspace)
		if err != nil {
			return sdk.EmptyResult(), fmt.Errorf("open swarm store: %w", err)
		}
		result, err := handle(ctx, call{
			db: db, host: pacedHost{sessionHost: req.Host, budget: &db.hostBudget},
			workspace: workspace, workspaceRoot: req.TrustedWorkspace.Root,
			invocation: req.InvocationID, caller: req.Caller, subject: req.SubjectSessionID, sessionID: req.SessionID,
		}, req.Input)
		if !readOnly {
			p.markWorkspaceActive(workspace)
			p.queueCallerPanelRefresh(workspace, req.Caller)
		}
		if err != nil {
			return sdk.EmptyResult(), err
		}
		return sdk.StructuredResult(result)
	})
}
