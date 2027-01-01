package cli

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
)

type automationCheckClient interface {
	TestAutomationPrecheck(context.Context, string) (contract.AutomationPrecheckResponse, error)
	ListAutomationTriggerTemplates(context.Context) (contract.AutomationTriggerTemplatesResponse, error)
	ListAutomationDiscardedEvents(context.Context, string, string) (contract.AutomationDiscardedEventsResponse, error)
	ReplayAutomationDiscardedEvent(context.Context, string) (RunRecord, error)
}

func (c *daemonClient) TestAutomationPrecheck(
	ctx context.Context,
	id string,
) (contract.AutomationPrecheckResponse, error) {
	var response contract.AutomationPrecheckResponse
	path := "/api/automation/jobs/" + url.PathEscape(strings.TrimSpace(id)) + "/precheck/test"
	err := c.doJSON(ctx, http.MethodPost, path, nil, nil, &response)
	return response, err
}

func (c *daemonClient) ListAutomationTriggerTemplates(
	ctx context.Context,
) (contract.AutomationTriggerTemplatesResponse, error) {
	var response contract.AutomationTriggerTemplatesResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/automation/trigger-templates", nil, nil, &response)
	return response, err
}

func (c *daemonClient) ListAutomationDiscardedEvents(
	ctx context.Context,
	owner, id string,
) (contract.AutomationDiscardedEventsResponse, error) {
	var response contract.AutomationDiscardedEventsResponse
	path := "/api/automation/" + url.PathEscape(owner) + "/" + url.PathEscape(strings.TrimSpace(id)) + "/discarded"
	err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &response)
	return response, err
}

func (c *daemonClient) ReplayAutomationDiscardedEvent(ctx context.Context, id string) (RunRecord, error) {
	var response contract.RunResponse
	path := "/api/automation/discarded/" + url.PathEscape(strings.TrimSpace(id)) + "/run"
	err := c.doJSON(ctx, http.MethodPost, path, nil, nil, &response)
	return response.Run, err
}
