package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/gin-gonic/gin"
)

const defaultProviderProxyMaxBodyBytes int64 = 64 << 10

func (h *BaseHandlers) providerProxyMaxBodyBytes() int64 {
	if h.ProviderProxyMaxBodyBytes > 0 {
		return h.ProviderProxyMaxBodyBytes
	}
	return defaultProviderProxyMaxBodyBytes
}

type ProviderProxyService interface {
	Status() providerproxy.Status
	Active() func()
	Connect(context.Context, providerproxy.ConnectRequest) (providerproxy.Status, error)
	Update(context.Context, providerproxy.Patch) (providerproxy.Status, error)
	Disconnect(context.Context) (providerproxy.Status, error)
	Check(context.Context) (providerproxy.Status, error)
	Poll(context.Context) (providerproxy.Status, error)
	Recheck(context.Context, string) error
}

func (h *BaseHandlers) ProviderProxyRequest(c *gin.Context) {
	principal, remote := remotehost.PrincipalFromContext(c.Request.Context())
	allowed := projectOperator(c)
	if remote {
		allowed = c.Request.Method == http.MethodGet &&
			remotehost.CheckScope(principal, remoteproto.ScopeSettings) == nil
	}
	if !allowed {
		p := providerproxy.ProblemForState(providerproxy.ReasonOperatorOnly, "")
		c.JSON(http.StatusForbidden, contract.ErrorPayload{Code: p.Code, Error: p.Message})
		return
	}
	if h.ProviderProxy == nil {
		c.JSON(
			http.StatusServiceUnavailable,
			contract.ErrorPayload{Error: "The provider proxy service is unavailable."},
		)
		return
	}
	ctx := c.Request.Context()
	var v providerproxy.Status
	var err error
	decode := func(dst any) bool {
		d := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, h.providerProxyMaxBodyBytes()))
		d.DisallowUnknownFields()
		if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
			c.JSON(
				http.StatusBadRequest,
				contract.ErrorPayload{Code: cmdPaletteInvalidRequestError, Error: "Invalid provider proxy request."},
			)
			return false
		}
		return true
	}
	switch c.Request.Method {
	case http.MethodPut:
		var r providerproxy.ConnectRequest
		if !decode(&r) {
			return
		}
		v, err = h.ProviderProxy.Connect(ctx, r)
	case http.MethodPatch:
		var p providerproxy.Patch
		if !decode(&p) {
			return
		}
		v, err = h.ProviderProxy.Update(ctx, p)
	case http.MethodDelete:
		v, err = h.ProviderProxy.Disconnect(ctx)
	case http.MethodPost:
		v, err = h.ProviderProxy.Check(ctx)
	default:
		v = h.ProviderProxy.Status()
	}
	if err != nil {
		if p, ok := errors.AsType[*providerproxy.Problem](err); ok {
			c.JSON(http.StatusBadRequest, contract.ErrorPayload{Code: p.Code, Error: p.Message})
			return
		}
		c.JSON(http.StatusInternalServerError, contract.ErrorPayload{Error: "Cannot save the provider proxy settings."})
		return
	}
	c.JSON(http.StatusOK, v)
}

func (h *BaseHandlers) RecheckProviderProxyAccount(c *gin.Context) {
	_, remote := remotehost.PrincipalFromContext(c.Request.Context())
	if remote || !projectOperator(c) {
		p := providerproxy.ProblemForState(providerproxy.ReasonOperatorOnly, "")
		c.JSON(http.StatusForbidden, contract.ErrorPayload{Code: p.Code, Error: p.Message})
		return
	}
	if h.ProviderProxy == nil {
		c.JSON(
			http.StatusServiceUnavailable,
			contract.ErrorPayload{Error: "The provider proxy service is unavailable."},
		)
		return
	}
	accountID := strings.TrimSpace(c.Param("account_id"))
	if accountID == "" {
		c.JSON(
			http.StatusBadRequest,
			contract.ErrorPayload{Code: cmdPaletteInvalidRequestError, Error: "Invalid provider proxy request."},
		)
		return
	}
	if err := h.ProviderProxy.Recheck(c.Request.Context(), accountID); err != nil {
		if p, ok := errors.AsType[*providerproxy.Problem](err); ok {
			status := http.StatusBadRequest
			switch p.Code {
			case providerproxy.ProblemCodeAccountNotFound:
				status = http.StatusNotFound
			case providerproxy.ProblemCodeAccountRecheckIneligible:
				status = http.StatusConflict
			case providerproxy.ProblemCodeOperatorOnly:
				status = http.StatusForbidden
			}
			c.JSON(status, contract.ErrorPayload{Code: p.Code, Error: p.Message})
			return
		}
		c.JSON(
			http.StatusInternalServerError,
			contract.ErrorPayload{Error: "Cannot recheck the provider proxy account."},
		)
		return
	}
	c.JSON(http.StatusOK, h.ProviderProxy.Status())
}
