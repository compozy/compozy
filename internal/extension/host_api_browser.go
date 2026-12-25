package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/compozy/compozy/internal/browser"
)

const browserProfilesList = "profiles/list"

type HostAPIBrowser interface {
	Execute(context.Context, browser.Actor, string, string, []byte) (any, error)
}

func WithHostAPIBrowser(get func() HostAPIBrowser) HostAPIOption {
	return func(h *HostAPIHandler) { h.browser = get }
}

func registerBrowserMethods(h *HostAPIHandler, handlers map[string]hostAPIMethodFunc) {
	for _, op := range []string{
		"open", "list", "get", "close", "reopen", "navigate", "snapshot", "save_screenshot", "act",
		"wait", "logs", browserProfilesList, "request_login", "journal/list", "journal/export",
	} {
		handlers["browser/"+op] = func(ctx context.Context, raw json.RawMessage) (any, error) {
			if h.browser == nil || h.browser() == nil {
				return nil, unavailableRPCError(errors.New("browser service is disabled"))
			}
			ws, tab, body, err := browser.SplitInput(raw)
			if err != nil {
				return nil, invalidParamsRPCError(err)
			}
			if op == browserProfilesList {
				if ws != "" {
					slog.WarnContext(ctx, "Omit workspace_id from browser/profiles/list before v0.8.15.")
				}
				ws = ""
			} else if ws != "@user" {
				ws, err = h.resolveRequiredWorkspaceID(ctx, ws)
				if err != nil {
					return nil, err
				}
			}
			a := browser.Actor{
				Kind:        browser.ActorExtension,
				ID:          hostAPIExtensionNameFromContext(ctx),
				WorkspaceID: ws,
				ProfileID:   hostAPIProfileID(ctx),
			}
			action := op
			switch op {
			case browserProfilesList:
				action = "profiles"
			case "request_login":
				action = "request-login"
			case "journal/list":
				action = "journal-list"
			case "journal/export":
				action = "journal-export"
			}
			return h.browser().Execute(ctx, a, action, tab, body)
		}
	}
}
