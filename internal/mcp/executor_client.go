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

	compozyconfig "github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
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
	// ping asks a pooled stdio child for a sign of life.
	ping func(context.Context) error
	// progress restarts the limit of a tool call when the server reports progress on it.
	progress *toolProgressRouter
	// pooled describes the use of a remote session that stays open for the next call.
	pooled *remoteSessionLease
}

const maxAuthorizationChallengeDrainBytes = int64(64 << 10)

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
		// The context of the caller owns the child, so only the start gets this limit.
		connectCtx, cancel := context.WithTimeout(ctx, DefaultStdioConnectTimeout)
		defer cancel()
		progress := &toolProgressRouter{}
		session, err := e.connectClient(connectCtx, mcpStdioTransport{command: launch.command}, progress.receive)
		if err != nil {
			return nil, errors.Join(err, launch.cleanup())
		}
		return &managedMCPClient{session: session, cleanup: launch.cleanup, progress: progress}, nil
	case compozyconfig.MCPServerTransportHTTP:
		httpClient, err := e.httpClientWithAuthorization(ctx, resolved, authorizationHeader)
		if err != nil {
			return nil, err
		}
		progress := &toolProgressRouter{}
		session, err := e.connectClient(ctx, &mcpsdk.StreamableClientTransport{
			Endpoint:             strings.TrimSpace(server.URL),
			HTTPClient:           httpClient,
			DisableStandaloneSSE: true,
			MaxRetries:           -1,
		}, progress.receive)
		if err != nil {
			return nil, err
		}
		return &managedMCPClient{session: session, progress: progress}, nil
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

func (e *CallExecutor) connectClient(
	ctx context.Context, transport mcpsdk.Transport, receiving ...mcpsdk.Middleware,
) (*mcpsdk.ClientSession, error) {
	return connectMCPClientWithCatalogChanges(ctx, transport, nil, receiving...)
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
	switch transport.(type) {
	case mcpStdioTransport, *mcpStdioTransport:
		return supportedProtocolVersion(version) || version == protocolVersionJune2025 || version == "2025-03-26" ||
			version == "2024-11-05"
	case *mcpsdk.StreamableClientTransport:
		return supportedProtocolVersion(version) || version == protocolVersionJune2025
	}
	return supportedProtocolVersion(version)
}

func (e *CallExecutor) openPooledStdioClient(ctx context.Context, resolved *ResolvedServer) (*managedMCPClient, error) {
	spec, err := e.clientStdioSpec(ctx, resolved)
	if err != nil {
		return nil, err
	}
	lease, err := e.stdioPool.acquire(ctx, spec, resolved.toolCallLimit)
	if err != nil {
		return nil, err
	}
	session := lease.session.session
	return &managedMCPClient{
		session: session, release: lease.release, progress: &lease.session.progress,
		ping: func(ctx context.Context) error { return session.Ping(ctx, nil) },
	}, nil
}

func (e *CallExecutor) clientStdioSpec(ctx context.Context, resolved *ResolvedServer) (mcpStdioSpec, error) {
	if resolved.listingSpec == nil {
		return e.mcpStdioSpec(ctx, resolved)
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
	if resolved.remoteAuth != nil {
		authorizationHeader = ""
	}
	client.Transport = authorizationRoundTripper{
		next: transport, header: authorizationHeader, headers: headers, remoteAuth: resolved.remoteAuth,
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

type authorizationRoundTripper struct {
	remoteAuth      *remoteAuthorization
	next            http.RoundTripper
	header          string
	headers         http.Header
	requireMetadata bool
	discoveryStatus *discoveryHTTPObservation
}

func (t authorizationRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	cloned := request.Clone(request.Context())
	for name, values := range t.headers {
		cloned.Header.Del(name)
		for _, value := range values {
			cloned.Header.Add(name, value)
		}
	}
	header := t.header
	if t.remoteAuth != nil {
		current, err := t.remoteAuth.read(request.Method)
		if err != nil {
			return nil, err
		}
		header = current
	}
	if header != "" {
		cloned.Header.Set("Authorization", header)
	}
	exchange := remoteCallExchangeFrom(request)
	exchange.observeRequest()
	response, err := t.next.RoundTrip(cloned)
	discoveryStatus := mcpDiscoveryHTTPStatus(request.Context())
	if discoveryStatus == nil {
		discoveryStatus = t.discoveryStatus
	}
	if discoveryStatus != nil && request.Method == http.MethodPost {
		discoveryStatus.observe(response, err)
	}
	if err != nil {
		return nil, err
	}
	exchange.observeResponse(response.StatusCode)
	if authErr := authorizationChallengeError(response); authErr != nil {
		if errors.Is(authErr, ErrAuthorizationRequired) {
			switch {
			case header != "" && request.Method == http.MethodPost:
				authErr = errors.Join(ErrAuthorizationRequired, mcpauth.ErrTokenRejected)
			case t.requireMetadata && header == "" &&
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
