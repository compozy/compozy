package extensionpkg

import (
	"context"
	"errors"
	"testing"
	"time"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
)

func TestHostAPILoopsUsage(t *testing.T) {
	t.Parallel()

	baseTime := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	newEnvironment := func(t *testing.T, reader *hostAPILoopUsageReader) *hostAPITestEnv {
		t.Helper()
		env := newHostAPITestEnv(t)
		env.handler.loopRuns = reader
		env.grant("extension-loops", []string{"loops/usage"}, []string{"loop.read"})
		return env
	}

	t.Run("Should return self usage when the run has no children", func(t *testing.T) {
		t.Parallel()

		parent := hostAPILoopUsageRun("parent", "ws-host-api", "delivery", 12, baseTime)
		env := newEnvironment(t, &hostAPILoopUsageReader{runs: map[string]looppkg.Run{parentKey(parent): parent}})

		result, err := env.call(t, "extension-loops", "loops/usage", map[string]any{
			"workspace_id": env.workspaceID, "run_id": parent.ID, "include_children": true,
		})
		if err != nil {
			t.Fatalf("Handle(loops/usage) error = %v", err)
		}
		var usage extensioncontract.LoopsUsageResult
		decodeResult(t, result, &usage)
		if usage.Scope != "self" || !usage.Complete || usage.TotalTokens != parent.TokensUsed ||
			len(usage.Children) != 0 {
			t.Fatalf("usage = %#v, want complete self usage for the parent only", usage)
		}
	})

	t.Run("Should return direct children in stable order and sum their usage", func(t *testing.T) {
		t.Parallel()

		parent := hostAPILoopUsageRun("parent", "ws-host-api", "delivery", 10, baseTime)
		first := hostAPILoopUsageRun("child-a", "ws-host-api", "research", 7, baseTime.Add(time.Minute))
		second := hostAPILoopUsageRun("child-b", "ws-host-api", "review", 5, baseTime.Add(2*time.Minute))
		reader := &hostAPILoopUsageReader{
			runs: map[string]looppkg.Run{
				parentKey(parent): parent,
				parentKey(first):  first,
				parentKey(second): second,
			},
			children: []looppkg.Run{second, first},
		}
		env := newEnvironment(t, reader)

		result, err := env.call(t, "extension-loops", "loops/usage", map[string]any{
			"workspace_id": env.workspaceID, "run_id": parent.ID, "include_children": true,
		})
		if err != nil {
			t.Fatalf("Handle(loops/usage) error = %v", err)
		}
		var usage extensioncontract.LoopsUsageResult
		decodeResult(t, result, &usage)
		if usage.Scope != "nested" || !usage.Complete || usage.TotalTokens != 22 || len(usage.Children) != 2 ||
			usage.Children[0].RunID != string(first.ID) || usage.Children[1].RunID != string(second.ID) {
			t.Fatalf("usage = %#v, want ordered, complete nested usage", usage)
		}
	})

	t.Run("Should report a child removed after listing as missing", func(t *testing.T) {
		t.Parallel()

		parent := hostAPILoopUsageRun("parent", "ws-host-api", "delivery", 10, baseTime)
		removed := hostAPILoopUsageRun("child-removed", "ws-host-api", "research", 4, baseTime.Add(time.Minute))
		reader := &hostAPILoopUsageReader{
			runs:     map[string]looppkg.Run{parentKey(parent): parent},
			children: []looppkg.Run{removed},
		}
		env := newEnvironment(t, reader)

		result, err := env.call(t, "extension-loops", "loops/usage", map[string]any{
			"workspace_id": env.workspaceID, "run_id": parent.ID, "include_children": true,
		})
		if err != nil {
			t.Fatalf("Handle(loops/usage) error = %v", err)
		}
		var usage extensioncontract.LoopsUsageResult
		decodeResult(t, result, &usage)
		if usage.Complete || len(usage.Missing) != 1 || usage.Missing[0] != string(removed.ID) ||
			len(usage.Children) != 0 || usage.TotalTokens != parent.TokensUsed {
			t.Fatalf("usage = %#v, want incomplete parent-only total with missing child", usage)
		}
	})

	t.Run("Should hide a run from another workspace", func(t *testing.T) {
		t.Parallel()

		foreign := hostAPILoopUsageRun("foreign", "ws-foreign", "delivery", 99, baseTime)
		env := newEnvironment(t, &hostAPILoopUsageReader{runs: map[string]looppkg.Run{parentKey(foreign): foreign}})

		_, err := env.call(t, "extension-loops", "loops/usage", map[string]any{
			"workspace_id": env.workspaceID, "run_id": foreign.ID, "include_children": true,
		})
		assertRPCErrorCode(t, err, HostAPINotFoundCode)
	})

	t.Run("Should require loop read permission", func(t *testing.T) {
		t.Parallel()

		parent := hostAPILoopUsageRun("parent", "ws-host-api", "delivery", 12, baseTime)
		env := newHostAPITestEnv(t)
		env.handler.loopRuns = &hostAPILoopUsageReader{runs: map[string]looppkg.Run{parentKey(parent): parent}}

		_, err := env.call(t, "extension-loops", "loops/usage", map[string]any{
			"workspace_id": env.workspaceID, "run_id": parent.ID, "include_children": false,
		})
		assertRPCErrorCode(t, err, CapabilityDeniedCode)
	})

	t.Run("Should skip children when they are not requested", func(t *testing.T) {
		t.Parallel()

		parent := hostAPILoopUsageRun("parent", "ws-host-api", "delivery", 12, baseTime)
		reader := &hostAPILoopUsageReader{
			runs:    map[string]looppkg.Run{parentKey(parent): parent},
			listErr: errors.New("children must not be listed"),
		}
		env := newEnvironment(t, reader)

		result, err := env.call(t, "extension-loops", "loops/usage", map[string]any{
			"workspace_id": env.workspaceID, "run_id": parent.ID, "include_children": false,
		})
		if err != nil {
			t.Fatalf("Handle(loops/usage) error = %v", err)
		}
		var usage extensioncontract.LoopsUsageResult
		decodeResult(t, result, &usage)
		if usage.Scope != "self" || !usage.Complete || len(usage.Children) != 0 ||
			usage.TotalTokens != parent.TokensUsed {
			t.Fatalf("usage = %#v, want complete self usage without children", usage)
		}
	})
}

