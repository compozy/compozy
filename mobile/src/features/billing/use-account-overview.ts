import { useFocusEffect } from "expo-router";
import { useCallback, useRef, useState } from "react";
import { AppState } from "react-native";

import { useDataSource } from "@/data/data-source-context";
import { useSession } from "@/features/auth/session-context";

import type { OverviewState } from "./subscription-section";

/**
 * Reads the plan and the subscription when the screen opens and each time the app returns, for
 * example from the store page. It also gives the plan to the session, so a lapse opens the paywall.
 */
export function useAccountOverview() {
  const { account } = useDataSource();
  const { updatePlan } = useSession();
  const [state, setState] = useState<OverviewState>({ status: "loading" });
  const latest = useRef(0);

  const reload = useCallback(async () => {
    latest.current += 1;
    const call = latest.current;
    try {
      const overview = await account.get();
      if (call !== latest.current) return;
      setState({ status: "ready", overview });
      updatePlan(overview.plan);
    } catch {
      if (call !== latest.current) return;
      // The last answer is better than an error row.
      setState(current => (current.status === "ready" ? current : { status: "error" }));
    }
  }, [account, updatePlan]);

  useFocusEffect(
    useCallback(() => {
      void reload();
      const subscription = AppState.addEventListener("change", next => {
        if (next === "active") void reload();
      });
      return () => {
        subscription.remove();
        // An answer that arrives after the screen closes changes nothing.
        latest.current += 1;
      };
    }, [reload])
  );

  const retry = useCallback(() => {
    setState({ status: "loading" });
    void reload();
  }, [reload]);

  return { state, reload, retry };
}
