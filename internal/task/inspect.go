package task

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

const (
	inspectRecentRunLimit        = 5
	inspectRecentEventLimit      = 10
	inspectEligibleSessionLimit  = 200
	inspectHashPrefixSHA256      = "sha256:"
	inspectHashTruncatedLength   = 8
	inspectErrorSummaryMaxLength = 160
)

// InspectTask returns a deterministic read-only snapshot for one task id.
func (m *Service) InspectTask(ctx context.Context, taskID string, actor ActorContext) (*InspectView, error) {
	actor = actor.WithReadOnly()
	if err := requireReadAuthority(actor); err != nil {
		return nil, err
	}

	trimmedID := strings.TrimSpace(taskID)
	if trimmedID == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrValidation)
	}

	record, err := m.loadAuthorizedTask(ctx, m.store, trimmedID, actor)
	if err != nil {
		return nil, err
	}
	return m.inspectTaskRecord(ctx, record, actor, InspectTargetTask, "")
}

// InspectRun returns a deterministic read-only snapshot rooted at one run id.
func (m *Service) InspectRun(ctx context.Context, runID string, actor ActorContext) (*InspectView, error) {
	actor = actor.WithReadOnly()
	if err := requireReadAuthority(actor); err != nil {
		return nil, err
	}

	run, taskRecord, err := m.loadRunWithTask(ctx, runID)
	if err != nil {
		return nil, err
	}
	if err := m.authorizeRunResource(ctx, actor, run, taskRecord); err != nil {
		return nil, err
	}
	return m.inspectTaskRecord(ctx, taskRecord, actor, InspectTargetRun, run.ID)
}

func (m *Service) inspectTaskRecord(
	ctx context.Context,
	taskRecord Task,
	actor ActorContext,
	target InspectTarget,
	focusedRunID string,
) (*InspectView, error) {
	asOf := m.now().UTC()
	childCount, err := m.authorizedChildCount(ctx, taskRecord.ID, actor)
	if err != nil {
		return nil, err
	}
	dependencies, err := m.store.ListDependencies(ctx, taskRecord.ID)
	if err != nil {
		return nil, err
	}
	readScope := store.ReadScope{ProfileID: taskRecord.ProfileID}
	runs, err := m.store.ListTaskRuns(ctx, RunQuery{ReadScope: readScope, TaskID: taskRecord.ID})
	if err != nil {
		return nil, err
	}
	events, err := m.store.ListTaskEvents(ctx, EventQuery{TaskID: taskRecord.ID, Limit: 1})
	if err != nil {
		return nil, err
	}

	summary, err := m.enrichTaskSummaryFromState(ctx, taskRecord, childCount, dependencies, runs, events)
	if err != nil {
		return nil, err
	}

	visibleDependencies, visibleRuns, _, references, err :=
		m.authorizedTaskViewRelations(ctx, actor, taskRecord, dependencies, runs, nil)
	if err != nil {
		return nil, err
	}
	filterTaskSummaryRelations(&summary, visibleDependencies, visibleRuns, references)
	currentRunSummary := inspectRunSummaryPtr(
		inspectCurrentRun(visibleRuns, taskRecord.CurrentRunID, focusedRunID),
		asOf,
	)
	boundSession, sessionCatalogPresent, eligibleSessionCount, err := m.inspectSessionState(
		ctx,
		taskRecord,
		currentRunSummary,
		readScope,
	)
	if err != nil {
		return nil, err
	}
	scheduler, err := m.inspectSchedulerState(ctx)
	if err != nil {
		return nil, err
	}
	recentEvents, err := m.inspectRecentEvents(ctx, readScope, taskRecord.ID, focusedRunID, visibleRuns)
	if err != nil {
		return nil, err
	}

	view := &InspectView{
		Target:                target,
		Task:                  summary,
		CurrentRun:            currentRunSummary,
		BoundSession:          boundSession,
		RecentRuns:            inspectRecentRuns(visibleRuns, asOf),
		RecentEvents:          recentEvents,
		Scheduler:             scheduler,
		AsOf:                  asOf,
		EligibleSessionCount:  eligibleSessionCount,
		SessionCatalogPresent: sessionCatalogPresent,
	}
	setInspectDiagnostics(view)
	return view, nil
}

func setInspectDiagnostics(view *InspectView) {
	diagnosticSnapshot := inspectDiagnosticSnapshot{
		Task:                  view.Task,
		CurrentRun:            view.CurrentRun,
		BoundSession:          view.BoundSession,
		RecentRuns:            view.RecentRuns,
		Scheduler:             view.Scheduler,
		AsOf:                  view.AsOf,
		EligibleSessionCount:  view.EligibleSessionCount,
		SessionCatalogPresent: view.SessionCatalogPresent,
	}
	view.Diagnostics = detectInspectDiagnostics(&diagnosticSnapshot)
	view.NextAction = inspectNextAction(view)
}

