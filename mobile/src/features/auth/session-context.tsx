import {
  createContext,
  use,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { AppState } from "react-native";

import type { StoreSource } from "@/data/account";
import { useDataSource } from "@/data/data-source-context";
import type { AccountSession, PlanName, SignedOutReason } from "@/data/types";

/** What the sign-in screen tells about the sign-out. The screen owns the words. */
export type SignOutNotice =
  /** The cloud did not confirm the sign-out (Business Rule 1). */
  | { kind: "revoke_failed" }
  /** The account is being deleted. A subscription of a store continues. */
  | { kind: "deleted"; storeSubscription: StoreSource | null };

export type SessionState =
  | { status: "loading" }
  /** No `reason`: the app started without a session. */
  | { status: "signed_out"; reason?: SignedOutReason; notice?: SignOutNotice | null }
  /** `restored`: the session was stored before this launch, so app lock applies at once. */
  | { status: "signed_in"; session: AccountSession; restored?: boolean };

interface SessionContextValue {
  state: SessionState;
  completeSignIn(session: AccountSession): void;
  signOut(): Promise<void>;
  /** Reads the account from the cloud again. A failed read changes nothing. */
  refresh(): Promise<void>;
  /** Takes the plan of a newer cloud read. */
  updatePlan(plan: PlanName): void;
  /** The cloud accepted the deletion, and the data source deleted the local account. */
  completeDeletion(storeSubscription: StoreSource | null): void;
}

const SessionContext = createContext<SessionContextValue | null>(null);

export function SessionProvider({
  children,
  initial,
}: {
  children: ReactNode;
  initial?: SessionState;
}) {
  const { auth } = useDataSource();
  const [state, setState] = useState<SessionState>(initial ?? { status: "loading" });
  const deviceId = state.status === "signed_in" ? state.session.deviceId : null;
  /** Number of the newest cloud read. An older answer must not undo a newer plan. */
  const newestRead = useRef(0);

  useEffect(() => {
    if (initial) return;
    let active = true;
    const finish = (session: AccountSession | null) => {
      if (!active) return;
      // A revocation can arrive first. It wins over the stored session.
      setState(current => {
        if (current.status !== "loading") return current;
        return session
          ? { status: "signed_in", session, restored: true }
          : { status: "signed_out" };
      });
    };
    // An unreadable stored session cannot be used. The user signs in again.
    auth.restore().then(finish, () => finish(null));
    return () => {
      active = false;
    };
  }, [auth, initial]);

  // US-007.AC-2: another device revoked this phone.
  useEffect(
    () =>
      auth.onRevoked(() =>
        setState(current =>
          current.status === "signed_out" ? current : { status: "signed_out", reason: "revoked" }
        )
      ),
    [auth]
  );

  const refresh = useCallback(async () => {
    newestRead.current += 1;
    const read = newestRead.current;
    const session = await auth.refresh().catch(() => null);
    if (!session || read !== newestRead.current) return;
    setState(current =>
      current.status === "signed_in" && current.session.deviceId === session.deviceId
        ? { ...current, session }
        : current
    );
  }, [auth]);

  // The plan can change on the web. The app reads it at the start of a session and on each return.
  useEffect(() => {
    if (!deviceId) return;
    void refresh();
    const subscription = AppState.addEventListener("change", next => {
      if (next === "active") void refresh();
    });
    return () => subscription.remove();
  }, [deviceId, refresh]);

  const completeSignIn = useCallback((session: AccountSession) => {
    setState({ status: "signed_in", session });
  }, []);

  const signOut = useCallback(async () => {
    const { revoked } = await auth.signOut();
    setState({
      status: "signed_out",
      reason: "user",
      notice: revoked ? null : { kind: "revoke_failed" },
    });
  }, [auth]);

  const updatePlan = useCallback((plan: PlanName) => {
    newestRead.current += 1;
    setState(current =>
      current.status === "signed_in" && current.session.plan !== plan
        ? { ...current, session: { ...current.session, plan } }
        : current
    );
  }, []);

  // The deletion also revokes this phone. This result wins over a revocation that arrives first.
  const completeDeletion = useCallback((storeSubscription: StoreSource | null) => {
    setState({
      status: "signed_out",
      reason: "deleted",
      notice: { kind: "deleted", storeSubscription },
    });
  }, []);

  const value = useMemo(
    () => ({ state, completeSignIn, signOut, refresh, updatePlan, completeDeletion }),
    [state, completeSignIn, signOut, refresh, updatePlan, completeDeletion]
  );
  return <SessionContext value={value}>{children}</SessionContext>;
}

export function useSession(): SessionContextValue {
  const value = use(SessionContext);
  if (!value) throw new Error("useSession needs a SessionProvider above it.");
  return value;
}

/** The signed-in account. Only screens behind the sign-in gate call it. */
export function useAccount(): AccountSession {
  const { state } = useSession();
  if (state.status !== "signed_in") throw new Error("useAccount needs a signed-in session.");
  return state.session;
}
