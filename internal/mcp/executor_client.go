package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/mcp/securehttp"
	"github.com/compozy/compozy/internal/mcppolicy"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/vault"
	"github.com/compozy/compozy/internal/version"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

type managedMCPClient struct {
	session       *mcpsdk.ClientSession
	cleanup       func() error
	borrowed      bool
	catalogStream *catalogNotificationStream
	// release returns a pooled session instead of closing it.
	release  func(stdioExchangeOutcome)
	exchange stdioExchangeOutcome
}

const maxAuthorizationChallengeDrainBytes = int64(64 << 10)
const minStdioDiscoveryResponseBudget = 3 * time.Second

var errStdioResponseDeadline = errors.New("mcp: stdio server response deadline exceeded")

// exchangeContext starts the stdio response timer only after preparation and pool admission.
func exchangeContext(
	ctx context.Context, client *managedMCPClient, responseBudget time.Duration,
) (context.Context, context.CancelFunc) {
	if client.release == nil || ctx.Err() != nil || responseBudget < minStdioDiscoveryResponseBudget {
		return ctx, func() {}
	}
	return context.WithTimeoutCause(ctx, responseBudget, errStdioResponseDeadline)
}

func (c *managedMCPClient) observeExchange(ctx context.Context, err error) {
	if c.release == nil {
		return
	}
	switch {
	case err == nil:
		c.exchange = stdioExchangeSucceeded
	case errors.Is(err, context.DeadlineExceeded) && context.Cause(ctx) == errStdioResponseDeadline:
		c.exchange = stdioExchangeTimedOut
	}
}

// observeToolExchange attributes the existing total deadline only when the RPC had a fair response window.
func (e *CallExecutor) observeToolExchange(
	ctx context.Context, client *managedMCPClient, startedAt time.Time, err error,
) {
	client.observeExchange(ctx, err)
	if client.release == nil || !errors.Is(err, context.DeadlineExceeded) ||
		context.Cause(ctx) != errMCPExecutorDeadline {
		return
	}
	// A local setup or pool wait that spent over half the budget must not penalize the child.
	if deadline, ok := ctx.Deadline(); ok && deadline.Sub(startedAt) >= e.timeout/2 {
		client.exchange = stdioExchangeTimedOut
	}
}

func (e *CallExecutor) openClient(
	ctx context.Context,
	resolved *ResolvedServer,
	authorizationHeader string,
) (*managedMCPClient, error) {
	rendered := *resolved
	if err := e.renderHTTPServer(ctx, &rendered); err != nil {
		return nil, err
	}
	return e.openRenderedClient(ctx, &rendered, authorizationHeader)
}

func (e *CallExecutor) openRenderedClient(
	ctx context.Context, resolved *ResolvedServer, authorizationHeader string,
) (*managedMCPClient, error) {
	server := resolved.Server
	transport := server.EffectiveTransport()
	switch transport {
	case compozyconfig.MCPServerTransportStdio:
		if e.stdioPool != nil {
			return e.openPooledStdioClient(ctx, resolved)
		}
		spec, err := e.clientStdioSpec(ctx, resolved)
		if err != nil {
			return nil, err
		}
		launch, err := newMCPStdioProcess(ctx, spec, mcpStdioLayout{}, nil)
		if err != nil {
			return nil, err
		}
		session, err := e.connectClient(ctx, &mcpsdk.CommandTransport{Command: launch.command})
		if err != nil {
			return nil, errors.Join(err, launch.cleanup())
		}
		return &managedMCPClient{session: session, cleanup: launch.cleanup}, nil
	case compozyconfig.MCPServerTransportHTTP:
		httpClient, err := e.httpClientWithAuthorization(ctx, resolved, authorizationHeader)
		if err != nil {
			return nil, err
		}
		session, err := e.connectClient(ctx, &mcpsdk.StreamableClientTransport{
			Endpoint:             strings.TrimSpace(server.URL),
			HTTPClient:           httpClient,
			DisableStandaloneSSE: true,
			MaxRetries:           -1,
		})
		if err != nil {
			return nil, err
		}
		return &managedMCPClient{session: session}, nil
	default:
		return nil, toolspkg.NewValidationError(
			"mcp_server.transport",
			toolspkg.ReasonMCPUnreachable,
			"unsupported mcp transport",
		)
	}
}

