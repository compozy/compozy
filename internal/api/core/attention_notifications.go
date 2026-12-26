package core

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strconv"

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
}

const (
	attentionNotificationItemCap = 100
	attentionBellPopulation      = "bell"
)

// AttentionNotifications lists unread occurrences across all workspaces and source profiles.
func (h *BaseHandlers) AttentionNotifications(c *gin.Context) {
	if !h.requireOperatorSurface(c, "notification inbox") {
		return
	}
	observer, scope, ok := h.attentionNotificationScope(c, attentionBellPopulation)
	if !ok {
		return
	}
	page := 1
	var groups automationFailureGroups
	if raw, requested := c.GetQuery("bell_page"); requested {
		number, err := strconv.Atoi(raw)
		if err != nil || number < 1 {
			h.respondError(c, http.StatusBadRequest, errors.New("api: bell_page must be a positive integer"))
			return
		}
		page = number
		groups = make(automationFailureGroups)
	}
	items, safetyItems, err := h.bellNotificationItems(c, observer, scope, groups)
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
	// Safety-hook retirement notices stay outside snapshot receipts so Clear all skips them.
	items = append(items, safetyItems...)
	slices.SortFunc(items, func(a, b contract.AttentionNotificationPayload) int {
		if order := b.OccurredAt.Compare(a.OccurredAt); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
	if groups != nil {
		items = groups.collapse(items)
	}
	response := contract.AttentionNotificationsResponse{Snapshot: snapshot, Total: len(items)}
	for _, item := range items {
		if item.Finished {
			response.Finished++
		} else {
			response.NeedsYou++
		}
	}
	start := len(items)
	if page-1 <= len(items)/attentionNotificationItemCap {
		start = (page - 1) * attentionNotificationItemCap
	}
	response.Items = items[start:min(len(items), start+attentionNotificationItemCap)]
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
	observer, scope, ok := h.attentionNotificationScope(c, population)
	if !ok {
		return
	}
	var request contract.AcknowledgeAttentionRequest
	if err := decodeStrictJSONBody(c, &request); err != nil || request.Snapshot == "" {
		h.respondError(c, http.StatusBadRequest, errors.New("api: valid notification snapshot is required"))
		return
	}
	if population == attentionBellPopulation && request.ID != "" {
		if handled, err := h.acknowledgeSafetyHookNotification(
			c.Request.Context(), observer, scope, request.Snapshot, request.ID,
		); handled {
			if err != nil {
				h.respondAttentionAckError(c, err)
				return
			}
			c.Status(http.StatusNoContent)
			return
		}
	}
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
		h.respondAttentionAckError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *BaseHandlers) respondAttentionAckError(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	if errors.Is(err, attention.ErrSnapshotUnavailable) {
		status = http.StatusConflict
	}
	h.respondError(c, status, err)
}

func (h *BaseHandlers) attentionNotificationScope(
	c *gin.Context, population string,
) (attentionNotificationObserver, attention.Scope, bool) {
	observer, ok := h.Observer.(attentionNotificationObserver)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: notification inbox is unavailable"))
		return nil, attention.Scope{}, false
	}
	query, ok := h.attentionOverviewQuery(c)
	if !ok {
		return nil, attention.Scope{}, false
	}
	scope := observe.OverviewAttentionScope(query)
	if population == attentionBellPopulation {
		scope.Population = attentionBellPopulation
	}
	return observer, scope, true
}

func (h *BaseHandlers) attentionOverviewQuery(c *gin.Context) (observe.OverviewQuery, bool) {
	actor, err := h.actorContext(c, actionOverview)
	if err != nil {
		h.respondError(c, StatusForActorError(err), err)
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
