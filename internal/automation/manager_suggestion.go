package automation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// SuggestionAcceptance is the durable suggestion transition and resulting Job.
type SuggestionAcceptance struct {
	Suggestion Suggestion `json:"suggestion"`
	Job        Job        `json:"job"`
}

// ListSuggestions lists exact-workspace suggestions after idempotently seeding
// the first-party starter catalog in an empty project. The starters need the default agent
// of the workspace folder, so a workspace without its folder lists only the stored ones.
func (m *Manager) ListSuggestions(
	ctx context.Context,
	readScope store.ReadScope,
	workspaceRef string,
	status SuggestionStatus,
) ([]Suggestion, error) {
	if err := readScope.Validate(); err != nil {
		return nil, err
	}
	ws, err := m.registeredSuggestionWorkspace(ctx, workspaceRef)
	if err != nil {
		return nil, err
	}
	if status != "" {
		if err := status.Validate("suggestion.status"); err != nil {
			return nil, err
		}
	}
	if readScope.AllProfiles || ws.RootMissing {
		return m.store.ListSuggestions(ctx, readScope, ws.ID, status)
	}
	stored, err := m.store.ListSuggestions(ctx, readScope, ws.ID, "")
	if err != nil {
		return nil, err
	}
	seed := !starterCatalogPresent(stored)
	if seed {
		hasAutomations, err := workspaceHasAutomations(ctx, m, readScope, ws.ID)
		if err != nil {
			return nil, err
		}
		seed = !hasAutomations
	}
	if !seed {
		return slices.DeleteFunc(stored, func(s Suggestion) bool { return status != "" && s.Status != status }), nil
	}
	// Only initial seeding needs the configured default agent. Use the registration ID
	// to prevent a rename between reads from changing the target.
	workspaceID, agentName, err := m.resolveSuggestionWorkspace(ctx, ws.ID)
	if errors.Is(err, workspacepkg.ErrWorkspaceRootMissing) {
		return m.store.ListSuggestions(ctx, readScope, ws.ID, status)
	}
	if err != nil {
		return nil, err
	}
	if err := m.ensureStarterSuggestions(ctx, readScope.ProfileID, workspaceID, agentName); err != nil {
		return nil, fmt.Errorf("automation: seed starter suggestions: %w", err)
	}
	return m.store.ListSuggestions(ctx, readScope, workspaceID, status)
}

// ErrSuggestionScope rejects edits that move a job to another owner.
var ErrSuggestionScope = errors.New("automation: the job must stay in the suggestion workspace and profile")

// SuggestionAcceptanceOptions carries the authenticated caller and optional edit.
type SuggestionAcceptanceOptions struct {
	Operator bool
	Job      *Job
}

