package core

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/observe/attention"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

type attentionNotificationObserver interface {
	attention.Store
	attention.AutomationFailureReader
	TaskAttentionItems(context.Context, observe.OverviewQuery) ([]observe.OverviewAttentionItem, error)
}

const attentionNotificationItemCap = 100
const attentionBellPopulation = "bell"

// AttentionNotifications lists unread occurrences across all workspaces and source profiles.
func (h *BaseHandlers) AttentionNotifications(c *gin.Context) {
	if !h.requireOperatorSurface(c, "notification inbox") {
		return
	}
	observer, scope, overviewQuery, ok := h.attentionNotificationScope(c, attentionBellPopulation)
	if !ok {
		return
	}
	items, err := h.bellNotificationItems(c, observer, scope, overviewQuery.Actor)
	if err != nil {
		h.respondError(c, http.StatusServiceUnavailable, err)
		return
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	snapshot, unread, err := observer.CaptureAttentionSnapshot(c.Request.Context(), scope, ids)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	visible := make(map[string]bool, len(unread))
	for _, id := range unread {
		visible[id] = true
	}
	var receipted []string
	items = slices.DeleteFunc(items, func(item contract.AttentionNotificationPayload) bool {
		if !visible[item.ID] && item.Kind == "layout-upgrade" {
			receipted = append(receipted, item.ID)
		}
		return !visible[item.ID]
	})
	h.repairLayoutUpgradeSources(c.Request.Context(), receipted)
	slices.SortFunc(items, func(a, b contract.AttentionNotificationPayload) int {
		if order := b.OccurredAt.Compare(a.OccurredAt); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
	response := contract.AttentionNotificationsResponse{Snapshot: snapshot, Total: len(items)}
	for _, item := range items {
		if item.Finished {
			response.Finished++
		} else {
			response.NeedsYou++
		}
	}
	response.Items = items[:min(len(items), attentionNotificationItemCap)]
	h.applyAutomationFailureTitles(c.Request.Context(), response.Items)
	c.JSON(http.StatusOK, response)
}

// AcknowledgeAttentionNotifications acknowledges exactly the frozen bell or Home population.
func (h *BaseHandlers) AcknowledgeAttentionNotifications(c *gin.Context) {
	if !h.requireOperatorSurface(c, "notification acknowledgement") {
		return
	}
	population := c.Query("surface")
	if population == "" {
		population = attentionBellPopulation
	}
	if population != attentionBellPopulation && population != "home" {
		h.respondError(c, http.StatusBadRequest, errors.New("api: notification surface must be bell or home"))
		return
	}
	observer, scope, _, ok := h.attentionNotificationScope(c, population)
	if !ok {
		return
	}
	var request contract.AcknowledgeAttentionRequest
	if err := decodeStrictJSONBody(c, &request); err != nil || request.Snapshot == "" {
		h.respondError(c, http.StatusBadRequest, errors.New("api: valid notification snapshot is required"))
		return
	}
	// The receipts are the commit point: every member of the frozen population is acknowledged in
	// one statement or none is. Conversion sources live in the window-manager store, outside that
	// transaction, so they follow the receipts and are idempotent: a failed source leaves this bell
	// fully read, and the next bell read (or a retry with the same snapshot) finishes it. Writing
	// sources first let a partial failure clear some conversions for every bell while the rest
	// stayed unread.
	var ids []string
	var err error
	if population == attentionBellPopulation {
		ids, err = observer.AttentionSnapshotOccurrences(c.Request.Context(), scope, request.Snapshot, request.ID)
	}
	if err == nil {
		err = observer.AcknowledgeAttentionSnapshot(c.Request.Context(), scope, request.Snapshot, request.ID)
	}
	if err == nil && population == attentionBellPopulation {
		err = h.acknowledgeMigrationNotifications(c.Request.Context(), ids)
	}
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, attention.ErrSnapshotUnavailable) {
			status = http.StatusConflict
		}
		h.respondError(c, status, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *BaseHandlers) attentionNotificationScope(
	c *gin.Context, population string,
) (attentionNotificationObserver, attention.Scope, observe.OverviewQuery, bool) {
	observer, ok := h.Observer.(attentionNotificationObserver)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: notification inbox is unavailable"))
		return nil, attention.Scope{}, observe.OverviewQuery{}, false
	}
	query, ok := h.attentionOverviewQuery(c)
	if !ok {
		return nil, attention.Scope{}, observe.OverviewQuery{}, false
	}
	scope := observe.OverviewAttentionScope(query)
	if population == attentionBellPopulation {
		scope.Population = attentionBellPopulation
	}
	return observer, scope, query, true
}

func (h *BaseHandlers) attentionOverviewQuery(c *gin.Context) (observe.OverviewQuery, bool) {
	actor, err := h.taskActorContext(c, taskActionOverview)
	if err != nil {
		h.respondError(c, StatusForTaskError(err), err)
		return observe.OverviewQuery{}, false
	}
	readScope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return observe.OverviewQuery{}, false
	}
	query := observe.OverviewQuery{ReadScope: readScope, Actor: actor.Actor}
	query.AcknowledgementProfileID = readScope.ProfileID
	if readScope.AllProfiles {
		query.AcknowledgementProfileID = store.DefaultProfileID
	}
	if name := c.Query("receipt_profile"); name != "" {
		if !h.requireOperatorSurface(c, "notification receipt profile") {
			return observe.OverviewQuery{}, false
		}
		if h.Profiles == nil {
			if name != profileDefaultName {
				h.respondError(c, http.StatusServiceUnavailable, errors.New("api: profile service is unavailable"))
				return observe.OverviewQuery{}, false
			}
			query.AcknowledgementProfileID = store.DefaultProfileID
		} else {
			resolved, err := h.profileService().Resolve(c.Request.Context(), profilepkg.ResolveInput{
				Flag: name, Lens: profilepkg.Lens{Kind: profilepkg.SelectionLensGlobal},
			})
			if err != nil {
				h.respondProfileReadScopeError(c, err)
				return observe.OverviewQuery{}, false
			}
			query.AcknowledgementProfileID = resolved.Profile.ID
		}
	}
	if !h.resolveOverviewWorkspace(c, &query) {
		return observe.OverviewQuery{}, false
	}
	return query, true
}
