import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_billing";
import { useCallback, useRef, useState } from "react";
import { Alert } from "react-native";

import { useDataSource } from "@/data/data-source-context";
import { useAccount } from "@/features/auth/session-context";

import { noticeText, type PaywallNotice } from "./paywall-state";
import { readPlanAfterStore } from "./paywall-store";

/** Settings → Restore purchases. The result shows in a native alert (US-005). */
export function useRestorePurchases(onRestored: () => void | Promise<void>) {
  const { account, billing, store } = useDataSource();
  const { accountId } = useAccount();
  const [restoring, setRestoring] = useState(false);
  const inFlight = useRef(false);

  const run = useCallback(async (): Promise<PaywallNotice | "restored"> => {
    const outcome = await store.restore(accountId);
    if (outcome.kind === "none") return "restore_none";
    if (outcome.kind === "other_account") return "other_account";
    if (outcome.kind === "failed") {
      return outcome.reason === "offline" ? "offline" : "restore_failed";
    }
    const overview = await readPlanAfterStore(billing, account);
    if (!overview) return "offline";
    void onRestored();
    return "restored";
  }, [account, accountId, billing, onRestored, store]);

  const restore = useCallback(async () => {
    if (inFlight.current) return;
    inFlight.current = true;
    setRestoring(true);
    const result = await run()
      .catch(() => "restore_failed" as const)
      .finally(() => {
        inFlight.current = false;
        setRestoring(false);
      });
    const locale = getLocale();
    Alert.alert(
      m.mobile_billing_restore({}, { locale }),
      result === "restored" ? m.mobile_billing_restored({}, { locale }) : noticeText(result, locale)
    );
  }, [run]);

  return { restoring, restore };
}
