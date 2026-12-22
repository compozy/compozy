import { useCallback, useReducer, useRef } from "react";

import { useDataSource } from "@/data/data-source-context";
import type { AuthProvider, SignedOutReason } from "@/data/types";

import { useSession } from "./session-context";
import { initialSignInState, signInReducer } from "./sign-in-state";

/** Runs the sign-in flow against the data source and hands the session to the app. */
export function useSignIn(notice?: SignedOutReason) {
  const data = useDataSource();
  const { completeSignIn } = useSession();
  const [state, dispatch] = useReducer(signInReducer, notice, initialSignInState);
  const lastProvider = useRef<AuthProvider>("apple");
  const inFlight = useRef(false);

  const start = useCallback(
    async (provider: AuthProvider) => {
      if (inFlight.current) return;
      inFlight.current = true;
      lastProvider.current = provider;
      dispatch({ type: "start", provider });
      try {
        const outcome = await data.auth.signIn(provider, {
          onProviderReturned: () => dispatch({ type: "provider_returned" }),
        });
        dispatch({ type: "result", outcome });
        if (outcome.kind === "signed_in") completeSignIn(outcome.session);
      } catch {
        dispatch({ type: "result", outcome: { kind: "error", error: "unknown" } });
      } finally {
        inFlight.current = false;
      }
    },
    [data, completeSignIn]
  );

  const retry = useCallback(() => {
    void start(lastProvider.current);
  }, [start]);

  return { state, start, retry };
}
