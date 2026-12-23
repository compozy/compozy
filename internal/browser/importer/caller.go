package importer

import (
	"strings"

	"github.com/compozy/compozy/internal/browser"
)

// CallerKind is the authenticated identity class of a request. It never comes from request JSON.
type CallerKind string

const (
	CallerOperator CallerKind = "operator"
	CallerAgent    CallerKind = "agent"
	// CallerApp is an extension or an app token.
	CallerApp    CallerKind = "app"
	CallerRemote CallerKind = "remote"
)

// Caller is one row of the permission table of the feature.
type Caller struct {
	Kind      CallerKind
	ProfileID string
	// AppWindow is true for a registered window client with its token.
	AppWindow bool
	// ID identifies the window or the operator for the sign-in request that an import answers.
	ID string
}

// permission is a column group of the permission table.
type permission int

const (
	readState permission = iota
	readDetails
	manage
	appWindow
)

// authorize reports the first refusal. The identity decides before any state of the import does.
func (c Caller) authorize(need permission) error {
	switch c.Kind {
	case CallerRemote:
		return failure(
			browser.ErrorCodeLoginImportLocalOnly,
			"Logins are available only on the Mac that runs CompozyOS.",
		)
	case CallerAgent:
		if need != readState {
			return failure(browser.ErrorCodeOperatorOnly, "Only the operator can manage the imported logins.")
		}
	case CallerOperator:
		if need == appWindow && !c.AppWindow {
			return failure(browser.ErrorCodeLoginImportNeedsApp, "Do this in the Browser app or in Settings.")
		}
	default:
		return failure(browser.ErrorCodeOperatorOnly, "Only the operator can manage the imported logins.")
	}
	if strings.TrimSpace(c.ProfileID) == "" {
		return failure(browser.ErrorCodePermissionDenied, "The CompozyOS profile is unavailable.")
	}
	return nil
}

func failure(code browser.ErrorCode, message string) error {
	return &browser.Error{Code: code, Message: message}
}
