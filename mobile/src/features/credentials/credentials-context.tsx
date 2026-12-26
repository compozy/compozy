import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_credentials";
import {
  createContext,
  use,
  useCallback,
  useEffect,
  useMemo,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from "react";
import { AccessibilityInfo, Alert } from "react-native";

import type { CredentialsApi } from "@/data/credentials";
import { useDataSource } from "@/data/data-source-context";
import { useSession } from "@/features/auth/session-context";
import { useAppLock } from "@/features/lock/app-lock-provider";
import { haptic } from "@/lib/haptics";

import { approveReason, problemText, resultText } from "./credential-copy";
import {
  CredentialStore,
  belongsTo,
  requestKey,
  type ApprovalScope,
  type CredentialSnapshot,
  type PasswordRequest,
  type WhileChecking,
} from "./credential-store";

interface CredentialsContextValue {
  store: CredentialStore;
  api: CredentialsApi;
  whileChecking: WhileChecking;
}

const CredentialsContext = createContext<CredentialsContextValue | null>(null);

/** Holds the store for a tree. Stories and tests pass their own store. */
export function CredentialStoreProvider({
  store,
  api,
  whileChecking,
  children,
}: CredentialsContextValue & { children: ReactNode }) {
  const value = useMemo(() => ({ store, api, whileChecking }), [store, api, whileChecking]);
  return <CredentialsContext value={value}>{children}</CredentialsContext>;
}

/**
 * Shares the 1Password requests with the tab badge, the queue, and the sessions. It needs the app
 * lock above it. Another account or device gets a new store, so no request crosses over.
 */
export function CredentialsProvider({ children }: { children: ReactNode }) {
  const { credentials } = useDataSource();
  const { state } = useSession();
  const { whileChecking } = useAppLock();
  const selfDeviceId = state.status === "signed_in" ? state.session.deviceId : null;
  const store = useMemo(
    () => new CredentialStore(credentials, selfDeviceId),
    [credentials, selfDeviceId]
  );
  return (
    <CredentialStoreProvider store={store} api={credentials} whileChecking={whileChecking}>
      {children}
    </CredentialStoreProvider>
  );
}

export function useCredentials(): CredentialsContextValue {
  const value = use(CredentialsContext);
  if (!value) throw new Error("The password hooks need a CredentialsProvider above them.");
  return value;
}

export function useCredentialSnapshot(): CredentialSnapshot {
  const { store } = useCredentials();
  return useSyncExternalStore(store.subscribe, store.getSnapshot);
}

/** Password requests that wait for a person, for the tab badge. */
export function usePasswordCount(): number {
  const { store } = useCredentials();
  return useSyncExternalStore(store.subscribe, () => store.getSnapshot().count);
}

/** The requests of one session and of its subagents, oldest first. */
export function useSessionPasswords({
  computerId,
  sessionId,
}: {
  computerId: string;
  sessionId: string;
}): PasswordRequest[] {
  return useCredentialSnapshot().requests.filter(
    entry => entry.computerId === computerId && belongsTo(entry, sessionId)
  );
}

export interface PasswordActions {
  approve(entry: PasswordRequest, scope: ApprovalScope): Promise<void>;
  deny(entry: PasswordRequest): Promise<void>;
  revoke(entry: PasswordRequest): Promise<void>;
}

/** Decides a request: the system check, the call, and the result as speech and haptics. */
export function usePasswordActions(): PasswordActions {
  const { store, whileChecking } = useCredentials();
  return useMemo(() => {
    const report = (key: string) => {
      const entry = store.getSnapshot().requests.find(request => request.key === key);
      if (!entry) return;
      const { phase, request, computerName } = entry;
      if (phase.kind === "ready" && phase.problem) {
        haptic("error");
        AccessibilityInfo.announceForAccessibility(
          problemText(phase.problem, computerName, getLocale())
        );
      } else if (phase.kind === "settled") {
        haptic(phase.here ? "success" : "error");
        AccessibilityInfo.announceForAccessibility(
          resultText(request, phase.here, getLocale()).title
        );
      }
    };
    return {
      approve: async (entry, scope) => {
        if (!entry.subject) return;
        const locale = getLocale();
        const text = {
          reason: approveReason(entry.subject, entry.computerName, locale),
          cancel: m.mobile_credentials_cancel({}, { locale }),
        };
        await store.approve(entry.key, scope, text, whileChecking);
        report(entry.key);
      },
      deny: async entry => {
        await store.deny(entry.key);
        report(entry.key);
      },
      revoke: async entry => {
        try {
          await store.revoke(entry.key);
          report(entry.key);
        } catch {
          revokeFailed(entry.computerName);
        }
      },
    };
  }, [store, whileChecking]);
}

/** The access can still be open, so the failure of a revoke never passes in silence. */
export function revokeFailed(computer: string): void {
  const options = { locale: getLocale() };
  Alert.alert(
    m.mobile_credentials_revoke_failed({}, options),
    m.mobile_credentials_revoke_failed_text({ computer }, options)
  );
}

/** Tells whether a request of a notification needs no decision now. */
export function usePasswordRequestEnded(): (target: {
  computerId: string;
  requestId: string;
}) => Promise<boolean> {
  const { store } = useCredentials();
  return useCallback(({ computerId, requestId }) => store.hasEnded(computerId, requestId), [store]);
}

export type PasswordLookup =
  | { status: "loading" }
  | { status: "found"; entry: PasswordRequest }
  | { status: "gone" }
  | { status: "unreachable" };

/** One request by its ID. It reads the computer when the queue does not have the request. */
export function usePasswordRequest(
  computerId: string,
  requestId: string
): { lookup: PasswordLookup; retry(): void } {
  const { store } = useCredentials();
  const { requests, computers } = useCredentialSnapshot();
  const key = requestKey(computerId, requestId);
  const listed = requests.find(entry => entry.key === key);
  // The queue drops an ended request, and this screen still shows its result.
  const [last, setLast] = useState(listed);
  if (listed && listed !== last) setLast(listed);
  const shown = listed ?? (last?.key === key ? last : undefined);
  const [attempt, setAttempt] = useState(0);
  // A notification can open the app before the computer connects. The connection starts a new read.
  const online = computers.some(computer => computer.id === computerId && computer.online);
  const read = JSON.stringify([key, attempt, online]);
  const [answer, setAnswer] = useState<{ read: string; status: "gone" | "unreachable" }>();
  const needsRead = !shown;

  useEffect(() => {
    if (!needsRead) return;
    let current = true;
    void store.open(computerId, requestId).then(
      entry => {
        if (current && !entry) setAnswer({ read, status: "gone" });
      },
      () => {
        if (current) setAnswer({ read, status: "unreachable" });
      }
    );
    return () => {
      current = false;
    };
  }, [store, computerId, requestId, needsRead, read]);

  const retry = useCallback(() => setAttempt(value => value + 1), []);
  if (shown) return { lookup: { status: "found", entry: shown }, retry };
  if (answer?.read === read) return { lookup: { status: answer.status }, retry };
  return { lookup: { status: "loading" }, retry };
}
