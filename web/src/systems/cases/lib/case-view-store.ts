/** What the reader opened and picked on one case. It lives as long as the case is on screen. */
import { createStoreLogic } from "@xstate/store";

interface CaseViewState {
  openGroups: ReadonlySet<string>;
  /** The selection whose group already opened, so a group that the reader closes stays closed. */
  revealed: string | null;
  reveals: number;
  graphPick: string | null;
}

type CaseViewEvents = {
  groupToggled: { group: string };
  groupsReplaced: { groups: readonly string[] };
  /** The address, another view or a late read selected an attempt that this group holds. */
  selectionShown: { attemptId: string; groups: readonly string[] };
  attemptRevealed: { groups: readonly string[] };
  graphPicked: { id: string | null; groups: readonly string[] };
};

const withGroups = (open: ReadonlySet<string>, groups: readonly string[]) =>
  new Set([...open, ...groups]);

export const caseViewLogic = createStoreLogic<
  CaseViewState,
  CaseViewEvents,
  never,
  { groups: readonly string[]; revealed: string | null }
>({
  context: ({ groups, revealed }) => ({
    openGroups: new Set(groups),
    revealed,
    reveals: 0,
    graphPick: null,
  }),
  on: {
    groupToggled: (context, { group }) => {
      const openGroups = new Set(context.openGroups);
      if (!openGroups.delete(group)) openGroups.add(group);
      return { ...context, openGroups };
    },
    groupsReplaced: (context, { groups }) => ({ ...context, openGroups: new Set(groups) }),
    selectionShown: (context, { attemptId, groups }) =>
      context.revealed === attemptId
        ? context
        : {
            ...context,
            revealed: attemptId,
            openGroups: withGroups(context.openGroups, groups),
          },
    attemptRevealed: (context, { groups }) => ({
      ...context,
      reveals: context.reveals + 1,
      openGroups: groups.length > 0 ? withGroups(context.openGroups, groups) : context.openGroups,
    }),
    graphPicked: (context, { id, groups }) => ({
      ...context,
      graphPick: id,
      openGroups: withGroups(context.openGroups, groups),
    }),
  },
});
