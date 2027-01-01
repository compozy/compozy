package session

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

var ErrRemoteWatchNotFound = errors.New("session: the remote reply watch was not found")
var errRemoteRepliesUnavailable = errors.New("session: remote replies are unavailable")

// RemoteReplyTarget accepts an owner from VerifyReplyRequest, without the session suffix.
type RemoteReplyTarget interface {
	FindRemoteReply(context.Context, string, string) (remoteproto.FoundWatch, error)
	PollRemoteReplies(context.Context, string, []remoteproto.ReplyCursor) (remoteproto.ReplyPage, error)
	AckRemoteReply(context.Context, string, string, int64) error
}

type remoteReplyStore interface {
	DeliverRemoteInteraction(context.Context, *store.ReplyWatch, *store.PendingInteraction, string) (bool, error)
	GetRemoteReplyWatchByRequest(context.Context, string, string) (store.ReplyWatch, error)
	DeliverRemoteReplyWatch(context.Context, string, int64, remoteproto.ReplySource) (int64, error)
	ListRemoteReplyOutbox(context.Context, string, int64, int) ([]store.RemoteReplyOutbox, error)
	AckRemoteReplyOutbox(context.Context, string, int64) error
	DeleteOldRemoteReplyOutbox(context.Context, time.Time) (int64, error)
	InsertRemoteReplyCollector(context.Context, store.RemoteReplyCollector) (store.RemoteReplyCollector, error)
	ListRemoteReplyCollectors(context.Context, store.RemoteReplyCollectorQuery) ([]store.RemoteReplyCollector, error)
	RefuseRemoteReplyAttempt(context.Context, string, int) error
	BindRemoteReplyCollector(context.Context, string, string, string) (bool, error)
	CollectRemoteReply(
		context.Context, string, *remoteproto.RemoteReply, time.Time,
		store.SessionInputQueueInsert,
		store.SessionMessageReceipt,
	) (bool, error)
	EndRemoteReplyCollector(
		context.Context,
		store.RemoteReplyCollector,
		time.Time,
		store.SessionInputQueueInsert,
		store.SessionMessageReceipt,
	) (bool, error)
	CloseRemoteReplyCollector(context.Context, store.RemoteReplyCollector) error
}

type remoteReplies struct {
	db        remoteReplyStore
	links     ReplyLinks
	transport ReplyCollectorTransport
	refresh   chan struct{}
	mu        sync.Mutex
	changed   chan struct{}
}

func newRemoteReplies(db store.ReplyWatchStore) remoteReplies {
	var repo remoteReplyStore
	if remote, ok := db.(remoteReplyStore); ok {
		repo = remote
	}
	return remoteReplies{db: repo, refresh: make(chan struct{}, 1), changed: make(chan struct{})}
}

func (s *replyWatchService) deliverRemote(ctx context.Context, w store.ReplyWatch) error {
	if s.remote.db == nil {
		return errRemoteRepliesUnavailable
	}
	revision, err := s.remote.db.DeliverRemoteReplyWatch(ctx, w.ID, w.LastRevision, remoteproto.ReplySource{})
	if err == nil && revision > 0 {
		s.signalRemoteReply()
	}
	return err
}

func (s *replyWatchService) signalRemoteReply() {
	s.remote.mu.Lock()
	close(s.remote.changed)
	s.remote.changed = make(chan struct{})
	s.remote.mu.Unlock()
}

func (s *replyWatchService) FindRemoteReply(ctx context.Context, owner, id string) (remoteproto.FoundWatch, error) {
	if s.remote.db == nil {
		return remoteproto.FoundWatch{}, errRemoteRepliesUnavailable
	}
	w, err := s.remote.db.GetRemoteReplyWatchByRequest(ctx, owner+"/", id)
	if errors.Is(err, sql.ErrNoRows) {
		return remoteproto.FoundWatch{}, nil
	}
	if err != nil {
		return remoteproto.FoundWatch{}, err
	}
	return remoteproto.FoundWatch{Found: true, WatchID: w.ID, SessionID: w.TargetSessionID}, nil
}

