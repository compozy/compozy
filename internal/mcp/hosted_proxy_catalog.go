package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/tools"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	mcpToolsCallMethod                   = "tools/call"
	defaultHostedDiscoveryRefreshTimeout = 250 * time.Millisecond
	defaultHostedPendingDiscoveryTTL     = 30 * time.Second
)

type hostedProxyCatalog struct {
	heldActions bool
	listMu      sync.Mutex
	mu          sync.Mutex

	threshold               int
	catalogMode             bool
	discoveryRefreshTimeout time.Duration
	pendingDiscoveryTTL     time.Duration

	server           *sdkmcp.Server
	projectionDigest string
	catalog          tools.AdvertisedCatalog
	freshness        *hostedListFreshness
	search           *tools.Descriptor
	listed           map[string]string
	listedAt         map[string]uint64
	deferred         map[tools.ToolID]*tools.ToolView

	directory     map[string]int
	pending       map[tools.ToolID]time.Time
	changed       chan struct{}
	delivery      hostedListDelivery
	memory        *hostedMemoryTrim
	subscriptions *hostedSubscriptionGate
}

func newHostedProxyCatalog(opts HostedProxyOptions) *hostedProxyCatalog {
	if opts.DiscoveryRefreshTimeout <= 0 {
		opts.DiscoveryRefreshTimeout = defaultHostedDiscoveryRefreshTimeout
	}
	if opts.PendingDiscoveryTTL <= 0 {
		opts.PendingDiscoveryTTL = defaultHostedPendingDiscoveryTTL
	}
	return &hostedProxyCatalog{
		threshold:               opts.ToolListThreshold,
		catalogMode:             opts.Catalog,
		discoveryRefreshTimeout: opts.DiscoveryRefreshTimeout,
		pendingDiscoveryTTL:     opts.PendingDiscoveryTTL,
		memory:                  newHostedMemoryTrim(opts.TrimMemory),
		freshness:               newHostedListFreshness(),
		subscriptions:           newHostedSubscriptionGate(),
	}
}

func (c *hostedProxyCatalog) budgeted() bool {
	return c.threshold > 0 && !c.catalogMode
}

// apply returns only the tools that the direct listing cut from this projection.
func (c *hostedProxyCatalog) apply(
	server *sdkmcp.Server, client HostedProxyClient, bindID string, projection HostedProjectionResponse,
) []tools.ToolView {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.applyLocked(server, client, bindID, projection)
}

func (c *hostedProxyCatalog) applyLocked(
	server *sdkmcp.Server, client HostedProxyClient, bindID string, projection HostedProjectionResponse,
) []tools.ToolView {
	c.server = server
	c.projectionDigest = projection.Digest
	full := tools.NewAdvertisedCatalog(projection.Tools)
	var changed bool
	var overflow []tools.ToolView
	switch {
	case c.catalogMode:
		listed, counts, cut := catalogListing(projection.Tools)
		overflow = cut
		listing := hostedListing{views: listed, catalog: true}
		// MCP sends instructions only at initialization. A new tools/list can read the current directory.
		if len(counts) > 0 {
			listing.directory = "\n\n" + catalogSourceDirectory(counts)
		} else if len(overflow) > 0 {
			listing.directory = "\n\n" + hostedDirectLimitNotice(listed)
		}
		next := reconcileHostedListing(server, client, bindID, c.listed, listing)
		changed = hostedToolFingerprintsChanged(c.listed, next)
		c.listed = next
	case c.budgeted():
		before := c.delivery.revision
		c.applyBudgetedListing(server, client, bindID, projection.Tools, full.Digest)
		changed = c.delivery.revision != before
	default:
		changed = applyHostedTools(server, client, bindID, projection.Tools)
	}
	if changed || full.Digest != c.catalog.Digest || full.NativeDigest != c.catalog.NativeDigest {
		c.freshness.advanceCatalog()
	}
	c.catalog = full
	c.memory.schedule()
	return overflow
}

