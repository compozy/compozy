package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const executorBearerValue = "Bearer"

func (e *CallExecutor) prepareAuthorization(ctx context.Context, resolved *ResolvedServer) (string, error) {
	if err := e.ensureAuthorized(ctx, resolved); err != nil {
		return "", err
	}
	header, err := e.authorizationHeader(ctx, resolved)
	if err != nil {
		return "", err
	}
	// The token read can overlap a login or a scope change by a different request.
	unlock, current := resolved.credentialEpoch.LockCurrent()
	if !current {
		return "", mcpauth.ErrTokenMutationStale
	}
	unlock()
	return header, nil
}

func (e *CallExecutor) ensureAuthorized(ctx context.Context, resolved *ResolvedServer) error {
	server := resolved.Server
	if !mcpauth.OAuthCapable(server) {
		return nil
	}
	status, err := e.readAuthStatus(ctx, resolved, nil)
	if err != nil {
		return err
	}
	switch status.Status {
	case mcpauth.StatusUnconfigured:
		if server.Auth.IsZero() {
			return nil
		}
		return toolspkg.MCPAuthRequiredError("", server.Name)
	case mcpauth.StatusInvalid:
		return toolspkg.NewToolError(toolspkg.ErrorCodeUnavailable, "", status.Diagnostic,
			toolspkg.ErrToolUnavailable, toolspkg.ReasonMCPAuthInvalid)
	case mcpauth.StatusAuthenticated:
		if !status.RenewalDue() {
			return nil
		}
		fallthrough
	case mcpauth.StatusExpired:
		if !status.Refreshable {
			return unavailableAuthError(toolspkg.ReasonMCPAuthExpired)
		}
		return e.ensureRenewedAuthorization(ctx, resolved)
	default:
		if failure := status.LastRefreshFailure; failure != nil && failure.GrantRejected {
			return toolspkg.MCPAuthSignInEndedError("", server.Name, failure.Reason())
		}
		reason, ok := toolspkg.MCPAuthStatusReason(redactedAuthStatus(status))
		if !ok || reason == toolspkg.ReasonMCPAuthRequired || reason == toolspkg.ReasonMCPAuthUnconfigured {
			return e.authorizationRequired(ctx, resolved)
		}
		return unavailableAuthError(reason)
	}
}

func (e *CallExecutor) ensureRenewedAuthorization(ctx context.Context, resolved *ResolvedServer) error {
	refreshed, err := e.refreshAuth(ctx, resolved)
	if errors.Is(err, mcpauth.ErrServerDisabled) {
		return mcpServerDisabledError(resolved.Server.Name)
	}
	if err != nil && (!refreshed.TokenPresent || !errors.Is(err, mcpauth.ErrTokenBindingInvalid)) {
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeUnavailable,
			"",
			"mcp auth refresh failed ("+e.refreshFailureReason(ctx, resolved, err)+")",
			toolspkg.ErrToolUnavailable,
			toolspkg.ReasonMCPAuthRefreshFailed,
		)
	}
	if failure := refreshed.LastRefreshFailure; refreshed.Status == mcpauth.StatusNeedsLogin &&
		failure != nil && failure.GrantRejected {
		return toolspkg.MCPAuthSignInEndedError("", resolved.Server.Name, failure.Reason())
	}
	if refreshed.Status == mcpauth.StatusAuthenticated {
		epoch, err := resolved.credentialEpoch.AfterRefresh(refreshed)
		if err != nil {
			return err
		}
		resolved.credentialEpoch = epoch
		if e.authRecovery != nil && !refreshed.RenewalDue() && refreshed.Diagnostic == "" {
			if err := e.authRecovery(ctx, resolved); err != nil {
				slog.WarnContext(ctx, "mcp.auth.recovery_failed", "server", resolved.Server.Name)
			}
		}
		return nil
	}
	reason, ok := toolspkg.MCPAuthStatusReason(redactedAuthStatus(refreshed))
	if !ok {
		reason = toolspkg.ReasonMCPAuthRefreshFailed
	}
	return unavailableAuthError(reason)
}

// refreshFailureReason names the last endpoint answer, including while a retry is backed off.
func (e *CallExecutor) refreshFailureReason(ctx context.Context, resolved *ResolvedServer, err error) string {
	if errors.Is(err, mcpauth.ErrRefreshBackoff) {
		if status, statusErr := e.readAuthStatus(ctx, resolved, nil); statusErr == nil &&
			status.LastRefreshFailure != nil {
			return status.LastRefreshFailure.Reason() + ", retry backed off"
		}
		return "retry backed off"
	}
	return mcpauth.RefreshFailureReason(err)
}

func (e *CallExecutor) authorizationRequired(ctx context.Context, resolved *ResolvedServer) error {
	if e.auth == nil {
		return toolspkg.MCPAuthRequiredError("", resolved.Server.Name)
	}
	cfg, err := e.serverAuthConfig(ctx, resolved, nil)
	if err != nil {
		return authorizationConfigError(err)
	}
	_, err = e.auth.AuthorizationToken(ctx, cfg)
	if err != nil && !errors.Is(err, mcpauth.ErrTokenNotFound) {
		return authorizationLookupError(err)
	}
	return toolspkg.MCPAuthRequiredError("", resolved.Server.Name)
}

