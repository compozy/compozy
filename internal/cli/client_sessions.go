package cli

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

func (c *daemonClient) CreateSession(ctx context.Context, request CreateSessionRequest) (SessionRecord, error) {
	var response struct {
		Session SessionRecord `json:"session"`
	}
	var wait time.Duration
	if request.NewWorktree != nil {
		wait = worktree.MoveProjectTimeout
	}
	if err := c.doJSONWithWait(ctx, wait, http.MethodPost, "/api/sessions", nil, request, &response); err != nil {
		return SessionRecord{}, err
	}
	return response.Session, nil
}

func (c *daemonClient) GetSessionHealth(ctx context.Context, id string) (SessionHealthRecord, error) {
	var response struct {
		Health SessionHealthRecord `json:"health"`
	}
	path, err := c.sessionScopedPath(ctx, id, "/health")
	if err != nil {
		return SessionHealthRecord{}, err
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &response); err != nil {
		return SessionHealthRecord{}, err
	}
	return response.Health, nil
}

func (c *daemonClient) GetSessionStatus(ctx context.Context, id string) (SessionStatusRecord, error) {
	var response SessionStatusRecord
	path, err := c.sessionReadPath(ctx, id, "/status")
	if err != nil {
		return SessionStatusRecord{}, err
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &response); err != nil {
		return SessionStatusRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) InspectSession(
	ctx context.Context,
	id string,
	query SessionInspectQuery,
) (SessionInspectRecord, error) {
	var response SessionInspectRecord
	path, err := c.sessionScopedPath(ctx, id, "/inspect")
	if err != nil {
		return SessionInspectRecord{}, err
	}
	if err := c.doJSON(ctx, http.MethodGet, path, sessionInspectValues(query), nil, &response); err != nil {
		return SessionInspectRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) RefreshSessionSoul(
	ctx context.Context,
	id string,
	request SessionSoulRefreshRequest,
) (AgentSoulRecord, error) {
	var response AgentSoulRecord
	path, err := c.sessionScopedPath(ctx, id, "/soul/refresh")
	if err != nil {
		return AgentSoulRecord{}, err
	}
	if err := c.doJSON(ctx, http.MethodPost, path, nil, request, &response); err != nil {
		return AgentSoulRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) StopSession(
	ctx context.Context,
	id string,
	wait, includeChildren bool,
	processes contract.SessionProcessPolicy,
) (SessionStopRecord, error) {
	path, err := c.sessionScopedPath(ctx, id, "/stop")
	if err != nil {
		return SessionStopRecord{}, err
	}
	client := c.httpClient
	if wait {
		client = c.streamHTTPClient()
	}
	var result SessionStopRecord
	if err := c.doJSONWithClient(
		ctx,
		http.MethodPost,
		path,
		nil,
		contract.StopSessionRequest{Wait: &wait, IncludeChildren: includeChildren, Processes: processes},
		&result,
		client,
	); err != nil {
		return SessionStopRecord{}, err
	}
	return result, nil
}

// ArchiveSession archives a stopped session, or stops and archives a live one when stop is set.
func (c *daemonClient) ArchiveSession(
	ctx context.Context,
	id string,
	stop bool,
	withChildren bool,
	processes contract.SessionProcessPolicy,
) (SessionRecord, error) {
	query := url.Values{}
	if processes != "" {
		query.Set("processes", string(processes))
	}
	if withChildren {
		query.Set("with_children", strconv.FormatBool(withChildren))
	}
	if stop {
		query.Set("stop", strconv.FormatBool(stop))
	}
	return c.setSessionArchived(ctx, id, "/archive", query)
}

func (c *daemonClient) UnarchiveSession(ctx context.Context, id string) (SessionRecord, error) {
	return c.setSessionArchived(ctx, id, "/unarchive", nil)
}

func (c *daemonClient) setSessionArchived(
	ctx context.Context,
	id string,
	suffix string,
	query url.Values,
) (SessionRecord, error) {
	var response contract.SessionResponse
	path, err := c.sessionScopedPath(ctx, id, suffix)
	if err != nil {
		return SessionRecord{}, err
	}
	if err := c.doJSON(ctx, http.MethodPost, path, query, nil, &response); err != nil {
		return SessionRecord{}, err
	}
	return response.Session, nil
}

func (c *daemonClient) DeleteSession(
	ctx context.Context,
	id string,
	withChildren bool,
	processes contract.SessionProcessPolicy,
) error {
	path, err := c.sessionScopedPath(ctx, id, "")
	if err != nil {
		return err
	}
	return c.doJSON(ctx, http.MethodDelete, path, sessionDeleteQuery(withChildren, processes), nil, nil)
}

func sessionDeleteQuery(withChildren bool, processes contract.SessionProcessPolicy) url.Values {
	query := url.Values{}
	if processes != "" {
		query.Set("processes", string(processes))
	}
	if withChildren {
		query.Set("with_children", "true")
	}
	return query
}

func (c *daemonClient) ResumeSession(ctx context.Context, id string) (SessionRecord, error) {
	var response struct {
		Session SessionRecord `json:"session"`
	}
	path, err := c.sessionScopedPath(ctx, id, "/attach")
	if err != nil {
		return SessionRecord{}, err
	}
	if err := c.doJSON(
		ctx,
		http.MethodPost,
		path,
		nil,
		nil,
		&response,
	); err != nil {
		return SessionRecord{}, err
	}
	return response.Session, nil
}

func (c *daemonClient) SetSessionRuntime(
	ctx context.Context,
	id string,
	request SetSessionRuntimeRequest,
) (SessionRecord, error) {
	var response contract.SessionResponse
	path, err := c.sessionScopedPath(ctx, id, "/runtime")
	if err != nil {
		return SessionRecord{}, err
	}
	if err := c.doJSON(ctx, http.MethodPut, path, nil, request, &response); err != nil {
		return SessionRecord{}, err
	}
	return response.Session, nil
}

func (c *daemonClient) ClearSessionRuntime(
	ctx context.Context,
	id string,
	expectedRevision int64,
) (SessionRecord, error) {
	var response contract.SessionResponse
	path, err := c.sessionScopedPath(ctx, id, "/runtime")
	if err != nil {
		return SessionRecord{}, err
	}
	query := url.Values{"expected_revision": []string{strconv.FormatInt(expectedRevision, 10)}}
	if err := c.doJSON(ctx, http.MethodDelete, path, query, nil, &response); err != nil {
		return SessionRecord{}, err
	}
	return response.Session, nil
}

func (c *daemonClient) SessionRecap(ctx context.Context, id string, limit int) (SessionRecapRecord, error) {
	var response struct {
		Recap SessionRecapRecord `json:"recap"`
	}
	path, err := c.sessionScopedPath(ctx, id, "/recap")
	if err != nil {
		return SessionRecapRecord{}, err
	}
	values := url.Values{}
	if limit > 0 {
		values.Set("limit", strconv.Itoa(limit))
	}
	if err := c.doJSON(ctx, http.MethodGet, path, values, nil, &response); err != nil {
		return SessionRecapRecord{}, err
	}
	return response.Recap, nil
}

func (c *daemonClient) RepairSession(
	ctx context.Context,
	id string,
	query SessionRepairQuery,
) (SessionRepairRecord, error) {
	var response struct {
		Repair SessionRepairRecord `json:"repair"`
	}
	path, err := c.sessionScopedPath(ctx, id, "/repair")
	if err != nil {
		return SessionRepairRecord{}, err
	}
	if err := c.doJSON(
		ctx,
		http.MethodPost,
		path,
		sessionRepairValues(query),
		nil,
		&response,
	); err != nil {
		return SessionRepairRecord{}, err
	}
	return response.Repair, nil
}

func (c *daemonClient) RewindSession(
	ctx context.Context,
	id string,
	request SessionRewindRequest,
) (SessionRewindRecord, error) {
	var response SessionRewindRecord
	path, err := c.sessionScopedPath(ctx, id, "/rewind")
	if err != nil {
		return SessionRewindRecord{}, err
	}
	// A restore of many files takes longer than a unary request.
	client := c.httpClient
	if request.RestoreFiles {
		client = c.streamHTTPClient()
	}
	if err := c.doJSONWithClient(ctx, http.MethodPost, path, nil, request, &response, client); err != nil {
		return SessionRewindRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) GetSessionTranscript(
	ctx context.Context,
	id string,
) (SessionTranscriptRecord, error) {
	var response SessionTranscriptRecord
	path, err := c.sessionReadPath(ctx, id, "/transcript")
	if err != nil {
		return SessionTranscriptRecord{}, err
	}
	query := url.Values{}
	query.Set("limit", "1")
	if err := c.doJSON(ctx, http.MethodGet, path, query, nil, &response); err != nil {
		return SessionTranscriptRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) ApproveSession(
	ctx context.Context,
	id string,
	request SessionApprovalRequest,
) (SessionApprovalRecord, error) {
	var response SessionApprovalRecord
	path, err := c.sessionScopedPath(ctx, id, "/approve")
	if err != nil {
		return SessionApprovalRecord{}, err
	}
	if err := c.doJSON(ctx, http.MethodPost, path, nil, request, &response); err != nil {
		return SessionApprovalRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) PromptSession(ctx context.Context, id string, message string) ([]AgentEventRecord, error) {
	messageID, err := store.NewID("msg")
	if err != nil {
		return nil, wrapCLIError("cli: generate prompt message id", err)
	}
	idempotencyKey, err := store.NewID("idem")
	if err != nil {
		return nil, wrapCLIError("cli: generate prompt idempotency key", err)
	}
	record, err := c.SendSessionPrompt(ctx, id, SessionPromptRequest{
		Message: message, MessageID: messageID, IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		return nil, err
	}
	if record.Events == nil {
		return []AgentEventRecord{}, nil
	}
	return record.Events, nil
}

func (c *daemonClient) SendSessionPrompt(
	ctx context.Context,
	id string,
	request SessionPromptRequest,
) (SessionPromptRecord, error) {
	return c.SendSessionPromptAs(ctx, id, request, agentidentity.Credentials{})
}

// SendSessionPromptAs sends a prompt on behalf of a validated agent session identity, which stamps the
// calling session as the message origin.
func (c *daemonClient) SendSessionPromptAs(
	ctx context.Context,
	id string,
	request SessionPromptRequest,
	credentials agentidentity.Credentials,
) (SessionPromptRecord, error) {
	path, err := c.sessionScopedPath(ctx, id, "/prompt")
	if err != nil {
		return SessionPromptRecord{}, err
	}
	var query url.Values
	if c.target.computerID == "" {
		query = url.Values{cliFormatKey: {"raw"}}
	}
	return c.doSessionPromptAs(ctx, http.MethodPost, path, query, request, credentials)
}

func (c *daemonClient) SteerSessionPrompt(
	ctx context.Context,
	id string,
	request contract.SteerPromptRequest,
) (SessionPromptRecord, error) {
	path, err := c.sessionScopedPath(ctx, id, "/steer")
	if err != nil {
		return SessionPromptRecord{}, err
	}
	return c.doSessionPrompt(ctx, http.MethodPost, path, request)
}

const sessionArchiveStoppedPath = "/api/sessions/archive-stopped"

type sessionArchiveStoppedClient interface {
	ArchiveStoppedSessions(
		context.Context,
		contract.SessionArchiveStoppedRequest,
	) (contract.SessionArchiveStoppedResponse, error)
}

var _ sessionArchiveStoppedClient = (*daemonClient)(nil)

// ArchiveStoppedSessions archives, or with DryRun previews, every eligible stopped thread in scope.
func (c *daemonClient) ArchiveStoppedSessions(
	ctx context.Context,
	request contract.SessionArchiveStoppedRequest,
) (contract.SessionArchiveStoppedResponse, error) {
	var response contract.SessionArchiveStoppedResponse
	err := c.doJSON(ctx, http.MethodPost, sessionArchiveStoppedPath, nil, request, &response)
	return response, err
}
