package cli

import (
	"context"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
)

const sessionSearchIndexPath = "/api/sessions/search/index"

// GetSessionSearchIndex reads the state of the text index.
func (c *daemonClient) GetSessionSearchIndex(ctx context.Context) (contract.SessionSearchIndexStatus, error) {
	var status contract.SessionSearchIndexStatus
	err := c.doJSON(ctx, http.MethodGet, sessionSearchIndexPath, nil, nil, &status)
	return status, err
}

// RebuildSessionSearchIndex asks the daemon for a new build and does not wait for its end.
func (c *daemonClient) RebuildSessionSearchIndex(ctx context.Context) (contract.SessionSearchIndexStatus, error) {
	var status contract.SessionSearchIndexStatus
	err := c.doJSON(ctx, http.MethodPost, sessionSearchIndexPath+"/rebuild", nil, nil, &status)
	return status, err
}
