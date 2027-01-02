package cli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"

	"net/http"
	"net/url"
	"os"

	"strings"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"

	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"

	"github.com/compozy/compozy/internal/sse"
)

const clientJSONMediaType = "application/json"

func (c *daemonClient) doJSON(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	requestBody any,
	responseBody any,
) (err error) {
	return c.doJSONWithClient(ctx, method, path, query, requestBody, responseBody, c.httpClient)
}

// doDownloadJSON waits for a daemon that downloads a package or a source. The daemon limits the download itself, so
// the unary budget must not cancel a slow transfer that still receives data.
func (c *daemonClient) doDownloadJSON(
	ctx context.Context,
	method string,
	path string,
	requestBody any,
	responseBody any,
) error {
	return c.doJSONWithClient(ctx, method, path, nil, requestBody, responseBody, c.streamHTTPClient())
}

// doJSONWithWait sends a request whose work can take the given time before the daemon answers.
func (c *daemonClient) doJSONWithWait(
	ctx context.Context,
	wait time.Duration,
	method string,
	path string,
	query url.Values,
	requestBody any,
	responseBody any,
) error {
	return c.doJSONWithClient(ctx, method, path, query, requestBody, responseBody, c.clientForWait(wait))
}

// clientForWait adds the time of the work to the limit for an answer. A client without a limit keeps none.
func (c *daemonClient) clientForWait(wait time.Duration) *http.Client {
	client := *c.httpClient
	if client.Timeout > 0 {
		client.Timeout += wait
	}
	return &client
}

func (c *daemonClient) doJSONWithClient(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	requestBody any,
	responseBody any,
	client *http.Client,
) (err error) {
	response, err := c.doRequestWithCredentialsAndClient(
		ctx,
		method,
		path,
		query,
		requestBody,
		"",
		clientAgentCredentials(ctx),
		client,
	)
	if err != nil {
		return err
	}
	defer mergeResponseBodyCloseError(&err, response, method, path)

	return clientTimeoutError(
		ctx, client, method, path, c.decodeJSONResponse(ctx, method, path, response, responseBody),
	)
}

func (c *daemonClient) doAgentJSON(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	requestBody any,
	credentials agentidentity.Credentials,
	responseBody any,
) (err error) {
	response, err := c.doRequestWithCredentials(ctx, method, path, query, requestBody, "", credentials)
	if err != nil {
		return err
	}
	defer mergeResponseBodyCloseError(&err, response, method, path)

	return clientTimeoutError(
		ctx, c.httpClient, method, path, c.decodeJSONResponse(ctx, method, path, response, responseBody),
	)
}

func (c *daemonClient) decodeJSONResponse(
	_ context.Context,
	method string,
	path string,
	response *http.Response,
	responseBody any,
) error {
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return readAPIError(response)
	}
	if responseBody == nil {
		return drainResponseBody(method, path, response.Body)
	}
	return decodeJSONResponseBody(method, path, response.Body, responseBody)
}

func (c *daemonClient) doSSE(
	ctx context.Context,
	path string,
	query url.Values,
	lastEventID string,
	handler SSEHandler,
) (err error) {
	response, err := c.doRequestWithCredentialsAndClient(
		ctx,
		http.MethodGet,
		path,
		query,
		nil,
		lastEventID,
		clientAgentCredentials(ctx),
		c.streamHTTPClient(),
	)
	if err != nil {
		return err
	}
	defer mergeResponseBodyCloseError(&err, response, http.MethodGet, path)

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return readAPIError(response)
	}

	if handler == nil {
		return drainResponseBody(http.MethodGet, path, response.Body)
	}
	return decodeSSE(ctx, response.Body, func(event SSEEvent) error {
		// A session event can also have the name error. Only the last frame of a stream that failed
		// has no ID.
		if event.Event == clientErrorKey && event.ID == "" {
			return readAPIErrorBody(http.StatusInternalServerError, "", event.Data)
		}
		return handler(event)
	})
}

