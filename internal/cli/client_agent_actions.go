package cli

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
)

func (c *daemonClient) AgentMe(
	ctx context.Context,
	credentials agentidentity.Credentials,
) (AgentMeRecord, error) {
	var response contract.AgentMeResponse
	if err := c.doAgentJSON(ctx, http.MethodGet, "/api/agent/me", nil, nil, credentials, &response); err != nil {
		return AgentMeRecord{}, err
	}
	return response.Me, nil
}

func (c *daemonClient) AgentContext(
	ctx context.Context,
	credentials agentidentity.Credentials,
) (AgentContextRecord, error) {
	var response contract.AgentContextResponse
	if err := c.doAgentJSON(ctx, http.MethodGet, "/api/agent/context", nil, nil, credentials, &response); err != nil {
		return AgentContextRecord{}, err
	}
	return response.Context, nil
}

func (c *daemonClient) AgentSpawn(
	ctx context.Context,
	request AgentSpawnRequest,
	credentials agentidentity.Credentials,
) (AgentSpawnRecord, error) {
	var response contract.AgentSpawnResponse
	if err := c.doAgentJSON(
		ctx,
		http.MethodPost,
		"/api/agent/spawn",
		nil,
		request,
		credentials,
		&response,
	); err != nil {
		return AgentSpawnRecord{}, err
	}
	return response.Spawn, nil
}

func (c *daemonClient) extensionAction(ctx context.Context, name string, action string) (ExtensionRecord, error) {
	var response struct {
		Extension ExtensionRecord `json:"extension"`
	}
	path := "/api/extensions/" + url.PathEscape(name) + "/" + action
	if err := c.doJSON(ctx, http.MethodPost, path, nil, nil, &response); err != nil {
		return ExtensionRecord{}, err
	}
	return response.Extension, nil
}

func (c *daemonClient) skillAction(
	ctx context.Context,
	name string,
	action string,
	query SkillQuery,
) (SkillActionRecord, error) {
	var response SkillActionRecord
	path := "/api/skills/" + url.PathEscape(name) + "/" + strings.TrimSpace(action)
	if err := c.doJSON(ctx, http.MethodPost, path, skillValues(query), nil, &response); err != nil {
		return SkillActionRecord{}, err
	}
	return response, nil
}