func (m *Service) inspectSessionState(
	ctx context.Context,
	taskRecord Task,
	currentRun *InspectRunSummary,
	readScope store.ReadScope,
) (*InspectSessionSummary, bool, int, error) {
	if m.inspectReader == nil {
		return nil, false, 0, nil
	}

	var boundSession *InspectSessionSummary
	if currentRun != nil && strings.TrimSpace(currentRun.BoundSessionID) != "" {
		session, err := m.inspectSession(ctx, readScope, currentRun.BoundSessionID)
		if err != nil {
			return nil, false, 0, err
		}
		boundSession = session
	}

	query := store.SessionListQuery{
		ReadScope: readScope,
		Limit:     inspectEligibleSessionLimit,
	}
	if taskRecord.Scope.Normalize() == ScopeWorkspace {
		query.WorkspaceID = taskRecord.WorkspaceID
	}
	sessions, err := m.inspectReader.ListSessions(ctx, query)
	if err != nil {
		return nil, false, 0, err
	}
	eligible := 0
	for i := range sessions {
		if inspectSessionCanClaim(&sessions[i]) {
			eligible++
		}
	}
	return boundSession, true, eligible, nil
}

func (m *Service) inspectSession(
	ctx context.Context,
	readScope store.ReadScope,
	sessionID string,
) (*InspectSessionSummary, error) {
	trimmedID := strings.TrimSpace(sessionID)
	if trimmedID == "" {
		return nil, nil
	}
	sessions, err := m.inspectReader.ListSessions(ctx, store.SessionListQuery{
		ReadScope: readScope,
		ID:        trimmedID,
		Limit:     1,
	})
	if err != nil {
		return nil, err
	}
	if len(sessions) == 0 {
		return &InspectSessionSummary{SessionID: trimmedID, State: inspectSessionMissingState}, nil
	}
	return new(inspectSessionSummaryFromStore(&sessions[0])), nil
}

func (m *Service) inspectSchedulerState(ctx context.Context) (InspectSchedulerState, error) {
	if m.inspectReader == nil {
		return InspectSchedulerState{}, nil
	}
	return m.inspectReader.GetSchedulerPauseState(ctx)
}

func (m *Service) inspectRecentEvents(
	ctx context.Context,
	readScope store.ReadScope,
	taskID string,
	runID string,
	visibleRuns []Run,
) ([]InspectEventSummary, error) {
	if m.inspectReader == nil {
		return nil, nil
	}
	query := store.EventSummaryQuery{ReadScope: readScope, TaskID: taskID, Limit: inspectRecentEventLimit}
	if strings.TrimSpace(runID) != "" {
		query.RunID = strings.TrimSpace(runID)
	}
	events, err := m.inspectReader.ListEventSummaries(ctx, query)
	if err != nil {
		return nil, err
	}
	visibleEvents := make([]store.EventSummary, 0, len(events))
	for _, event := range events {
		if strings.TrimSpace(event.RunID) == "" || containsRunID(visibleRuns, event.RunID) {
			visibleEvents = append(visibleEvents, event)
		}
	}
	return inspectEventSummariesFromStore(visibleEvents), nil
}

func inspectCurrentRun(runs []Run, currentRunID string, focusedRunID string) *Run {
	if run := inspectRunByID(runs, focusedRunID); run != nil {
		return run
	}
	if run := inspectRunByID(runs, currentRunID); run != nil {
		return run
	}
	var current *Run
	for idx := range runs {
		run := runs[idx]
		if current == nil || inspectRunPreferred(run, *current) {
			current = &runs[idx]
		}
	}
	return current
}

func inspectRunByID(runs []Run, id string) *Run {
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return nil
	}
	index := slices.IndexFunc(runs, func(run Run) bool {
		return strings.TrimSpace(run.ID) == trimmedID
	})
	if index < 0 {
		return nil
	}
	return &runs[index]
}

func inspectRunPreferred(candidate Run, current Run) bool {
	candidateRank := activeRunRank(candidate.Status)
	currentRank := activeRunRank(current.Status)
	if candidateRank != currentRank {
		return candidateRank > currentRank
	}
	return runComesAfter(candidate, current)
}

func inspectRecentRuns(runs []Run, asOf time.Time) []InspectRunSummary {
	sorted := append([]Run(nil), runs...)
	slices.SortStableFunc(sorted, func(a, b Run) int {
		return cmp.Or(cmp.Compare(b.Attempt, a.Attempt), b.QueuedAt.Compare(a.QueuedAt), cmp.Compare(b.ID, a.ID))
	})
	if len(sorted) > inspectRecentRunLimit {
		sorted = sorted[:inspectRecentRunLimit]
	}
	summaries := make([]InspectRunSummary, 0, len(sorted))
	for _, run := range sorted {
		summaries = append(summaries, inspectRunSummaryFromRun(run, asOf))
	}
	return summaries
}