// AcceptSuggestion durably accepts one pending proposal and creates its Job
// through the same validation and authoritative persistence path as CreateJob.
func (m *Manager) AcceptSuggestion(
	ctx context.Context,
	profileID string,
	workspaceRef string,
	suggestionID string,
	opt SuggestionAcceptanceOptions,
) (SuggestionAcceptance, error) {
	workspaceID, _, err := m.resolveSuggestionWorkspace(ctx, workspaceRef)
	if err != nil {
		return SuggestionAcceptance{}, err
	}
	suggestion, err := m.store.GetSuggestion(ctx, profileID, workspaceID, strings.TrimSpace(suggestionID))
	if err != nil {
		return SuggestionAcceptance{}, err
	}
	if err := validateSuggestionAcceptance(&suggestion, opt, profileID, workspaceID); err != nil {
		return SuggestionAcceptance{}, err
	}
	prepared, err := m.prepareSuggestedJob(ctx, &suggestion)
	if err != nil {
		return SuggestionAcceptance{}, err
	}
	existing, jobExists, err := m.suggestedJobIdentityState(ctx, prepared)
	if err != nil {
		if latest, getErr := m.store.GetSuggestion(
			ctx,
			profileID,
			workspaceID,
			suggestion.ID,
		); getErr == nil &&
			latest.Status != SuggestionStatusPending {
			return SuggestionAcceptance{}, ErrSuggestionResolved
		}
		return SuggestionAcceptance{}, err
	}
	if !jobExists {
		if err := validateOneTimeSchedule(nil, prepared.Schedule, m.now()); err != nil {
			return SuggestionAcceptance{}, err
		}
	}

	suggestion.Payload = prepared
	var putResource func(context.Context, *store.WriteTx) error
	if jobExists {
		suggestion.Payload = existing
	} else if m.resourceDefinitionsEnabled() {
		putResource = func(ctx context.Context, tx *store.WriteTx) error {
			_, err := resources.PutInTx(
				ctx,
				m.jobResources,
				tx,
				m.resourceActorForSource(JobSourceDynamic),
				resources.Draft[Job]{
					ID:    prepared.ID,
					Scope: ResourceScopeForAutomation(prepared.Scope, prepared.WorkspaceID),
					Spec:  prepared,
				},
			)
			return err
		}
	}
	accepted, err := m.store.AcceptSuggestionJob(ctx, &suggestion, jobExists, putResource)
	if err != nil {
		return SuggestionAcceptance{}, err
	}
	m.recordSuggestionTransition(ctx, &accepted, accepted.Payload.ID)
	if jobExists {
		return SuggestionAcceptance{Suggestion: accepted, Job: existing}, nil
	}
	created, err := m.applyAcceptedJob(ctx, accepted.Payload)
	if err != nil {
		return SuggestionAcceptance{}, err
	}
	return SuggestionAcceptance{Suggestion: accepted, Job: created}, nil
}

func validateSuggestionAcceptance(
	suggestion *Suggestion,
	opt SuggestionAcceptanceOptions,
	profileID, workspaceID string,
) error {
	if (suggestion.PersonOnly || suggestion.Source == SuggestionSourceUsage || opt.Job != nil) && !opt.Operator {
		return ErrSuggestionPersonOnly
	}
	if suggestion.Status != SuggestionStatusPending {
		return ErrSuggestionResolved
	}
	if opt.Job != nil {
		if opt.Job.Scope != "" && opt.Job.Scope != AutomationScopeWorkspace ||
			opt.Job.WorkspaceID != "" && opt.Job.WorkspaceID != workspaceID ||
			opt.Job.ProfileID != "" && opt.Job.ProfileID != profileID {
			return ErrSuggestionScope
		}
		suggestion.Payload = cloneJob(*opt.Job)
		suggestion.Payload.ProfileID = suggestion.ProfileID
	}
	return nil
}

// Projection follows commit. Recovery can replay a committed definition if the runtime stops here.
func (m *Manager) applyAcceptedJob(ctx context.Context, job Job) (Job, error) {
	if m.resourceDefinitionsEnabled() {
		if err := m.applyJobResourcesFromStore(ctx); err != nil {
			return Job{}, err
		}
		return m.effectiveJob(ctx, job.ID)
	}
	current, err := m.effectiveJobFromStored(ctx, job)
	if err != nil {
		return Job{}, err
	}
	if err := m.applyJobToRuntime(ctx, current); err != nil {
		return Job{}, err
	}
	return current, nil
}

// DismissSuggestion durably dismisses one pending proposal without creating a Job.
func (m *Manager) DismissSuggestion(
	ctx context.Context,
	profileID string,
	workspaceRef string,
	suggestionID string,
) (Suggestion, error) {
	ws, err := m.registeredSuggestionWorkspace(ctx, workspaceRef)
	if err != nil {
		return Suggestion{}, err
	}
	dismissed, err := m.store.ResolveSuggestion(
		ctx,
		profileID,
		ws.ID,
		strings.TrimSpace(suggestionID),
		SuggestionStatusDismissed,
	)
	if err != nil {
		return Suggestion{}, err
	}
	m.recordSuggestionTransition(ctx, &dismissed, "")
	return dismissed, nil
}

func starterCatalogPresent(stored []Suggestion) bool {
	for _, entry := range starterSuggestionCatalog {
		key := starterSuggestionDedupKey(entry.key)
		if !slices.ContainsFunc(stored, func(s Suggestion) bool { return s.DedupKey == key }) {
			return false
		}
	}
	return true
}

