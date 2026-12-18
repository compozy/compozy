package remotehost

import (
	"context"
	"net/http"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
)

// BindBrowserViewer runs after the browser ticket is claimed. Use the ticket's
// mode for this check and for the viewer's input gate.
func BindBrowserViewer(
	ctx context.Context,
	mode string,
	requested, limits config.BrowserRemoteConfig,
	closeStream func(int, string),
) (config.BrowserRemoteConfig, error) {
	principal, remote := PrincipalFromContext(ctx)
	if !remote {
		return requested, nil
	}
	if !limits.Enabled {
		return config.BrowserRemoteConfig{}, &Failure{
			Status:  http.StatusForbidden,
			Code:    "browser_remote_disabled",
			Message: "Remote browser streaming is disabled.",
		}
	}
	var scope remoteproto.Scope
	switch mode {
	case "read":
		scope = remoteproto.ScopeBrowserR
	case "operate":
		scope = remoteproto.ScopeBrowserW
	default:
		return config.BrowserRemoteConfig{}, errBrowserTicketInvalid
	}
	if err := CheckScope(principal, scope); err != nil {
		return config.BrowserRemoteConfig{}, err
	}
	if closeStream == nil {
		return config.BrowserRemoteConfig{}, errInvalidBrowserRequest
	}
	OnStreamClose(ctx, closeStream)
	if err := ctx.Err(); err != nil {
		return config.BrowserRemoteConfig{}, err
	}
	return config.BrowserRemoteConfig{Enabled: true,
		MaxFPS:     browserCap(requested.MaxFPS, limits.MaxFPS),
		MaxWidth:   browserCap(requested.MaxWidth, limits.MaxWidth),
		MaxQuality: browserCap(requested.MaxQuality, limits.MaxQuality)}, nil
}

func browserCap(request, limit int) int {
	if request <= 0 {
		return limit
	}
	return min(request, limit)
}
