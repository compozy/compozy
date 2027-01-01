package nativeapps

import "net/http"

const (
	Unavailable = "native_apps_unavailable"
	NotAllowed  = "native_app_not_allowed"
	Stale       = "stale_target"
	Active      = "operator_active"
)

type Error struct {
	Code                   string    `json:"code"`
	Message                string    `json:"message"`
	Reason                 string    `json:"reason,omitempty"`
	Retryable              bool      `json:"retryable"`
	EffectMayHaveCommitted bool      `json:"effect_may_have_committed"`
	Details                *Progress `json:"details,omitempty"`
}

type Progress struct {
	CharactersSent int `json:"characters_sent"`
}

func (e *Error) Error() string { return e.Code }
func (e *Error) HTTPStatus() int {
	switch e.Code {
	case NotAllowed:
		return http.StatusForbidden
	case Unavailable:
		return http.StatusServiceUnavailable
	default:
		return http.StatusConflict
	}
}
func Disabled(reason string) *Error {
	return &Error{
		Code:    Unavailable,
		Reason:  reason,
		Message: "Desktop apps are unavailable. Check the desktop app status.",
	}
}
func Denied() *Error {
	return &Error{Code: NotAllowed, Message: "The operator must permit this app for this agent."}
}
func stale() *Error {
	return &Error{Code: Stale, Message: "The window changed. Read the window again."}
}
func interrupted(sent int, uncertain bool) *Error {
	committed := sent > 0 || uncertain
	return &Error{
		Code:                   Active,
		Message:                "The person is using the computer. Read the window again before the next action.",
		Retryable:              !committed,
		EffectMayHaveCommitted: committed,
		Details:                &Progress{CharactersSent: sent},
	}
}
func unknown() *Error {
	return &Error{
		Code:                   Unavailable,
		Reason:                 stateDriverStopped,
		Message:                "The result is unknown. Do not repeat the action.",
		EffectMayHaveCommitted: true,
	}
}
