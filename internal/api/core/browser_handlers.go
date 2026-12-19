package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/wire"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/gin-gonic/gin"
)

const (
	errorCodeKey      = "code"
	limitKey          = "limit"
	journalOutcomeKey = "outcome"
	downloadIDKey     = "download_id"
)

type BrowserService interface {
	Execute(context.Context, browser.Actor, string, string, []byte) (any, error)
	GetArtifact(context.Context, browser.Actor, string) (browser.ArtifactHandle, error)
	Attach(context.Context, browser.Actor, string, string, *wire.FrameWindow) (*browser.Stream, error)
}

// Keep cleanup failures available to middleware without exposing them to clients.
func recordBrowserCloseError(c *gin.Context, err error) {
	if err != nil {
		c.Error(err).Type = gin.ErrorTypePrivate
	}
}

func staleBrowserPrompt() *browser.Error {
	return &browser.Error{
		Code:    browser.ErrorCodeStalePrompt,
		Message: "Read the current browser prompt before you answer.",
	}
}

func browserError(c *gin.Context, err error) {
	if e, ok := errors.AsType[*browser.Error](err); ok {
		if e.Code == browser.ErrorCodeStaleRef && strings.HasSuffix(c.FullPath(), "/uploads") &&
			c.Query("document_gen") != "" {
			e = staleBrowserPrompt()
		}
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
	if c.Request.Method == http.MethodPost || c.Request.Method == http.MethodPut {
		if c.Request.Body == nil {
			return nil, nil
		}
		return io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20))
	}
	fields := map[string]any{}
	for _, key := range []string{
		"kind", "level", "cursor", "failed_only", limitKey, "after_seq",
		"tab_id", "session_id", "since", "until", "format", "actor_kind", "q", journalOutcomeKey,
	} {
		value, ok := c.GetQuery(key)
		if !ok {
			continue
		}
		var err error
		switch key {
		case limitKey, "after_seq":
			fields[key], err = strconv.ParseUint(value, 10, 64)
		case "failed_only":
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
	if width, ok := c.GetQuery("w"); ok {
		artifact, err = BrowserThumbnail(src, width)
		if err != nil {
			browserError(c, err)
			return
		}
		defer func() { recordBrowserCloseError(c, artifact.Body.Close()) }()
	}
	headers := map[string]string{
		cacheControlHeader:       cacheControlNoStore,
		contentTypeOptionsHeader: contentTypeNoSniff,
	}
	c.DataFromReader(http.StatusOK, artifact.Bytes, artifact.MIMEType, artifact.Body, headers)
}

func (h *BaseHandlers) BrowserOperation(op string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if h.Browser == nil {
			browserError(c, browserDenied(browser.ErrorCodeDisabled))
			return
		}
		actor, err := h.browserActor(c, op)
		if err != nil {
			browserError(c, err)
			return
		}
		switch op {
		case "journal-list", "journal-export", "journal-facets":
			// Reject this filter until the journal store applies it before pagination.
			if c.Query(journalOutcomeKey) != "" {
				c.JSON(http.StatusNotImplemented, browser.Error{
					Code: "not_implemented", Message: "The journal does not support the outcome filter yet.",
				})
				return
			}
		}
		ctx := c.Request.Context()
		id := c.Param("tab_id")
		if id == "" {
			id = c.Param("id")
		}
		if op == "vault-delete" {
			id = c.Query("ref")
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
			var ticket browser.TicketRequest
			if err := json.Unmarshal(raw, &ticket); err != nil {
				browserError(c, browserDenied(browser.ErrorCodeInvalidRequest))
				return
			}
			if principal, remote := remotehost.PrincipalFromContext(
				ctx,
			); remote && ticket.Mode == browser.AttachOperate &&
				!principal.Scopes[remoteproto.ScopeBrowserW] {
				browserError(c, browserDenied(browser.ErrorCodeRemoteScopeDenied))
				return
			}
		}
		value, err := h.browserRequest(c, actor, op, id, raw)
		if err != nil {
			if e, ok := errors.AsType[*browser.Error](err); ok && e.Code == browser.ErrorCodeEngineInstalling {
				status, statusErr := h.Browser.Execute(ctx, actor, statusKey, "", nil)
				if statusErr == nil {
					c.JSON(202, gin.H{errorCodeKey: e.Code, statusKey: status})
					return
				}
			}
			browserError(c, err)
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

// Only an identified dialog answer uses the prompt conflict. Legacy actions keep the stale reference code.
func identifiedDialogAnswer(raw []byte) bool {
	var req browser.ActRequest
	return json.Unmarshal(raw, &req) == nil && req.Action == "dialog" && req.Dialog != nil &&
		(req.Dialog.DialogID != "" || req.Dialog.DocumentGen != 0)
}

// Find and profile preview are interactive requests. They never enter the tool or action journal.
func (h *BaseHandlers) browserRequest(c *gin.Context, a browser.Actor, op, id string, raw []byte) (any, error) {
	ctx := c.Request.Context()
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
		preview := false
		if values, present := c.GetQueryArray("preview"); present {
			if len(values) != 1 || (values[0] != trueValue && values[0] != "false") {
				return nil, browserDenied(browser.ErrorCodeInvalidRequest)
			}
			preview = values[0] == trueValue
		}
		return service.ProfileClear(ctx, a, id, preview)
	default:
		result, err := h.Browser.Execute(ctx, a, op, id, raw)
		if op == "act" && errors.Is(err, &browser.Error{Code: browser.ErrorCodeStaleRef}) &&
			identifiedDialogAnswer(raw) {
			return nil, staleBrowserPrompt()
		}
		return result, err
	}
}
