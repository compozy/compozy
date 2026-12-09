package loop

func noOpCoordinatorPlan(run Run) CoordinatorCompletionPlan {
	return terminalCoordinatorPlan(run, &CoordinatorTerminal{
		Status: string(StatusNoOp),
		Cause:  string(TransitionCauseContract),
	})
}

func terminalCoordinatorPlan(run Run, terminal *CoordinatorTerminal) CoordinatorCompletionPlan {
	return CoordinatorCompletionPlan{
		Snapshot: GenerationSnapshot{
			LoopRunID:  string(run.ID),
			Generation: max(1, run.Generation),
		},
		Terminal: terminal,
	}
}
