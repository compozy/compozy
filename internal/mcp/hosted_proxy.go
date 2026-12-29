package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/tools/toolcatalog"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	hostedProxyAudioKey = "audio"
	hostedProxyImageKey = "image"
	hostedProxyTextKey  = "text"
)

var hostedServerToolFingerprints sync.Map
var hostedSDKTools toolcatalog.Interner[string, sdkmcp.Tool]

type hostedToolRegistry interface {
	AddTool(tool *sdkmcp.Tool, handler sdkmcp.ToolHandler)
	RemoveTools(names ...string)
}

// HostedProjectionHandler receives projection snapshots from the daemon stream.
type HostedProjectionHandler func(HostedProjectionResponse) error

// HostedProxyClient is the UDS client surface consumed by the hosted stdio proxy.
type HostedProxyClient interface {
	ReportHostedMCPServed(context.Context, HostedServedRequest) error
	BindHostedMCP(ctx context.Context, req HostedBindRequest) (HostedBindResponse, error)
	HostedMCPProjection(ctx context.Context, bindID string) (HostedProjectionResponse, error)
	RefreshHostedMCPProjection(ctx context.Context, bindID, digest string) (HostedProjectionResponse, error)
	StreamHostedMCPProjection(
		ctx context.Context,
		bindID string,
		lastDigest string,
		handler HostedProjectionHandler,
	) error
	CallHostedMCP(ctx context.Context, req HostedCallRequest) (HostedCallResponse, error)
	ReleaseHostedMCP(ctx context.Context, req HostedReleaseRequest) error
}

// HostedProxyOptions configures one `compozy tool mcp` stdio proxy process.
type HostedProxyOptions struct {
	ToolListThreshold int
	Catalog           bool
	SessionID         string
	Nonce             string
	Stdin             io.Reader
	Stdout            io.Writer
	Stderr            io.Writer
	Version           string

	// DiscoveryRefreshTimeout defaults to 250 ms when nonpositive.
	DiscoveryRefreshTimeout time.Duration
	// PendingDiscoveryTTL defaults to 30 s when nonpositive.
	PendingDiscoveryTTL time.Duration

	// TrimMemory runs once the proxy is idle after it applies or lists a projection. Nil disables it.
	TrimMemory func()
}

