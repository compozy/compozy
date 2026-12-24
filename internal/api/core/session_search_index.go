package core

import (
	"context"
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/sessionsearch"
	"github.com/gin-gonic/gin"
)

const sessionSearchIndexSurface = "session search index"

var errSessionSearchIndexUnavailable = errors.New("api: session search index is unavailable")

// SessionSearchIndexService searches the text of every session, reports its index and builds it again.
type SessionSearchIndexService interface {
	Search(ctx context.Context, request sessionsearch.Request) (sessionsearch.Result, error)
	// DropRemoved takes out of a search result the threads that lost text after the search started.
	DropRemoved(result *sessionsearch.Result)
	Preview(ctx context.Context, request sessionsearch.PreviewRequest) (sessionsearch.Preview, error)
	Status(ctx context.Context) (sessionsearch.Status, error)
	Rebuild(ctx context.Context) error
}

// GetSessionSearchIndex returns the state and the totals of the text index.
// The totals cover every profile of the computer, so agents do not read them.
func (h *BaseHandlers) GetSessionSearchIndex(c *gin.Context) {
	if !h.requireOperatorSurface(c, sessionSearchIndexSurface) {
		return
	}
	if h.SessionSearchIndex == nil {
		h.respondError(c, http.StatusServiceUnavailable, errSessionSearchIndexUnavailable)
		return
	}
	h.respondSessionSearchIndex(c, http.StatusOK)
}

// RebuildSessionSearchIndex accepts a new build. During a build it changes nothing.
// The build covers every profile of the computer, so agents do not start it.
func (h *BaseHandlers) RebuildSessionSearchIndex(c *gin.Context) {
	if !h.requireOperatorSurface(c, sessionSearchIndexSurface) {
		return
	}
	if h.SessionSearchIndex == nil {
		h.respondError(c, http.StatusServiceUnavailable, errSessionSearchIndexUnavailable)
		return
	}
	if err := h.SessionSearchIndex.Rebuild(c.Request.Context()); err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	h.respondSessionSearchIndex(c, http.StatusAccepted)
}

func (h *BaseHandlers) respondSessionSearchIndex(c *gin.Context, code int) {
	status, err := h.SessionSearchIndex.Status(c.Request.Context())
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(code, contract.SessionSearchIndexStatus{
		State:           contract.SessionSearchIndexState(status.State),
		IndexedSessions: status.IndexedSessions,
		TotalSessions:   status.TotalSessions,
		FailedSessions:  status.FailedSessions,
		SizeBytes:       status.SizeBytes,
		LastErrorCode:   status.LastErrorCode,
	})
}
