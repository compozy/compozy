package mcp

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/tools"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	hostedDirectoryMaxServers   = 16
	hostedDirectoryMaxNameBytes = 72
	hostedPendingDiscoveryLimit = 512
)

// hostedCoreBuiltinTools lists the essential CompozyOS native tools always exposed eagerly
// when DeferBuiltins is enabled for hosts with tight tool budgets (e.g., native Antigravity).
// Remaining compozy__* tools are deferred behind compozy__tool_search / compozy__tool_info
// and registered dynamically via notifications/tools/list_changed.
var hostedCoreBuiltinTools = map[tools.ToolID]struct{}{
	tools.ToolIDToolSearch:           {},
	tools.ToolIDToolInfo:             {},
	"compozy__tool_artifact_read":    {},
	"compozy__subagent_capabilities": {},
	"compozy__subagent_delegate":     {},
	"compozy__subagent_status":       {},
	"compozy__subagent_cancel":       {},
	"compozy__skill_list":            {},
	"compozy__skill_view":            {},
	"compozy__monitor_create":        {},
	"compozy__monitor_list":          {},
	"compozy__monitor_cancel":        {},
	"compozy__terminal_exec":         {},
	"compozy__terminal_list":         {},
	"compozy__terminal_read":         {},
	"compozy__session_status":        {},
	"compozy__session_list":          {},
	"compozy__session_create":        {},
	"compozy__session_prompt":        {},
	"compozy__session_history":       {},
	"compozy__clarify":               {},
	"compozy__notify":                {},
	"compozy__worktree_create":       {},
	"compozy__worktree_list":         {},
}

func isHostedCoreBuiltinTool(id tools.ToolID) bool {
	_, ok := hostedCoreBuiltinTools[id]
	return ok
}

type hostedDiscovery func(context.Context, []tools.ToolID) int

type hostedListing struct {
	views     []tools.ToolView
	directory string
	discover  hostedDiscovery
}

func (c *hostedProxyCatalog) applyBudgetedListing(
	server *sdkmcp.Server, client HostedProxyClient, bindID string, views []tools.ToolView, digest string,
) {
	c.prunePending(time.Now())
	previous := c.listed
	counts := make(map[string]int)
	c.search = nil
	for i := range views {
		d := &views[i].Descriptor
		if d.Source.Kind == tools.SourceMCP {
			counts[d.Source.RawServerName]++
		}
		if d.ID == tools.ToolIDToolSearch {
			c.search = d
		}
	}
	deferred := make(map[tools.ToolID]*tools.ToolView)
	servers := make(map[string]int)
	deferredBuiltins := 0
	listing := hostedListing{
		views: make([]tools.ToolView, 0, len(views)),
		discover: func(ctx context.Context, ids []tools.ToolID) int {
			return c.discover(ctx, server, client, bindID, ids)
		},
	}
	for i := range views {
		view := &views[i]
		d := &view.Descriptor
		name := d.Source.RawServerName
		count := counts[name]
		_, listed := previous[d.ID.String()]
		_, requested := c.pending[d.ID]
		promoted := requested && hostedToolActivatable(view)
		delete(c.pending, d.ID)
		if c.search != nil && !listed && !promoted {
			if c.threshold > 0 && d.Source.Kind == tools.SourceMCP && count > c.threshold {
				deferred[d.ID] = view
				servers[name] = count
				continue
			}
			if c.deferBuiltins && d.Source.Kind == tools.SourceBuiltin && !isHostedCoreBuiltinTool(d.ID) {
				deferred[d.ID] = view
				deferredBuiltins++
				continue
			}
		}
		listing.views = append(listing.views, *view)
	}
	listing.directory = hostedDirectoryText(servers, deferredBuiltins)
	if c.search != nil && c.catalog.Digest != "" && digest != c.catalog.Digest &&
		(len(c.deferred) > 0 || len(deferred) > 0) {
		// A change to hidden tools can leave the visible list identical but still needs a new receipt.
		delete(previous, tools.ToolIDToolSearch.String())
	}
	next := reconcileHostedListing(server, client, bindID, previous, listing)
	c.trackListingRevision(previous, next)
	c.listed, c.deferred, c.deferredBuiltins, c.directory = next, deferred, deferredBuiltins, servers
}

func (c *hostedProxyCatalog) trackListingRevision(previous, next map[string]string) {
	if maps.Equal(previous, next) {
		return
	}
	c.delivery.revision++
	if c.listedAt == nil {
		c.listedAt = make(map[string]uint64, len(next))
	}
	maps.DeleteFunc(c.listedAt, func(name string, _ uint64) bool {
		_, retained := next[name]
		return !retained
	})
	for name, fingerprint := range next {
		if prior, listed := previous[name]; !listed || prior != fingerprint {
			c.listedAt[name] = c.delivery.revision
		}
	}
	c.signal()
}

func hostedToolActivatable(view *tools.ToolView) bool {
	return view.Decision.Callable && view.Availability.Executable
}

