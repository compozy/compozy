package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/wire"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/gin-gonic/gin"
)

const (
	browserStateKey = "state"
	errorCodeKey    = "code"
	limitKey        = "limit"
	downloadIDKey   = "download_id"
)

type BrowserService interface {
	Execute(context.Context, browser.Actor, string, string, []byte) (any, error)
	GetArtifact(context.Context, browser.Actor, string) (browser.ArtifactHandle, error)
	PrepareStream(context.Context, browser.Actor, string, string, *wire.FrameWindow) (*browser.PendingStream, error)
}

// Keep cleanup failures available to middleware without exposing them to clients.
func recordBrowserCloseError(c *gin.Context, err error) {
	if err != nil {
		c.Error(err).Type = gin.ErrorTypePrivate
	}
}

func browserError(c *gin.Context, err error) {
	if e, ok := errors.AsType[*browser.Error](err); ok {
		if e.Code == browser.ErrorCodeWorkspaceAccessDenied {
			c.JSON(http.StatusForbidden, e)
			return
		}
		if e.Code == browser.ErrorCodeHostSetupRequired {
			c.JSON(
				http.StatusServiceUnavailable,
				gin.H{errorCodeKey: e.Code, "message": e.Message, "remediation_command": "compozy browser setup"},
			)
			return
		}
		c.JSON(browser.HTTPStatus(e.Code), e)
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{
		errorCodeKey: "browser_failed", "message": "The browser operation failed.",
	})
}

func browserInput(c *gin.Context) ([]byte, error) {
	if c.Request.Method == http.MethodPost || c.Request.Method == http.MethodPut ||
		c.Request.Method == http.MethodPatch {
		if c.Request.Body == nil {
			return nil, nil
		}
		return io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20))
	}
	fields := map[string]any{}
	for _, key := range []string{
		"mine", "group", browserStateKey, "creator_session_id", "closed", "life",
		"kind", "level", "cursor", "failed_only", limitKey, "after_seq",
		"tab_id", "session_id", sinceQueryKey, untilQueryKey, "format", "actor_kind", "q", "outcome",
	} {
		value, ok := c.GetQuery(key)
		if !ok {
			continue
		}
		var err error
		switch key {
		case limitKey, "after_seq", "life":
			fields[key], err = strconv.ParseUint(value, 10, 64)
		case "failed_only", "closed", "mine":
			fields[key], err = strconv.ParseBool(value)
		default:
			fields[key] = value
		}
		if err != nil {
			return nil, err
		}
	}
	return json.Marshal(fields)
}

func (h *BaseHandlers) browserArtifact(c *gin.Context, actor browser.Actor) {
	src, err := h.Browser.GetArtifact(c.Request.Context(), actor, c.Param("id"))
	if err != nil {
		browserError(c, err)
		return
	}
	defer func() { recordBrowserCloseError(c, src.Body.Close()) }()
	artifact := src
	c.Header(contentTypeOptionsHeader, contentTypeNoSniff)
	c.Header(cacheControlHeader, cacheControlNoStore)
	if width, ok := c.GetQuery("w"); ok {
		tag := browserThumbnailTag(c.Param("id"), src.Digest, width)
		unchanged := tag != "" && thumbnailMatches(c.GetHeader("If-None-Match"), tag)
		if unchanged {
			_, err = thumbnailWidth(src, width)
		} else {
			artifact, err = BrowserThumbnail(src, width)
		}
		if err != nil {
			browserError(c, err)
			return
		}
		if tag != "" {
			c.Header(cacheControlHeader, "private, no-cache")
			c.Header("ETag", tag)
		}
		if unchanged {
			c.Status(http.StatusNotModified)
			return
		}
		defer func() { recordBrowserCloseError(c, artifact.Body.Close()) }()
	}
	c.DataFromReader(http.StatusOK, artifact.Bytes, artifact.MIMEType, artifact.Body, nil)
}

func browserProfileReplacement(c *gin.Context, op string) string {
	if strings.HasPrefix(op, "vault-") {
		return "/api/browser-vault-policies"
	}
	if op == "recent-visits" {
		return "/api/browser-journal/recent-visits"
	}
	path := "/api/browser-profiles"
	if id := c.Param("id"); id != "" {
		path += "/" + url.PathEscape(id)
	}
	switch op {
	case "profile-clear":
		if c.Request.Method == http.MethodGet {
			return path + "/clear-preview"
		}
		return path + "/clear"
	case "profile-import":
		return path + "/cookies/import"
	case "cookie-batch":
		return path + "/cookies/import-batch"
	default:
		return path
	}
}

func validateBrowserTicket(ctx context.Context, raw []byte) error {
	var ticket browser.TicketRequest
	if err := json.Unmarshal(raw, &ticket); err != nil {
		return browserDenied(browser.ErrorCodeInvalidRequest)
	}
	principal, remote := remotehost.PrincipalFromContext(ctx)
	if remote && ticket.Mode == browser.AttachOperate && !principal.Scopes[remoteproto.ScopeBrowserW] {
		return browserDenied(browser.ErrorCodeRemoteScopeDenied)
	}
	return nil
}

