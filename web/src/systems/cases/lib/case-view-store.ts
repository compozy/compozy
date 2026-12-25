/** What the reader opened and picked on one case. It lives as long as the case is on screen. */
import { createStoreLogic } from "@xstate/store";

interface CaseViewState {
  openGroups: ReadonlySet<string>;
  /**
   * The selection and its groups that already opened, so a group that the reader closes stays closed.
   * A later page can put the selection inside one more group.
   */
  revealed: { attemptId: string; groups: readonly string[] } | null;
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
  { groups: readonly string[]; revealed: CaseViewState["revealed"] }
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
    selectionShown: (context, { attemptId, groups }) => {
      const shown = new Set(
        context.revealed?.attemptId === attemptId ? context.revealed.groups : []
      );
      const added = groups.filter(group => !shown.has(group));
      if (added.length === 0) return context;
      return {
        ...context,
        revealed: { attemptId, groups: [...shown, ...added] },
        openGroups: withGroups(context.openGroups, added),
      };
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
