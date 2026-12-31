package core

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

// SessionBatchSeenManager reads the complete population before any mark changes its order.
type SessionBatchSeenManager interface {
	SessionAttentionSeenManager
	AttentionTargets(context.Context, string, string, string, []string) ([]store.AttentionTarget, error)
}

type sessionOccurrenceManager interface {
	MarkAttentionSeenWithOptions(context.Context, string, session.AttentionSeenOptions) (*session.Info, error)
}

// MarkSessionOccurrence applies the same occurrence fence for the single and batch routes.
func MarkSessionOccurrence(
	ctx context.Context,
	manager SessionAttentionSeenManager,
	instances *AgentInstanceAPI,
	id string,
	opts session.AttentionSeenOptions,
) (*session.Info, error) {
	return markSessionOccurrenceAt(ctx, manager, instances, id, opts, instanceSeenCutoff(instances))
}

func instanceSeenCutoff(instances *AgentInstanceAPI) time.Time {
	if instances != nil && instances.Clock != nil {
		return instances.Clock().UTC()
	}
	return time.Now().UTC()
}

func markSessionOccurrenceAt(ctx context.Context, manager SessionAttentionSeenManager, instances *AgentInstanceAPI,
	id string, opts session.AttentionSeenOptions, cutoff time.Time) (*session.Info, error) {
	var main *store.SessionInstanceSignal
	if instances != nil && instances.Store != nil {
		opts.CheckMain = func(info *session.Info) error {
			var err error
			main, err = mainAttentionSignal(ctx, instances, info, cutoff, opts.AcknowledgeBlockers)
			return err
		}
	}
	var info *session.Info
	var err error
	if extended, ok := manager.(sessionOccurrenceManager); ok {
		info, err = extended.MarkAttentionSeenWithOptions(ctx, id, opts)
	} else if !opts.AcknowledgeBlockers && !opts.DryRun && opts.Expected == nil {
		info, err = manager.MarkAttentionSeen(ctx, id)
		if err == nil && info != nil && info.InstanceID != "" && opts.CheckMain != nil {
			err = opts.CheckMain(info)
		}
	} else {
		return nil, session.ErrAttentionSeenUnavailable
	}
	if err != nil || main == nil {
		return info, err
	}
	if !opts.DryRun {
		if _, err := instances.markSeen(ctx, main.InstanceID, cutoff, true); err != nil {
			return nil, err
		}
	}
	if opts.Result != nil {
		opts.Result.Marked = true
		opts.Result.Acknowledged = opts.Result.Acknowledged || main.InteractionKind != ""
	}
	return info, nil
}

func mainAttentionSignal(
	ctx context.Context,
	instances *AgentInstanceAPI,
	info *session.Info,
	cutoff time.Time,
	acknowledge bool,
) (*store.SessionInstanceSignal, error) {
	projections, err := instances.readCatalog(ctx, []string{info.InstanceID}, false)
	if err != nil {
		return nil, err
	}
	for _, row := range projections {
		if row.MainID != info.ID || row.Signal.InstanceID != info.InstanceID ||
			row.Signal.ProfileID != info.ProfileID ||
			row.Signal.WorkspaceID != info.WorkspaceID ||
			row.Signal.AgentName != info.AgentName ||
			row.Signal.Column != store.SessionBoardNeedsYou {
			continue
		}
		if row.Signal.ReportAt != nil && row.Signal.ReportAt.After(cutoff) {
			return nil, session.ErrAttentionChanged
		}
		if !acknowledge {
			blocker := session.AttentionBlockerForInfo(&session.Info{CatalogInstance: &row.Signal})
			if blocker != session.AttentionBlockerNone {
				return nil, &session.AttentionRequiresActionError{SessionID: info.ID, Blocker: blocker}
			}
		}
		return &row.Signal, nil
	}
	return nil, nil
}