func (h *BaseHandlers) BrowserOperation(op string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if h.Browser == nil {
			browserError(c, browserDenied(browser.ErrorCodeDisabled))
			return
		}
		if strings.HasPrefix(op, "all-") && c.Query("all_workspaces") != trueValue {
			browserError(c, browserDenied(browser.ErrorCodeInvalidRequest))
			return
		}
		if c.Param("workspace_id") != "" && browser.ProfileOperation(op) {
			// Remove the workspace aliases in v0.8.15.
			replacement := browserProfileReplacement(c, op)
			c.Header("Deprecation", trueValue)
			c.Header("Warning", `299 CompozyOS "Use `+replacement+` without a workspace before v0.8.15."`)
		}
		actor, err := h.browserActor(c, op)
		if err != nil {
			browserError(c, err)
			return
		}
		ctx := c.Request.Context()
		id := c.Param("tab_id")
		if id == "" {
			id = c.Param("id")
		}
		if op == "vault-delete" {
			id = c.Query("ref")
		}
		if op == "catalog-stream" {
			h.streamBrowserCatalog(c, actor)
			return
		}
		if op == "artifact" {
			h.browserArtifact(c, actor)
			return
		}
		raw, err := browserInput(c)
		if err == nil {
			raw, err = browserPathInput(c, raw)
		}
		if err != nil {
			browserError(c, browserDenied(browser.ErrorCodeInvalidRequest))
			return
		}
		if op == "attach-ticket" {
			if err := validateBrowserTicket(ctx, raw); err != nil {
				browserError(c, err)
				return
			}
		}
		value, err := h.browserRequest(c, actor, op, id, raw)
		if err != nil {
			h.browserOperationError(c, actor, op, err)
			return
		}
		if archive, ok := value.(browser.JournalExport); ok {
			c.Header("Content-Disposition", `attachment; filename="journal.zip"`)
			c.Header(cacheControlHeader, cacheControlNoStore)
			c.Data(http.StatusOK, "application/zip", archive.Content)
			return
		}
		c.JSON(http.StatusOK, browserViewerResult(ctx, value))
	}
}

func (h *BaseHandlers) browserOperationError(c *gin.Context, actor browser.Actor, op string, err error) {
	e, ok := errors.AsType[*browser.Error](err)
	if ok && op == "certificate-trust" && e.Code == browser.ErrorCodeDesktopUnavailable {
		c.JSON(http.StatusServiceUnavailable, e)
		return
	}
	if ok && e.Code == browser.ErrorCodeEngineInstalling {
		status, statusErr := h.Browser.Execute(c.Request.Context(), actor, statusKey, "", nil)
		if statusErr == nil {
			c.JSON(202, gin.H{errorCodeKey: e.Code, statusKey: status})
			return
		}
	}
	browserError(c, err)
}

func browserPathInput(c *gin.Context, raw []byte) ([]byte, error) {
	for param, key := range map[string]string{
		"sid": "annotation_session_id", "req_id": "request_id", downloadIDKey: downloadIDKey,
	} {
		id := c.Param(param)
		if id == "" {
			continue
		}
		fields := map[string]json.RawMessage{}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
				return nil, browserDenied(browser.ErrorCodeInvalidRequest)
			}
		}
		value, err := json.Marshal(id)
		if err != nil {
			return nil, err
		}
		fields[key] = value
		return json.Marshal(fields)
	}
	return raw, nil
}

// Find and profile preview are interactive requests. They never enter the tool or action journal.
func (h *BaseHandlers) browserRequest(c *gin.Context, a browser.Actor, op, id string, raw []byte) (any, error) {
	ctx := c.Request.Context()
	if op == "relay-ticket" {
		if values := c.Request.Header.Values("Compozy-Desktop-Capabilities"); len(values) > 0 {
			ctx = browser.WithDesktopCapabilities(ctx, strings.Join(values, ","))
		}
	}
	switch op {
	case "find":
		service, ok := h.Browser.(interface {
			Find(context.Context, browser.Actor, string, browser.FindRequest) (browser.FindResult, error)
		})
		if !ok {
			return nil, browserDenied(browser.ErrorCodeDisabled)
		}
		var req browser.FindRequest
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
			return nil, browserDenied(browser.ErrorCodeInvalidRequest)
		}
		c.Header(cacheControlHeader, cacheControlNoStore)
		return service.Find(ctx, a, id, req)
	case "profile-clear":
		service, ok := h.Browser.(interface {
			ProfileClear(context.Context, browser.Actor, string, bool) (browser.ProfileClearResult, error)
		})
		if !ok {
			return nil, browserDenied(browser.ErrorCodeDisabled)
		}
		var fields map[string]json.RawMessage
		if len(raw) != 0 && (json.Unmarshal(raw, &fields) != nil || len(fields) > 0) {
			return nil, browserDenied(browser.ErrorCodeInvalidRequest)
		}
		c.Header(cacheControlHeader, cacheControlNoStore)
		return service.ProfileClear(ctx, a, id, c.Request.Method == http.MethodGet)
	default:
		return h.Browser.Execute(ctx, a, op, id, raw)
	}
}