func (m *Manager) registeredSuggestionWorkspace(ctx context.Context, ref string) (workspacepkg.Workspace, error) {
	ref = strings.TrimSpace(ref)
	if ctx == nil || ref == "" {
		return workspacepkg.Workspace{}, errors.New("automation: suggestion context and workspace are required")
	}
	if registry, ok := m.workspaceResolver.(interface {
		Get(context.Context, string) (workspacepkg.Workspace, error)
	}); ok {
		ws, err := registry.Get(ctx, ref)
		if err == nil && strings.TrimSpace(ws.ID) == "" {
			return workspacepkg.Workspace{}, errors.New("automation: registered suggestion workspace id is required")
		}
		return ws, err
	}
	id, _, err := m.resolveSuggestionWorkspace(ctx, ref)
	return workspacepkg.Workspace{ID: id}, err
}

func (m *Manager) resolveSuggestionWorkspace(
	ctx context.Context,
	workspaceRef string,
) (string, string, error) {
	if ctx == nil {
		return "", "", errors.New("automation: suggestion context is required")
	}
	workspaceRef = strings.TrimSpace(workspaceRef)
	if workspaceRef == "" {
		return "", "", errors.New("automation: suggestion workspace is required")
	}
	resolved, err := m.workspaceResolver.Resolve(ctx, workspaceRef)
	if err != nil {
		return "", "", fmt.Errorf("automation: resolve suggestion workspace: %w", err)
	}
	workspaceID := strings.TrimSpace(resolved.ID)
	agentName := strings.TrimSpace(resolved.Config.Defaults.Agent)
	if workspaceID == "" {
		return "", "", errors.New("automation: resolved suggestion workspace id is required")
	}
	if agentName == "" {
		return "", "", errors.New("automation: resolved suggestion default agent is required")
	}
	return workspaceID, agentName, nil
}

func (m *Manager) prepareSuggestedJob(ctx context.Context, suggestion *Suggestion) (Job, error) {
	job := cloneJob(suggestion.Payload)
	job.ID = suggestionJobID(suggestion.ProfileID, suggestion.WorkspaceID, suggestion.DedupKey)
	job.Scope = AutomationScopeWorkspace
	job.WorkspaceID = suggestion.WorkspaceID
	job.Source = JobSourceDynamic
	prepared, err := m.prepareJobForCreate(ctx, job)
	if err != nil {
		return Job{}, fmt.Errorf("automation: validate suggestion %q job: %w", suggestion.ID, err)
	}
	return prepared, nil
}

func (m *Manager) suggestedJobIdentityState(ctx context.Context, prepared Job) (Job, bool, error) {
	current, err := m.authoritativeJobDefinition(ctx, prepared.ID)
	switch {
	case errors.Is(err, ErrJobNotFound):
		return Job{}, false, nil
	case err != nil:
		return Job{}, false, fmt.Errorf("automation: inspect suggested job %q: %w", prepared.ID, err)
	case sameJobDefinition(current, prepared):
		return current, true, nil
	default:
		return Job{}, false, fmt.Errorf(
			"automation: suggested job id %q conflicts with another definition",
			prepared.ID,
		)
	}
}

func (m *Manager) authoritativeJobDefinition(ctx context.Context, id string) (Job, error) {
	if !m.resourceDefinitionsEnabled() {
		return m.store.GetJob(ctx, id)
	}
	record, err := m.jobResources.Get(ctx, m.resourceActor, id)
	if errors.Is(err, resources.ErrNotFound) {
		return Job{}, ErrJobNotFound
	}
	if err != nil {
		return Job{}, err
	}
	return cloneJob(record.Spec), nil
}

func (m *Manager) recordSuggestionTransition(ctx context.Context, suggestion *Suggestion, jobID string) {
	if err := m.store.RecordSuggestionTransition(ctx, suggestion, jobID); err != nil {
		m.logger.Warn(
			"automation.suggestion.transition_record_failed",
			"suggestion_id", suggestion.ID,
			"workspace_id", suggestion.WorkspaceID,
			"status", suggestion.Status,
			"error", err,
		)
	}
}
