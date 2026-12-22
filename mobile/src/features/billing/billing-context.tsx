import { createContext, use, useMemo, useSyncExternalStore, type ReactNode } from "react";

import { useDataSource } from "@/data/data-source-context";
import { useSession } from "@/features/auth/session-context";

import { INITIAL_PAYWALL } from "./paywall-state";
import { holdsPaywall, PaywallStore } from "./paywall-store";

const PaywallContext = createContext<PaywallStore | null>(null);

/**
 * Keeps the purchase of the signed-in account above the router. So the navigation can ask whether
 * the paywall must stay open.
 */
export function BillingProvider({ children }: { children: ReactNode }) {
  const data = useDataSource();
  const { state, updatePlan, refresh } = useSession();
  const accountId = state.status === "signed_in" ? state.session.accountId : null;
  const store = useMemo(() => {
    if (!accountId) return null;
    return new PaywallStore({
      accountId,
      account: data.account,
      billing: data.billing,
      store: data.store,
      onPro: overview => {
        updatePlan(overview.plan);
        // This read also stores the plan for the next launch.
        void refresh();
      },
    });
  }, [accountId, data, refresh, updatePlan]);
  return <PaywallContext value={store}>{children}</PaywallContext>;
}

/** The paywall of the signed-in account. Null when signed out. */
export function usePaywallStore(): PaywallStore | null {
  return use(PaywallContext);
}

const noSubscription = () => () => undefined;

/** True while a purchase result must stay on the screen. */
export function usePaywallHold(): boolean {
  const store = usePaywallStore();
  return useSyncExternalStore(store?.subscribe ?? noSubscription, () =>
    holdsPaywall(store?.getSnapshot() ?? INITIAL_PAYWALL)
  );
}