func (s *replyWatchService) ownedWatch(ctx context.Context, owner, id string) (store.ReplyWatch, error) {
	if s.remote.db == nil {
		return store.ReplyWatch{}, errRemoteRepliesUnavailable
	}
	w, err := s.store.GetReplyWatch(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return store.ReplyWatch{}, err
	}
	prefix, _, ok := strings.Cut(w.SenderKey, "/")
	if !ok || prefix != owner || w.Role != store.ReplyWatchRoleRemote {
		return store.ReplyWatch{}, ErrRemoteWatchNotFound
	}
	return w, nil
}

func (s *replyWatchService) AckRemoteReply(ctx context.Context, owner, id string, revision int64) error {
	w, err := s.ownedWatch(ctx, owner, id)
	if err != nil || revision > w.LastRevision || revision <= 0 {
		return err
	}
	return s.remote.db.AckRemoteReplyOutbox(ctx, id, revision)
}

func (s *replyWatchService) PollRemoteReplies(
	ctx context.Context,
	owner string,
	cursors []remoteproto.ReplyCursor,
) (remoteproto.ReplyPage, error) {
	deadline := time.NewTimer(25 * time.Second)
	defer deadline.Stop()
	// Supersession and deletion can commit outside Deliver.
	refresh := time.NewTicker(2 * time.Second)
	defer refresh.Stop()
	for {
		s.remote.mu.Lock()
		changed := s.remote.changed
		s.remote.mu.Unlock()
		page, err := s.replyPage(ctx, owner, cursors)
		if err != nil || len(page.Replies)+len(page.Closed) > 0 || len(cursors) == 0 {
			return page, err
		}
		select {
		case <-ctx.Done():
			return remoteproto.ReplyPage{}, ctx.Err()
		case <-deadline.C:
			return page, nil
		case <-changed:
		case <-refresh.C:
		}
	}
}

func (s *replyWatchService) replyPage(
	ctx context.Context,
	owner string,
	cursors []remoteproto.ReplyCursor,
) (remoteproto.ReplyPage, error) {
	page := remoteproto.ReplyPage{Replies: []remoteproto.RemoteReply{}, Closed: []remoteproto.ClosedWatch{}}
	for _, cursor := range cursors {
		w, err := s.ownedWatch(ctx, owner, cursor.WatchID)
		if errors.Is(err, ErrRemoteWatchNotFound) {
			page.Closed = append(page.Closed, remoteproto.ClosedWatch{WatchID: cursor.WatchID, Reason: "not_found"})
			continue
		}
		if err != nil {
			return remoteproto.ReplyPage{}, err
		}
		// The regular sweep skips busy sessions. A poll must observe a blocked consuming turn.
		if w.State == store.ReplyWatchArmed {
			if target, ok := s.manager.Get(w.TargetSessionID); ok && len(target.Info().PendingInteractions) > 0 {
				if err := s.reconcileArmed(ctx, w, replyWatchEvent); err != nil {
					return remoteproto.ReplyPage{}, err
				}
			}
		}
		rows, err := s.remote.db.ListRemoteReplyOutbox(ctx, w.ID, cursor.LastRevision, 2)
		if err != nil {
			return remoteproto.ReplyPage{}, err
		}
		for _, r := range rows {
			page.Replies = append(page.Replies, remoteproto.RemoteReply{
				WatchID:   w.ID,
				Revision:  r.Revision,
				Final:     r.Final,
				Interim:   r.Interim,
				Outcome:   r.Outcome,
				Text:      r.ReplyText,
				Truncated: r.ReplyTruncated,
				Hop:       r.Hop,
				From: remoteproto.ReplySource{
					SessionID:   r.FromSessionID,
					WorkspaceID: r.FromWorkspaceID,
					ProfileID:   r.FromProfileID,
					AgentName:   r.FromAgentName,
					Title:       r.FromTitle,
				},
			})
		}
		if len(rows) == 0 && (w.State == store.ReplyWatchAbandoned || w.State == store.ReplyWatchDelivered) {
			reason := "ended"
			if w.AbandonReason == "superseded" {
				reason = w.AbandonReason
			}
			page.Closed = append(page.Closed, remoteproto.ClosedWatch{WatchID: w.ID, Reason: reason})
		}
	}
	return page, nil
}