type hostAPILoopUsageReader struct {
	runs     map[string]looppkg.Run
	children []looppkg.Run
	listErr  error
}

func (r *hostAPILoopUsageReader) GetLoopRun(
	_ context.Context,
	workspaceID looppkg.WorkspaceID,
	runID looppkg.RunID,
) (looppkg.Run, error) {
	run, ok := r.runs[string(workspaceID)+":"+string(runID)]
	if !ok {
		return looppkg.Run{}, looppkg.ErrRunNotFound
	}
	return run, nil
}

func (r *hostAPILoopUsageReader) ListLoopRuns(_ context.Context, query looppkg.RunListQuery) ([]looppkg.Run, error) {
	if r.listErr != nil {
		return nil, r.listErr
	}
	if query.ParentLoopRunID == "" {
		return nil, errors.New("parent_loop_run_id is required")
	}
	return append([]looppkg.Run(nil), r.children...), nil
}

func hostAPILoopUsageRun(
	id string,
	workspaceID string,
	loopName string,
	tokens int64,
	createdAt time.Time,
) looppkg.Run {
	return looppkg.Run{
		ID:          looppkg.RunID(id),
		WorkspaceID: looppkg.WorkspaceID(workspaceID),
		LoopName:    loopName,
		TokensUsed:  tokens,
		CreatedAt:   createdAt,
	}
}

func parentKey(run looppkg.Run) string {
	return string(run.WorkspaceID) + ":" + string(run.ID)
}
