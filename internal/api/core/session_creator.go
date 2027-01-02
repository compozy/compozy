package core

import (
	"context"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/uilocale"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

// ApplyCreators associates visible rows by ID because the catalog can omit internal sessions.
func (v SessionMessageViewer) ApplyCreators(
	ctx context.Context,
	infos []*session.Info,
	rows []contract.SessionPayload,
) {
	v.access = make(map[workspaceaccess.TargetRef]bool)
	records := make(map[string]store.SessionStartedBy)
	for _, info := range infos {
		if info != nil && info.StartedBy.Kind != "" {
			records[info.ID] = info.StartedBy
		}
	}
	for i := range rows {
		rows[i].StartedBy = v.StartedBy(ctx, records[rows[i].ID])
	}
}

// sessionPayloadForCaller builds one session payload with the creator that the caller can read.
func (h *BaseHandlers) sessionPayloadForCaller(
	c *gin.Context,
	info *session.Info,
	includeHealth bool,
) (contract.SessionPayload, error) {
	ctx := c.Request.Context()
	payload, err := h.sessionPayloadWithOptionalHealth(ctx, info, includeHealth)
	if err != nil {
		return contract.SessionPayload{}, err
	}
	payload.Placement = sessionPlacement(uilocale.FromRequest(c.Request), info.ComputerPlacement)
	payload.StartedBy = h.creatorViewer(c).StartedBy(ctx, info.StartedBy)
	return payload, nil
}

func (h *BaseHandlers) creatorViewer(c *gin.Context) SessionMessageViewer {
	ctx := c.Request.Context()
	origin := requestOperatorOrigin(c)
	actor := workspaceaccess.ActorRef{Kind: origin.Kind, Operator: origin.Kind == workspaceaccess.ActorHuman}
	if credentials := agentCallerCredentialsFromRequest(c); hasAgentCallerIdentityCredentials(credentials) {
		actor = workspaceaccess.ActorRef{}
		if caller, err := h.resolveAgentCaller(ctx, credentials, "session catalog"); err == nil {
			actor = workspaceaccess.ActorRef{
				Kind:        workspaceaccess.ActorAgentSession,
				SessionID:   caller.Session.ID,
				WorkspaceID: caller.Session.WorkspaceID,
				ProfileID:   caller.Session.ProfileID,
				AgentName:   caller.Session.AgentName,
			}
		}
	}
	return SessionMessageViewer{Actor: actor, Policy: h.WorkspaceAccess}
}

// AgentSessionCreator applies the catalog rules to the current agent's own session.
func AgentSessionCreator(
	ctx context.Context,
	info *session.Info,
	policy workspaceaccess.Policy,
) *contract.SessionStartedBy {
	viewer := SessionMessageViewer{
		Actor: workspaceaccess.ActorRef{Kind: workspaceaccess.ActorAgentSession, SessionID: info.ID,
			WorkspaceID: info.WorkspaceID, ProfileID: info.ProfileID, AgentName: info.AgentName},
		Policy: policy,
	}
	return viewer.StartedBy(ctx, info.StartedBy)
}
