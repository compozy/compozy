import { useIsFocused } from "expo-router";
import { useEffect, useSyncExternalStore } from "react";

import { PaywallArt } from "@/features/auth/welcome/paywall-art";
import { openSupport } from "@/lib/links";

import type { PaywallStore } from "./paywall-store";
import { PaywallView } from "./paywall-view";

/** Connects the paywall to its store while the screen is open. */
export function PaywallScreen({ store, onAccount }: { store: PaywallStore; onAccount(): void }) {
  const state = useSyncExternalStore(store.subscribe, store.getSnapshot);
  // The Account sheet covers the screen, so the art stops.
  const focused = useIsFocused();

  useEffect(() => {
    store.start();
    return store.stop;
  }, [store]);

  return (
    <PaywallView
      state={state}
      art={<PaywallArt paused={!focused} />}
      onSubscribe={product => void store.subscribeTo(product)}
      onRestore={() => void store.restore()}
      onReloadPlans={() => void store.loadPlans()}
      onCheckAgain={() => void store.checkAgain()}
      onSeePlans={store.seePlans}
      onContinue={store.finishSuccess}
      onAccount={onAccount}
      onSupport={openSupport}
    />
  );
}
