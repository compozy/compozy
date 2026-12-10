package loop

import (
	"context"
	"strings"
)

func (r *CoordinatorRunner) applyPausedNodeControls(
	ctx context.Context,
	run Run,
	plan CoordinatorCompletionPlan,
) (CoordinatorCompletionPlan, error) {
	controls, err := r.listNodeControls(ctx, run)
	if err != nil {
		return CoordinatorCompletionPlan{}, err
	}
	paused := make(map[NodeID]struct{})
	for _, control := range controls {
		if control.Paused {
			paused[control.NodeID] = struct{}{}
		}
	}
	if len(paused) == 0 {
		return plan, nil
	}
	payload, err := GenerationSnapshotPayloadFrom(plan.Snapshot.Payload)
	if err != nil {
		return CoordinatorCompletionPlan{}, err
	}
	parked := false
	for index := range payload.Outputs {
		if _, found := paused[NodeID(payload.Outputs[index].NodeID)]; !found {
			continue
		}
		switch payload.Outputs[index].Status {
		case generationOutputPending, generationOutputEnqueued, generationOutputRetrying:
			parked = true
			payload.Outputs[index].Status = generationOutputPaused
			payload.Outputs[index].ExecutionID = ""
			payload.Outputs[index].Epoch++
		}
	}
	if !parked {
		return plan, nil
	}
	plan.Snapshot.Payload = payload
	plan.NodeExecutions, err = nodeExecutionsWithoutPausedNodes(plan.NodeExecutions, paused)
	if err != nil {
		return CoordinatorCompletionPlan{}, err
	}
	plan.NodeCells = nodeCellsWithoutPausedNodes(plan.NodeCells, paused)
	plan.GenerationInFlight = true
	if len(plan.NodeExecutions) == 0 {
		if plan.Terminal != nil && plan.Terminal.ReasonCode == noReadyNodesReasonCode {
			plan.Terminal = nil
		}
		if plan.Terminal == nil {
			plan.Yield = true
		}
	}
	return plan, nil
}

func nodeExecutionsWithoutPausedNodes(
	execs []CoordinatorEnqueueSpec,
	paused map[NodeID]struct{},
) ([]CoordinatorEnqueueSpec, error) {
	filtered := make([]CoordinatorEnqueueSpec, 0, len(execs))
	for _, exec := range execs {
		nodeID := strings.TrimSpace(exec.NodeID)
		if nodeID == "" {
			metadata, err := parseCoordinatorActionRunMetadata(exec.Metadata)
			if err != nil {
				return nil, err
			}
			nodeID = metadata.NodeID
		}
		if _, found := paused[NodeID(nodeID)]; found {
			continue
		}
		filtered = append(filtered, exec)
	}
	return filtered, nil
}

func nodeCellsWithoutPausedNodes(
	cells []CoordinatorCellSpec,
	paused map[NodeID]struct{},
) []CoordinatorCellSpec {
	filtered := make([]CoordinatorCellSpec, 0, len(cells))
	for _, cell := range cells {
		if _, found := paused[cell.NodeID]; found {
			continue
		}
		filtered = append(filtered, cell)
	}
	return filtered
}
