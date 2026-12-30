import { createStoreLogic } from "@xstate/store";

import { PROVIDER_USAGE_ALL_TAB } from "../lib/view-model";

export type ProviderUsageView = "accounts" | "windows";

interface ProviderUsageViewContext {
  tab: string;
  view: ProviderUsageView;
  /** Periods from now, in the reset windows. */
  page: number;
  /** `null` while the search is closed. */
  query: string | null;
  openId: string | null;
  /** The row a reset window sent the operator to: it takes the focus once. */
  revealedId: string | null;
}

/** What one open panel shows. It starts over each time the panel opens. */
export const providerUsageViewLogic = createStoreLogic({
  context: (): ProviderUsageViewContext => ({
    tab: PROVIDER_USAGE_ALL_TAB,
    view: "accounts",
    page: 0,
    query: null,
    openId: null,
    revealedId: null,
  }),
  on: {
    tabSelected: (context, { tab }: { tab: string }) => ({ ...context, tab, openId: null }),
    viewChanged: (context, { view }: { view: ProviderUsageView }) => ({ ...context, view }),
    pageChanged: (context, { page }: { page: number }) => ({
      ...context,
      page: Math.max(0, page),
    }),
    queryChanged: (context, { query }: { query: string | null }) => ({ ...context, query }),
    rowOpened: (context, { id, open }: { id: string; open: boolean }) => ({
      ...context,
      openId: open ? id : context.openId === id ? null : context.openId,
    }),
    rowRevealed: (context, { id }: { id: string }) => ({
      ...context,
      view: "accounts" as const,
      openId: id,
      revealedId: id,
    }),
    revealSettled: context => ({ ...context, revealedId: null }),
  },
});