func (e *CallExecutor) renderHTTPServer(ctx context.Context, resolved *ResolvedServer) error {
	if resolved.Server.EffectiveTransport() != compozyconfig.MCPServerTransportHTTP {
		return nil
	}
	rendered, secrets, err := resolved.Server.RenderInputs(
		func(ref string) (string, error) { return e.resolveSecretRef(ctx, ref) },
	)
	if err != nil {
		return err
	}
	if err := mcppolicy.ValidateRemoteURL(rendered.URL); err != nil {
		return errors.New("mcp: invalid rendered endpoint")
	}
	for _, secret := range secrets {
		registerMCPRequestSecret(ctx, secret)
	}
	// Rendering can omit optional Agent Plugin headers, so use the authored definition here.
	resolved.requireResourceMetadata = resolved.Server.Auth.IsZero() && mcpauth.OAuthWithPluginHeaders(resolved.Server)
	resolved.Server = rendered
	headers, err := e.resolveMCPRequestHeaders(ctx, rendered)
	if err != nil {
		return err
	}
	resolved.requestHeaders = headers
	return nil
}

func (e *CallExecutor) connectClient(ctx context.Context, transport mcpsdk.Transport) (*mcpsdk.ClientSession, error) {
	return connectMCPClient(ctx, transport)
}

func connectMCPClient(ctx context.Context, transport mcpsdk.Transport) (*mcpsdk.ClientSession, error) {
	return connectMCPClientWithCatalogChanges(ctx, transport, nil)
}

func connectMCPClientWithCatalogChanges(
	ctx context.Context, transport mcpsdk.Transport, onChange func(context.Context, *mcpsdk.ToolListChangedRequest),
	receiving ...mcpsdk.Middleware,
) (*mcpsdk.ClientSession, error) {
	client := mcpsdk.NewClient(
		&mcpsdk.Implementation{Name: "compozy", Version: version.Current().Version},
		&mcpsdk.ClientOptions{
			Capabilities:           &mcpsdk.ClientCapabilities{},
			MultiRoundTrip:         &mcpsdk.MultiRoundTripOptions{Disabled: true},
			ToolListChangedHandler: onChange,
		},
	)
	client.AddSendingMiddleware(executorToolListCache)
	client.AddReceivingMiddleware(receiving...)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, normalizeMCPError("", err)
	}
	if result := session.InitializeResult(); result == nil ||
		!supportsNegotiatedProtocol(transport, result.ProtocolVersion) {
		version := ""
		if result != nil {
			version = result.ProtocolVersion
		}
		return nil, errors.Join(
			&UnsupportedProtocolVersionError{Version: version},
			closeMCPClient(&managedMCPClient{session: session}),
		)
	}
	return session, nil
}

func supportsNegotiatedProtocol(transport mcpsdk.Transport, version string) bool {
	if _, remote := transport.(*mcpsdk.StreamableClientTransport); remote && version == protocolVersionJune2025 {
		return true
	}
	return supportedProtocolVersion(version)
}

func (e *CallExecutor) openPooledStdioClient(ctx context.Context, resolved *ResolvedServer) (*managedMCPClient, error) {
	spec, err := e.clientStdioSpec(ctx, resolved)
	if err != nil {
		return nil, err
	}
	lease, err := e.stdioPool.acquire(ctx, spec)
	if err != nil {
		return nil, err
	}
	return &managedMCPClient{session: lease.session.session, release: lease.release}, nil
}

func (e *CallExecutor) clientStdioSpec(ctx context.Context, resolved *ResolvedServer) (mcpStdioSpec, error) {
	if resolved.listingSpec == nil {
		return e.mcpStdioSpec(ctx, resolved.Server, resolved.Target)
	}
	if err := e.prepareMCPDataDir(resolved.Server); err != nil {
		return mcpStdioSpec{}, err
	}
	return *resolved.listingSpec, nil
}