func mergeResponseBodyCloseError(
	target *error,
	response *http.Response,
	method string,
	path string,
) {
	if target == nil || response == nil || response.Body == nil {
		return
	}
	if err := response.Body.Close(); err != nil {
		*target = errors.Join(
			*target,
			wrapCLIError("cli: close %s %s response body", err, method, path),
		)
	}
}

func (c *daemonClient) doRequest(
	ctx context.Context,
	method string,
	path string,
	requestBody any,
) (*http.Response, error) {
	return c.doRequestWithCredentials(
		ctx,
		method,
		path,
		nil,
		requestBody,
		"",
		clientAgentCredentials(ctx),
	)
}

type clientLanguageContextKey struct{}

type clientAgentCredentialsContextKey struct{}

func withClientAgentCredentials(ctx context.Context, credentials agentidentity.Credentials) context.Context {
	return context.WithValue(ctx, clientAgentCredentialsContextKey{}, credentials)
}

type clientAgentShellContextKey struct{}

// withClientAgentShell marks the requests of a tool or approval command that runs in the shell of a managed
// session.
func withClientAgentShell(ctx context.Context, deps commandDeps) context.Context {
	credentials := agentCredentialsFromEnv(deps)
	caller := cmp.Or(credentials.SessionID, credentials.AgentName)
	if caller == "" {
		return ctx
	}
	return context.WithValue(ctx, clientAgentShellContextKey{}, caller)
}

func clientAgentCredentials(ctx context.Context) agentidentity.Credentials {
	if ctx == nil {
		return agentidentity.Credentials{}
	}
	credentials, ok := ctx.Value(clientAgentCredentialsContextKey{}).(agentidentity.Credentials)
	if !ok {
		return agentidentity.Credentials{}
	}
	return credentials
}

func (c *daemonClient) doRequestWithCredentials(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	requestBody any,
	lastEventID string,
	credentials agentidentity.Credentials,
) (*http.Response, error) {
	return c.doRequestWithCredentialsAndClient(
		ctx,
		method,
		path,
		query,
		requestBody,
		lastEventID,
		credentials,
		c.httpClient,
	)
}

// doRequestWithCredentialsAndClient lets long-lived requests opt out of the JSON request timeout.
func (c *daemonClient) doRequestWithCredentialsAndClient(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	requestBody any,
	lastEventID string,
	credentials agentidentity.Credentials,
	client *http.Client,
) (*http.Response, error) {
	return c.doRequestWithJSON(ctx, clientReaderRequest{
		Method:      method,
		Path:        path,
		Query:       query,
		LastEventID: lastEventID,
		Credentials: credentials,
		Client:      client,
	}, requestBody)
}

func (c *daemonClient) doRequestWithJSON(
	ctx context.Context, options clientReaderRequest, requestBody any,
) (*http.Response, error) {
	if requestBody != nil {
		payload, err := json.Marshal(requestBody)
		if err != nil {
			return nil, wrapCLIError("cli: encode %s %s request", err, options.Method, options.Path)
		}
		options.Body = bytes.NewReader(payload)
		options.ContentType = clientJSONMediaType
	}
	return c.doRequestWithReaderAndClient(ctx, options)
}

type clientReaderRequest struct {
	Method         string
	Path           string
	Query          url.Values
	Body           io.Reader
	Headers        http.Header
	Accept         string
	ContentType    string
	ContentLength  int64
	ExpectContinue bool
	LastEventID    string
	Credentials    agentidentity.Credentials
	Client         *http.Client
}