func (e *CallExecutor) authStatus(
	ctx context.Context,
	resolved *ResolvedServer,
) (toolspkg.MCPAuthStatus, error) {
	status, err := e.readAuthStatus(ctx, resolved, e.authRenewal)
	return redactedAuthStatus(status), err
}

func (e *CallExecutor) readAuthStatus(
	ctx context.Context, resolved *ResolvedServer, schedule func(mcpauth.ServerConfig),
) (mcpauth.Status, error) {
	server := resolved.Server
	unconfigured := mcpauth.Status{
		Owner: resolved.Target.Owner, ServerName: server.Name, Scope: resolved.Target.Scope,
		WorkspaceID: resolved.Target.WorkspaceID, Status: mcpauth.StatusUnconfigured, RemoteURL: server.URL,
	}
	cfg, err := e.serverAuthConfig(ctx, resolved, e.resolveSecretRef)
	if err != nil {
		if server.IsDisabled() {
			return unconfigured, nil
		}
		return mcpauth.Status{}, authorizationConfigError(err)
	}
	if !mcpauth.OAuthCapable(server) || (e.auth == nil && (server.Auth.IsZero() || server.IsDisabled())) {
		return unconfigured, nil
	}
	if e.auth == nil {
		return mcpauth.Status{}, toolspkg.NewValidationError(
			"auth",
			toolspkg.ReasonDependencyMissing,
			"mcp auth service is required for auth-enabled servers",
		)
	}
	status, err := e.auth.Status(ctx, cfg)
	if err != nil {
		if server.IsDisabled() || (cfg.Implicit && canProbeWithoutStoredCredential(err)) {
			return unconfigured, nil
		}
		return mcpauth.Status{}, authorizationLookupError(err)
	}
	if schedule != nil && !server.IsDisabled() && status.RefreshDue() {
		schedule(cfg)
	}
	return status, nil
}

func (e *CallExecutor) refreshAuth(
	ctx context.Context,
	resolved *ResolvedServer,
) (mcpauth.Status, error) {
	if e.auth == nil {
		return mcpauth.Status{}, toolspkg.NewValidationError(
			"auth",
			toolspkg.ReasonDependencyMissing,
			"mcp auth service is required for refresh",
		)
	}
	cfg, err := e.serverAuthConfig(ctx, resolved, e.resolveSecretRef)
	if err != nil {
		return mcpauth.Status{}, fmt.Errorf("mcp: build auth config: %w", err)
	}
	if toolspkg.FreshMCPDiscovery(ctx) {
		ctx = mcpauth.WithRetryNow(ctx)
	}
	return e.auth.Refresh(ctx, cfg)
}

func (e *CallExecutor) authorizationHeader(ctx context.Context, resolved *ResolvedServer) (string, error) {
	if e == nil || e.auth == nil || !mcpauth.OAuthCapable(resolved.Server) {
		return "", nil
	}
	cfg, err := e.serverAuthConfig(ctx, resolved, nil)
	if err != nil {
		return "", authorizationConfigError(err)
	}
	token, revision, err := e.authGeneration.ReadAtRevision(ctx, cfg.Target, func() (mcpauth.TokenRecord, error) {
		return e.auth.AuthorizationToken(ctx, cfg)
	})
	switch {
	case cfg.Implicit && errors.Is(err, mcpauth.ErrTokenDefinitionChanged):
		return "", nil
	case err != nil && cfg.Implicit && canProbeWithoutStoredCredential(err):
		return "", nil
	case errors.Is(err, mcpauth.ErrTokenNotFound):
		return "", toolspkg.MCPAuthRequiredError("", resolved.Server.Name)
	case err != nil:
		return "", authorizationLookupError(err)
	}
	access := strings.TrimSpace(token.AccessToken)
	tokenType := strings.TrimSpace(token.TokenType)
	if access == "" || (tokenType != "" && !strings.EqualFold(tokenType, executorBearerValue)) {
		return "", authorizationLookupError(mcpauth.ErrTokenBindingInvalid)
	}
	resolved.authRevision = revision
	registerMCPRequestSecret(ctx, access)
	registerMCPRequestSecret(ctx, token.RefreshToken)
	return "Bearer " + access, nil
}

func canProbeWithoutStoredCredential(err error) bool {
	return !errors.Is(err, mcpauth.ErrTokenResolution) && !errors.Is(err, mcpauth.ErrTokenBindingInvalid) &&
		!errors.Is(err, mcpauth.ErrTokenRejected) && !errors.Is(err, mcpauth.ErrTokenExpired) &&
		!errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
}