func hostedDirectoryText(servers map[string]int, deferredBuiltins int) string {
	if len(servers) == 0 && deferredBuiltins <= 0 {
		return ""
	}
	var directory strings.Builder
	if deferredBuiltins > 0 {
		fmt.Fprintf(
			&directory,
			"\n\nCompozyOS native tools (%d deferred). Search with compozy__tool_search "+
				"or inspect with compozy__tool_info to register callable matches.",
			deferredBuiltins,
		)
	}
	directory.WriteString(hostedServerDirectory(servers))
	return directory.String()
}

func hostedServerDirectory(servers map[string]int) string {
	if len(servers) == 0 {
		return ""
	}
	var directory strings.Builder
	directory.WriteString(
		"\n\nMCP servers with deferred tools. Search by server name and action to register callable matches.",
	)
	names := slices.Sorted(maps.Keys(servers))
	for _, name := range names[:min(len(names), hostedDirectoryMaxServers)] {
		label := diagnostics.RedactAndBound(strings.Join(strings.Fields(name), " "), hostedDirectoryMaxNameBytes)
		fmt.Fprintf(&directory, "\n- %q (%d tools). External MCP server.", label, servers[name])
	}
	if more := len(servers) - hostedDirectoryMaxServers; more > 0 {
		fmt.Fprintf(&directory, "\n- %d more servers. Search across all servers.", more)
	}
	return directory.String()
}

func (c *hostedProxyCatalog) prunePending(now time.Time) {
	maps.DeleteFunc(c.pending, func(_ tools.ToolID, expires time.Time) bool { return !expires.After(now) })
}

func (c *hostedProxyCatalog) discover(
	ctx context.Context, server *sdkmcp.Server, client HostedProxyClient, bindID string, ids []tools.ToolID,
) int {
	if len(ids) == 0 {
		return 0
	}
	wait := c.activate(server, client, bindID, ids)
	if len(wait) == 0 {
		return 0
	}
	return c.awaitDiscovery(ctx, wait)
}

func (c *hostedProxyCatalog) activate(
	server *sdkmcp.Server, client HostedProxyClient, bindID string, ids []tools.ToolID,
) []tools.ToolID {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.search == nil {
		return nil
	}
	now := time.Now()
	c.prunePending(now)
	wait := make([]tools.ToolID, 0, min(len(ids), tools.CatalogDiscoveryLimit))
	added := false
	for _, id := range ids[:min(len(ids), tools.CatalogDiscoveryLimit)] {
		name := id.String()
		allowed := strings.HasPrefix(name, "mcp__") || (c.deferBuiltins && strings.HasPrefix(name, "compozy__"))
		if !allowed || slices.Contains(wait, id) {
			continue
		}
		if c.nameDelivered(name) {
			continue
		}
		if view, deferred := c.deferred[id]; deferred {
			if !hostedToolActivatable(view) {
				continue
			}
			tool := hostedMCPTool(view.Descriptor)
			discover := func(ctx context.Context, ids []tools.ToolID) int {
				return c.discover(ctx, server, client, bindID, ids)
			}
			c.listed[tool.Name] = registerHostedTool(
				server, client, bindID, view.Descriptor, &tool, "", discover,
			)
			c.listedAt[tool.Name] = c.delivery.revision + 1
			delete(c.deferred, id)
			added = true
		} else if _, listed := c.listed[name]; !listed {
			c.queuePending(id, now)
		}
		wait = append(wait, id)
	}
	if added {
		if c.pruneDirectory() {
			search := hostedMCPTool(*c.search)
			search.Description += hostedDirectoryText(c.directory, c.deferredBuiltins)
			c.listed[search.Name] = registerHostedTool(
				server, client, bindID, *c.search, &search, c.listed[search.Name],
				func(ctx context.Context, ids []tools.ToolID) int {
					return c.discover(ctx, server, client, bindID, ids)
				},
			)
		}
		c.delivery.revision++
		c.freshness.advanceCatalog()
		c.signal()
	}
	return wait
}

func (c *hostedProxyCatalog) pruneDirectory() bool {
	remaining := make(map[string]struct{}, len(c.directory))
	remainingBuiltins := 0
	for _, view := range c.deferred {
		if view.Descriptor.Source.Kind == tools.SourceBuiltin {
			remainingBuiltins++
			continue
		}
		remaining[view.Descriptor.Source.RawServerName] = struct{}{}
	}
	before := len(c.directory)
	beforeBuiltins := c.deferredBuiltins
	c.deferredBuiltins = remainingBuiltins
	maps.DeleteFunc(c.directory, func(name string, _ int) bool {
		_, deferred := remaining[name]
		return !deferred
	})
	return len(c.directory) != before || c.deferredBuiltins != beforeBuiltins
}

func (c *hostedProxyCatalog) queuePending(id tools.ToolID, now time.Time) {
	if _, queued := c.pending[id]; queued || len(c.pending) >= hostedPendingDiscoveryLimit {
		return
	}
	if c.pending == nil {
		c.pending = make(map[tools.ToolID]time.Time)
	}
	c.pending[id] = now.Add(c.pendingDiscoveryTTL)
}
