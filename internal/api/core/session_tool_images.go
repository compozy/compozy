package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/gin-gonic/gin"
)

type toolImageReferencesKey struct{}

type sessionToolImageReader interface {
	TranscriptToolImage(ctx context.Context, id, toolCallID, digest string) (transcript.ToolImage, bool, error)
}

// selectToolImages reads the tool_images query of a transcript read. The request context keeps the
// choice, because a stream writes many frames for one request.
func selectToolImages(c *gin.Context) error {
	switch mode := strings.TrimSpace(c.Query("tool_images")); mode {
	case "", contract.SessionToolImagesInline:
		return nil
	case contract.SessionToolImagesReference:
		c.Request = c.Request.WithContext(
			context.WithValue(c.Request.Context(), toolImageReferencesKey{}, true),
		)
		return nil
	default:
		return fmt.Errorf(
			"invalid tool_images query: %q; use %s or %s",
			mode, contract.SessionToolImagesInline, contract.SessionToolImagesReference,
		)
	}
}

// selectStreamToolImages refuses references for raw frames, which repeat the stored events.
func selectStreamToolImages(c *gin.Context, frameMode string) error {
	if err := selectToolImages(c); err != nil {
		return err
	}
	if frameMode == contract.SessionStreamFrameRaw && toolImageReferences(c.Request.Context()) {
		return fmt.Errorf(
			"tool_images=%s is not supported for raw frames; use frames=%s",
			contract.SessionToolImagesReference, contract.SessionStreamFrameTranscript,
		)
	}
	return nil
}

func toolImageReferences(ctx context.Context) bool {
	selected, ok := ctx.Value(toolImageReferencesKey{}).(bool)
	return ok && selected
}

// SessionTranscriptImage returns the bytes of one image that a transcript page references. The
// digest names the bytes, so a browser can keep them.
func (h *BaseHandlers) SessionTranscriptImage(c *gin.Context) {
	digest := strings.ToLower(strings.TrimSpace(c.Param("digest")))
	if decoded, err := hex.DecodeString(digest); err != nil || len(decoded) != sha256.Size {
		h.respondError(c, http.StatusBadRequest, errors.New("digest must be a hexadecimal SHA-256"))
		return
	}
	toolCallID := c.Query("tool_call_id")
	if strings.TrimSpace(toolCallID) == "" {
		h.respondError(c, http.StatusBadRequest, errors.New("tool_call_id query is required"))
		return
	}
	sessionID, _, ok := h.routeSessionRead(c)
	if !ok {
		return
	}
	reader, ok := h.Sessions.(sessionToolImageReader)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("transcript image reader is unavailable"))
		return
	}
	image, found, err := reader.TranscriptToolImage(c.Request.Context(), sessionID, toolCallID, digest)
	if err != nil {
		h.logSessionReadError("transcript image", sessionID, err)
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	if !found {
		h.respondError(c, http.StatusNotFound, errors.New("transcript image not found"))
		return
	}
	c.Header("Content-Type", image.MIME)
	c.Header(contentTypeOptionsHeader, contentTypeNoSniff)
	c.Header("Content-Security-Policy", rawFileContentSecurityPolicy)
	c.Header("Cross-Origin-Resource-Policy", "same-origin")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header(cacheControlHeader, "private, max-age=31536000, immutable")
	c.Header("ETag", `"`+image.Digest+`"`)
	http.ServeContent(c.Writer, c.Request, "", time.Time{}, bytes.NewReader(image.Data))
}
