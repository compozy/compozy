package contract

import "github.com/compozy/compozy/internal/store"

type SessionToolGrantListResponse struct {
	Grants []store.SessionToolGrant `json:"grants"`
}

const SessionToolGrantNotFoundCode = "grant_not_found"
