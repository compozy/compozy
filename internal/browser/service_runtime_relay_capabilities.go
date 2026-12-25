package browser

import (
	"context"
	"slices"
	"strings"
)

const (
	pageDialogsCapability        = "page_dialogs"
	dependentWindow              = "dependent_window"
	httpAuthCapability    string = "http_auth"
)

type desktopCapabilitiesKey struct{}

func WithDesktopCapabilities(ctx context.Context, header string) context.Context {
	return context.WithValue(ctx, desktopCapabilitiesKey{}, header)
}

// A missing header identifies an app with the original ticket contract until v0.10.0.
func desktopCapabilities(ctx context.Context) (advertised, negotiated []string) {
	header, present := ctx.Value(desktopCapabilitiesKey{}).(string)
	if !present {
		return nil, nil
	}
	advertised = []string{
		"input_activity",
		dependentWindow,
		"page_open",
		"gesture",
		"audio_state",
		"cookie-encryption",
		"input_lease",
		pageDialogsCapability,
		httpAuthCapability,
		"hook_workspaces",
		"page_position",
		certificateCapability,
		"cookie_checkpoint",
		"chrome_files",
		"dia_files",
	}
	for value := range strings.SplitSeq(header, ",") {
		name := strings.TrimSpace(value)
		if slices.Contains(advertised, name) && !slices.Contains(negotiated, name) {
			negotiated = append(negotiated, name)
		}
	}
	return advertised, negotiated
}

func DesktopUnavailable(cause string) *Error {
	message := "The desktop app does not host this page now. It returns when the app connects. " +
		"To continue without the app, open the URL without browser_profile. " +
		"That page does not have the same sign-ins."
	if cause == "background_unsupported" {
		message = "The desktop app shows this browser profile only in a window of the operator. " +
			"Open the URL without browser_profile, then sign in with browser_request_login if the site needs it."
	}
	return &Error{Code: ErrorCodeDesktopUnavailable, Message: message, Cause: cause}
}