func (c *hostedProxyCatalog) middleware(client HostedProxyClient, bindID string) sdkmcp.Middleware {
	return func(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
		return func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
			if method != mcpToolsListMethod {
				return next(ctx, method, req)
			}
			defer c.memory.schedule()
			if err := c.subscriptions.wait(ctx); err != nil {
				return nil, fmt.Errorf("mcp: wait for hosted subscription acknowledgment: %w", err)
			}
			// Serialize snapshots and receipts so an older digest cannot overwrite a newer one.
			c.listMu.Lock()
			defer c.listMu.Unlock()
			result, digest, version, err := c.refreshedList(ctx, client, bindID, next, req)
			if err != nil {
				return result, err
			}
			if err := client.ReportHostedMCPServed(
				ctx,
				HostedServedRequest{BindID: bindID, Digest: digest},
			); err != nil {
				slog.WarnContext(ctx, "mcp.hosted.served_receipt_failed", "bind_id", bindID, "error", err)
			}
			// A newer projection applied while the receipt was in flight may already have
			// emitted tools/list_changed; omit TTL so MCP 2026 clients do not cache stale data.
			if c.freshness.stale(version) {
				result = uncachedHostedListResult(result)
			}
			if c.heldActions {
				result = heldListResult(result)
			}
			return result, nil
		}
	}
}

// A held call returns an approval ticket instead of the backend result. SDK tools can be shared across binds.
func heldListResult(result sdkmcp.Result) sdkmcp.Result {
	list, ok := result.(*sdkmcp.ListToolsResult)
	if !ok || list == nil {
		return result
	}
	out := *list
	out.Tools = append([]*sdkmcp.Tool(nil), list.Tools...)
	for i, tool := range out.Tools {
		if tool != nil && tool.OutputSchema != nil {
			copyTool := *tool
			copyTool.OutputSchema = nil
			out.Tools[i] = &copyTool
		}
	}
	return &out
}

func hostedToolFingerprintsChanged(previous, next map[string]string) bool {
	if !maps.Equal(previous, next) {
		return true
	}
	for _, fingerprint := range next {
		if fingerprint == "" {
			return true
		}
	}
	return false
}

func hostedListRequestID(req sdkmcp.Request) string {
	if req == nil || req.GetExtra() == nil {
		return ""
	}
	return req.GetExtra().Header.Get(hostedListRequestHeader)
}

func uncachedHostedListResult(result sdkmcp.Result) sdkmcp.Result {
	list, ok := result.(*sdkmcp.ListToolsResult)
	if !ok || list == nil || list.TTLMs <= 0 {
		return result
	}
	uncached := *list
	uncached.TTLMs = 0
	return &uncached
}

// callMiddleware reads the current projection once when a call names a tool that this proxy does not serve.
// A prompt can grant tools just before the agent calls them, and the projection stream applies that change later.
// The daemon still authorizes every call, so a refresh changes only discovery.
func (c *hostedProxyCatalog) callMiddleware(
	server *sdkmcp.Server, client HostedProxyClient, bindID string,
) sdkmcp.Middleware {
	return func(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
		return func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
			call, ok := req.(*sdkmcp.CallToolRequest)
			if method == mcpToolsCallMethod && ok && call.Params != nil && !c.serves(server, call.Params.Name) {
				overflow := c.refresh(ctx, server, client, bindID)
				if c.catalogMode && !c.serves(server, call.Params.Name) {
					failure := catalogMiss(call.Params.Name, overflow)
					return &sdkmcp.CallToolResult{
						IsError:           true,
						Content:           []sdkmcp.Content{&sdkmcp.TextContent{Text: hostedToolErrorMessage(failure)}},
						StructuredContent: hostedToolErrorStructuredContent(failure),
					}, nil
				}
			}
			return next(ctx, method, req)
		}
	}
}

func (c *hostedProxyCatalog) serves(server *sdkmcp.Server, name string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.budgeted() || c.catalogMode {
		_, listed := c.listed[name]
		_, deferred := c.deferred[tools.ToolID(name)]
		return listed || deferred
	}
	_, registered := hostedToolFingerprints(server)[name]
	return registered
}

