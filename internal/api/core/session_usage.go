package core

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	loggerpkg "github.com/compozy/compozy/internal/logger"
	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/session/contextusage"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

// SessionUsage returns the aggregated token-usage summary for one session.
//
// The summary is sourced from the daemon's authoritative per-session token-stats
// aggregate (populated by the observer as usage-bearing agent events are seen), so
// the web inspector Usage tab renders real data instead of a structurally empty
// metric surface. A session that never reported usage yields an empty summary
// (turn_count 0, absent token/cost fields) rather than a fabricated zero grid.
func (h *BaseHandlers) SessionUsage(c *gin.Context) {
	_, sessionID, info, ok := h.routeSessionInWorkspace(c)
	if !ok {
		return
	}
	if h.Observer == nil {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: observer is required"))
		return
	}
	stats, err := h.Observer.QueryTokenStats(
		c.Request.Context(),
		store.TokenStatsQuery{SessionID: sessionID},
	)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	usage := observe.AggregateSessionTokenUsage(stats)
	payload := contract.SessionUsagePayload{
		InputTokens:      usage.InputTokens,
		OutputTokens:     usage.OutputTokens,
		CacheReadTokens:  usage.CacheReadTokens,
		CacheWriteTokens: usage.CacheWriteTokens,
		TotalTokens:      usage.TotalTokens,
		TotalCost:        usage.TotalCost,
		CostCurrency:     usage.CostCurrency,
		CostStatus: contract.CostStatus(
			usage.CostStatus,
		),
		CostSource: contract.CostSource(usage.CostSource),
		TurnCount:  usage.TurnCount,
	}
	input, err := h.sessionContextInput(c.Request.Context(), sessionID, info)
	if err != nil {
		h.sessionStreamLogger().Log(
			c.Request.Context(), loggerpkg.ErrorLevel(err, slog.LevelWarn),
			"api: session context unavailable", "session_id", sessionID, "error", err,
		)
	}
	payload.Context = contextUsagePayload(contextusage.Derive(input))
	if err == nil {
		payload.WorkTime = &contract.SessionWorkTimePayload{
			ActiveDurationMS:    input.WorkTime.ActiveDurationMS,
			TurnCount:           input.WorkTime.TurnCount,
			LastCompletedTurnID: input.WorkTime.LastCompletedTurnID,
		}
	}
	c.JSON(http.StatusOK, contract.SessionUsageResponse{Usage: payload})
}
