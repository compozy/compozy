package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

type SessionMessageReader interface {
	ListSessionMessageReceipts(context.Context, store.SessionMessageReceiptQuery) ([]store.SessionMessageReceipt, error)
}

type SessionMessagesQuery struct {
	Scope         store.ReadScope
	Workspace     string
	AllWorkspaces bool
	Since         string
	Cursor        string
	Limit         *int
}

type messagePosition struct {
	Seq   int64
	Since time.Time
}

func (input SessionMessagesQuery) page(now time.Time) (store.SessionMessageReceiptQuery, string, error) {
	q := store.SessionMessageReceiptQuery{Scope: input.Scope, AllWorkspaces: input.AllWorkspaces}
	if input.AllWorkspaces == (input.Workspace != "") {
		return q, "", session.ErrCatalogScopeInvalid
	}
	if !q.AllWorkspaces {
		ws := input.Workspace
		if ws == workspaceaccess.UserSelector {
			ws = ""
		}
		q.WorkspaceIDs = []string{ws}
	}
	fingerprint, err := listcursor.Fingerprint(q)
	if err != nil {
		return q, "", err
	}
	limit := 100
	if input.Limit != nil {
		limit = *input.Limit
	}
	if limit < 1 || limit > 500 {
		return q, "", errors.New("limit must be between 1 and 500")
	}
	q.Limit = limit + 1
	q.Since = now.Add(-time.Hour)
	if input.Since != "" {
		q.Since, err = time.Parse(time.RFC3339Nano, input.Since)
		if err != nil {
			return q, "", errors.New("since must be an RFC 3339 timestamp")
		}
	}
	if input.Cursor != "" {
		pos, decodeErr := listcursor.Decode[messagePosition](
			input.Cursor,
			1,
			contract.SessionMessageEvent,
			fingerprint,
			listcursor.DefaultMaxEncodedSize,
		)
		if decodeErr != nil || pos.Seq <= 0 || pos.Since.IsZero() || (input.Since != "" && !pos.Since.Equal(q.Since)) {
			return q, "", listcursor.ErrInvalid
		}
		q.AfterSeq, q.Since = pos.Seq, pos.Since
	}
	// A timestamp from a client can lose part of a second in transit. The query
	// still excludes every expired receipt, including on a subsequent page.
	if input.Cursor == "" && now.Sub(q.Since) >= store.SessionMessageRetention+time.Second {
		return q, "", errors.New("since accepts at most 7 days")
	}
	return q, fingerprint, nil
}

// SessionMessages reads a receiver-scoped page. Its cursor keeps the original time boundary.
func SessionMessages(
	ctx context.Context,
	reader SessionMessageReader,
	viewer SessionMessageViewer,
	input SessionMessagesQuery,
	now time.Time,
) (contract.SessionMessagesResponse, error) {
	var result contract.SessionMessagesResponse
	q, fingerprint, err := input.page(now)
	if err != nil {
		return result, fmt.Errorf("%w: %w", session.ErrListQueryInvalid, err)
	}
	anchor := q.Since.UTC()
	if cutoff := now.Add(-store.SessionMessageRetention); q.Since.Before(cutoff) {
		q.Since = cutoff
	}
	viewer.access = make(map[workspaceaccess.TargetRef]bool)
	// The query limits the receivers to the approved aggregate. Senders still need independent access.
	viewer.aggregateReceivers = q.AllWorkspaces &&
		workspaceaccess.DispatchDecision(ctx, viewer.Actor.SessionID, workspaceaccess.TargetRef{
			Kind: workspaceaccess.TargetAggregate, ProfileID: q.Scope.ProfileID, AllProfiles: q.Scope.AllProfiles,
		}).Allowed
	result.Messages = make([]contract.SessionMessagePayload, 0)
	var last int64
	for {
		rows, readErr := reader.ListSessionMessageReceipts(ctx, q)
		if readErr != nil {
			return result, readErr
		}
		for i := range rows {
			r := &rows[i]
			if r.Seq <= q.AfterSeq {
				return result, errors.New("api: message sequence did not advance")
			}
			q.AfterSeq = r.Seq
			item, ok := viewer.project(ctx, r, q.Scope.ProfileID)
			if !ok {
				continue
			}
			if len(result.Messages) == q.Limit-1 {
				result.NextCursor, err = listcursor.Encode(
					1,
					contract.SessionMessageEvent,
					fingerprint,
					messagePosition{Seq: last, Since: anchor},
				)
				return result, err
			}
			result.Messages = append(result.Messages, item)
			last = r.Seq
		}
		if len(rows) < q.Limit {
			return result, nil
		}
	}
}

func (h *BaseHandlers) ListSessionMessages(c *gin.Context) {
	if !h.requireOperatorOrGrantedAgent(c, "session catalog") {
		return
	}
	actor, ok := h.instanceActor(c)
	if !ok {
		return
	}
	scope, all, workspace, err := h.parseSessionCatalogReadScope(c)
	if err != nil {
		if isProfileDomainError(err) {
			respondProfileError(c, err)
		} else {
			h.respondError(c, http.StatusBadRequest, err)
		}
		return
	}
	input := SessionMessagesQuery{
		Scope:         scope,
		AllWorkspaces: all,
		Workspace:     workspace,
		Since:         c.Query("since"),
		Cursor:        c.Query("cursor"),
	}
	if raw, found := c.GetQuery("limit"); found {
		limit, parseErr := strconv.Atoi(raw)
		if parseErr != nil {
			h.respondError(c, http.StatusBadRequest, errors.New("limit must be an integer"))
			return
		}
		input.Limit = &limit
	}
	reader, ok := h.Sessions.(SessionMessageReader)
	if !ok {
		reader, ok = h.SessionCatalog.(SessionMessageReader)
		if !ok {
			h.respondError(c, http.StatusServiceUnavailable, errors.New("api: message receipts are unavailable"))
			return
		}
	}
	viewer := SessionMessageViewer{Actor: actor, Policy: h.WorkspaceAccess}
	response, err := SessionMessages(c.Request.Context(), reader, viewer, input, h.nowUTC())
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, session.ErrListQueryInvalid) {
			status = http.StatusBadRequest
		}
		h.respondError(c, status, err)
		return
	}
	c.JSON(http.StatusOK, response)
}
