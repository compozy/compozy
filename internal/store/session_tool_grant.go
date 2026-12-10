package store

import (
	"context"
	"errors"
	"time"
)

var ErrSessionToolGrantNotFound = errors.New("session tool grant not found")

type SessionToolGrant struct {
	ID        string     `json:"id"`
	Publisher string     `json:"publisher"`
	Pattern   string     `json:"pattern"`
	Source    string     `json:"source"`
	CreatedAt time.Time  `json:"created_at"`
	RevokedAt *time.Time `json:"revoked_at"`
}

type SessionToolGrantRevocation struct {
	ID        string    `json:"id"`
	RevokedAt time.Time `json:"revoked_at"`
	Publisher string    `json:"-"`
	Pattern   string    `json:"-"`
}

type SessionToolGrantResult struct {
	Applied bool   `json:"applied"`
	GrantID string `json:"grant_id,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

type PromptToolGrantPlan struct {
	Grants            []SessionToolGrant
	RestrictedCommand string
}

type ChildToolGrant struct {
	Grant                   SessionToolGrant
	ReceiptID               string
	AppliedAnnotationIntent string
	Applied                 bool
}

type SessionToolGrantStore interface {
	ListSessionToolGrants(context.Context, string, bool) ([]SessionToolGrant, error)
	RevokeSessionToolGrant(context.Context, string, string) (SessionToolGrantRevocation, error)
}
