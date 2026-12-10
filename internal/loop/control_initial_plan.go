package loop

import "github.com/compozy/compozy/internal/loop/dsl"

func newInitialControlCoordinatorPlan(
	run Run,
	generation int,
	graph dsl.Graph,
	topology controlTopology,
	gatesEnabled bool,
	outputs []GenerationOutput,
) (CoordinatorCompletionPlan, error) {
	plan := CoordinatorCompletionPlan{
		NodeCells:      make([]CoordinatorCellSpec, 0, len(graph.Nodes)),
		NodeExecutions: make([]CoordinatorEnqueueSpec, 0, len(graph.Nodes)),
		Snapshot: GenerationSnapshot{
			LoopRunID:  string(run.ID),
			Generation: generation,
		},
	}
	if err := appendCoordinatorCellsForOutputs(
		&plan,
		run,
		generation,
		graph,
		topology,
		gatesEnabled,
		outputs,
	); err != nil {
		return CoordinatorCompletionPlan{}, err
	}
	return plan, nil
}
