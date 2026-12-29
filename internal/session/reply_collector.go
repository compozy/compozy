package session

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

var unlimitedReplyExpiry = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)

// ReplyLinks reports link changes and the current live connections. The service owns all poll workers.
type ReplyLinks interface {
	WatchReplyLinks(context.Context, func())
	ReplyComputerName(context.Context, remoteproto.ComputerID) string
	ReplyLinkLive(context.Context, remoteproto.ComputerID) bool
}

func WithReplyCollector(transport ReplyCollectorTransport, links ReplyLinks) ReplyWatchOption {
	return func(s *replyWatchService) {
		s.remote.transport = transport
		s.remote.links = links
	}
}

func (m *Manager) replyCollector() (*replyWatchService, error) {
	s, ok := m.ReplyWatches().(*replyWatchService)
	if !ok || s.remote.db == nil {
		return nil, errRemoteRepliesUnavailable
	}
	return s, nil
}

// BeginRemoteReply returns the durable request ID. Use the original message ID and the resolved target address.
func (m *Manager) BeginRemoteReply(
	ctx context.Context,
	route remoteproto.ReplyRoute,
	sender, address, message string,
	hop int,
) (string, error) {
	s, err := m.replyCollector()
	if err != nil {
		return "", err
	}
	if hop < 1 || hop > acp.MaxSessionMessageHops || !validReplyAddress(address) {
		return "", errors.New("session: invalid remote reply address or hop")
	}
	now := m.now()
	expires := unlimitedReplyExpiry
	if ttl := s.replyWatchTTL(); ttl > 0 {
		expires = now.Add(ttl)
	}
	row, err := s.remote.db.InsertRemoteReplyCollector(ctx, store.RemoteReplyCollector{
		ID:               rand.Text(),
		SenderSessionID:  sender,
		TargetComputerID: string(route.Computer),
		SentAs:           string(route.SentAs),
		TargetAddress:    address,
		MessageID:        message,
		Hop:              hop,
		CreatedAt:        now,
		ExpiresAt:        expires,
	})
	return row.ID, err
}

func validReplyAddress(address string) bool {
	if id, ok := strings.CutPrefix(address, "session:"); ok {
		return id != ""
	}
	name, ok := strings.CutPrefix(address, "agent:")
	parts := strings.Split(name, "/")
	return ok && len(parts) == 3 && parts[0] != "" && parts[2] != ""
}

func (m *Manager) BindRemoteReply(ctx context.Context, requestID, watchID, sessionID string) error {
	s, err := m.replyCollector()
	if err != nil {
		return err
	}
	_, err = s.remote.db.BindRemoteReplyCollector(ctx, requestID, watchID, sessionID)
	s.refreshCollectors()
	return err
}

// A refusal releases only this attempt. Another send can still require recovery.
func (m *Manager) FailRemoteReply(ctx context.Context, requestID string, hop int) error {
	s, err := m.replyCollector()
	if err != nil {
		return err
	}
	defer s.refreshCollectors()
	return s.remote.db.RefuseRemoteReplyAttempt(ctx, requestID, hop)
}

// LostRemoteReply leaves the request in sending. Only Find can resolve a lost response.
func (m *Manager) LostRemoteReply() {
	if s, err := m.replyCollector(); err == nil {
		s.refreshCollectors()
	}
}

func (s *replyWatchService) removeCollector(ctx context.Context, c store.RemoteReplyCollector) error {
	_, err := s.remote.db.EndRemoteReplyCollector(
		ctx,
		c,
		time.Time{},
		store.SessionInputQueueInsert{},
		store.SessionMessageReceipt{},
	)
	return err
}

func (s *replyWatchService) refreshCollectors() {
	select {
	case s.remote.refresh <- struct{}{}:
	default:
	}
}

func (s *replyWatchService) eachCollector(
	ctx context.Context,
	sender string,
	visit func(store.RemoteReplyCollector) error,
) error {
	if s.remote.db == nil {
		return nil
	}
	filter := store.RemoteReplyCollectorQuery{SenderSessionID: sender, Limit: 256}
	for {
		rows, err := s.remote.db.ListRemoteReplyCollectors(ctx, filter)
		if err != nil {
			return err
		}
		for _, c := range rows {
			if err := visit(c); err != nil {
				return err
			}
		}
		if len(rows) < filter.Limit {
			return nil
		}
		filter.AfterID = rows[len(rows)-1].ID
	}
}

func (s *replyWatchService) collectorSignals(
	ctx context.Context,
	sender string,
	until time.Time,
	signals []WorkSignal,
) ([]WorkSignal, error) {
	if sender == "" {
		return signals, nil
	}
	now := s.manager.now()
	err := s.eachCollector(ctx, sender, func(c store.RemoteReplyCollector) error {
		if c.State != store.RemoteReplyClosing && now.Before(c.ExpiresAt) {
			signals = append(
				signals,
				WorkSignal{Kind: WorkSignalAwaitingReply, Since: c.CreatedAt, Ref: c.ID, ValidUntil: until},
			)
		}
		return nil
	})
	return signals, err
}

