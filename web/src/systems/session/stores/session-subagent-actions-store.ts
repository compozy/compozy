import { createStoreLogic } from "@xstate/store";

import type { SubagentView } from "../components/subagents/types";
import type { SessionBatchResult } from "../lib/session-batch";
import type { SubagentActionScope, SubagentSelectionEntry } from "../lib/subagent-selection";

export type { SubagentActionScope } from "../lib/subagent-selection";

/** What one confirmation holds while its DELETE flies. */
export interface PendingSubagentDelete {
  subagent: SubagentView;
  scope: SubagentActionScope;
}

/** A selection's delete confirmation: every subagent it removes, and who hears the outcome. */
export interface PendingSubagentDeleteMany {
  entries: readonly SubagentSelectionEntry[];
  /** Receives the keys still selected after the run: the ones that failed. */
  onSelectionChange?: (remainingKeys: readonly string[]) => void;
}

interface SubagentActionsContext {
  pending: PendingSubagentDelete | null;
  /** The open selection delete, or null. */
  pendingMany: PendingSubagentDeleteMany | null;
  /** The last delete failure, kept beside the open confirmation. */
  failure: string | null;
  /** The row whose rename dialog is open, or null. */
  renaming: PendingSubagentDelete | null;
  /** The last rename refusal, shown in the open dialog. */
  renameFailure: string | null;
  /** A selection batch is running; one at a time. */
  batching: boolean;
  /** The open selection delete's receipts, by selection key. */
  batchResults: readonly SessionBatchResult[];
}

const closed: SubagentActionsContext = {
  pending: null,
  pendingMany: null,
  failure: null,
  renaming: null,
  renameFailure: null,
  batching: false,
  batchResults: [],
};

/**
 * The rail's subagent confirmation and batch state. One store per list host, above the
 * threads, so a dialog and its receipts survive the branch whose row opened it.
 */
export const sessionSubagentActionsLogic = createStoreLogic({
  context: (): SubagentActionsContext => closed,
  on: {
    deleteOpened: (context, { pending }: { pending: PendingSubagentDelete }) => ({
      ...context,
      pending,
      pendingMany: null,
      failure: null,
    }),
    deleteManyOpened: (context, { pendingMany }: { pendingMany: PendingSubagentDeleteMany }) => ({
      ...context,
      pending: null,
      pendingMany,
      failure: null,
      batchResults: [],
    }),
    deleteFailed: (context, { failure }: { failure: string | null }) => ({ ...context, failure }),
    deleteClosed: context => ({
      ...context,
      pending: null,
      pendingMany: null,
      failure: null,
      batchResults: [],
    }),
    batchStarted: context => ({ ...context, batching: true }),
    batchProgressed: (context, { results }: { results: readonly SessionBatchResult[] }) => ({
      ...context,
      batchResults: results,
    }),
    batchSettled: context => ({ ...context, batching: false }),
    renameOpened: (context, { renaming }: { renaming: PendingSubagentDelete }) => ({
      ...context,
      renaming,
      renameFailure: null,
    }),
    renameFailed: (context, { failure }: { failure: string | null }) => ({
      ...context,
      renameFailure: failure,
    }),
    renameClosed: context => ({ ...context, renaming: null, renameFailure: null }),
  },
});
