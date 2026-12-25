package core

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/ginutil"
	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/ingress"
	"github.com/gin-gonic/gin"
)

// WebhookIngressPolicy carries the checks that one listener adds to webhook deliveries.
type WebhookIngressPolicy struct {
	Admit   func(context.Context, automationpkg.Trigger) error
	Limiter *ingress.DeliveryLimiter
}

// WebhookHandler accepts external webhook deliveries for the triggers of one scope.
func (h *BaseHandlers) WebhookHandler(scope automationpkg.Scope, policy WebhookIngressPolicy) gin.HandlerFunc {
	return func(c *gin.Context) { h.deliverWebhook(c, scope, policy) }
}

func (h *BaseHandlers) deliverWebhook(c *gin.Context, scope automationpkg.Scope, policy WebhookIngressPolicy) {
	if h.Account != nil && h.Account.AdmitNewWork() != nil {
		refuseSignedOutWebhook(c)
		return
	}
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}

	request, err := webhookRequestFromHTTP(c, scope)
	if err != nil {
		h.refuseWebhook(c, policy.Limiter, err)
		return
	}

	request.Admit = policy.Admit
	request.Verified = func(trigger automationpkg.Trigger) error { return policy.Limiter.Admit(trigger.ID) }
	result, err := manager.HandleWebhook(c.Request.Context(), request)
	if err != nil {
		h.refuseWebhook(c, policy.Limiter, err)
		return
	}
	c.JSON(http.StatusOK, contract.WebhookDeliveryResponse{Result: WebhookDeliveryPayloadFromResult(result)})
}

func (h *BaseHandlers) refuseWebhook(c *gin.Context, limiter *ingress.DeliveryLimiter, err error) {
	if webhookCallerUnverified(err) {
		if limitErr := limiter.Refuse(c.Request.URL.Path, c.RemoteIP()); limitErr != nil {
			err = limitErr
		}
	}
	if limit, ok := errors.AsType[*ingress.RateLimitError](err); ok {
		seconds := max(int64(math.Ceil(limit.RetryAfter.Seconds())), int64(1))
		c.Header("Retry-After", strconv.FormatInt(seconds, 10))
		h.respondError(c, http.StatusTooManyRequests, ingress.ErrRateLimited)
		return
	}
	switch {
	case errors.Is(err, account.ErrSignInRequired):
		refuseSignedOutWebhook(c)
	case errors.Is(err, ingress.ErrUnavailable):
		c.JSON(FailureStatus(c, http.StatusServiceUnavailable, err), contract.ErrorPayload{
			Error: "Webhook ingress is unavailable.", Code: ingress.ErrUnavailable.Error(), Retryable: true,
		})
	case errors.Is(err, ingress.ErrNotConfirmed):
		c.JSON(http.StatusConflict, contract.ErrorPayload{
			Error: "Confirm this webhook's current endpoint before accepting deliveries.",
			Code:  ingress.ErrNotConfirmed.Error(),
		})
	default:
		h.respondError(c, StatusForAutomationError(err), err)
	}
}

// webhookCallerUnverified reports a refusal that came before a valid signature. These requests must
// not spend the budget of the trigger, because anyone who knows the URL can send them.
func webhookCallerUnverified(err error) bool {
	return errors.Is(err, ErrAutomationValidation) ||
		errors.Is(err, automationpkg.ErrWebhookEndpointInvalid) ||
		errors.Is(err, automationpkg.ErrWebhookTriggerNotRegistered) ||
		errors.Is(err, automationpkg.ErrWebhookSecretRequired) ||
		errors.Is(err, automationpkg.ErrWebhookTimestampInvalid) ||
		errors.Is(err, automationpkg.ErrWebhookSignatureInvalid)
}

func refuseSignedOutWebhook(c *gin.Context) {
	ginutil.ExpectFailure(c)
	c.Header("Retry-After", "60")
	c.JSON(FailureStatus(c, http.StatusServiceUnavailable, account.ErrSignInRequired), contract.ErrorPayload{
		Error: account.ErrSignInRequired.Message, Code: account.ErrSignInRequired.Code, Retryable: true,
	})
}
