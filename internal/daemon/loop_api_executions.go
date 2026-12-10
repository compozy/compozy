package daemon

import (
	"context"
	"slices"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

var _ execution.Reader = (*daemonLoopAPIService)(nil)

func (s *daemonLoopAPIService) executionReader() (execution.Reader, error) {
	if s != nil && s.executions != nil {
		return s.executions, nil
	}
	if s != nil {
		if reader, ok := s.persistence.(execution.Reader); ok {
			return reader, nil
		}
	}
	return nil, looppkg.ErrActionDependencyMissing
}

func (s *daemonLoopAPIService) ListLoopExecutions(
	ctx context.Context,
	query execution.Query,
) (execution.List, error) {
	reader, err := s.executionReader()
	if err != nil {
		return execution.List{}, err
	}
	scope, err := normalizeExecutionScope(query.Scope)
	if err != nil {
		return execution.List{}, err
	}
	query.Scope = scope
	query, _, err = query.Normalize()
	if err != nil {
		return execution.List{}, err
	}
	if query.RunID != "" {
		run, getErr := s.persistence.GetLoopRunByID(ctx, looppkg.RunID(query.RunID))
		if getErr != nil {
			return execution.List{}, getErr
		}
		workspaceID := string(run.WorkspaceID)
		if workspaceID == "" {
			workspaceID = workspaceaccess.UserSelector
		}
		if !scope.ReadScope.Matches(run.ProfileID) ||
			(!scope.AllWorkspaces && string(run.WorkspaceID) != scope.WorkspaceID) ||
			(scope.AllWorkspaces && len(scope.WorkspaceIDs) > 0 && !slices.Contains(scope.WorkspaceIDs, workspaceID)) {
			return execution.List{}, looppkg.ErrRunNotFound
		}
	}
	return reader.ListLoopExecutions(ctx, query)
}

func (s *daemonLoopAPIService) GetLoopExecution(
	ctx context.Context,
	key execution.Key,
) (execution.Detail, error) {
	reader, err := s.executionReader()
	if err != nil {
		return execution.Detail{}, err
	}
	ws, err := normalizeLoopWorkspaceID(key.WorkspaceID)
	if err != nil {
		return execution.Detail{}, err
	}
	key.WorkspaceID = string(ws)
	return reader.GetLoopExecution(ctx, key)
}

func (s *daemonLoopAPIService) ReadLoopExecutionResult(
	ctx context.Context,
	key execution.Key,
	offset int64,
	limit int64,
) (execution.ResultPage, error) {
	reader, err := s.executionReader()
	if err != nil {
		return execution.ResultPage{}, err
	}
	ws, err := normalizeLoopWorkspaceID(key.WorkspaceID)
	if err != nil {
		return execution.ResultPage{}, err
	}
	key.WorkspaceID = string(ws)
	return reader.ReadLoopExecutionResult(ctx, key, offset, limit)
}

func (s *daemonLoopAPIService) SummarizeLoopExecutions(
	ctx context.Context,
	query execution.SummaryQuery,
) (execution.Summary, error) {
	reader, err := s.executionReader()
	if err != nil {
		return execution.Summary{}, err
	}
	scope, err := normalizeExecutionScope(query.Scope)
	if err != nil {
		return execution.Summary{}, err
	}
	query.Scope = scope
	return reader.SummarizeLoopExecutions(ctx, query)
}

func normalizeExecutionScope(scope execution.Scope) (execution.Scope, error) {
	if !scope.AllWorkspaces {
		ws, err := normalizeLoopWorkspaceID(scope.WorkspaceID)
		if err != nil {
			return execution.Scope{}, err
		}
		scope.WorkspaceID = string(ws)
	}
	return scope.Normalize()
}