// RunHostedProxy binds to the daemon and serves hosted Compozy tools over MCP stdio.
func RunHostedProxy(ctx context.Context, client HostedProxyClient, opts HostedProxyOptions) error {
	if ctx == nil {
		return errors.New("mcp: proxy context is required")
	}
	if client == nil {
		return errors.New("mcp: proxy client is required")
	}
	sessionID := strings.TrimSpace(opts.SessionID)
	if sessionID == "" {
		return ErrHostedSessionRequired
	}
	nonce := strings.TrimSpace(opts.Nonce)
	if nonce == "" {
		return ErrHostedNonceRequired
	}
	stdin := opts.Stdin
	if stdin == nil {
		return errors.New("mcp: proxy stdin is required")
	}
	stdout := opts.Stdout
	if stdout == nil {
		return errors.New("mcp: proxy stdout is required")
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	version := strings.TrimSpace(opts.Version)
	if version == "" {
		version = "0.0.0"
	}

	bind, err := bindHostedMCPWithDialRetry(ctx, client, HostedBindRequest{SessionID: sessionID, Nonce: nonce})
	if err != nil {
		return err
	}
	defer func() {
		releaseErr := client.ReleaseHostedMCP(context.Background(), HostedReleaseRequest{BindID: bind.BindID})
		if releaseErr != nil {
			slog.New(slog.NewTextHandler(stderr, nil)).Error("hosted MCP release failed", "error", releaseErr)
		}
	}()

	mcpServer, catalog := newHostedServer(client, opts, bind, version, false)
	defer hostedServerToolFingerprints.Delete(mcpServer)
	defer catalog.memory.stop()
	// The server owns its registered tools, so the process does not keep the decoded projection too.
	bind.Tools, bind.Catalog = nil, tools.AdvertisedCatalog{}
	budgeted := catalog.budgeted()
	if budgeted {
		stdout = hostedListOutput{Writer: stdout, catalog: catalog}
	}

	proxyCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var streamWG sync.WaitGroup
	streamWG.Go(func() { streamHostedProjectionCatalog(proxyCtx, client, mcpServer, bind, catalog) })

	transport := hostedIdentityTransport{
		Transport:     &sdkmcp.IOTransport{Reader: io.NopCloser(stdin), Writer: nopWriteCloser{Writer: stdout}},
		trackLists:    budgeted,
		subscriptions: catalog.subscriptions,
		freshness:     catalog.freshness,
	}
	err = mcpServer.Run(proxyCtx, hostedProviderProtocolTransport{Transport: transport})
	cancel()
	streamWG.Wait()
	return err
}

func streamHostedProjection(
	ctx context.Context,
	client HostedProxyClient,
	mcpServer *sdkmcp.Server,
	initial HostedBindResponse,
) {
	streamHostedProjectionCatalog(ctx, client, mcpServer, initial, &hostedProxyCatalog{catalog: initial.Catalog})
}

func streamHostedProjectionCatalog(
	ctx context.Context, client HostedProxyClient, mcpServer *sdkmcp.Server,
	initial HostedBindResponse, catalog *hostedProxyCatalog,
) {
	lastDigest := strings.TrimSpace(initial.Digest)
	for {
		err := client.StreamHostedMCPProjection(
			ctx,
			initial.BindID,
			lastDigest,
			func(snapshot HostedProjectionResponse) error {
				if strings.TrimSpace(snapshot.Digest) == "" || snapshot.Digest == lastDigest {
					return nil
				}
				lastDigest = snapshot.Digest
				catalog.apply(mcpServer, client, initial.BindID, snapshot)
				return nil
			},
		)
		if ctx.Err() != nil || errors.Is(err, ErrHostedBindNotFound) || errors.Is(err, ErrHostedBindRequired) {
			return
		}
		// A refresh failure is not a provider disconnect. Calls still go through the
		// daemon's current authorization, and the next stream rebuild repairs discovery.
		if err != nil {
			slog.Warn(
				"mcp: hosted projection stream interrupted; reconnecting",
				"error",
				diagnostics.RedactAndBound(err.Error(), 1024),
			)
		}
		retry := time.NewTimer(HostedProjectionFallbackRefresh)
		select {
		case <-ctx.Done():
			retry.Stop()
			return
		case <-retry.C:
		}
	}
}

func applyHostedTools(
	mcpServer *sdkmcp.Server,
	client HostedProxyClient,
	bindID string,
	views []tools.ToolView,
) bool {
	if mcpServer == nil {
		return false
	}
	previous := hostedToolFingerprints(mcpServer)
	next := reconcileHostedTools(mcpServer, client, bindID, previous, views)
	setHostedToolFingerprints(mcpServer, next)
	return hostedToolFingerprintsChanged(previous, next)
}

func reconcileHostedTools(
	registry hostedToolRegistry,
	client HostedProxyClient,
	bindID string,
	previous map[string]string,
	views []tools.ToolView,
) map[string]string {
	return reconcileHostedListing(registry, client, bindID, previous, hostedListing{views: views})
}

func reconcileHostedListing(
	registry hostedToolRegistry,
	client HostedProxyClient,
	bindID string,
	previous map[string]string,
	listing hostedListing,
) map[string]string {
	next := make(map[string]string, len(listing.views))
	for i := range listing.views {
		view := &listing.views[i]
		id := view.Descriptor.ID
		tool := hostedMCPTool(view.Descriptor)
		if id == tools.ToolIDToolCall && listing.catalog {
			tool.Meta["anthropic/alwaysLoad"] = true
		}
		if id == tools.ToolIDToolSearch {
			tool.Description += listing.directory
		}
		next[tool.Name] = registerHostedTool(
			registry, client, bindID, view.Descriptor, &tool, previous[tool.Name], listing.discover,
		)
	}
	stale := make([]string, 0, len(previous))
	for name := range previous {
		if _, retained := next[name]; !retained {
			stale = append(stale, name)
		}
	}
	if len(stale) > 0 {
		registry.RemoveTools(stale...)
	}
	return next
}

func registerHostedTool(
	registry hostedToolRegistry, client HostedProxyClient, bindID string,
	descriptor tools.Descriptor, tool *sdkmcp.Tool, previousFingerprint string, discover hostedDiscovery,
) string {
	requiresStructured := descriptor.RequiresStructuredResult()
	fingerprint := hostedToolFingerprint(tool, requiresStructured)
	if fingerprint == "" || fingerprint != previousFingerprint {
		if fingerprint != "" {
			shared, err := hostedSDKTools.Intern(fingerprint, func() (*sdkmcp.Tool, error) { return tool, nil })
			if err == nil {
				tool = shared
			}
		}
		registry.AddTool(tool, func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			return callHostedTool(ctx, client, bindID, requiresStructured, req, discover)
		})
	}
	return fingerprint
}

