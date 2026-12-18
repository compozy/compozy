package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/wire"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/gin-gonic/gin"
)

type BrowserService interface {
	Execute(context.Context, browser.Actor, string, string, []byte) (any, error)
	GetArtifact(context.Context, browser.Actor, string) (browser.ArtifactHandle, error)
	Attach(context.Context, browser.Actor, string, string, *wire.FrameWindow) (*browser.Stream, error)
}

func browserError(c *gin.Context, err error) {
	if e, ok := errors.AsType[*browser.Error](err); ok {
		if e.Code == browser.ErrorCodeHostSetupRequired {
			c.JSON(http.StatusServiceUnavailable, gin.H{"code": e.Code, "message": e.Message, "remediation_command": "compozy browser setup"})
			return
		}
		c.JSON(browser.HTTPStatus(e.Code), e)
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"code": "browser_failed", "message": "The browser operation failed."})
}

func browserInput(c *gin.Context) ([]byte, error) {
	if c.Request.Method == http.MethodPost {
		if c.Request.Body == nil {
			return nil, nil
		}
		return io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20))
	}
	fields := map[string]any{}
	for _, key := range []string{"kind", "level", "cursor", "failed_only", "limit", "after_seq"} {
		value, ok := c.GetQuery(key)
		if !ok {
			continue
		}
		var err error
		switch key {
		case "limit", "after_seq":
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
		ctx := c.Request.Context()
		id := c.Param("tab_id")
		if op == "artifact" {
			artifact, err := h.Browser.GetArtifact(ctx, actor, c.Param("id"))
			if err != nil {
				browserError(c, err)
				return
			}
			defer func() {
				if err := artifact.Body.Close(); err != nil {
					c.Error(err)
				}
			}()
			c.DataFromReader(200, artifact.Bytes, artifact.MIMEType, artifact.Body, map[string]string{"Cache-Control": "no-store", "X-Content-Type-Options": "nosniff"})
			return
		}
		raw, err := browserInput(c)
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
			if principal, remote := remotehost.PrincipalFromContext(ctx); remote && ticket.Mode == browser.AttachOperate && !principal.Scopes[remoteproto.ScopeBrowserW] {
				browserError(c, browserDenied(browser.ErrorCodeRemoteScopeDenied))
				return
			}
		}
		value, err := h.Browser.Execute(ctx, actor, op, id, raw)
		if err != nil {
			if e, ok := errors.AsType[*browser.Error](err); ok && e.Code == browser.ErrorCodeEngineInstalling {
				status, statusErr := h.Browser.Execute(ctx, actor, "status", "", nil)
				if statusErr == nil {
					c.JSON(202, gin.H{"code": e.Code, "status": status})
					return
				}
			}
			browserError(c, err)
			return
		}
		c.JSON(http.StatusOK, value)
	}
}
