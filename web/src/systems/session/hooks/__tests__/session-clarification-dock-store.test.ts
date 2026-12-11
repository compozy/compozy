import { describe, expect, it } from "vitest";

import { createSessionClarificationDockLogic } from "../session-clarification-dock-store";

// Suite: session clarification dock selection
// Invariant: marking is local domain state owned by the dock store; marking toggles
// never submit and the marked order survives until the question changes.
describe("session clarification dock store", () => {
  it("Should mark and unmark a choice in the order it was marked", () => {
    const store = createSessionClarificationDockLogic().createStore();

    store.trigger.choiceToggled({ index: 2 });
    store.trigger.choiceToggled({ index: 0 });
    expect(store.getSnapshot().context.selectedIndices).toEqual([2, 0]);

    store.trigger.choiceToggled({ index: 2 });
    expect(store.getSnapshot().context.selectedIndices).toEqual([0]);
  });

  it("Should start every mounted question with no marked choices", () => {
    const first = createSessionClarificationDockLogic().createStore();
    const second = createSessionClarificationDockLogic().createStore();

    first.trigger.choiceToggled({ index: 1 });

    expect(first.getSnapshot().context.selectedIndices).toEqual([1]);
    expect(second.getSnapshot().context.selectedIndices).toEqual([]);
  });
});
