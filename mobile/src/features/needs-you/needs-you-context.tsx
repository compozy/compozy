import { QUESTION_INTERACTION_KIND } from "@compozy/client-core";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_needs_you";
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
import { AccessibilityInfo } from "react-native";

import { useDataSource } from "@/data/data-source-context";
import type { RequestTarget } from "@/data/needs-you";
import { useSession } from "@/features/auth/session-context";
import { useAppLock } from "@/features/lock/app-lock-provider";
import { haptic } from "@/lib/haptics";

import { announcement } from "./interaction-copy";
import {
  NeedsYouStore,
  answerStateOf,
  findEntry,
  type AnswerPhase,
  type ConfirmAnswer,
  type NeedsYouEntry,
  type NeedsYouSnapshot,
  type QuestionAnswer,
  type RequestLookup,
} from "./needs-you-store";
import { isReach } from "./request-entry";

interface NeedsYouContextValue {
  contentVisible?: boolean;
  store: NeedsYouStore;
  /** Runs the biometric check when the last one is older than 1 minute (US-008.AC-2). */
  confirm: ConfirmAnswer;
}

const NeedsYouContext = createContext<NeedsYouContextValue | null>(null);

/** Holds the store for a tree. Stories pass their own store and a check that always passes. */
export function NeedsYouStoreProvider({
  store,
  confirm,
  contentVisible = true,
  children,
}: NeedsYouContextValue & { children: ReactNode }) {
  const value = useMemo(
    () => ({ store, confirm, contentVisible }),
    [store, confirm, contentVisible]
  );
  return <NeedsYouContext value={value}>{children}</NeedsYouContext>;
}

/**
 * Shares the pending requests with the tab badge, the queue, and the transcript. It needs the
 * app lock above it. Another account or device gets a new store, so no request crosses over.
 */
export function NeedsYouProvider({ children }: { children: ReactNode }) {
  const { needsYou } = useDataSource();
  const { state } = useSession();
  const { confirm, contentVisible } = useAppLock();
  const selfDeviceId = state.status === "signed_in" ? state.session.deviceId : null;
  const store = useMemo(
    () => new NeedsYouStore({ api: needsYou, selfDeviceId }),
    [needsYou, selfDeviceId]
  );
  // The check runs after a tap, so its prompt takes the language of that moment.
  const confirmAnswer = useCallback(
    () => confirm(m.mobile_needs_you_confirm_answer({}, { locale: getLocale() })),
    [confirm]
  );
  return (
    <NeedsYouStoreProvider store={store} confirm={confirmAnswer} contentVisible={contentVisible}>
      {children}
    </NeedsYouStoreProvider>
  );
}

export function useHeldContext() {
  return use(NeedsYouContext);
}

function useNeedsYouContext(): NeedsYouContextValue {
  const value = use(NeedsYouContext);
  if (!value) throw new Error("The needs-you hooks need a NeedsYouProvider above them.");
  return value;
}

export function useNeedsYouSnapshot(): NeedsYouSnapshot {
  const { store } = useNeedsYouContext();
  return useSyncExternalStore(store.subscribe, store.getSnapshot);
}

/** Requests that wait for an answer, for the tab badge (US-017.AC-2). */
export function useNeedsYouCount(): number {
  const { store } = useNeedsYouContext();
  return useSyncExternalStore(store.subscribe, () => store.getSnapshot().count);
}

export interface AnswerActions {
  decide(entry: NeedsYouEntry, decision: string): Promise<AnswerPhase>;
  answer(entry: NeedsYouEntry, answer: QuestionAnswer): Promise<AnswerPhase>;
  /** Keeps the text of the answer field. */
  setDraft(entry: NeedsYouEntry, text: NeedsYouEntry["draft"]): void;
}

/** Answers a request: the biometric check, the call, and the outcome as speech and haptics. */
export function useAnswerActions(): AnswerActions {
  const { store, confirm } = useNeedsYouContext();
  return useMemo(() => {
    const announce = (entry: NeedsYouEntry, phase: AnswerPhase) => {
      const text = announcement(
        phase,
        {
          question: entry.item.interaction.kind === QUESTION_INTERACTION_KIND,
          reach: isReach(entry),
          computerName: entry.item.computerName,
        },
        getLocale()
      );
      if (phase.kind === "settled") {
        haptic(phase.state.kind === "answered" ? "success" : "error");
      } else if (phase.kind === "idle" && phase.problem) haptic("error");
      if (text) AccessibilityInfo.announceForAccessibility(text);
      return phase;
    };
    return {
      decide: async (entry, decision) =>
        announce(entry, await store.decide(entry, decision, confirm)),
      answer: async (entry, answer) => announce(entry, await store.answer(entry, answer, confirm)),
      setDraft: store.setDraft,
    };
  }, [store, confirm]);
}