func (c *daemonClient) doRequestWithReaderAndClient(
	ctx context.Context,
	options clientReaderRequest,
) (*http.Response, error) {
	if ctx == nil {
		return nil, cliErrorf("cli: context is required")
	}
	if options.Client == nil {
		return nil, cliErrorf("cli: http client is required")
	}
	options.Query = profileQueryValues(ctx, options.Query)

	target := c.target.requestBaseURL() + options.Path
	if len(options.Query) > 0 {
		target += "?" + options.Query.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, options.Method, target, options.Body)
	if err != nil {
		return nil, wrapCLIError("cli: build %s %s request", err, options.Method, options.Path)
	}
	req.Header.Set("User-Agent", defaultUserAgentName)
	var language string
	if value, ok := ctx.Value(clientLanguageContextKey{}).(string); ok {
		language = value
	}
	if req.URL.Path == "/api/computers/placement" && usePortuguese() {
		language = cliPortuguese
	}
	if language != "" {
		req.Header.Set("Accept-Language", language)
	}
	maps.Copy(req.Header, options.Headers)
	if options.ContentLength > 0 {
		req.ContentLength = options.ContentLength
	}
	if options.ExpectContinue {
		req.Header.Set("Expect", "100-continue")
	}
	if options.Accept != "" {
		req.Header.Set("Accept", options.Accept)
	}
	if strings.TrimSpace(options.ContentType) != "" {
		req.Header.Set("Content-Type", options.ContentType)
	}
	if strings.TrimSpace(options.LastEventID) != "" {
		req.Header.Set("Last-Event-ID", strings.TrimSpace(options.LastEventID))
	}
	setAgentIdentityHeaders(req, options.Credentials)
	if caller, ok := ctx.Value(clientAgentShellContextKey{}).(string); ok {
		req.Header.Set(agentidentity.HeaderShellSession, caller)
	}

	response, err := options.Client.Do(req)
	if err != nil {
		if c.target.kind == clientTargetLocal && isDaemonUnavailableTransportError(err) {
			return nil, newDaemonUnavailableError(c.target.socketPath, options.Method, options.Path, err)
		}
		err = wrapCLIError("cli: %s %s via %s", err, options.Method, options.Path, c.target.displayName())
		return nil, clientTimeoutError(ctx, options.Client, options.Method, options.Path, err)
	}
	return response, nil
}

const daemonUnavailableMessage = "CompozyOS daemon is not reachable at %s while requesting %s %s."

func newDaemonUnavailableError(socketPath string, method string, path string, err error) error {
	item := diagnosticspkg.NewItem(diagnosticspkg.ItemSpec{
		ID:       "cli.daemon_unavailable",
		Code:     contract.CodeDaemonUnavailable,
		Category: contract.CategoryDaemon,
		Title:    "Daemon unavailable",
		Message: fmt.Sprintf(
			daemonUnavailableMessage,
			socketPath,
			method,
			path,
		),
		Severity:      contract.SeverityError,
		DataFreshness: contract.FreshnessOffline,
	},
		diagnosticspkg.WithSuggestedCommand("compozy daemon start"),
		diagnosticspkg.WithEvidence(map[string]any{
			"socket_path":     socketPath,
			clientMethodKey:   method,
			automationPathKey: path,
			"cause":           err,
		}),
	)
	return diagnosticspkg.NewStructuredError(item, err)
}

func isDaemonUnavailableTransportError(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED)
}

// streamHTTPClient preserves long-lived streams when no dedicated client has been configured.
func (c *daemonClient) streamHTTPClient() *http.Client {
	if c != nil && c.streamClient != nil {
		return c.streamClient
	}
	if c == nil {
		return nil
	}
	return c.httpClient
}

func setAgentIdentityHeaders(req *http.Request, credentials agentidentity.Credentials) {
	if req == nil {
		return
	}
	if sessionID := strings.TrimSpace(credentials.SessionID); sessionID != "" {
		req.Header.Set(agentidentity.HeaderSessionID, sessionID)
	}
	if agentName := strings.TrimSpace(credentials.AgentName); agentName != "" {
		req.Header.Set(agentidentity.HeaderAgent, agentName)
	}
}

// clientStreamEventLimit accepts the largest tool result that the daemon writes as one event.
const clientStreamEventLimit = 64 << 20

func decodeSSE(ctx context.Context, reader io.Reader, handler SSEHandler) error {
	return sse.DecodeWithLimit(ctx, reader, clientStreamEventLimit, handler)
}
