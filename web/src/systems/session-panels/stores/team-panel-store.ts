import { createStoreLogic } from "@xstate/store";

import type { TeamActivityView, TeamFocus } from "../lib/team-run/types";

interface TeamPanelContext {
  /** The member view that covers the tab. */
  member: string | null;
  /** The last request of one surface to another tab. */
  focus: TeamFocus | null;
  /** The form of the limits is open, or it opens when Overview has it. */
  limits: boolean;
}

function nextKey(context: TeamPanelContext): number {
  return (context.focus?.key ?? 0) + 1;
}

/** The navigation of one open team panel. The selected tab stays in the right region. */
export const teamPanelLogic = createStoreLogic({
  context: (): TeamPanelContext => ({ member: null, focus: null, limits: false }),
  on: {
    memberOpened: (context, { name }: { name: string }) => ({ ...context, member: name }),
    memberClosed: context => (context.member === null ? undefined : { ...context, member: null }),
    /** The tabs show again. */
    tabRequested: context =>
      context.member === null && !context.limits
        ? undefined
        : { ...context, member: null, limits: false },
    limitsRequested: context => ({ ...context, member: null, limits: true }),
    limitsClosed: context => (context.limits ? { ...context, limits: false } : undefined),
    activityRequested: (
      context,
      target: { view?: TeamActivityView; at?: number; turn?: string }
    ) => ({
      member: null,
      limits: false,
      focus: {
        tab: "activity" as const,
        key: nextKey(context),
        view: target.view,
        at: target.at,
        turn: target.turn,
      },
    }),
    messageRequested: (context, { message }: { message: number }) => ({
      member: null,
      limits: false,
      focus: { tab: "messages" as const, key: nextKey(context), message },
    }),
  },
});

export type TeamPanelStore = ReturnType<typeof teamPanelLogic.createStore>;
