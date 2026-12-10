package loop

import (
	"time"

	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
)

func dependenciesSucceededForOutput(
	graph dsl.Graph,
	topology controlTopology,
	outputs []GenerationOutput,
	output GenerationOutput,
) bool {
	nodeID := dsl.NodeID(output.NodeID)
	if fanOutID, ok := topology.isCollectForFanOut(nodeID); ok {
		return collectDependenciesReady(graph, topology, outputs, fanOutID, output)
	}
	outputMap := generationOutputMap(outputs)
	for _, dependency := range topology.dependencies[nodeID] {
		dependencyOutput, ok := dependencyOutputForNode(topology, outputMap, nodeID, dependency, output.ItemIndex)
		if !ok || !generationOutputSatisfiesDependency(dependencyOutput.Status) {
			return false
		}
	}
	return true
}

func generationOutputSatisfiesDependency(status string) bool {
	return status == generationOutputSucceeded || status == generationOutputPartial
}

func dependencyOutputForNode(
	topology controlTopology,
	outputs map[generationOutputKey]GenerationOutput,
	nodeID dsl.NodeID,
	dependency dsl.NodeID,
	itemIndex int,
) (GenerationOutput, bool) {
	if topology.sameFanOutBody(nodeID, dependency) {
		output, ok := outputs[generationOutputKey{nodeID: string(dependency), itemIndex: itemIndex}]
		return output, ok
	}
	output, ok := outputs[generationOutputKey{nodeID: string(dependency), itemIndex: 0}]
	return output, ok
}

func fanOutOutputBranchIndexes(outputs []GenerationOutput, fanOutID dsl.NodeID) ([]int, bool) {
	for _, output := range outputs {
		if output.NodeID != string(fanOutID) || output.ItemIndex != 0 {
			continue
		}
		materialization, ok, err := parseFanOutMaterialization(generationOutputRuntimePayload(output))
		if err != nil || !ok {
			return nil, false
		}
		return fanOutBranchIndexes(materialization), true
	}
	return nil, false
}

func fanOutSlotAvailable(
	graph dsl.Graph,
	topology controlTopology,
	outputs []GenerationOutput,
	output GenerationOutput,
) bool {
	fanOutID, inScope := topology.inFanOutBody(dsl.NodeID(output.NodeID))
	if !inScope {
		return true
	}
	if branchStarted(topology, outputs, fanOutID, output.ItemIndex) {
		return true
	}
	limit := fanOutMaxParallel(outputs, fanOutID)
	if limit <= 0 {
		limit = 1
	}
	active := 0
	branchIndexes, ok := fanOutOutputBranchIndexes(outputs, fanOutID)
	if !ok {
		return false
	}
	for _, itemIndex := range branchIndexes {
		if branchStarted(topology, outputs, fanOutID, itemIndex) &&
			!branchComplete(graph, topology, outputs, fanOutID, itemIndex) {
			active++
		}
	}
	return active < limit
}

func branchStarted(
	topology controlTopology,
	outputs []GenerationOutput,
	fanOutID dsl.NodeID,
	itemIndex int,
) bool {
	scope := topology.fanOutScopes[fanOutID]
	for _, output := range outputs {
		if output.ItemIndex != itemIndex {
			continue
		}
		if _, ok := scope.body[dsl.NodeID(output.NodeID)]; !ok {
			continue
		}
		if output.Status != generationOutputPending {
			return true
		}
	}
	return false
}

func branchComplete(
	graph dsl.Graph,
	topology controlTopology,
	outputs []GenerationOutput,
	fanOutID dsl.NodeID,
	itemIndex int,
) bool {
	scope := topology.fanOutScopes[fanOutID]
	outputMap := generationOutputMap(outputs)
	for nodeID := range scope.body {
		if !graphNodeExists(graph, nodeID) {
			continue
		}
		output, ok := outputMap[generationOutputKey{nodeID: string(nodeID), itemIndex: itemIndex}]
		if !ok || !generationOutputTerminal(output.Status) {
			return false
		}
	}
	return true
}

func fanOutMaxParallel(outputs []GenerationOutput, fanOutID dsl.NodeID) int {
	for _, output := range outputs {
		if output.NodeID != string(fanOutID) || output.ItemIndex != 0 {
			continue
		}
		materialization, ok, err := parseFanOutMaterialization(generationOutputRuntimePayload(output))
		if err != nil || !ok {
			return 0
		}
		return materialization.MaxParallel
	}
	return 0
}

