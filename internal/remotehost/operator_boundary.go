package remotehost

import (
	"net/http"
	"strings"
)

const claimHeaderName = "X-Compozy-Claim-Token"

// RejectClaimToken refuses the header or a declaration of it as a trailer.
func RejectClaimToken(req *http.Request) error {
	if _, declared := req.Trailer[claimHeaderName]; declared || len(req.Header.Values(claimHeaderName)) != 0 {
		return ErrClaimTokenNotRemote
	}
	return nil
}

// OperatorRouteRejection reserves controller, agent and preview routes before any SPA fallback.
func OperatorRouteRejection(path string, browser bool) error {
	switch {
	case path == "/c" || strings.HasPrefix(path, "/c/"):
		if browser {
			return &Failure{http.StatusForbidden, "remote_bridge_browser_denied",
				"Open the computer from its own address.", nil}
		}
		return &Failure{http.StatusForbidden, "remote_bridge_not_transitive",
			"A remote connection cannot use this computer to reach another computer.", nil}
	case strings.HasPrefix(path, "/api/account"), strings.HasPrefix(path, "/api/computers"),
		path == "/api/agent", strings.HasPrefix(path, "/api/agent/"), isFilePreviewRoute(path):
		return ErrRouteNotRemote
	default:
		return nil
	}
}

// isFilePreviewRoute matches preview reads and the two routes that mint a preview. A preview URL is a
// local capability without a device sign-in. The mint routes match by shape, because a raw file path
// can end in the same segments. The prefix mirrors contract.FilePreviewPathPrefix.
func isFilePreviewRoute(path string) bool {
	if strings.HasPrefix(path, "/api/file-previews/") {
		return true
	}
	rest, ok := strings.CutPrefix(path, "/api/workspaces/")
	if !ok {
		return false
	}
	parts := strings.Split(rest, "/")
	switch len(parts) {
	case 3:
		return parts[1] == "files" && parts[2] == "previews"
	case 5:
		return parts[1] == "worktrees" && parts[3] == "files" && parts[4] == "previews"
	default:
		return false
	}
}
