package browser

import "time"

type ServerWait struct {
	Address string    `json:"address"`
	Since   time.Time `json:"since"`
}

type CertificateDetails struct {
	Subject     string    `json:"subject"`
	Issuer      string    `json:"issuer"`
	ExpiresAt   time.Time `json:"expires_at"`
	Fingerprint string    `json:"fingerprint"`
	Trustable   bool      `json:"trustable"`
	ChallengeID string    `json:"challenge_id,omitempty"`
}

type TrustCertificateRequest struct {
	ChallengeID string `json:"challenge_id"`
}

type TrustedCertificate struct {
	TabID       string `json:"tab_id"`
	Origin      string `json:"origin"`
	Fingerprint string `json:"fingerprint"`
	ErrorCode   string `json:"error_code"`
}
