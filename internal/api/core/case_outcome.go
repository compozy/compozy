package core

import (
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cases"
	"github.com/gin-gonic/gin"
)

const caseOutcomeOperatorMessage = "Only the operator can state this result. An agent uses compozy__case_conclude."

// PostCaseOutcome records the result that the operator states. An agent has its own door.
func (h *BaseHandlers) PostCaseOutcome(c *gin.Context) {
	access, ok := h.caseOperatorAccess(c)
	if !ok {
		return
	}
	var request cases.OutcomeRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		h.caseError(c, &cases.OutcomeInvalidError{Field: "body"})
		return
	}
	result, err := h.caseService().Conclude(c.Request.Context(), cases.OperatorStatement{
		CaseID: c.Param("id"), Kind: request.Kind, Note: request.Note, RequestKey: request.IdempotencyKey,
	}, access)
	if err != nil {
		h.caseError(c, err)
		return
	}
	status := http.StatusOK
	if result.Created {
		status = http.StatusCreated
	}
	c.JSON(status, result)
}

// DeleteCaseOutcome withdraws the statement of the operator, or only the one that stated_at names.
func (h *BaseHandlers) DeleteCaseOutcome(c *gin.Context) {
	access, ok := h.caseOperatorAccess(c)
	if !ok {
		return
	}
	result, err := h.caseService().Withdraw(c.Request.Context(), c.Param("id"), c.Query("stated_at"), access)
	if err != nil {
		h.caseError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// caseOperatorAccess refuses agent credentials before any case is read, so the refusal names none.
func (h *BaseHandlers) caseOperatorAccess(c *gin.Context) (cases.AccessFilter, bool) {
	if hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c)) {
		c.JSON(http.StatusForbidden, contract.ErrorPayload{
			Code: cases.ErrOutcomeOperatorOnly.Error(), Error: caseOutcomeOperatorMessage,
		})
		return cases.AccessFilter{}, false
	}
	// A statement belongs to one profile, so the scope of every profile is refused as in other writes.
	if _, err := h.resolveProfileMutationScope(c); err != nil {
		h.respondProfileReadScopeError(c, err)
		return cases.AccessFilter{}, false
	}
	return h.caseAccess(c)
}

// caseOutcomeStatus maps the refusals of a statement. It returns zero for every other error.
func caseOutcomeStatus(err error) (int, string) {
	for _, mapping := range []struct {
		cause  error
		status int
	}{
		{cases.ErrOutcomeOperatorOnly, http.StatusForbidden},
		{cases.ErrOutcomeNotParticipant, http.StatusForbidden},
		{cases.ErrOutcomeOriginDenied, http.StatusForbidden},
		{cases.ErrOutcomeInvalid, http.StatusUnprocessableEntity},
		{cases.ErrOutcomeTargetRequired, http.StatusUnprocessableEntity},
		{cases.ErrOutcomeKeyConflict, http.StatusConflict},
	} {
		if errors.Is(err, mapping.cause) {
			return mapping.status, mapping.cause.Error()
		}
	}
	return 0, ""
}
