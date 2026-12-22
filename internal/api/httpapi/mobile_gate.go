package httpapi

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
)

// mobileAdmittedKey marks a request that the mobile operation gate admitted.
const mobileAdmittedKey = "compozy.remote.mobile_admitted"

// mobileOperationGate applies the mobile operation set (Business Rule 18, Decisions D1 and D9) to
// remote sessions whose device the applied security snapshot lists as mobile. It runs after
// the body limit, so the strict body decode reads a bounded body.
func mobileOperationGate() gin.HandlerFunc {
	return func(c *gin.Context) {
		principal, remote := remotehost.PrincipalFromContext(c.Request.Context())
		if !remote || !principal.Mobile() {
			c.Next()
			return
		}
		route := c.FullPath()
		if route == "" {
			// NoRoute answers route_not_remote for every remote caller.
			c.Next()
			return
		}
		body, ok := mobileGateBody(c, route)
		if !ok {
			return
		}
		query := c.Request.URL.Query()
		if err := remotehost.AdmitMobile(principal, c.Request.Method, route, query, body); err != nil {
			core.RespondRemoteError(c, err)
			return
		}
		c.Set(mobileAdmittedKey, true)
		c.Next()
	}
}

// mobileGateBody reads and restores the JSON body of a mutating mobile operation.
func mobileGateBody(c *gin.Context, route string) ([]byte, bool) {
	op, admitted := remotehost.MobileOperationFor(c.Request.Method, route)
	if !admitted || op.Fields == nil || op.Upload || c.Request.Body == nil || c.Request.Body == http.NoBody {
		return nil, true
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			core.RespondError(c, http.StatusRequestEntityTooLarge, errRequestBodyTooLarge, false)
		} else {
			core.RespondError(c, http.StatusBadRequest, fmt.Errorf("httpapi: read remote request body: %w", err), false)
		}
		c.Abort()
		return nil, false
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	return body, true
}

// requiredRemoteScope maps an admitted mobile operation to sessions:operate. A phone holds
// only that scope, and the gate already limited the request to the mobile operation set.
func requiredRemoteScope(c *gin.Context, scope remoteproto.Scope) remoteproto.Scope {
	if c.GetBool(mobileAdmittedKey) {
		return remoteproto.ScopeSessions
	}
	return scope
}
