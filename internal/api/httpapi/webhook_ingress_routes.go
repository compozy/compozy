package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/ginutil"
	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/ingress"
	"github.com/compozy/compozy/internal/remotehost"
)

func NewRemoteWebhookRoutes(
	logger *slog.Logger,
	manager core.AutomationManager,
	admit func(context.Context, string, ingress.SubjectRef) error,
	now func() time.Time,
) http.Handler {
	router := ginutil.NewEngine()
	router.Use(webhookRequestLoggingMiddleware(logger), ginutil.Recovery(logger))
	handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
		Automation: manager, Logger: logger, MaskInternalErrors: true,
	})
	check := func(ctx context.Context, trigger automation.Trigger) error {
		return admit(ctx, remotehost.WebhookIngressBase(ctx),
			ingress.SubjectRef{Kind: ingress.SubjectWebhookTrigger, ID: trigger.ID})
	}
	ginutil.QuietDebug(func() {
		registerWebhookEndpoints(router.Group("/api"), handlers, core.WebhookIngressPolicy{
			Admit:   check,
			Limiter: ingress.NewDeliveryLimiter(defaultIngressRequestLimit, defaultIngressRequestWindow, now),
		})
	})
	return router
}

func registerWebhookEndpoints(api gin.IRouter, handlers *core.BaseHandlers, policy core.WebhookIngressPolicy) {
	webhooks := api.Group("/webhooks")
	webhooks.POST("/global/:endpoint", handlers.WebhookHandler(automation.AutomationScopeGlobal, policy))
	webhooks.POST(
		"/workspaces/:workspace_id/:endpoint",
		handlers.WebhookHandler(automation.AutomationScopeWorkspace, policy),
	)
}
