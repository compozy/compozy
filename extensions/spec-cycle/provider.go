package speccycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	conductorRole = "conductor"
	builderRole   = "implementer"
	reviewerRole  = "reviewer"
	panelTitle    = "Spec Cycle"
	panelReadTool = "ext__spec_cycle__panel_read"

	// leadKind keeps the host early-stop alert on the conductor. The conductor supervises the other kinds.
	leadKind = "lead"
)

type hostAPI interface {
	Request(context.Context, sdk.HostAPIMethod, any, any) error
}

type provider struct {
	dataRoot     string
	profile      string
	mu           sync.Mutex
	views        map[string]*panelView
	runs         map[runKey]*panelRun
	badgeMu      sync.Mutex
	badgeFlights map[runKey]chan struct{}
	badges       map[runKey]int
	badgeCtx     context.Context
	badgeCancel  context.CancelFunc
	badgeActive  sync.WaitGroup
	badgeTimers  map[runKey]*badgeRefresh
	attachMu     sync.Mutex
	forge        forgeCache
}

func newProvider(p *provider, options ...sdk.Option) (*sdk.Extension, error) {
	ext := sdk.NewExtension(sdk.ExtensionDefinition{
		Name: Name, Version: "0.8.0", MinCompozyVersion: "0.3.0-beta.1",
		Description: "Spec authoring and agent-led delivery in isolated worktrees.",
		Resources: sdk.DescribeResources{
			Skills: []sdk.DescribeResourcePath{{Path: "skills"}},
			Agents: []sdk.DescribeResourcePath{{Path: "agents"}},
			SessionPanels: []contracts.SessionPanelManifest{{
				ID: Name, Kind: "blocks", Title: panelTitle, Icon: "list-checks", DefaultSize: "45%", Program: true,
				Source: contracts.PanelSource{Tool: panelReadTool},
				Activation: &contracts.PanelActivation{
					Annotation: contracts.PanelAnnotationMatch{Namespace: Name, Kinds: []string{leadKind}},
				},
			}},
		},
		Subprocess: sdk.DescribeSubprocess{
			Command: "{{compozy_executable}}", Args: []string{"__internal", "extension-provider", Name},
		},
		Permissions: sdk.PermissionsConfig{Requires: []sdk.HostAPIMethod{
			sdk.HostAPIMethodSessionsAnnotate, sdk.HostAPIMethodSessionsList, sdk.HostAPIMethodSessionsStatus,
			sdk.HostAPIMethodSessionsEvents, sdk.HostAPIMethodSessionsUsage,
			sdk.HostAPIMethod(contracts.HostAPIMethodPanelsBadge),
			sdk.HostAPIMethod(contracts.HostAPIMethodViewPatch),
		}},
	}, options...)
	if err := sdk.Tool(ext, "attach", sdk.ToolOptions{
		ID:          "ext__spec_cycle__attach",
		Description: "Attach the calling spec-cycle session to its spec directory.",
		Risk:        sdk.RiskMutating,
		InputSchema: json.RawMessage(
			`{"type":"object","properties":{"spec_dir":{"type":"string","minLength":1}},` +
				`"required":["spec_dir"],"additionalProperties":false}`,
		),
	}, p.attachTool); err != nil {
		return nil, fmt.Errorf("register attach tool: %w", err)
	}
	if err := sdk.Tool(ext, "panel_read", sdk.ToolOptions{
		ID:          panelReadTool,
		Description: "Read the Spec Cycle panel for a conductor session.",
		ReadOnly:    true,
		Risk:        sdk.RiskRead,
		InputSchema: json.RawMessage(
			`{"type":"object","properties":{"session_id":{"type":"string","minLength":1},"tab":{"type":"string"},` +
				`"after":{"type":"integer","minimum":0,` +
				`"description":"Activity continuation from the first entry ID, or a legacy Unix timestamp in milliseconds."},` +
				`"limit":{"type":"integer","minimum":0,"maximum":200}},` +
				`"required":["session_id"],"additionalProperties":false}`,
		),
	}, p.readTool); err != nil {
		return nil, fmt.Errorf("register panel read tool: %w", err)
	}
	if err := sdk.Tool(ext, "render_overview", sdk.ToolOptions{
		ID:          "ext__spec_cycle__render_overview",
		Description: "Validate the spec summary and write its approval page. Return the path, stale sources, and warnings.",
		Risk:        sdk.RiskMutating,
		InputSchema: json.RawMessage(
			`{"type":"object","properties":{"spec_dir":{"type":"string","minLength":1},"summary_reviewed":{"type":"boolean"}},"required":["spec_dir"],"additionalProperties":false}`,
		),
	}, p.renderOverviewTool); err != nil {
		return nil, fmt.Errorf("register overview tool: %w", err)
	}
	onSessionChanged := func(ctx context.Context, ext sdk.ExtensionContext, frame sdk.SessionChangedNotification) error {
		p.sessionChanged(ctx, ext.Host, &frame)
		return nil
	}
	if err := sdk.SessionSubscriber(ext, onSessionChanged); err != nil {
		return nil, fmt.Errorf("register session subscriber: %w", err)
	}
	if err := ext.SessionPanel(
		Name,
		sdk.PanelHandlers{Open: p.openPanel, Event: p.panelEvent, Close: p.closePanel},
	); err != nil {
		return nil, fmt.Errorf("register Spec Cycle panel: %w", err)
	}
	return ext, nil
}

func Describe() (contracts.DescribePayload, error) {
	ext, err := newProvider(&provider{})
	if err != nil {
		return contracts.DescribePayload{}, fmt.Errorf("describe Spec Cycle provider: %w", err)
	}
	result, err := ext.Describe()
	if err != nil {
		return contracts.DescribePayload{}, fmt.Errorf("describe extension: %w", err)
	}
	return result, nil
}

func RunProvider(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer) error {
	p := &provider{
		dataRoot: os.Getenv("COMPOZY_EXTENSION_DATA_ROOT"), profile: os.Getenv("COMPOZY_EXTENSION_PROFILE_ID"),
		views: make(map[string]*panelView), runs: make(map[runKey]*panelRun),
	}
	if p.dataRoot == "" || p.profile == "" {
		return errors.New("spec-cycle: daemon extension data root and profile are required")
	}
	ext, err := newProvider(p, sdk.WithStdio(stdin, stdout), sdk.WithStderr(stderr))
	if err != nil {
		return fmt.Errorf("initialize Spec Cycle provider: %w", err)
	}
	p.startBadgeRefreshes(ctx)
	defer p.stopBadgeRefreshes()
	ext.OnReady(func(ctx context.Context, _ *sdk.HostAPI, _ sdk.ExtensionSession) error {
		<-ctx.Done()
		p.stopBadgeRefreshes()
		p.closeViews()
		return nil
	})
	if err := ext.Run(ctx); err != nil {
		return fmt.Errorf("run Spec Cycle provider: %w", err)
	}
	return nil
}
