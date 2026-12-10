package contract

import "github.com/compozy/compozy/internal/sessionpanel"

type SessionPanelErrorResponse struct {
	Error sessionpanel.PanelError `json:"error"`
}
