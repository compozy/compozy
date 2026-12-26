package cli

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/transcript"
)

// SearchSessionTranscript searches the session projection across retained history.
func (c *daemonClient) SearchSessionTranscript(
	ctx context.Context,
	id string,
	query transcript.SearchQuery,
) (contract.SessionTranscriptSearchResponse, error) {
	var result contract.SessionTranscriptSearchResponse
	path, err := c.sessionReadPath(ctx, id, "/transcript/search")
	if err != nil {
		return result, err
	}
	query, err = query.Normalize()
	if err != nil {
		return result, err
	}
	values := url.Values{"q": {query.Query}, listLimitField: {strconv.Itoa(query.Limit)}}
	if query.Match != transcript.SearchMatchLiteral {
		values.Set(sessionSearchMatchFlag, string(query.Match))
	}
	err = c.doJSON(ctx, http.MethodGet, path, values, nil, &result)
	return result, err
}

// SessionSearchAllQuery selects the sessions and the words of a search across sessions.
type SessionSearchAllQuery struct {
	Text string
	// Workspace is empty for a search of every project.
	Workspace string
	Archive   string
	Later     string
	Badge     string
	Limit     int
}

// SearchSessions searches the titles and the messages of every readable session.
func (c *daemonClient) SearchSessions(
	ctx context.Context,
	query SessionSearchAllQuery,
) (contract.SessionSearchResponse, error) {
	var result contract.SessionSearchResponse
	values := url.Values{"q": {query.Text}, listLimitField: {strconv.Itoa(query.Limit)}}
	if query.Workspace == "" {
		values.Set("all_workspaces", toolBoolTrue)
	}
	setTrimmedValue(values, cliWorkspaceIDKey, query.Workspace)
	setTrimmedValue(values, sessionSearchArchiveFlag, query.Archive)
	setTrimmedValue(values, sessionSearchLaterFlag, query.Later)
	setTrimmedValue(values, "badge", query.Badge)
	err := c.doJSON(ctx, http.MethodGet, "/api/sessions/search", values, nil, &result)
	return result, err
}

// GetSessionOutline returns the full retained operator-message trail.
func (c *daemonClient) GetSessionOutline(
	ctx context.Context,
	id string,
) (contract.SessionTranscriptOutlineResponse, error) {
	var result contract.SessionTranscriptOutlineResponse
	path, err := c.sessionReadPath(ctx, id, "/transcript/outline")
	if err != nil {
		return result, err
	}
	err = c.doJSON(ctx, http.MethodGet, path, nil, nil, &result)
	return result, err
}

// sessionReadPath preserves Global ownership for reads without widening project mutations.
func (c *daemonClient) sessionReadPath(ctx context.Context, id, suffix string) (string, error) {
	sessionID, err := requirePathValue("session_id", id)
	if err != nil {
		return "", err
	}
	record, err := c.GetSessionForRouting(ctx, sessionID)
	if err != nil {
		return "", wrapCLIError("cli: resolve session %q history owner", err, sessionID)
	}
	base := "/api"
	if workspaceID := strings.TrimSpace(record.WorkspaceID); workspaceID != "" {
		base += "/workspaces/" + url.PathEscape(workspaceID)
	}
	return base + "/sessions/" + url.PathEscape(sessionID) + suffix, nil
}
