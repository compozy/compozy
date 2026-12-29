package session

import (
	"context"

	"github.com/compozy/compozy/internal/remoteproto"
)

// ReplyCollectorTransport uses one identity for each request.
type ReplyCollectorTransport interface {
	Poll(
		ctx context.Context,
		route remoteproto.ReplyRoute,
		cursors []remoteproto.ReplyCursor,
	) (remoteproto.ReplyPage, error)
	Find(ctx context.Context, route remoteproto.ReplyRoute, requestID string) (remoteproto.FoundWatch, error)
	Ack(ctx context.Context, route remoteproto.ReplyRoute, watchID string, revision int64) error
}