func authorizationConfigError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return normalizeMCPError("", err)
	}
	return toolspkg.NewToolError(toolspkg.ErrorCodeUnavailable, "",
		"mcp: could not resolve OAuth configuration; check the configured credential references",
		toolspkg.ErrToolUnavailable, toolspkg.ReasonMCPAuthInvalid)
}

func authorizationLookupError(err error) error {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return normalizeMCPError("", err)
	case errors.Is(err, mcpauth.ErrTokenRejected):
		return rejectedBearerError("")
	case errors.Is(err, mcpauth.ErrTokenExpired):
		return unavailableAuthError(toolspkg.ReasonMCPAuthExpired)
	case errors.Is(err, mcpauth.ErrTokenBindingInvalid):
		return unavailableAuthError(toolspkg.ReasonMCPAuthInvalid)
	case errors.Is(err, mcpauth.ErrTokenResolution):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeUnavailable,
			"",
			"mcp: stored token could not be resolved; check the credential store",
			toolspkg.ErrToolUnavailable,
			toolspkg.ReasonMCPAuthInvalid,
		)
	default:
		return toolspkg.NewToolError(toolspkg.ErrorCodeUnavailable, "",
			"mcp: token store unavailable; check the credential store",
			toolspkg.ErrToolUnavailable, toolspkg.ReasonMCPAuthInvalid)
	}
}

func rejectedBearerError(id toolspkg.ToolID) error {
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeUnavailable,
		id,
		mcpauth.ErrTokenRejected.Error()+"; check auth status",
		mcpauth.ErrTokenRejected,
		toolspkg.ReasonMCPAuthRequired,
	)
}

func (e *CallExecutor) recordBearerRejection(ctx context.Context, resolved *ResolvedServer, err error) {
	if e.authGeneration == nil || !errors.Is(err, mcpauth.ErrTokenRejected) {
		return
	}
	if err := e.authGeneration.RejectIfCurrent(resolved.Target, resolved.authRevision); err != nil {
		slog.WarnContext(ctx, "mcp.auth.record_rejection_failed", "server", resolved.Target.ServerName)
	}
}

func unavailableAuthError(reason toolspkg.ReasonCode) error {
	message := "mcp authentication is unavailable"
	if reason == toolspkg.ReasonMCPAuthInvalid {
		message = "mcp: stored token does not match the server definition; sign in again"
	}
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeUnavailable,
		"",
		message,
		toolspkg.ErrToolUnavailable,
		reason,
	)
}

func redactedAuthStatus(status mcpauth.Status) toolspkg.MCPAuthStatus {
	var expiresAt *time.Time
	if status.ExpiresAt != nil {
		expiresAt = new(status.ExpiresAt.UTC())
	}
	return toolspkg.MCPAuthStatus{
		Owner: status.Owner, Scope: string(status.Scope), WorkspaceID: status.WorkspaceID,
		ServerName:         strings.TrimSpace(status.ServerName),
		Status:             strings.TrimSpace(string(status.Status)),
		AuthType:           strings.TrimSpace(status.AuthType),
		ClientID:           strings.TrimSpace(status.ClientID),
		Scopes:             trimStrings(status.Scopes),
		ExpiresAt:          expiresAt,
		Refreshable:        status.Refreshable,
		TokenPresent:       status.TokenPresent,
		Diagnostic:         strings.TrimSpace(status.Diagnostic),
		LastRefreshFailure: redactedRefreshFailure(status.LastRefreshFailure),
	}
}

func redactedRefreshFailure(failure *mcpauth.RefreshFailure) *toolspkg.MCPAuthRefreshFailure {
	if failure == nil {
		return nil
	}
	return &toolspkg.MCPAuthRefreshFailure{
		Class: failure.Class, HTTPStatus: failure.HTTPStatus, OAuthError: failure.OAuthError,
		GrantRejected: failure.GrantRejected, Attempts: failure.Attempts, OccurredAt: failure.OccurredAt.UTC(),
	}
}

func (e *CallExecutor) serverAuthConfig(
	ctx context.Context,
	resolved *ResolvedServer,
	resolve func(context.Context, string) (string, error),
) (mcpauth.ServerConfig, error) {
	server, secrets, err := resolved.Server.RenderInputs(
		func(ref string) (string, error) { return e.resolveSecretRef(ctx, ref) },
	)
	if err != nil {
		return mcpauth.ServerConfig{}, err
	}
	for _, secret := range secrets {
		registerMCPRequestSecret(ctx, secret)
	}
	server.Headers = resolved.Server.Headers
	cfg, err := mcpauth.ServerConfigFromMCP(ctx, resolved.Target, server, resolve)
	cfg.ConsentScope = resolved.ConsentScope
	if cfg.ConsentScope == (mcpauth.ConsentScope{}) {
		cfg.ConsentScope = mcpauth.ConsentScopeFromContext(ctx)
	}
	if err != nil {
		return mcpauth.ServerConfig{}, err
	}
	cfg.DefinitionDigest, err = compozyconfig.MCPDefinitionDigest(resolved.Server, e.digestKey)
	return cfg, err
}
