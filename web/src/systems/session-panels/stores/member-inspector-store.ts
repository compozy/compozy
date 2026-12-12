import { createStoreLogic } from "@xstate/store";

interface MemberSelection {
  sessionId: string;
  member?: string;
}

/** Only the original identity survives a reconnect. The live roster supplies all details. */
export const memberInspectorLogic = createStoreLogic({
  context: (): { selection: MemberSelection | null } => ({ selection: null }),
  on: {
    select: (context, { selection }: { selection: MemberSelection }) => {
      if (context.selection || !selection.sessionId) return;
      return { selection };
    },
    close: () => ({ selection: null }),
  },
});

export type MemberInspectorStore = ReturnType<typeof memberInspectorLogic.createStore>;
