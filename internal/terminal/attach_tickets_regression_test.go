package terminal

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAttachTicketRegistryScopeExpiryAndConcurrency(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ticket := AttachTicket{
		Token:     "tkt-" + strings.Repeat("ab", 24),
		Binding:   AttachTicketBinding{WorkspaceID: "ws", ProfileID: "profile", TerminalID: "term", Mode: "write"},
		Actor:     Actor{ID: "actor", ProfileID: "profile"},
		ExpiresAt: now.Add(time.Minute),
	}
	t.Run("scope mismatch does not consume", func(t *testing.T) {
		r := newAttachTicketRegistry()
		r.mint(ticket, now)
		for _, tc := range []struct {
			workspace string
			terminal  ID
			mode      string
		}{{"other", "term", "write"}, {"ws", "other", "write"}, {"ws", "term", "read"}} {
			if _, err := r.claimStream(
				ticket.Token,
				tc.workspace,
				tc.terminal,
				tc.mode,
				now,
			); !errors.Is(
				err,
				ErrTicketInvalid,
			) {
				t.Fatalf("scope error = %v", err)
			}
		}
		got, err := r.claimStream(ticket.Token, "ws", "term", "write", now)
		if err != nil || got.Actor != ticket.Actor {
			t.Fatalf("claim = %#v, %v", got, err)
		}
		if _, err := r.claimStream(ticket.Token, "ws", "term", "write", now); !errors.Is(err, ErrTicketInvalid) {
			t.Fatalf("reuse error = %v", err)
		}
	})
	t.Run("claim preserves issued actor and profile", func(t *testing.T) {
		r := newAttachTicketRegistry()
		r.mint(ticket, now)
		claimed, err := r.claimStream(ticket.Token, "ws", "term", "write", now)
		if err != nil {
			t.Fatalf("claim: %v", err)
		}
		if claimed.Actor != ticket.Actor || claimed.Binding.ProfileID != ticket.Binding.ProfileID {
			t.Fatalf("claim changed issued identity: actor=%#v profile=%q", claimed.Actor, claimed.Binding.ProfileID)
		}
	})
	t.Run("expiration at deadline", func(t *testing.T) {
		r := newAttachTicketRegistry()
		r.mint(ticket, now)
		if _, err := r.claimStream(
			ticket.Token,
			"ws",
			"term",
			"write",
			ticket.ExpiresAt,
		); !errors.Is(
			err,
			ErrTicketExpired,
		) {
			t.Fatalf("expired error = %v", err)
		}
	})
	t.Run("only one concurrent claim", func(t *testing.T) {
		r := newAttachTicketRegistry()
		r.mint(ticket, now)
		const count = 16
		results := make(chan error, count)
		var wg sync.WaitGroup
		for range count {
			wg.Go(func() {
				_, err := r.claimStream(ticket.Token, "ws", "term", "write", now)
				results <- err
			})
		}
		wg.Wait()
		close(results)
		successes := 0
		for err := range results {
			if err == nil {
				successes++
			} else if !errors.Is(err, ErrTicketInvalid) {
				t.Fatalf("claim error = %v", err)
			}
		}
		if successes != 1 {
			t.Fatalf("successful claims = %d, want 1", successes)
		}
	})
}
