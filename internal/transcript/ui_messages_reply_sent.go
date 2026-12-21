package transcript

import (
	"context"
	"encoding/json/v2"

	"github.com/compozy/compozy/internal/store"
)

func decodeSentReply(stored store.SessionEvent) *decodedStoredEvent {
	decoded := &decodedStoredEvent{
		stored: stored,
		parsed: event{ID: stored.ID, Type: stored.Type, TurnID: stored.TurnID, Timestamp: stored.Timestamp},
	}
	var reply store.SessionReplySent
	if json.Unmarshal([]byte(stored.Content), &reply) == nil && reply.TurnID == stored.TurnID &&
		reply.AnswerID != "" && reply.SenderSessionID != "" && reply.WatchID != "" {
		reply.SenderTitle = redactDisplayString(reply.SenderTitle)
		decoded.sentReply = &reply
	}
	return decoded
}

// A turn can span multiple assistant entries. Route by the first event of the selected
// message, even if another turn has started since the answer.
func (p *Projector) routeSentReply(ctx context.Context, decoded *decodedStoredEvent) (EntryIdentity, bool, error) {
	reply := decoded.sentReply
	if reply == nil {
		return EntryIdentity{}, false, nil
	}
	var entry EntryIdentity
	var ok bool
	var err error
	if key, known := p.replySources[reply.AnswerID]; known {
		entry, ok, err = p.resolveIdentity(ctx, key)
	} else if p.resolver != nil {
		entry, ok, err = p.resolver.ReplySourceEntryIdentity(ctx, reply.AnswerID)
		if current, known := p.Identity(entry.Key); known {
			entry = current
		}
	}
	if !ok || entry.Kind != EntryKindAssistant || entry.TurnID != reply.TurnID {
		return EntryIdentity{}, false, err
	}
	return entry, true, err
}