func appendReadyNodeRunsControlAware(
	plan *CoordinatorCompletionPlan,
	run Run,
	generation int,
	resolved *ResolvedDefinition,
	topology controlTopology,
	gatesEnabled bool,
	outputs []GenerationOutput,
	scheduledAt time.Time,
) error {
	indexes := generationOutputIndexMap(outputs)
	for _, output := range sortedGenerationOutputs(outputs) {
		if output.Status != generationOutputPending {
			continue
		}
		node, ok := graphNode(resolved.Definition.Graph, dsl.NodeID(output.NodeID))
		if !ok || isCoordinatorOwnedNodeWithGates(node, gatesEnabled) {
			continue
		}
		if !dependenciesSucceededForOutput(resolved.Definition.Graph, topology, outputs, output) {
			continue
		}
		if !fanOutSlotAvailable(resolved.Definition.Graph, topology, outputs, output) {
			continue
		}
		metadata, err := coordinatorNodeMetadataForOutput(run, generation, node, topology, outputs, output)
		if err != nil {
			return err
		}
		kind := execution.KindWorker
		var goalControlEpoch *int64
		runID := NodeCellAttemptRunID(
			run.ID, generation, string(node.ID), output.ItemIndex, output.Attempt,
		)
		idempotencyKey := NodeCellAttemptIdempotencyKey(
			run.ID, generation, string(node.ID), output.ItemIndex, output.Attempt,
		)
		if dsl.ActionKind(node.Kind) == dsl.ActionGoal {
			kind = execution.KindGoalSegment
			goalControlEpoch = new(initialGoalSegmentEpoch)
			runID = GoalSegmentRunID(run.ID, generation, node.ID, output.ItemIndex, initialGoalSegmentEpoch)
			idempotencyKey = GoalSegmentIdempotencyKey(
				run.ID,
				generation,
				node.ID,
				output.ItemIndex,
				initialGoalSegmentEpoch,
			)
		}
		output.Status = generationOutputEnqueued
		output.ExecutionID = runID
		if output.FirstScheduledAt == nil {
			output.FirstScheduledAt = new(scheduledAt.UTC())
		}
		key := generationOutputKey{nodeID: output.NodeID, itemIndex: output.ItemIndex}
		if idx, exists := indexes[key]; exists {
			outputs[idx] = output
		}
		plan.NodeExecutions = append(plan.NodeExecutions, CoordinatorEnqueueSpec{
			ExecutionID:      runID,
			Kind:             kind,
			LoopRunID:        string(run.ID),
			Generation:       new(generation),
			NodeID:           string(node.ID),
			ItemIndex:        new(output.ItemIndex),
			Attempt:          output.Attempt,
			CellEpoch:        output.Epoch,
			GoalControlEpoch: goalControlEpoch,
			IdempotencyKey:   idempotencyKey,
			Metadata:         metadata,
		})
	}
	return nil
}

func allGenerationOutputsSucceededControlAware(
	graph dsl.Graph,
	topology controlTopology,
	outputs []GenerationOutput,
) bool {
	if len(graph.Nodes) == 0 {
		return false
	}
	outputMap := generationOutputMap(outputs)
	for _, node := range graph.Nodes {
		if fanOutID, inFanOut := topology.inFanOutBody(node.ID); inFanOut {
			fanOutOutput, fanOutOutputExists := outputMap[generationOutputKey{
				nodeID:    string(fanOutID),
				itemIndex: 0,
			}]
			if fanOutOutputExists && outputRefMarksSkippedRoute(fanOutOutput.OutputRef) {
				continue
			}
			if fanOutCollectSettled(topology, outputMap, fanOutID) {
				continue
			}
			branchIndexes, ok := fanOutOutputBranchIndexes(outputs, fanOutID)
			if !ok {
				return false
			}
			for _, itemIndex := range branchIndexes {
				output, ok := outputMap[generationOutputKey{nodeID: string(node.ID), itemIndex: itemIndex}]
				if !ok || output.Status != generationOutputSucceeded {
					return false
				}
			}
			continue
		}
		output, ok := outputMap[generationOutputKey{nodeID: string(node.ID), itemIndex: 0}]
		if !ok || output.Status != generationOutputSucceeded && output.Status != generationOutputPartial {
			return false
		}
	}
	return true
}

func graphNodeExists(graph dsl.Graph, nodeID dsl.NodeID) bool {
	_, ok := graphNode(graph, nodeID)
	return ok
}
