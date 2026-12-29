package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/gin-gonic/gin"
)

type streamToolDetailsKey struct{}

func parseToolDetails(c *gin.Context) (transcript.DetailMode, error) {
	switch mode := strings.TrimSpace(c.Query("tool_details")); mode {
	case "", contract.SessionToolDetailsInline:
		return transcript.DetailInline, nil
	case contract.SessionToolDetailsReference:
		return transcript.DetailReference, nil
	default:
		return transcript.DetailInline, fmt.Errorf("invalid tool_details query: %q; use inline or reference", mode)
	}
}

func selectStreamToolDetails(c *gin.Context, frameMode string) error {
	details, err := parseToolDetails(c)
	if err != nil || details == transcript.DetailInline {
		return err
	}
	if frameMode == contract.SessionStreamFrameRaw {
		return errors.New("tool_details=reference is not supported for raw frames; use frames=transcript")
	}
	c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), streamToolDetailsKey{}, details))
	return nil
}

func streamToolDetails(ctx context.Context) transcript.DetailMode {
	if details, ok := ctx.Value(streamToolDetailsKey{}).(transcript.DetailMode); ok {
		return details
	}
	return transcript.DetailInline
}

type sessionToolDetailReader interface {
	TranscriptToolDetail(
		ctx context.Context,
		sessionID, entryID, toolCallID string,
	) (transcript.ToolDetail, bool, error)
}

// SessionTranscriptTool returns the complete part with the same image policy as the page.
func (h *BaseHandlers) SessionTranscriptTool(c *gin.Context) {
	c.Header(cacheControlHeader, "no-store")
	sessionID, _, ok := h.routeSessionRead(c)
	if !ok {
		return
	}
	entryID := c.Query("entry_id")
	if strings.TrimSpace(entryID) == "" {
		c.JSON(
			http.StatusBadRequest,
			contract.ErrorPayload{Code: "entry_id_required", Error: "entry_id query is required"},
		)
		return
	}
	if err := selectToolImages(c); err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	reader, ok := h.Sessions.(sessionToolDetailReader)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("transcript tool reader is unavailable"))
		return
	}
	ctx := c.Request.Context()
	detail, found, err := reader.TranscriptToolDetail(ctx, sessionID, entryID, c.Param("tool_call_id"))
	if err != nil {
		h.logSessionReadError("transcript tool", sessionID, err)
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	if !found {
		c.JSON(
			http.StatusNotFound,
			contract.ErrorPayload{Code: "tool_call_not_found", Error: "transcript tool call not found"},
		)
		return
	}
	entries := []transcript.Entry{{Message: transcript.UIMessage{Parts: []transcript.UIMessagePart{detail.Part}}}}
	detail.Part = transcriptEntriesFor(ctx, sessionID, entries)[0].Message.Parts[0]
	c.JSON(http.StatusOK, detail)
}