func (c *hostedProxyCatalog) refresh(
	ctx context.Context, server *sdkmcp.Server, client HostedProxyClient, bindID string,
) []tools.ToolView {
	projection, err := client.HostedMCPProjection(ctx, bindID)
	if err != nil {
		slog.WarnContext(ctx, "mcp.hosted.call_refresh_failed",
			"bind_id", bindID, "error", diagnostics.RedactAndBound(err.Error(), 1024))
		return nil
	}
	return c.apply(server, client, bindID, projection)
}

func (c *hostedProxyCatalog) refreshedList(
	ctx context.Context, client HostedProxyClient, bindID string, next sdkmcp.MethodHandler, req sdkmcp.Request,
) (sdkmcp.Result, string, hostedListVersion, error) {
	for range hostedProjectionGenerationRetries {
		c.mu.Lock()
		installed := c.projectionDigest
		c.mu.Unlock()
		projection, err := client.RefreshHostedMCPProjection(ctx, bindID, installed)
		if err != nil {
			return nil, "", hostedListVersion{}, fmt.Errorf("mcp: refresh hosted projection: %w", err)
		}
		if projection.Digest == "" && installed != "" {
			return nil, "", hostedListVersion{}, fmt.Errorf("mcp: hosted projection has no digest")
		}
		c.mu.Lock()
		if projection.Digest == installed && c.projectionDigest != installed {
			c.mu.Unlock()
			continue
		}
		// A stream update must not separate the comparison or installation from the SDK snapshot.
		return func() (sdkmcp.Result, string, hostedListVersion, error) {
			defer c.mu.Unlock()
			if projection.Digest != installed {
				c.applyLocked(c.server, client, bindID, projection)
			}
			return c.listSnapshotLocked(ctx, next, req)
		}()
	}
	return nil, "", hostedListVersion{}, fmt.Errorf("mcp: hosted projection changed during each refresh")
}

func (c *hostedProxyCatalog) listSnapshotLocked(
	ctx context.Context, next sdkmcp.MethodHandler, req sdkmcp.Request,
) (sdkmcp.Result, string, hostedListVersion, error) {
	sdkRequest := req
	if c.catalogMode {
		// The wire cursor addresses the pinned order, not the SDK's alphabetical order.
		original, ok := req.(*sdkmcp.ListToolsRequest)
		if !ok || original == nil {
			return nil, c.catalog.Digest, hostedListVersion{}, fmt.Errorf("mcp: invalid list request %T", req)
		}
		copied := *original
		if original.Params != nil {
			params := *original.Params
			params.Cursor = ""
			copied.Params = &params
		}
		sdkRequest = &copied
	}
	result, err := next(ctx, mcpToolsListMethod, sdkRequest)
	if err != nil {
		return result, c.catalog.Digest, hostedListVersion{}, err
	}
	if c.catalogMode {
		if err := pageCatalog(req, result, c.catalog); err != nil {
			return nil, c.catalog.Digest, hostedListVersion{}, err
		}
	}
	if c.budgeted() {
		c.delivery.record(req, result)
	}
	return result, c.catalog.Digest, c.freshness.snapshot(hostedListRequestID(req)), nil
}

func (c *hostedProxyCatalog) signal() {
	if c.changed != nil {
		close(c.changed)
	}
	c.changed = make(chan struct{})
}

func (c *hostedProxyCatalog) unready(ids []tools.ToolID) (int, <-chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	count := 0
	for _, id := range ids {
		view := c.deferred[id]
		if !c.nameDelivered(id.String()) && (view == nil || hostedToolActivatable(view)) {
			count++
		}
	}
	return count, c.changed
}

func (c *hostedProxyCatalog) nameDelivered(name string) bool {
	revision, listed := c.listedAt[name]
	return listed && revision <= c.delivery.delivered
}

func (c *hostedProxyCatalog) awaitDiscovery(ctx context.Context, ids []tools.ToolID) int {
	delay := time.NewTimer(c.discoveryRefreshTimeout)
	defer delay.Stop()
	for {
		count, changed := c.unready(ids)
		if count == 0 {
			return 0
		}
		select {
		case <-changed:
		case <-delay.C:
			count, _ = c.unready(ids)
			return count
		case <-ctx.Done():
			return count
		}
	}
}
