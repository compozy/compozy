package contract

import "time"

// SuspiciousContentItem contains the stored preview only for an operator.
type SuspiciousContentItem struct {
	ID              string     `json:"id"`
	InstanceID      string     `json:"instance_id"`
	SessionID       string     `json:"session_id,omitempty"`
	TurnID          string     `json:"turn_id,omitempty"`
	Source          string     `json:"source"`
	SourceRef       string     `json:"source_ref,omitempty"`
	Rule            string     `json:"rule"`
	ContentRedacted string     `json:"content_redacted,omitempty"`
	ContentDigest   string     `json:"content_digest,omitempty"`
	State           string     `json:"state"`
	CreatedAt       time.Time  `json:"created_at"`
	ClearedAt       *time.Time `json:"cleared_at,omitempty"`
}

type SuspiciousContentListResponse struct {
	Items []SuspiciousContentItem `json:"items"`
}

type SuspiciousContentReleaseRequest struct {
	Decision string `json:"decision"`
}

type SuspiciousContentReleaseResponse struct {
	Item SuspiciousContentItem `json:"item"`
}
