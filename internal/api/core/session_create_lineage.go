package core

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

// validateCreateSessionLineageKind accepts only the kinds a plain create may record;
// continue and fork are written by the derive path alone.
func validateCreateSessionLineageKind(transport string, req contract.CreateSessionRequest) error {
	kind := store.LineageKind(strings.TrimSpace(req.LineageKind))
	if kind == store.LineageKindRoot {
		return nil
	}
	if kind != store.LineageKindProvenance && kind != store.LineageKindRecovery {
		return prefixedError(transport, fmt.Sprintf(
			"lineage_kind must be %q or %q, got %q",
			store.LineageKindProvenance,
			store.LineageKindRecovery,
			kind,
		))
	}
	if strings.TrimSpace(req.ParentSessionID) == "" {
		return prefixedError(transport, "lineage_kind requires parent_session_id")
	}
	return nil
}

// createSessionLineageKind maps an accepted create request kind to the store kind;
// provenance is the default relation for a parented create.
func createSessionLineageKind(value string) store.LineageKind {
	if kind := store.LineageKind(strings.TrimSpace(value)); kind != store.LineageKindRoot {
		return kind
	}
	return store.LineageKindProvenance
}

// createSessionParent is the provenance parent of one create request.
type createSessionParent struct {
	sessionID string
	// inferred marks a parent that comes from the agent identity of the caller and not from the request.
	inferred bool
}

// resolveCreateSessionParent picks the provenance parent for one create request:
// an explicit parent wins; otherwise a validated agent caller links its own session.
func (h *BaseHandlers) resolveCreateSessionParent(
	c *gin.Context,
	req contract.CreateSessionRequest,
) (createSessionParent, error) {
	if explicit := strings.TrimSpace(req.ParentSessionID); explicit != "" {
		return createSessionParent{sessionID: explicit}, nil
	}
	credentials := agentCallerCredentialsFromRequest(c)
	if !hasAgentCallerIdentityCredentials(credentials) {
		return createSessionParent{}, nil
	}
	caller, err := h.resolveAgentCaller(c.Request.Context(), credentials, agentActionSessionCreate)
	if err != nil {
		return createSessionParent{}, fmt.Errorf("api: resolve create session caller identity: %w", err)
	}
	return createSessionParent{sessionID: caller.Session.ID, inferred: true}, nil
}

// linkCreateSessionParent records the parent in the create options. An explicit parent must be readable in
// the mutation profile. The session manager decides about an inferred parent, because only the manager
// knows the final workspace, and it drops a parent that the session cannot link to.
func (h *BaseHandlers) linkCreateSessionParent(
	c *gin.Context,
	opts *session.CreateOpts,
	parent createSessionParent,
	mutationScope profilepkg.ReadScope,
	lineageKind string,
) bool {
	if parent.sessionID == "" {
		return true
	}
	if !parent.inferred {
		info, err := h.Sessions.Status(c.Request.Context(), parent.sessionID)
		if err != nil {
			h.respondError(c, StatusForSessionError(err), err)
			return false
		}
		if !h.requireSessionInProfile(c, info, mutationScope) {
			return false
		}
	}
	opts.Lineage = &store.SessionLineage{
		ParentSessionID: parent.sessionID,
		Kind:            createSessionLineageKind(lineageKind),
	}
	opts.ParentInferred = parent.inferred
	return true
}
