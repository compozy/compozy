package loop

import "github.com/compozy/compozy/internal/loop/dsl"

func evaluateSourceControlNode(
	eval *controlEvalContext,
	plan *CoordinatorCompletionPlan,
	output GenerationOutput,
	node dsl.Node,
	outputs []GenerationOutput,
	outputBlobs *[]GenerationOutputBlob,
) (GenerationOutput, *CoordinatorTerminal, bool, error) {
	if isInputSourceNode(node) {
		evaluated, err := evaluateInputSourceNode(eval.run, output, node)
		return evaluated, nil, true, err
	}
	if isFileImportSourceNode(node) {
		evaluated, err := evaluateFileImportNode(
			eval.run,
			eval.generation,
			eval.resolved,
			eval.topology,
			eval.history,
			output,
			node,
			outputs,
		)
		return evaluated, nil, true, err
	}
	if isWatchSourceNode(node) {
		evaluated, terminal, err := evaluateWatchSourceNode(
			eval.ctx,
			plan,
			eval.run,
			eval.generation,
			eval.resolved,
			eval.topology,
			eval.history,
			output,
			node,
			outputs,
			eval.watchRuntime,
		)
		return evaluated, terminal, true, err
	}
	if isWatchEventsNode(node) {
		evaluated, terminal, err := evaluateWatchEventsNode(
			&watchEventsEvaluationContext{
				control:     *eval,
				plan:        plan,
				outputs:     outputs,
				outputBlobs: outputBlobs,
			},
			output,
			node,
		)
		return evaluated, terminal, true, err
	}
	return output, nil, false, nil
}