func inspectRunSummaryPtr(run *Run, asOf time.Time) *InspectRunSummary {
	if run == nil {
		return nil
	}
	return new(inspectRunSummaryFromRun(*run, asOf))
}

func inspectRunSummaryFromRun(run Run, asOf time.Time) InspectRunSummary {
	heartbeatAge := inspectHeartbeatAgeSeconds(run, asOf)
	return InspectRunSummary{
		RunID:                   run.ID,
		TaskID:                  run.TaskID,
		Status:                  run.Status.Normalize(),
		ClaimTokenHashTruncated: truncateClaimTokenHash(run.ClaimTokenHash),
		LeaseUntil:              run.LeaseUntil,
		HeartbeatAt:             run.HeartbeatAt,
		HeartbeatAgeSeconds:     heartbeatAge,
		Retries:                 inspectRetryCount(run),
		LastErrorSummary:        inspectErrorSummary(run.Error),
		FailureKind:             inspectFailureKind(run),
		BoundSessionID:          strings.TrimSpace(run.SessionID),
		StartedAt:               run.StartedAt,
		EndedAt:                 run.EndedAt,
		PreviousRunID:           inspectPreviousRunID(run),
		QueuedAt:                run.QueuedAt,
		Attempt:                 int(run.Attempt),
		RecoveryCount:           int(run.RecoveryCount),
	}
}

func inspectHeartbeatAgeSeconds(run Run, asOf time.Time) *int64 {
	heartbeatAt := run.HeartbeatAt
	if heartbeatAt.IsZero() && run.Status.Normalize() == TaskRunStatusClaimed {
		heartbeatAt = run.ClaimedAt
	}
	if heartbeatAt.IsZero() || asOf.Before(heartbeatAt) {
		return nil
	}
	return new(int64(asOf.Sub(heartbeatAt).Seconds()))
}

func inspectRetryCount(run Run) int {
	if run.Attempt <= 1 {
		return 0
	}
	return int(run.Attempt - 1)
}

func inspectErrorSummary(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) <= inspectErrorSummaryMaxLength {
		return trimmed
	}
	return strings.TrimSpace(trimmed[:inspectErrorSummaryMaxLength])
}

func inspectFailureKind(run Run) string {
	if strings.TrimSpace(run.FailureKind) != "" {
		return strings.TrimSpace(run.FailureKind)
	}
	if run.Status.Normalize() == TaskRunStatusFailed && strings.TrimSpace(run.Error) != "" {
		return "error"
	}
	return ""
}

func inspectPreviousRunID(run Run) string {
	if strings.TrimSpace(run.PreviousRunID) != "" {
		return strings.TrimSpace(run.PreviousRunID)
	}
	if run.Review == nil {
		return ""
	}
	return strings.TrimSpace(run.Review.ParentRunID)
}

func truncateClaimTokenHash(value string) string {
	trimmed := strings.TrimSpace(value)
	trimmed = strings.TrimPrefix(trimmed, inspectHashPrefixSHA256)
	if len(trimmed) <= inspectHashTruncatedLength {
		return trimmed
	}
	return trimmed[:inspectHashTruncatedLength]
}

func inspectSessionSummaryFromStore(session *store.SessionInfo) InspectSessionSummary {
	failureKind := ""
	if session.Failure != nil {
		failureKind = string(session.Failure.Kind)
	}
	return InspectSessionSummary{
		SessionID:      session.ID,
		State:          strings.TrimSpace(session.State),
		AgentName:      strings.TrimSpace(session.AgentName),
		ProviderName:   strings.TrimSpace(session.Provider),
		WorkspaceID:    strings.TrimSpace(session.WorkspaceID),
		StartedAt:      session.CreatedAt,
		LastActivityAt: session.UpdatedAt,
		StopReason:     string(session.StopReason),
		FailureKind:    failureKind,
	}
}

func inspectEventSummariesFromStore(events []store.EventSummary) []InspectEventSummary {
	summaries := make([]InspectEventSummary, 0, len(events))
	for _, event := range events {
		summaries = append(summaries, InspectEventSummary{
			ID:        event.ID,
			Type:      event.Type,
			SessionID: event.SessionID,
			TaskID:    event.TaskID,
			RunID:     event.RunID,
			Outcome:   event.Outcome,
			Summary:   event.Summary,
			Timestamp: event.Timestamp,
		})
	}
	return summaries
}

func inspectSessionCanClaim(session *store.SessionInfo) bool {
	state := strings.ToLower(strings.TrimSpace(session.State))
	if state != managerActiveKey {
		return false
	}
	if session.Failure != nil && !session.Failure.IsZero() {
		return false
	}
	return true
}
