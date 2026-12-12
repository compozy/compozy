import { createStoreLogic } from "@xstate/store";

interface SessionClarificationDockContext {
  /** Indices marked on a multiple question, in the order the operator marked them. */
  selectedIndices: readonly number[];
}

type SessionClarificationDockEventPayloadMap = {
  choiceToggled: { index: number };
};

/**
 * Selection state for the clarification dock's multiple question. The dock owns
 * one store per mounted question, so resolving or replacing the question resets
 * the marks without a second copy of the selection lifecycle.
 */
export function createSessionClarificationDockLogic() {
  return createStoreLogic<SessionClarificationDockContext, SessionClarificationDockEventPayloadMap>(
    {
      context: { selectedIndices: [] },
      on: {
        choiceToggled: (context, event) => ({
          selectedIndices: context.selectedIndices.includes(event.index)
            ? context.selectedIndices.filter(marked => marked !== event.index)
            : [...context.selectedIndices, event.index],
        }),
      },
    }
  );
}