/** The queue with its refresh state. */
export function useNeedsYouQueue() {
  const { store } = useNeedsYouContext();
  const snapshot = useNeedsYouSnapshot();
  const [refreshing, setRefreshing] = useState(false);
  const refresh = useCallback(async () => {
    setRefreshing(true);
    store.dismissSettled();
    await store.refresh().finally(() => setRefreshing(false));
  }, [store]);
  return { snapshot, refreshing, refresh, dismissSettled: store.dismissSettled };
}

/**
 * Tells whether a request needs no answer now: this phone answered it, or its computer says that it
 * ended. False when the computer does not say.
 */
export function useRequestEnded(): (target: RequestTarget) => Promise<boolean> {
  const { store } = useNeedsYouContext();
  return useCallback(
    async (target: RequestTarget) => {
      const snapshot = store.getSnapshot();
      const entry = findEntry(snapshot, target);
      if (entry?.held?.operation)
        return ["resolved", "unavailable"].includes(entry.held.operation.state);
      if (entry) return entry.phase.kind === "settled";
      const silent = [...snapshot.offlineComputers, ...snapshot.unreadComputers];
      if (silent.some(({ id }) => id === target.computerId)) return false;
      const lookup = await store.lookUp(target);
      if (lookup.status === "rule-changed") return true;
      if (lookup.status === "found" && lookup.entry.held?.operation)
        return lookup.entry.held.operation.state === "resolved";
      if (lookup.status === "found" && lookup.entry.held?.approval)
        return lookup.entry.held.approval.approval_status !== "pending";
      return lookup.status === "outcome" && lookup.state.kind !== "pending";
    },
    [store]
  );
}

const LOADING: RequestLookup = { status: "loading" };

/** Keep only this open card mounted while its computer is offline. Drafts live in the card. */
function useListedRequest(
  store: NeedsYouStore,
  snapshot: NeedsYouSnapshot,
  target: RequestTarget,
  key: string
) {
  const listed = findEntry(snapshot, target);
  const [last, setLast] = useState<{
    store: NeedsYouStore;
    key: string;
    entry: NeedsYouEntry;
  } | null>(null);
  if (listed?.held && last?.entry !== listed) setLast({ store, key, entry: listed });
  if (listed || !last) return listed;
  if (
    last.store === store &&
    last.key === key &&
    snapshot.offlineComputers.some(({ id }) => id === target.computerId)
  )
    return last.entry;
  setLast(null);
  return null;
}

/** One request by its ID. It reads the computer when the queue does not have the request. */
export function useRequest(target: RequestTarget): { lookup: RequestLookup; retry(): void } {
  const { store } = useNeedsYouContext();
  const snapshot = useNeedsYouSnapshot();
  const { computerId, workspaceId, sessionId, requestId } = target;
  const [attempt, setAttempt] = useState(0);
  const [round, setRound] = useState(0);
  const [read, setRead] = useState({ key: "", lookup: LOADING, loadedAt: 0 });
  // Another request, or "Try again", shows the loading state. A repeated read does not.
  const key = JSON.stringify([attempt, computerId, workspaceId, sessionId, requestId]);
  const lookup = read.key === key ? read.lookup : LOADING;
  const { loadedAt } = snapshot;
  const listed = useListedRequest(store, snapshot, target, key);
  const needsRead = !listed && snapshot.status !== "loading";
  // A notification can open the app before the computer connects. The next load tries again.
  const readAgain = needsRead && lookup.status === "unreachable" && loadedAt > read.loadedAt;

  if (readAgain && round !== loadedAt) setRound(loadedAt);

  useEffect(() => {
    if (!needsRead) return;
    let current = true;
    const startedAt = store.getSnapshot().loadedAt;
    void store.lookUp({ computerId, workspaceId, sessionId, requestId }).then(result => {
      if (current) setRead({ key, lookup: result, loadedAt: startedAt });
    });
    return () => {
      current = false;
    };
  }, [store, needsRead, round, key, computerId, workspaceId, sessionId, requestId]);

  const retry = useCallback(() => setAttempt(value => value + 1), []);
  if (listed) return { lookup: { status: "found", entry: listed }, retry };
  if (lookup.status !== "found") return { lookup, retry };
  const answer = answerStateOf(snapshot, lookup.entry.item.key);
  return { lookup: { status: "found", entry: { ...lookup.entry, ...answer } }, retry };
}