func (s *replyWatchService) closeSenderCollectors(ctx context.Context, sender string) error {
	if sender == "" {
		return nil
	}
	defer s.refreshCollectors()
	return s.eachCollector(ctx, sender, func(c store.RemoteReplyCollector) error {
		return s.closeCollector(ctx, &c, s.manager.now())
	})
}

// Unlimited watches still need a finite retry window after settlement.
func replyAckDeadline(now, expires time.Time) time.Time {
	if expires.Equal(unlimitedReplyExpiry) {
		return now.Add(compozyconfig.DefaultSessionMessagingConfig().ReplyWatchTTL)
	}
	return expires
}

func (s *replyWatchService) closeCollector(ctx context.Context, c *store.RemoteReplyCollector, now time.Time) error {
	if c.RemoteWatchID == "" || !now.Before(c.ExpiresAt) {
		return s.removeCollector(ctx, *c)
	}
	if c.State == store.RemoteReplyClosing {
		return nil
	}
	c.ExpiresAt = replyAckDeadline(now, c.ExpiresAt)
	return s.remote.db.CloseRemoteReplyCollector(ctx, *c)
}

func (s *replyWatchService) sweepRemoteReplies(ctx context.Context) {
	if s.remote.db == nil {
		return
	}
	now := s.manager.now()
	if ttl := s.replyWatchTTL(); ttl > 0 {
		_, err := s.remote.db.DeleteOldRemoteReplyOutbox(ctx, now.Add(-ttl))
		s.logError(ctx, err)
	}
	err := s.eachCollector(ctx, "", func(c store.RemoteReplyCollector) error {
		if c.State == store.RemoteReplyClosing {
			s.logError(ctx, s.closeCollector(ctx, &c, now))
			return nil
		}
		if !now.Before(c.ExpiresAt) {
			s.logError(
				ctx,
				s.finishCollector(ctx, c, store.ReplyOutcomeExpired, "The remote reply watch expired.", time.Time{}),
			)
			return nil
		}
		sender, err := s.manager.StoredStatus(ctx, c.SenderSessionID)
		if errors.Is(err, ErrSessionNotFound) || (err == nil && sender.ArchivedAt != nil) {
			s.logError(ctx, s.closeCollector(ctx, &c, now))
		}
		return nil
	})
	s.logError(ctx, err)
	s.refreshCollectors()
}

// Shutdown joins the collectors with reconciliation. A resume that they start is a separate wake.
func (s *replyWatchService) startCollectors(ctx context.Context) {
	if s.remote.db == nil || s.remote.transport == nil || s.remote.links == nil {
		return
	}
	s.operations.Go(func() {
		if s.recoveryGate != nil {
			select {
			case <-s.recoveryGate:
			case <-ctx.Done():
				return
			}
		}
		s.operations.Go(func() { s.remote.links.WatchReplyLinks(ctx, s.refreshCollectors) })
		s.runCollectors(ctx)
	})
}

type replyGroup struct {
	route    remoteproto.ReplyRoute
	rows     []store.RemoteReplyCollector
	nextFind map[string]time.Time
	acked    map[string]int64
	after    string
}

func collectorRoute(c store.RemoteReplyCollector) remoteproto.ReplyRoute {
	return remoteproto.ReplyRoute{
		Computer: remoteproto.ComputerID(c.TargetComputerID),
		SentAs:   remoteproto.ReplyIdentity(c.SentAs),
	}
}

// One worker owns all network calls for a route until its pass ends.
func (s *replyWatchService) runCollectors(ctx context.Context) {
	running := map[remoteproto.ReplyRoute]bool{}
	groups := map[remoteproto.ReplyRoute]*replyGroup{}
	done := make(chan remoteproto.ReplyRoute)
	for ctx.Err() == nil {
		pending := map[remoteproto.ReplyRoute][]store.RemoteReplyCollector{}
		err := s.eachCollector(ctx, "", func(c store.RemoteReplyCollector) error {
			route := collectorRoute(c)
			pending[route] = append(pending[route], c)
			return nil
		})
		if err == nil {
			for route := range groups {
				if !running[route] && len(pending[route]) == 0 {
					delete(groups, route)
				}
			}
			for route, rows := range pending {
				if running[route] || !s.remote.links.ReplyLinkLive(ctx, route.Computer) {
					continue
				}
				group := groups[route]
				if group == nil {
					group = &replyGroup{route: route}
					groups[route] = group
				}
				group.rows = rows
				running[route] = true
				s.operations.Go(func() {
					pause := s.collectGroup(ctx, group)
					if pause > 0 {
						timer := time.NewTimer(pause)
						defer timer.Stop()
						select {
						case <-ctx.Done():
							return
						case <-timer.C:
						}
					}
					select {
					case done <- route:
					case <-ctx.Done():
					}
				})
			}
		} else {
			s.logError(ctx, err)
		}
		select {
		case <-ctx.Done():
			return
		case route := <-done:
			delete(running, route)
		case <-s.remote.refresh:
		}
	}
}
