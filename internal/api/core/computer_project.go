package core

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remotehost"
)

func (h *BaseHandlers) AddComputerProject(c *gin.Context) {
	if p, remote := remotehost.PrincipalFromContext(c.Request.Context()); remote {
		RespondRemoteError(c, remotehost.OperatorRouteRejection(c.Request.URL.Path, p.Browser))
		return
	}
	if !projectOperator(c) || computers.CarriesClaimToken(c.Request) {
		c.AbortWithStatusJSON(http.StatusForbidden, contract.ErrorPayload{
			Code: "operator_only", Error: "Only the local operator can add a project to another computer.",
		})
		return
	}
	var input contract.AddComputerProjectRequest
	if err := decodeStrictJSONBody(c, &input); err != nil || strings.TrimSpace(input.WorkspaceID) == "" {
		invalidComputerBody(c)
		return
	}
	c.AbortWithStatusJSON(http.StatusServiceUnavailable, contract.ErrorPayload{
		Code: "computers_unavailable", Error: "Computers are unavailable.",
	})
}
