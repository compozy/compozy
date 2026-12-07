import { createStoreLogic } from "@xstate/store";

import type { SessionBatchResult } from "../lib/session-batch";
import type { SubagentSelectionEntry } from "../lib/subagent-selection";

interface SessionDeleteSubagentsContext {
  /** The selection's subagents that the open session delete confirmation removes. */
  entries: readonly SubagentSelectionEntry[];
  /** Their receipts, by selection key, across the runs of one confirmation. */
  results: readonly SessionBatchResult[];
  /** A subagent run is in flight; one at a time. */
  running: boolean;
}

/**
 * The subagent half of a session delete confirmation. One store per lifecycle host, so its
 * rows and receipts live as long as the confirmation does.
 */
export const sessionDeleteSubagentsLogic = createStoreLogic({
  context: (): SessionDeleteSubagentsContext => ({ entries: [], results: [], running: false }),
  on: {
    entriesSet: (context, { entries }: { entries: readonly SubagentSelectionEntry[] }) => ({
      ...context,
      entries,
      results: [],
    }),
    runStarted: context => ({ ...context, running: true }),
    resultsChanged: (context, { results }: { results: readonly SessionBatchResult[] }) => ({
      ...context,
      results,
    }),
    runSettled: context => ({ ...context, running: false }),
  },
});
