package daemon

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	mcppkg "github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/telemetry"
	"github.com/compozy/compozy/internal/tools"
)

func recordSummaryProjectionObservation(ctx context.Context, outcome, reason string, err error) {
	if _, inRefresh := ctx.Value(sessionMCPSummaryBatchKey{}).(*sessionMCPSummaryBatch); inRefresh {
		mcppkg.RecordProjectionObservation(ctx, telemetry.MCPProjectionSessionSummary, outcome, reason, err)
	}
}

// rebuildReason names the first input that no longer matches this snapshot.
func (cached *sessionMCPSummarySnapshot) rebuildReason(
	fence sessionMCPReadFence, fenceChanged bool, identity any, scopeKey string,
) string {
	switch {
	case cached.fence.redaction != fence.redaction:
		return telemetry.MCPProjectionReasonRedaction
	case fenceChanged:
		return telemetry.MCPProjectionReasonEpoch
	case identity == nil || cached.identity != identity:
		return telemetry.MCPProjectionReasonPolicy
	case cached.scopeKey != scopeKey:
		return telemetry.MCPProjectionReasonExternal
	default:
		return telemetry.MCPProjectionReasonInventory
	}
}

// toolSecretRevision identifies the registered secrets that can change a discovered MCP tool. The
// epoch covers a catalog that changes, so an unrelated credential keeps the summaries.
func (s *bootState) toolSecretRevision() [sha256.Size]byte {
	if provider, ok := s.mcpToolProvider.(*tools.MCPProvider); ok {
		return provider.SecretRevision()
	}
	return redact.SecretFingerprint()
}

// refresh publishes changed summaries without holding the cache lock across reads or durable writes.
func (r *sessionMCPReadModel) refresh(ctx context.Context) error {
	manager, ok := r.state.sessions.(interface {
		BoundMCPSessionIDs() []string
		RecordMCPChanged(context.Context, string, session.MCPSummary) error
	})
	if !ok {
		return nil
	}
	r.refreshMu.Lock()
	defer r.refreshMu.Unlock()
	// Revalidate health once per scope, sharing discovery within this batch until a fence moves.
	r.batch++
	var readCtx context.Context
	var fence sessionMCPReadFence
	active := map[string]bool{}
	var errs []error
	for _, id := range manager.BoundMCPSessionIDs() {
		active[id] = true
		if current := r.state.sessionMCPReadFence(); readCtx == nil || fence != current {
			fence = current
			readCtx = r.registry.FreshReadContext(tools.WithCachedMCPProjection(
				context.WithValue(ctx, sessionMCPSummaryBatchKey{}, &sessionMCPSummaryBatch{id: r.batch, fence: fence}),
			))
		}
		summary, err := r.SessionMCPSummary(readCtx, id)
		if err != nil {
			errs = append(errs, fmt.Errorf("daemon: read MCP summary for session %q: %w", id, err))
			continue
		}
		current := session.MCPSummary{}
		if summary != nil {
			current = *summary
		}
		r.mu.Lock()
		previous, exists := r.summaries[id]
		r.mu.Unlock()
		if exists && previous == current {
			continue
		}
		if err := manager.RecordMCPChanged(ctx, id, current); err != nil {
			errs = append(errs, fmt.Errorf("daemon: record MCP summary for session %q: %w", id, err))
			continue
		}
		r.mu.Lock()
		r.summaries[id] = current
		r.mu.Unlock()
	}
	r.mu.Lock()
	for id := range r.summaries {
		if !active[id] {
			delete(r.summaries, id)
		}
	}
	now := time.Now()
	for key, snapshot := range r.scopes {
		if snapshot.batch != r.batch && !now.Before(snapshot.expiresAt) {
			delete(r.scopes, key)
		}
	}
	for id, snapshot := range r.snapshots {
		if !active[id] && now.Sub(snapshot.lastRead) >= r.summaryIdleTTL() {
			delete(r.snapshots, id)
		}
	}
	r.mu.Unlock()
	return errors.Join(errs...)
}
