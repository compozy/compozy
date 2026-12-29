package workspaceaccess

import (
	"context"
	"sync"
)

type dispatchKey struct{}

type dispatchPlace struct {
	session string
	place   string
}

type dispatchDecisions struct {
	mu      sync.Mutex
	allowed map[dispatchPlace]Decision
}

// WithDispatch starts a fresh record even when a tool calls another tool.
func WithDispatch(ctx context.Context) context.Context {
	return context.WithValue(ctx, dispatchKey{}, &dispatchDecisions{})
}

func decisionsFromContext(ctx context.Context) *dispatchDecisions {
	if ctx == nil {
		return nil
	}
	if d, ok := ctx.Value(dispatchKey{}).(*dispatchDecisions); ok {
		return d
	}
	return nil
}

// RecordDispatchDecision stores only resolved places that the dispatcher admitted.
func RecordDispatchDecision(ctx context.Context, session string, target TargetRef, decision Decision) {
	d := decisionsFromContext(ctx)
	key := dispatchPlace{session, target.PlaceKey()}
	if d == nil || key.place == "" || !decision.Allowed {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.allowed == nil {
		d.allowed = make(map[dispatchPlace]Decision)
	}
	d.allowed[key] = decision
}

// DispatchDecision returns the decision for this session and place in this call.
func DispatchDecision(ctx context.Context, session string, target TargetRef) Decision {
	d := decisionsFromContext(ctx)
	if d == nil {
		return Decision{}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.allowed[dispatchPlace{session, target.PlaceKey()}]
}

// AuthorizeForCall leaves other places and direct handler calls to the policy.
func AuthorizeForCall(ctx context.Context, policy Policy, req *Request) (Decision, error) {
	if decision := DispatchDecision(ctx, req.Actor.SessionID, req.Target); decision.Allowed {
		return decision, nil
	}
	if policy == nil {
		return Decision{Source: SourceDenied, Denial: DenialInvalid}, nil
	}
	return policy.Authorize(ctx, *req)
}
