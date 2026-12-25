package sessionpanel

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/store"
)

type pendingInteractionReader func(context.Context, string, []string) ([]store.PendingInteraction, error)

type attentionSession struct {
	available bool
	pending   []store.PendingInteraction
}

func (s *Service) fillAttention(ctx context.Context, scope Scope, tree *extensionprotocol.Panel) {
	cache := make(map[string]attentionSession)
	walkPanel(tree, func(block *extensionprotocol.PanelBlock) bool {
		if block.Type == attentionBlockType && len(block.Sessions) != 0 {
			block.Attention = s.readAttention(ctx, scope, block.Sessions, cache)
		}
		return true
	})
}

func (s *Service) readAttention(
	ctx context.Context, scope Scope, ids []string, cache map[string]attentionSession,
) *extensionprotocol.PanelAttention {
	result := &extensionprotocol.PanelAttention{}
	seen := make(map[string]struct{}, len(ids))
	var pending []store.PendingInteraction
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if _, duplicate := seen[id]; duplicate || id == "" {
			continue
		}
		seen[id] = struct{}{}
		session, cached := cache[id]
		if !cached {
			session = s.readAttentionSession(ctx, scope, id)
			cache[id] = session
		}
		if !session.available {
			result.UnavailableSessions++
			continue
		}
		pending = append(pending, session.pending...)
	}
	slices.SortFunc(pending, func(a, b store.PendingInteraction) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.InteractionID, b.InteractionID))
	})
	for _, interaction := range pending {
		if !store.ValidPendingInteractionKind(interaction.Kind) {
			continue
		}
		result.Pending = append(result.Pending, extensionprotocol.PanelAttentionItem{
			SessionID: interaction.SessionID, InteractionID: interaction.InteractionID,
			Kind: interaction.Kind, Text: cmp.Or(interaction.Title, interaction.Payload.ToolID),
			Choices: append(slices.Clone(interaction.Payload.Choices), interaction.Payload.Decisions...),
		})
	}
	return result
}

func (s *Service) readAttentionSession(ctx context.Context, scope Scope, id string) attentionSession {
	info, err := s.status(ctx, id)
	if err != nil || !inScope(scope, info) || s.pending == nil {
		return attentionSession{}
	}
	pending, err := s.pending(ctx, id, nil)
	return attentionSession{available: err == nil, pending: pending}
}

func (f TextFormat) renderAttention(attention *extensionprotocol.PanelAttention, line func(string)) {
	if attention == nil {
		return
	}
	for _, item := range attention.Pending {
		line(item.Text)
		if len(item.Choices) != 0 {
			line(f.label("Choices: ") + strings.Join(item.Choices, ", "))
		}
	}
}

func (f TextFormat) renderUnavailableAttention(attention *extensionprotocol.PanelAttention, line func(string)) {
	if attention == nil {
		return
	}
	switch attention.UnavailableSessions {
	case 0:
	case 1:
		line(f.label("1 session is unavailable."))
	default:
		line(fmt.Sprintf(f.label("%s sessions are unavailable."), f.number(attention.UnavailableSessions)))
	}
}
