package browser

import (
	"context"
	"crypto/rand"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/listcursor"
)

const (
	CatalogReady       = "ready"
	CatalogReset       = "reset"
	catalogRemoved     = "removed"
	catalogRetention   = 512
	catalogMergeWindow = 250 * time.Millisecond
)

type catalogKey struct{ profile, workspace, tab string }

type catalogPending struct {
	event CatalogEvent
	timer *time.Timer
}

type catalogStream struct {
	mu      sync.Mutex
	cursor  CatalogCursor
	pending map[catalogKey]*catalogPending
	history []CatalogEvent
	subs    map[*catalogSubscription]struct{}
}

type catalogSubscription struct {
	profile     string
	allowed     map[string]bool
	fingerprint string
	out         chan CatalogEvent
}

func (s *catalogStream) cursorLocked() CatalogCursor {
	if s.cursor.Epoch == "" {
		s.cursor.Epoch = rand.Text()
	}
	return s.cursor
}

func (m *Manager) catalogCursor() CatalogCursor {
	s := &m.catalog
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cursorLocked()
}

func (m *Manager) publishCatalog(event CatalogEvent) {
	s := &m.catalog
	s.mu.Lock()
	defer s.mu.Unlock()
	key := catalogKey{event.ProfileID, event.WorkspaceID, event.TabID}
	if event.Kind != "upserted" || event.HomeChanged || event.PreviousHomeSessionID != "" {
		event.HomeChanged = event.HomeChanged || event.PreviousHomeSessionID != ""
		s.flushLocked(key)
		s.emitLocked(event)
		return
	}
	if s.pending == nil {
		s.pending = make(map[catalogKey]*catalogPending)
	}
	if pending := s.pending[key]; pending != nil {
		pending.event = event
		return
	}
	pending := &catalogPending{event: event}
	s.pending[key] = pending
	pending.timer = time.AfterFunc(catalogMergeWindow, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		// Stop can race the callback after a move starts a new window for this tab.
		if s.pending[key] == pending {
			s.flushLocked(key)
		}
	})
}

func (m *Manager) publishCatalogMove(event CatalogEvent) {
	event.HomeChanged = true
	m.publishCatalogNow(event)
}

func (m *Manager) publishCatalogNow(event CatalogEvent) {
	s := &m.catalog
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flushLocked(catalogKey{event.ProfileID, event.WorkspaceID, event.TabID})
	s.emitLocked(event)
}

func (m *Manager) publishReveal(reveal RevealEvent) {
	m.publishCatalogNow(CatalogEvent{
		Kind: "browser_reveal", ProfileID: reveal.ProfileID, WorkspaceID: reveal.WorkspaceID,
		TabID: reveal.TabID, HomeSessionID: reveal.HomeSessionID, Reveal: &reveal,
	})
}

func (s *catalogStream) flushLocked(key catalogKey) {
	if pending := s.pending[key]; pending != nil {
		delete(s.pending, key)
		pending.timer.Stop()
		s.emitLocked(pending.event)
	}
}

func (s *catalogStream) emitLocked(event CatalogEvent) {
	if event.Reveal == nil {
		s.cursor.Seq++
		event.Cursor = s.cursorLocked()
		if len(s.history) == catalogRetention {
			s.history[0] = CatalogEvent{}
			s.history = s.history[1:]
		}
		s.history = append(s.history, event)
	}
	for sub := range s.subs {
		if !sub.send(event) {
			// A slow reader reconnects at the last event it received.
			s.removeLocked(sub)
		}
	}
}

func (s *catalogStream) removeLocked(sub *catalogSubscription) {
	if _, ok := s.subs[sub]; ok {
		delete(s.subs, sub)
		close(sub.out)
	}
}

func (sub *catalogSubscription) send(event CatalogEvent) bool {
	if event.Kind != CatalogReady && event.Kind != CatalogReset &&
		(event.ProfileID != sub.profile || !sub.allowed[event.WorkspaceID]) {
		return true
	}
	if event.Reveal == nil {
		event.EventID = "c1." + event.Cursor.Epoch + "." + sub.fingerprint + "." + strconv.FormatUint(
			event.Cursor.Seq,
			10,
		)
	}
	select {
	case sub.out <- event:
		return true
	default:
		return false
	}
}

func (m *Manager) catalogOwners(ctx context.Context, a Actor, r CatalogRequest) ([]Actor, error) {
	if (r.WorkspaceID != "") == r.AllWorkspaces || r.WorkspaceID != a.WorkspaceID {
		return nil, invalidAction()
	}
	if a.Kind == ActorApp {
		return nil, denied()
	}
	if !r.AllWorkspaces {
		if err := m.authorize(ctx, a); err != nil {
			return nil, err
		}
		return []Actor{a}, nil
	}
	if a.Kind != ActorHuman || m.cfg.Runtime.WorkspaceIDs == nil {
		return nil, denied()
	}
	if err := m.authorizeProfile(ctx, a); err != nil {
		return nil, err
	}
	return m.aggregateOwners(ctx, a)
}

func (m *Manager) CatalogStream(ctx context.Context, a Actor, r CatalogRequest) (<-chan CatalogEvent, error) {
	owners, err := m.catalogOwners(ctx, a, r)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]bool, len(owners))
	for _, owner := range owners {
		allowed[owner.WorkspaceID] = true
	}
	fingerprint, err := listcursor.Fingerprint(struct {
		Profile string
		All     bool
		Allowed map[string]bool
	}{a.ProfileID, r.AllWorkspaces, allowed})
	if err != nil {
		return nil, err
	}
	sub := &catalogSubscription{
		profile: a.ProfileID, allowed: allowed, fingerprint: fingerprint,
		out: make(chan CatalogEvent, catalogRetention+2),
	}
	s := &m.catalog
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.subs == nil {
		s.subs = make(map[*catalogSubscription]struct{})
	}
	s.subs[sub] = struct{}{}
	context.AfterFunc(ctx, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.removeLocked(sub)
	})
	s.replayLocked(sub, r.LastEventID)
	return sub.out, nil
}

// Subscribe and replay under the same lock so a change cannot cross the ready fence.
func (s *catalogStream) replayLocked(sub *catalogSubscription, last string) {
	fence := s.cursorLocked()
	if last != "" {
		prefix := "c1." + fence.Epoch + "." + sub.fingerprint + "."
		raw, ok := strings.CutPrefix(last, prefix)
		after, err := strconv.ParseUint(raw, 10, 64)
		if !ok || err != nil || after > fence.Seq || fence.Seq-after > uint64(len(s.history)) {
			sub.send(CatalogEvent{Kind: CatalogReset, Cursor: fence})
		} else {
			for _, event := range s.history {
				if event.Cursor.Seq > after {
					sub.send(event)
				}
			}
		}
	}
	sub.send(CatalogEvent{Kind: CatalogReady, Cursor: fence})
}
