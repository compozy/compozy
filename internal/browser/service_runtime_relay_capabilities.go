package browser

import (
	"context"
	"slices"
	"strings"
)

const dependentWindow = "dependent_window"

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
		"background_guest",
		"input_activity",
		dependentWindow,
		"page_open",
		"gesture",
		"audio_state",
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
		"To continue without the app, open the URL with another browser_profile. " +
		"That profile does not have the same sign-ins."
	switch cause {
	case "app_minimized":
		message = "Restore the app window, then try again."
	case "app_outdated":
		message = "Update the desktop app, then try again."
	}
	return &Error{Code: ErrorCodeDesktopUnavailable, Message: message, Cause: cause}
}
