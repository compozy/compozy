package core

import (
	"context"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/gin-gonic/gin"
)

type browserCatalogSource interface {
	CatalogStream(context.Context, browser.Actor, browser.CatalogRequest) (<-chan browser.CatalogEvent, error)
}

func (h *BaseHandlers) streamBrowserCatalog(c *gin.Context, a browser.Actor) {
	source, ok := h.Browser.(browserCatalogSource)
	if !ok {
		browserError(c, browserDenied(browser.ErrorCodeDisabled))
		return
	}
	var all bool
	if value, present := c.GetQuery("all_workspaces"); present {
		var err error
		if all, err = strconv.ParseBool(value); err != nil {
			browserError(c, browserDenied(browser.ErrorCodeInvalidRequest))
			return
		}
	}
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	events, err := source.CatalogStream(ctx, a, browser.CatalogRequest{
		WorkspaceID: a.WorkspaceID, AllWorkspaces: all, LastEventID: eventStreamCursor(c),
	})
	if err != nil {
		browserError(c, err)
		return
	}
	writer, closeStream, ok := h.prepareEventStream(c)
	if !ok {
		return
	}
	defer closeStream()
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case event, open := <-events:
			if !open {
				return
			}
			if err := WriteSSE(writer, browserCatalogMessage(event)); err != nil {
				h.logSSEWriteFailure("browser.catalog", err)
				return
			}
		case <-ticker.C:
			if err := WriteSSEComment(writer, "keep-alive"); err != nil {
				return
			}
		case <-h.StreamDoneChannel():
			return
		case <-ctx.Done():
			return
		}
	}
}

func browserCatalogMessage(e browser.CatalogEvent) SSEMessage {
	if e.Kind == browser.CatalogReady || e.Kind == browser.CatalogReset {
		return SSEMessage{ID: e.EventID, Name: e.Kind, Data: gin.H{"catalog": e.Cursor}}
	}
	data := gin.H{
		"workspace_id": e.WorkspaceID, "profile_id": e.ProfileID,
		"tab_id": e.TabID, "home_session_id": e.HomeSessionID,
	}
	if e.Reveal != nil {
		data["turn_age_ms"] = e.Reveal.TurnAge.Milliseconds()
		data["expires_in_ms"] = e.Reveal.ExpiresIn.Milliseconds()
		return SSEMessage{Name: "browser_reveal", Data: data}
	}
	data["catalog"] = e.Cursor
	data["kind"] = e.Kind
	if e.HomeChanged {
		data["previous_home_session_id"] = e.PreviousHomeSessionID
	}
	if e.Reason != "" {
		data["reason"] = e.Reason
	}
	return SSEMessage{ID: e.EventID, Name: "browser_catalog_changed", Data: data}
}