func hostedMCPTool(descriptor tools.Descriptor) sdkmcp.Tool {
	name := descriptor.ID.String()
	readOnly := descriptor.ReadOnly
	destructive := new(descriptor.Destructive)
	if descriptor.ID == tools.ToolIDToolCall {
		destructive = nil
		readOnly = false
	}
	openWorld := descriptor.OpenWorld
	var outputSchema any
	if descriptor.Backend.Kind != tools.BackendNativeGo {
		outputSchema = hostedOutputSchema(descriptor.OutputSchema)
	}
	return sdkmcp.Tool{
		OutputSchema: outputSchema,
		Name:         name,
		Title:        descriptor.Presentation().DisplayTitle,
		Description:  hostedToolDescription(descriptor),
		InputSchema:  cloneRaw(descriptor.InputSchema),
		Annotations: &sdkmcp.ToolAnnotations{
			Title:           descriptor.Presentation().DisplayTitle,
			ReadOnlyHint:    readOnly,
			IdempotentHint:  descriptor.ExecutionMetadata().Idempotent,
			DestructiveHint: destructive,
			OpenWorldHint:   &openWorld,
		},
		Meta: hostedToolMeta(descriptor),
	}
}

func hostedToolFingerprint(tool *sdkmcp.Tool, requiresStructured bool) string {
	payload, err := json.Marshal(struct {
		Tool               *sdkmcp.Tool
		RequiresStructured bool
	}{tool, requiresStructured})
	if err != nil {
		// Invalid raw schema JSON cannot be fingerprinted safely. An empty
		// fingerprint conservatively re-registers the tool on the next projection.
		return ""
	}
	digest := sha256.Sum256(payload)
	return fmt.Sprintf("%x", digest)
}

func callHostedTool(
	ctx context.Context,
	client HostedProxyClient,
	bindID string,
	requiresStructured bool,
	req *sdkmcp.CallToolRequest,
	discover hostedDiscovery,
) (*sdkmcp.CallToolResult, error) {
	rawInput, err := rawArguments(req.Params.Arguments)
	if err != nil {
		return &sdkmcp.CallToolResult{
			Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: err.Error()}},
			IsError: true,
		}, nil
	}
	progress := startHostedToolProgress(ctx, req)
	defer progress()
	discoverTools := discover != nil && tools.IsCatalogDiscoveryTool(tools.ToolID(req.Params.Name))
	response, err := client.CallHostedMCP(ctx, HostedCallRequest{
		BindID:        bindID,
		ToolName:      req.Params.Name,
		ToolCallID:    hostedToolCallID(req),
		CorrelationID: hostedCallIdentity(bindID, hostedRequestIdentity(req)),
		Input:         rawInput,
		DiscoverTools: discoverTools,
	})
	if err != nil {
		if partial, ok, partialErr := hostedToolPartialErrorResult(err); ok {
			if partialErr != nil {
				return &sdkmcp.CallToolResult{
					Content: []sdkmcp.Content{
						&sdkmcp.TextContent{Text: hostedToolErrorMessage(partialErr)},
					},
					IsError: true,
				}, nil
			}
			return partial, nil
		}
		return &sdkmcp.CallToolResult{
			Content: []sdkmcp.Content{
				&sdkmcp.TextContent{Text: hostedToolErrorMessage(err)},
			},
			StructuredContent: hostedToolErrorStructuredContent(err),
			IsError:           true,
		}, nil
	}
	if response.EffectiveToolID != "" {
		requiresStructured = response.RequiresStructured
	}
	render := hostedToolResult
	if requiresStructured {
		render = hostedDeclaredToolResult
	}
	result, err := render(response.Result)
	if discoverTools && err == nil && !result.IsError {
		if pending := discover(ctx, response.DiscoveredToolIDs); pending > 0 {
			result.Content = append([]sdkmcp.Content{&sdkmcp.TextContent{Text: fmt.Sprintf(
				"The hosted MCP tool list is still refreshing for %d returned tools. "+
					"If a new name is unavailable, retry discovery after the list refreshes.", pending,
			)}}, result.Content...)
		}
	}
	return result, err
}

