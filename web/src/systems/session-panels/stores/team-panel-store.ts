import { createStoreLogic } from "@xstate/store";

import type { TeamActivityView, TeamFocus } from "../lib/team-run/types";

interface TeamPanelContext {
  /** The member view that covers the tab. */
  member: string | null;
  /** The last request of one surface to another tab. */
  focus: TeamFocus | null;
  /** Number of requests so far, so each one has its own key. */
  requests: number;
  /** The form of the limits is open, or it opens when Overview has it. */
  limits: boolean;
}

/** The navigation of one open team panel. The selected tab stays in the right region. */
export const teamPanelLogic = createStoreLogic({
  context: (): TeamPanelContext => ({
    member: null,
    focus: null,
    requests: 0,
    limits: false,
  }),
  on: {
    memberOpened: (context, { name }: { name: string }) => ({ ...context, member: name }),
    memberClosed: context => (context.member === null ? undefined : { ...context, member: null }),
    /** The tabs show again. A tab that the operator selects has no request of another surface. */
    tabRequested: context =>
      context.member === null && !context.limits && context.focus === null
        ? undefined
        : { ...context, member: null, limits: false, focus: null },
    limitsRequested: context => ({ ...context, member: null, limits: true }),
    limitsClosed: context => (context.limits ? { ...context, limits: false } : undefined),
    needRequested: (context, { need }: { need: string }) => ({
      member: null,
      limits: false,
      requests: context.requests + 1,
      focus: { tab: "overview" as const, key: context.requests + 1, need },
    }),
    activityRequested: (
      context,
      target: { view?: TeamActivityView; at?: number; turn?: string }
    ) => ({
      member: null,
      limits: false,
      requests: context.requests + 1,
      focus: {
        tab: "activity" as const,
        key: context.requests + 1,
        view: target.view,
        at: target.at,
        turn: target.turn,
      },
    }),
    messagesRequested: (context, target: { message?: number; to?: string }) => ({
      member: null,
      limits: false,
      requests: context.requests + 1,
      focus: { tab: "messages" as const, key: context.requests + 1, ...target },
    }),
  },
});

export type TeamPanelStore = ReturnType<typeof teamPanelLogic.createStore>;
