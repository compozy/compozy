import { createStoreLogic } from "@xstate/store";

interface SessionListShownRowsContext {
  /** The session of each row on screen (`sessionRowKey`), by the block of rows that shows it. */
  readonly blocks: Readonly<Record<string, readonly string[]>>;
}

/**
 * The sessions that a list has on screen. Each block reads its own pages, so only the blocks
 * together know it. A block leaves when it folds or unmounts.
 */
export const sessionListShownRowsLogic = createStoreLogic({
  context: (): SessionListShownRowsContext => ({ blocks: {} }),
  on: {
    shown: (context, { block, rowKeys }: { block: string; rowKeys: readonly string[] }) => ({
      blocks: { ...context.blocks, [block]: rowKeys },
    }),
    left: (context, { block }: { block: string }) => {
      if (!(block in context.blocks)) return context;
      const { [block]: _left, ...blocks } = context.blocks;
      return { blocks };
    },
  },
});
