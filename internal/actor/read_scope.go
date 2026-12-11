package actor

import (
	"errors"
	"fmt"
	"strings"
)

// ErrReadScopeInvalid reports an implicit or contradictory profile read boundary.
var ErrReadScopeInvalid = errors.New("actor: read scope is invalid")

// ReadScope selects exactly one profile or the explicit labeled aggregate.
type ReadScope struct {
	ProfileID   string
	AllProfiles bool
}

// Validate rejects every implicit or contradictory read boundary.
func (s ReadScope) Validate() error {
	profileID := strings.TrimSpace(s.ProfileID)
	if s.AllProfiles && profileID != "" {
		return fmt.Errorf("%w: aggregate read forbids profile id", ErrReadScopeInvalid)
	}
	if !s.AllProfiles && profileID == "" {
		return fmt.Errorf("%w: scoped read requires profile id", ErrReadScopeInvalid)
	}
	return nil
}

// Matches reports whether an owner belongs to this validated read boundary.
func (s ReadScope) Matches(profileID string) bool {
	return s.AllProfiles || strings.TrimSpace(profileID) == strings.TrimSpace(s.ProfileID)
}
