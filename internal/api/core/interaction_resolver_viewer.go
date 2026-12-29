package core

import (
	"context"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/gin-gonic/gin"
)

type sessionStatusReader interface {
	Status(ctx context.Context, id string) (*session.Info, error)
}

type resolverViewKey struct{}

type resolverView struct {
	viewer   SessionMessageViewer
	sessions sessionStatusReader
}

// WithResolverViewer makes each read in ctx hide the agent that decided an interaction when the
// viewer cannot read that agent. A person at this computer reads every agent.
func WithResolverViewer(
	ctx context.Context,
	viewer SessionMessageViewer,
	sessions sessionStatusReader,
) context.Context {
	return context.WithValue(ctx, resolverViewKey{}, resolverView{viewer: viewer, sessions: sessions})
}

func (h *BaseHandlers) setResolverViewer(c *gin.Context) {
	c.Request = c.Request.WithContext(WithResolverViewer(c.Request.Context(), h.creatorViewer(c), h.Sessions))
}

// visibleResolver applies the rule of SessionMessageViewer. The receiver is the session that asked.
// A read without a viewer has no proof of access, so it hides the agent.
func visibleResolver(
	ctx context.Context,
	receiver string,
	resolver *store.InteractionResolver,
) *store.InteractionResolver {
	if resolver == nil || resolver.Hidden {
		return resolver
	}
	hidden := &store.InteractionResolver{Hidden: true}
	view, ok := ctx.Value(resolverViewKey{}).(resolverView)
	if !ok {
		return hidden
	}
	workspace, profile := "", ""
	if resolver.Kind == acp.PromptOriginKindSession && !view.viewer.Actor.Operator {
		// The record holds no place, so the current place of the session decides.
		info, err := view.sessions.Status(ctx, resolver.SessionID)
		if err != nil || info == nil {
			return hidden
		}
		workspace, profile = info.WorkspaceID, info.ProfileID
	}
	if !view.viewer.visible(ctx, resolver.Kind, workspace, profile, receiver) {
		return hidden
	}
	return resolver
}

func entriesWithVisibleResolvers(ctx context.Context, receiver string, entries []transcript.Entry) []transcript.Entry {
	return transcript.ProjectEntryResolvers(entries,
		func(resolver *store.InteractionResolver) *store.InteractionResolver {
			return visibleResolver(ctx, receiver, resolver)
		})
}

// EventWithVisibleResolver applies the viewer of ctx to the content of one stored event.
func EventWithVisibleResolver(ctx context.Context, event store.SessionEvent) store.SessionEvent {
	event.Content = transcript.ProjectEventResolver(event.Content,
		func(resolver *store.InteractionResolver) *store.InteractionResolver {
			return visibleResolver(ctx, event.SessionID, resolver)
		})
	return event
}

// VisibleInteractionPayloads converts canonical records for the viewer of ctx.
func VisibleInteractionPayloads(
	ctx context.Context,
	values []store.PendingInteraction,
) []contract.PendingInteractionPayload {
	payloads := PendingInteractionPayloadsFromStore(values)
	for i := range payloads {
		payloads[i].Resolver = visibleResolver(ctx, payloads[i].SessionID, payloads[i].Resolver)
	}
	return payloads
}