func hostedToolDescription(descriptor tools.Descriptor) string {
	short := strings.HasSuffix(descriptor.Description, shortSchemaNotice)
	if short {
		descriptor.Description = strings.TrimSuffix(descriptor.Description, shortSchemaNotice)
	}
	sections := make([]string, 0, 2)
	if title := strings.TrimSpace(descriptor.Presentation().DisplayTitle); title != "" {
		if description := strings.TrimSpace(descriptor.Description); description != "" {
			sections = append(sections, title+"\n\n"+description)
		} else {
			sections = append(sections, title)
		}
	} else if description := strings.TrimSpace(descriptor.Description); description != "" {
		sections = append(sections, description)
	}

	if id := strings.TrimSpace(descriptor.ID.String()); id != "" {
		sections = append(sections, "Compozy canonical tool ID: "+id)
	}

	if short {
		sections = append(sections, shortSchemaNotice)
	}
	return strings.Join(sections, "\n\n")
}

func hostedSearchHint(descriptor tools.Descriptor) string {
	values := make([]string, 0, 6+len(descriptor.SearchHints)+len(descriptor.Tags)+len(descriptor.Toolsets))
	if id := strings.TrimSpace(descriptor.ID.String()); id != "" {
		values = append(values, id)
	}
	if title := strings.TrimSpace(descriptor.Presentation().DisplayTitle); title != "" {
		values = append(values, title)
	}
	if description := strings.TrimSpace(descriptor.Description); description != "" {
		values = append(values, description)
	}
	values = append(values, cleanedValues(descriptor.SearchHints)...)
	values = append(values, cleanedValues(descriptor.Tags)...)
	for _, toolset := range descriptor.Toolsets {
		if value := strings.TrimSpace(toolset.String()); value != "" {
			values = append(values, value)
		}
	}
	return strings.Join(values, " | ")
}

func cleanedValues(values []string) []string {
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	return cleaned
}

func rawArguments(args any) (json.RawMessage, error) {
	if args == nil {
		return json.RawMessage(`{}`), nil
	}
	if raw, ok := args.(json.RawMessage); ok {
		return cloneRaw(raw), nil
	}
	payload, err := json.Marshal(args)
	if err != nil {
		return nil, fmt.Errorf("mcp: marshal hosted MCP arguments: %w", err)
	}
	if len(payload) == 0 || string(payload) == jsonNullLiteral {
		return json.RawMessage(`{}`), nil
	}
	return json.RawMessage(payload), nil
}

func hostedToolCallID(req *sdkmcp.CallToolRequest) string {
	if req == nil || req.Params == nil || req.Params.Meta == nil {
		return ""
	}
	if value, ok := req.Params.Meta["toolCallId"]; ok {
		if text, ok := value.(string); ok {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

func hostedToolFingerprints(server *sdkmcp.Server) map[string]string {
	if server == nil {
		return nil
	}
	value, ok := hostedServerToolFingerprints.Load(server)
	if !ok {
		return nil
	}
	fingerprints, ok := value.(map[string]string)
	if !ok {
		return nil
	}
	return maps.Clone(fingerprints)
}

func setHostedToolFingerprints(server *sdkmcp.Server, fingerprints map[string]string) {
	hostedServerToolFingerprints.Store(server, maps.Clone(fingerprints))
}

func hostedRequestIdentity(req *sdkmcp.CallToolRequest) string {
	if req == nil || req.Params == nil {
		return ""
	}
	id, ok := req.Params.Meta[hostedRequestIDMeta].(string)
	if !ok {
		return ""
	}
	return id
}
