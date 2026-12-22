package browser

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
	"time"
)

const (
	AttachRead      = "read"
	AttachOperate   = "operate"
	AttachTicketTTL = 30 * time.Second
	attachCapacity  = 256
)

type AttachTickets struct {
	mu      sync.Mutex
	tickets map[[sha256.Size]byte]AttachTicket
	now     func() time.Time
}

func NewAttachTickets() *AttachTickets {
	return &AttachTickets{tickets: make(map[[sha256.Size]byte]AttachTicket), now: time.Now}
}

func (r *AttachTickets) Mint(actor Actor, b AttachBinding, takeover bool, incarnation uint64) (AttachTicket, error) {
	if !validActor(actor) || b.ProfileID == "" || b.TabID == "" || actor.ProfileID != b.ProfileID ||
		actor.WorkspaceID != b.WorkspaceID ||
		(b.Mode != AttachRead && b.Mode != AttachOperate) ||
		(takeover && b.Mode != AttachOperate) ||
		(b.Mode == AttachOperate && actor.Kind != ActorHuman) {
		return AttachTicket{}, denied()
	}
	var entropy [24]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return AttachTicket{}, err
	}
	token := "tkt-" + hex.EncodeToString(entropy[:])
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	var oldest [sha256.Size]byte
	var expiry time.Time
	for k, t := range r.tickets {
		if !now.Before(t.ExpiresAt) {
			delete(r.tickets, k)
			continue
		}
		if expiry.IsZero() || t.ExpiresAt.Before(expiry) {
			oldest = k
			expiry = t.ExpiresAt
		}
	}
	if len(r.tickets) >= attachCapacity {
		delete(r.tickets, oldest)
	}
	t := AttachTicket{
		incarnation: incarnation,
		Binding:     b,
		Actor:       actor,
		ExpiresAt:   now.Add(AttachTicketTTL),
		takeover:    takeover,
	}
	r.tickets[sha256.Sum256([]byte(token))] = t
	t.Token = token
	return t, nil
}

// Claim consumes the token before any subsequent stream setup can fail.
func (r *AttachTickets) Claim(token string, b AttachBinding, incarnation uint64) (AttachTicket, error) {
	if len(token) != 52 || !strings.HasPrefix(token, "tkt-") {
		return AttachTicket{}, denied()
	}
	digest := sha256.Sum256([]byte(token))
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tickets[digest]
	if !ok || t.incarnation != incarnation || t.Binding != b {
		return AttachTicket{}, denied()
	}
	delete(r.tickets, digest)
	if !r.now().Before(t.ExpiresAt) {
		return AttachTicket{}, denied()
	}
	return t, nil
}

func (r *AttachTickets) InvalidateTab(profileID, workspaceID string, page pageKey) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, t := range r.tickets {
		b := t.Binding
		if b.ProfileID == profileID && b.WorkspaceID == workspaceID && b.TabID == page.id &&
			t.incarnation == page.incarnation {
			delete(r.tickets, k)
		}
	}
}
