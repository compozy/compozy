package loop

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/loop/dsl"
)

func appendCoordinatorArtifactsForOutputs(
	plan *CoordinatorCompletionPlan,
	run Run,
	generation int,
	graph dsl.Graph,
	topology controlTopology,
	gatesEnabled bool,
	outputs []GenerationOutput,
) error {
	return appendCoordinatorCellsForOutputs(
		plan,
		run,
		generation,
		graph,
		topology,
		gatesEnabled,
		outputs,
	)
}

func appendCoordinatorCellsForOutputs(
	plan *CoordinatorCompletionPlan,
	run Run,
	generation int,
	graph dsl.Graph,
	topology controlTopology,
	gatesEnabled bool,
	outputs []GenerationOutput,
) error {
	existing := make(map[generationOutputKey]struct{}, len(plan.NodeCells))
	for _, spec := range plan.NodeCells {
		existing[generationOutputKey{nodeID: string(spec.NodeID), itemIndex: spec.ItemIndex}] = struct{}{}
	}
	planned := coordinatorPlannedNodeCells(plan.NodeExecutions)
	for _, output := range sortedGenerationOutputs(outputs) {
		if GenerationOutputStatusParked(output.Status) {
			continue
		}
		if _, parked := requiredParkedProducerOutput(graph, topology, outputs, output); parked {
			continue
		}
		node, ok := graphNode(graph, dsl.NodeID(output.NodeID))
		if !ok {
			continue
		}
		if isCoordinatorOwnedNodeWithGates(node, gatesEnabled) {
			continue
		}
		key := generationOutputKey{nodeID: string(node.ID), itemIndex: output.ItemIndex}
		if _, ok := planned[key]; !ok {
			continue
		}
		if _, ok := existing[key]; ok {
			continue
		}
		metadata, err := coordinatorNodeMetadataForOutput(run, generation, node, topology, outputs, output)
		if err != nil {
			return err
		}
		plan.NodeCells = append(plan.NodeCells, CoordinatorCellSpec{
			CellID:     coordinatorNodeCellID(run.ID, generation, node.ID, output.ItemIndex),
			Generation: generation,
			NodeID:     node.ID,
			ItemIndex:  output.ItemIndex,
			Label:      fmt.Sprintf("Loop %s node %s", run.LoopName, node.ID),
			Metadata:   metadata,
		})
		existing[key] = struct{}{}
	}
	return nil
}

func coordinatorPlannedNodeCells(execs []CoordinatorEnqueueSpec) map[generationOutputKey]struct{} {
	cells := make(map[generationOutputKey]struct{}, len(execs))
	for _, exec := range execs {
		nodeID := strings.TrimSpace(exec.NodeID)
		if nodeID == "" || exec.ItemIndex == nil {
			continue
		}
		cells[generationOutputKey{nodeID: nodeID, itemIndex: *exec.ItemIndex}] = struct{}{}
	}
	return cells
}

func coordinatorNodeMetadataForOutput(
	run Run,
	generation int,
	node dsl.Node,
	topology controlTopology,
	outputs []GenerationOutput,
	output GenerationOutput,
) (json.RawMessage, error) {
	item, hasItem, err := fanOutItemForOutput(topology, outputs, node.ID, output.ItemIndex)
	if err != nil {
		return nil, err
	}
	metadata, err := coordinatorNodeMetadataWithFanOutItem(
		run,
		generation,
		node,
		output.ItemIndex,
		output.Attempt,
		output.Epoch,
		item,
		hasItem,
	)
	if err != nil {
		return nil, err
	}
	if node.Review == nil || !OutputRefLooksContentAddressed(output.OutputRef) {
		return metadata, nil
	}
	var payload map[string]any
	if err := json.Unmarshal(metadata, &payload); err != nil {
		return nil, fmt.Errorf("loop: decode reviewed node metadata for %s: %w", node.ID, err)
	}
	payload["reviewed_params_ref"] = output.OutputRef
	metadata, err = json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("loop: marshal reviewed node metadata for %s: %w", node.ID, err)
	}
	return metadata, nil
}

func fanOutItemForOutput(
	topology controlTopology,
	outputs []GenerationOutput,
	nodeID dsl.NodeID,
	itemIndex int,
) (any, bool, error) {
	fanOutID, ok := topology.inFanOutBody(nodeID)
	if !ok {
		return nil, false, nil
	}
	return fanOutItem(outputs, fanOutID, itemIndex)
}