func closeMCPClient(client *managedMCPClient) error {
	if client == nil || client.borrowed {
		return nil
	}
	if client.release != nil {
		client.release(client.exchange)
		return nil
	}
	var err error
	if client.session != nil {
		if closeErr := client.session.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("mcp: close client session: %w", closeErr))
		}
	}
	if client.cleanup != nil {
		if cleanupErr := client.cleanup(); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("mcp: clean up client resources: %w", cleanupErr))
		}
	}
	return err
}

func joinMCPClientCleanup(err error, client *managedMCPClient) error {
	return errors.Join(err, closeMCPClient(client))
}

func (e *CallExecutor) httpClientWithAuthorization(
	ctx context.Context,
	resolved *ResolvedServer,
	authorizationHeader string,
) (*http.Client, error) {
	client := e.httpClientForServer(resolved)
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	headers := resolved.requestHeaders
	if headers == nil {
		var err error
		headers, err = e.resolveMCPRequestHeaders(ctx, resolved.Server)
		if err != nil {
			return nil, err
		}
	}
	configureMCPRedirectPolicy(
		client,
		resolved.Server.Auth.Enabled() || authorizationHeader != "",
		authorizationHeader != "" || len(headers) > 0,
	)
	client.Transport = authorizationRoundTripper{
		next: transport, header: authorizationHeader, headers: headers,
		requireMetadata: resolved.requireResourceMetadata,
		discoveryStatus: mcpDiscoveryHTTPStatus(ctx),
	}
	return client, nil
}

func configureMCPRedirectPolicy(client *http.Client, authEnabled bool, carriesCredentials bool) {
	previous := client.CheckRedirect
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if authEnabled {
			return http.ErrUseLastResponse
		}
		if carriesCredentials && len(via) > 0 && !sameHTTPOrigin(via[0].URL, request.URL) {
			return http.ErrUseLastResponse
		}
		if previous != nil {
			return previous(request, via)
		}
		if len(via) >= 10 {
			return errors.New("mcp: stopped after 10 redirects")
		}
		return nil
	}
}

func sameHTTPOrigin(left *url.URL, right *url.URL) bool {
	if left == nil || right == nil {
		return false
	}
	return strings.EqualFold(left.Scheme, right.Scheme) && strings.EqualFold(left.Host, right.Host)
}

func (e *CallExecutor) resolveMCPRequestHeaders(
	ctx context.Context,
	server compozyconfig.MCPServer,
) (http.Header, error) {
	headers := make(http.Header, len(server.Headers)+len(server.SecretHeaders))
	for name, value := range server.Headers {
		headers.Set(name, value)
	}
	names := slices.Sorted(maps.Keys(server.SecretHeaders))
	for _, name := range names {
		value, err := e.resolveSecretRef(ctx, server.SecretHeaders[name])
		if err != nil {
			return nil, fmt.Errorf(
				"mcp: resolve secret header %s for server %q: %w",
				name,
				server.Name,
				err,
			)
		}
		headers.Set(name, value)
	}
	return headers, nil
}

func (e *CallExecutor) httpClientForServer(resolved *ResolvedServer) *http.Client {
	if strings.TrimSpace(resolved.Server.CatalogEntry) != "" {
		return securehttp.NewClient(
			securehttp.WithTimeout(e.timeout),
			securehttp.WithMaxResponseBodyBytes(mcpTransportResponseBodySize),
		).HTTPClient()
	}
	return e.httpClientForCall()
}

type authorizationRoundTripper struct {
	next            http.RoundTripper
	header          string
	headers         http.Header
	requireMetadata bool
	discoveryStatus *atomic.Int32
}

type mcpDiscoveryHTTPStatusKey struct{}

func mcpDiscoveryHTTPStatus(ctx context.Context) *atomic.Int32 {
	if status, ok := ctx.Value(mcpDiscoveryHTTPStatusKey{}).(*atomic.Int32); ok {
		return status
	}
	return nil
}