// ValidateMarkSeenScope normalizes selectors before authorization and execution.
func ValidateMarkSeenScope(req *contract.SessionMarkSeenBatchRequest) error {
	req.WorkspaceID = strings.TrimSpace(req.WorkspaceID)
	req.RootSessionID = strings.TrimSpace(req.RootSessionID)
	scopes := 0
	for _, set := range []bool{req.SessionIDs != nil, req.RootSessionID != "", req.WorkspaceID != "", req.AllWorkspaces} {
		if set {
			scopes++
		}
	}
	if scopes != 1 {
		return errors.New("select exactly one session scope")
	}
	if req.SessionIDs != nil && (len(req.SessionIDs) == 0 || len(req.SessionIDs) > 500) {
		return errors.New("select 1 to 500 sessions")
	}
	for i, id := range req.SessionIDs {
		req.SessionIDs[i] = strings.TrimSpace(id)
		if req.SessionIDs[i] == "" {
			return errors.New("session IDs cannot be empty")
		}
	}
	return nil
}

// MarkSessionsSeen handles operator batch marks over HTTP and UDS.
func (h *BaseHandlers) MarkSessionsSeen(c *gin.Context) {
	if !h.requireOperatorSurface(c, "mark sessions seen") {
		return
	}
	manager, ok := h.Sessions.(SessionBatchSeenManager)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, session.ErrAttentionSeenUnavailable)
		return
	}
	scope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	var req contract.SessionMarkSeenBatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondArchiveStoppedInvalid(c, err)
		return
	}
	if err := ValidateMarkSeenScope(&req); err != nil {
		respondArchiveStoppedInvalid(c, err)
		return
	}
	ctx, cancel := sessionChangeContext(c)
	defer cancel()
	if req.WorkspaceID != "" {
		id, status, err := h.archiveStoppedWorkspaceID(ctx, req.WorkspaceID)
		if err != nil {
			h.respondArchiveStoppedWorkspaceError(c, status, err)
			return
		}
		req.WorkspaceID = id
	}
	result, err := MarkSessionBatch(ctx, manager, h.AgentInstances, scope.ProfileID, req)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// MarkSessionBatch captures the selected population and reports each independent outcome.
func MarkSessionBatch(
	ctx context.Context,
	manager SessionBatchSeenManager,
	instances *AgentInstanceAPI,
	profile string,
	req contract.SessionMarkSeenBatchRequest,
) (contract.SessionMarkSeenBatchResponse, error) {
	report := contract.SessionMarkSeenBatchResponse{
		DryRun:     req.DryRun,
		SkipCounts: map[string]int{},
		Failures:   []contract.SessionMarkSeenFailure{},
	}
	if err := ValidateMarkSeenScope(&req); err != nil {
		return report, err
	}
	cutoff := instanceSeenCutoff(instances)
	rows, err := manager.AttentionTargets(ctx, profile, req.WorkspaceID, req.RootSessionID, req.SessionIDs)
	if err != nil {
		return report, err
	}
	report.Matched = len(rows)
	for i := range rows {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		row := &rows[i]
		var change session.AttentionSeenResult
		_, err := markSessionOccurrenceAt(ctx, manager, instances, row.ID, session.AttentionSeenOptions{
			Expected: row, DryRun: req.DryRun, AcknowledgeBlockers: req.AcknowledgeBlockers, Result: &change,
		}, cutoff)
		if err != nil {
			report.Skipped++
			if refusal, ok := errors.AsType[*session.AttentionRequiresActionError](err); ok {
				report.SkipCounts[string(refusal.Blocker)]++
				continue
			}
			code := attentionSeenErrorCode(err)
			if code == "" {
				code = "mark_seen_failed"
			}
			report.SkipCounts[code]++
			if len(report.Failures) < 100 {
				report.Failures = append(
					report.Failures,
					contract.SessionMarkSeenFailure{
						SessionID: row.ID,
						Code:      code,
						Error:     "The session could not be marked as seen.",
					},
				)
			}
			continue
		}
		if change.Marked {
			report.Marked++
		} else {
			report.Unchanged++
		}
		if change.Acknowledged {
			report.Acknowledged++
		}
	}
	return report, nil
}
