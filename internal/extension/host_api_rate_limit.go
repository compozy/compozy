package extensionpkg

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"

	"strings"
	"sync"
	"time"

	apicontract "github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cmdpalette"

	"github.com/compozy/compozy/internal/subprocess"
)

func (h *HostAPIHandler) workspaceHostAPIRateKey(ctx context.Context, name string, raw json.RawMessage) string {
	key, bound := hostAPIInstanceKeyFromContext(ctx)
	if !bound || key.Name != name {
		return name
	}
	workspace := key.WorkspaceID
	if workspace == "" {
		var params struct {
			WorkspaceID  string `json:"workspace_id"`
			Workspace    string `json:"workspace"`
			InvocationID string `json:"invocation_id"`
		}
		if json.Unmarshal(raw, &params) == nil {
			if invocation, ok := h.activeToolInvocation(ctx, params.InvocationID); ok {
				workspace = invocation.workspaceID
			}
			if workspace == "" && h.workspaces != nil {
				// Use a registered, canonical workspace. Random request strings must
				// never mint new buckets or bypass the default extension budget.
				scope := cmp.Or(params.WorkspaceID, params.Workspace)
				if resolved, err := h.rateScopeWorkspaceID(ctx, scope); err == nil {
					workspace = resolved
				}
			}
		}
	}
	if workspace == "" {
		return name
	}
	return name + "\x00" + hostAPIProfileID(ctx) + "\x00" + workspace
}

func (h *HostAPIHandler) viewHostAPIRateKey(ctx context.Context, name string, params json.RawMessage) string {
	key, bound := hostAPIInstanceKeyFromContext(ctx)
	if !bound || key.Name != name {
		return name
	}
	profile := hostAPIProfileID(ctx)
	workspace := key.WorkspaceID
	var frame struct {
		ViewSession string `json:"view_session"`
	}
	reader, ok := h.views.(interface {
		ProgramViewWorkspace(context.Context, cmdpalette.SessionToken) (cmdpalette.WorkspaceID, bool)
	})
	if ok && json.Unmarshal(params, &frame) == nil && frame.ViewSession != "" {
		if scope, authorized := reader.ProgramViewWorkspace(ctx, cmdpalette.SessionToken{
			ViewSession: frame.ViewSession, Extension: name,
			ExtensionProfile: cmdpalette.ProfileLensID(profile), ExtensionWorkspace: cmdpalette.WorkspaceID(workspace),
		}); authorized {
			workspace = string(scope)
		}
	}
	return name + "\x00" + profile + "\x00" + workspace
}

const (
	defaultViewHostAPIRateLimit = 60
	defaultViewHostAPIBurst     = 120
)

type hostAPIRateMaintenance struct {
	idle  time.Duration
	sweep time.Duration
}

func (m hostAPIRateMaintenance) resolved() hostAPIRateMaintenance {
	if m.idle <= 0 {
		m.idle = 10 * time.Minute
	}
	if m.sweep <= 0 {
		m.sweep = time.Minute
	}
	return m
}

type hostAPIRateLimiter struct {
	maintenance hostAPIRateMaintenance
	mu          sync.Mutex
	now         func() time.Time
	limit       int
	burst       int
	entries     map[string]hostAPIRateState
	nextSweep   time.Time
}

type hostAPIRateState struct {
	tokens    float64
	updatedAt time.Time
}

func newHostAPIRateLimiter(limit int, burst int, now func() time.Time) *hostAPIRateLimiter {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &hostAPIRateLimiter{
		maintenance: hostAPIRateMaintenance{}.resolved(),
		now:         now,
		limit:       limit,
		burst:       burst,
		entries:     make(map[string]hostAPIRateState),
	}
}

func (l *hostAPIRateLimiter) Allow(extName string, method string) error {
	if l == nil || l.limit <= 0 || l.burst <= 0 {
		return nil
	}

	key := strings.TrimSpace(extName)
	if key == "" {
		key = hostAPIUnknownExtensionName
	}
	now := l.now()

	l.mu.Lock()
	defer l.mu.Unlock()

	if !now.Before(l.nextSweep) {
		idle := max(l.maintenance.idle, time.Duration(float64(l.burst)/float64(l.limit)*float64(time.Second)))
		for bucket, state := range l.entries {
			if now.Sub(state.updatedAt) >= idle {
				delete(l.entries, bucket)
			}
		}
		l.nextSweep = now.Add(l.maintenance.sweep)
	}
	state := l.entries[key]
	if state.updatedAt.IsZero() {
		state.tokens = float64(l.burst)
		state.updatedAt = now
	}

	elapsed := now.Sub(state.updatedAt).Seconds()
	if elapsed > 0 {
		state.tokens = minFloat(float64(l.burst), state.tokens+(elapsed*float64(l.limit)))
		state.updatedAt = now
	}

	if state.tokens >= 1 {
		state.tokens--
		l.entries[key] = state
		return nil
	}

	needed := 1 - state.tokens
	retryAfter := max(time.Duration((needed/float64(l.limit))*float64(time.Second)), time.Millisecond)
	l.entries[key] = state

	return subprocess.NewRPCError(HostAPIRateLimitedCode, "Rate limited", map[string]any{
		hostAPIScopeKey:  "host_api." + strings.TrimSpace(method),
		"retry_after_ms": retryAfter.Milliseconds(),
		hostAPILimitKey:  l.limit,
		"burst":          l.burst,
	})
}

func hostAPIJobUpdateTouchesImmutableConfigFields(req apicontract.UpdateJobRequest) bool {
	return req.Name != nil ||
		req.Prompt != nil ||
		req.Schedule != nil ||
		req.Task != nil ||
		req.LoopTarget != nil ||
		req.LoopInputCommand != nil ||
		req.Retry != nil ||
		req.FireLimit != nil ||
		req.FailureLimit != nil
}

func hostAPITriggerUpdateTouchesImmutableConfigFields(req apicontract.UpdateTriggerRequest) bool {
	return req.Name != nil ||
		req.Prompt != nil ||
		req.Event != nil ||
		req.Filter != nil ||
		req.LoopTarget != nil ||
		req.Retry != nil ||
		req.FireLimit != nil ||
		req.WebhookID != nil ||
		req.EndpointSlug != nil ||
		req.WebhookSecretValue != nil
}

func minFloat(left, right float64) float64 {
	if left < right {
		return left
	}
	return right
}

func cloneJSONMap(source map[string]any) map[string]any {
	if len(source) == 0 {
		return nil
	}
	return maps.Clone(source)
}

func cloneHostAPIStringMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return nil
	}
	return maps.Clone(source)
}
