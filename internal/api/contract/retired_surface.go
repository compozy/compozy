package contract

// RetiredSurfaceErrorPayload is returned with HTTP 410 Gone for retired Task API routes.
type RetiredSurfaceErrorPayload struct {
	Code        string `json:"code"`
	Message     string `json:"message"`
	Replacement string `json:"replacement"`
}
