package browser

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"strings"
	"time"
)

type RelayTicketRequest struct {
	DesktopClientID string `json:"desktop_client_id"`
	ProductWCID     int64  `json:"product_wc_id"`
}

type RelayTicketResult struct {
	Ticket           string   `json:"ticket"`
	ProtectedOrigins []string `json:"protected_origins"`
}

type relayTicket struct {
	client, profile string
	product         int64
	expires         time.Time
}

type relayReplacement struct{}

func WithRelayReplacement(ctx context.Context) context.Context {
	return context.WithValue(ctx, relayReplacement{}, true)
}

func (m *Manager) relayOperator(ctx context.Context, a Actor) error {
	cfg := m.cfg.Runtime
	if cfg.Remote != nil && cfg.Remote(ctx) || a.ID != "operator" || cfg.Desktop == nil || cfg.Purges == nil {
		return denied()
	}
	return profileOperator(a)
}

func (m *Manager) relayTicket(ctx context.Context, a Actor, raw []byte) (any, error) {
	if err := m.relayOperator(ctx, a); err != nil {
		return nil, err
	}
	var req RelayTicketRequest
	if err := decodeInput(raw, &req); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.DesktopClientID) == "" || len(req.DesktopClientID) > 256 || req.ProductWCID <= 0 {
		return nil, invalidAction()
	}
	s := m.cfg.Runtime.state
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for key, t := range s.tickets {
		if !now.Before(t.expires) {
			delete(s.tickets, key)
		}
	}
	if len(s.tickets) >= attachCapacity {
		return nil, denied()
	}
	token := "rtkt-" + rand.Text()
	s.tickets[sha256.Sum256([]byte(token))] = relayTicket{
		client:  req.DesktopClientID,
		product: req.ProductWCID,
		profile: a.ProfileID,
		expires: now.Add(AttachTicketTTL),
	}
	return RelayTicketResult{Ticket: token, ProtectedOrigins: m.cfg.Guard.Origins}, nil
}

func (m *Manager) ServeDesktopRelay(ctx context.Context, a Actor, ticket string, conn io.ReadWriteCloser) error {
	if err := m.relayOperator(ctx, a); err != nil {
		return err
	}
	if conn == nil || !strings.HasPrefix(ticket, "rtkt-") || len(ticket) > 128 {
		return denied()
	}
	cfg := m.cfg.Runtime
	s := cfg.state
	digest := sha256.Sum256([]byte(ticket))
	s.mu.Lock()
	t, ok := s.tickets[digest]
	delete(s.tickets, digest)
	s.mu.Unlock()
	if !ok || t.profile != a.ProfileID || !time.Now().Before(t.expires) {
		return denied()
	}
	replace, ok := ctx.Value(relayReplacement{}).(bool)
	return cfg.Desktop.Serve(ctx, DesktopConnection{
		ProfileID: t.profile, ClientID: t.client, ProductWCID: t.product, Replace: ok && replace,
		Policy: cfg.Policy, Hooks: m.cfg.Hooks, Pending: cfg.Purges.Pending, Acknowledge: s.profiles.AcknowledgePurge,
	}, conn)
}

func (m *Manager) desktopTab(t *liveTab, p ProfileRecord) DesktopTab {
	return DesktopTab{ProfileID: p.ProfileID, WorkspaceID: t.owner.WorkspaceID, ID: t.id, Partition: p.Partition(),
		Guard: func(ctx context.Context, url, resource string, top bool) error {
			if err := m.runtimeAccess(ctx, t.owner); err != nil {
				return err
			}
			req := NavigationRequest{Actor: t.owner, TabID: t.id, URL: url, ResourceType: resource, TopLevel: top}
			if err := m.cfg.Guard.Check(ctx, req, m.cfg.Hooks); err != nil {
				return err
			}
			if m.cfg.PreNavigate != nil {
				t.mu.Lock()
				tainted := t.info.VaultTainted
				t.mu.Unlock()
				return m.cfg.PreNavigate(ctx, req, tainted)
			}
			return nil
		},
		Notify: func(ctx context.Context, kind string, open bool, epoch uint64, client string) error {
			m.mu.Lock()
			ready := m.tabs[t.id] == t && t.ready && !m.closed && m.removing[t.owner.WorkspaceID] == ""
			m.mu.Unlock()
			if !ready {
				return nil
			}
			switch kind {
			case "devtools":
				t.control.mu.Lock()
				t.control.state.DevTools = open
				t.control.mu.Unlock()
			case "human_input":
				c := t.control
				c.mu.Lock()
				if c.state.Draining || c.state.Epoch+1 != epoch {
					c.mu.Unlock()
					return controlLost()
				}
				a := Actor{
					Kind:        ActorHuman,
					ID:          client,
					ProfileID:   t.owner.ProfileID,
					WorkspaceID: t.owner.WorkspaceID,
					IsOperator:  true,
				}
				if err := c.transfer(ctx, a); err != nil {
					return err
				}
				t.observe(opControl, "", 0)
			case "detached", "disconnected":
				return m.desktopDetached(ctx, t, kind == "disconnected")
			default:
				return nil
			}
			return t.hub.BroadcastControl()
		}}
}

func (m *Manager) desktopDetached(ctx context.Context, t *liveTab, disconnected bool) error {
	tabs := []*liveTab{t}
	if disconnected && t.lease != nil {
		m.mu.Lock()
		for _, other := range m.tabs {
			if other != t && other.ready && other.lease == t.lease && other.info.Runtime == RuntimeDesktop {
				tabs = append(tabs, other)
			}
		}
		m.mu.Unlock()
	}
	// Release every sibling before a headless driver claims the profile.
	var result error
	var restore []*liveTab
	for _, old := range tabs {
		if err := m.closeTab(ctx, old, false); err != nil {
			result = errors.Join(result, err)
			continue
		}
		if !old.profile.Ephemeral {
			restore = append(restore, old)
		}
	}
	for _, old := range restore {
		info := old.snapshot()
		req := OpenRequest{
			BrowserProfile: info.BrowserProfile,
			URL:            info.URL,
			Viewport:       info.Viewport,
			Runtime:        RuntimeHeadless,
		}
		m.mu.Lock()
		if m.closed || m.removing[old.owner.WorkspaceID] != "" {
			m.mu.Unlock()
			return result
		}
		m.dormant[old.id] = dormantTab{
			loopRunID: old.owner.LoopRunID,
			profile:   old.owner.ProfileID,
			workspace: old.owner.WorkspaceID,
			request:   req,
		}
		m.mu.Unlock()
		_, err := m.open(ctx, old.owner, old.id, req, true)
		if err == nil {
			slog.WarnContext(
				ctx,
				"The browser changed to the headless runtime.",
				fieldTabID,
				old.id,
				"storage_warning",
				"The browser cannot transfer localStorage or IndexedDB.",
			)
		} else if !errors.Is(err, &Error{Code: ErrorCodeProfileRuntimeConflict}) {
			result = errors.Join(result, err)
		}
	}
	return result
}