func (t authorizationRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	cloned := request.Clone(request.Context())
	for name, values := range t.headers {
		cloned.Header.Del(name)
		for _, value := range values {
			cloned.Header.Add(name, value)
		}
	}
	if t.header != "" {
		cloned.Header.Set("Authorization", t.header)
	}
	response, err := t.next.RoundTrip(cloned)
	discoveryStatus := mcpDiscoveryHTTPStatus(request.Context())
	if discoveryStatus == nil {
		discoveryStatus = t.discoveryStatus
	}
	if discoveryStatus != nil && request.Method == http.MethodPost {
		var status int32
		if err == nil && response != nil && response.StatusCode >= 300 && response.StatusCode <= 999 {
			status = int32(response.StatusCode)
		}
		discoveryStatus.Store(status)
	}
	if err != nil {
		return nil, err
	}
	if authErr := authorizationChallengeError(response); authErr != nil {
		if errors.Is(authErr, ErrAuthorizationRequired) {
			switch {
			case t.header != "" && request.Method == http.MethodPost:
				authErr = errors.Join(ErrAuthorizationRequired, mcpauth.ErrTokenRejected)
			case t.requireMetadata && t.header == "" &&
				mcpauth.AdvertisedProtectedResourceMetadataURL(response.Header, request.URL.String()) == "":
				authErr = errRemoteAuthenticationRejected
			}
		}
		return nil, errors.Join(authErr, drainAndCloseAuthorizationChallenge(response.Body))
	}
	return response, nil
}

func drainAndCloseAuthorizationChallenge(body io.ReadCloser) error {
	if body == nil {
		return nil
	}
	var cleanupErr error
	if _, err := io.Copy(io.Discard, io.LimitReader(body, maxAuthorizationChallengeDrainBytes)); err != nil {
		cleanupErr = fmt.Errorf("mcp: drain authorization challenge response body: %w", err)
	}
	if err := body.Close(); err != nil {
		cleanupErr = errors.Join(
			cleanupErr,
			fmt.Errorf("mcp: close authorization challenge response body: %w", err),
		)
	}
	return cleanupErr
}

func authorizationChallengeError(response *http.Response) error {
	if response == nil {
		return nil
	}
	if response.StatusCode == http.StatusUnauthorized {
		return ErrAuthorizationRequired
	}
	return insufficientScopeError(response)
}

func insufficientScopeError(response *http.Response) error {
	if response == nil || response.StatusCode != http.StatusForbidden {
		return nil
	}
	challenges, err := oauthex.ParseWWWAuthenticate(response.Header.Values("WWW-Authenticate"))
	if err != nil {
		return nil
	}
	for _, challenge := range challenges {
		if challenge.Scheme != "bearer" || challenge.Params["error"] != "insufficient_scope" {
			continue
		}
		return &InsufficientScopeError{Scopes: trimStrings(strings.Fields(challenge.Params["scope"]))}
	}
	return nil
}

func (e *CallExecutor) httpClientForCall() *http.Client {
	cloned := *e.httpClient
	if cloned.Timeout <= 0 || cloned.Timeout > e.timeout {
		cloned.Timeout = e.timeout
	}
	return &cloned
}

func (e *CallExecutor) resolveSecretRef(ctx context.Context, ref string) (string, error) {
	normalized := vault.NormalizeRef(ref)
	if normalized == "" {
		return "", nil
	}
	if e != nil && e.secretResolver != nil {
		value, err := e.secretResolver.ResolveRef(ctx, normalized)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(value) != "" {
			registerMCPRequestSecret(ctx, value)
		}
		return value, nil
	}
	if vault.IsEnvRef(normalized) {
		envName, err := vault.EnvNameFromRef(normalized)
		if err != nil {
			return "", err
		}
		if e != nil && e.lookupSecret != nil {
			value := e.lookupSecret(envName)
			if strings.TrimSpace(value) == "" {
				return "", fmt.Errorf("%w: env:%s", vault.ErrMissingSecret, envName)
			}
			registerMCPRequestSecret(ctx, value)
			return value, nil
		}
	}
	return "", fmt.Errorf("%w: %s", vault.ErrUnsupportedSecretRef, normalized)
}
