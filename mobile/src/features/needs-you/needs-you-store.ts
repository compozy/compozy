import {
  buildNeedsYouQueue,
  interactionAnswerState,
  interactionReadState,
  interactionStateForRefusal,
  needsYouItemKey,
  parseTimestamp,
  permissionCardModel,
  permissionDecisionBody,
  questionAnswerBody,
  questionCardModel,
  QUESTION_INTERACTION_KIND,
  type InteractionAnswerResult,
  type InteractionReader,
  type InteractionState,
  type NeedsYouItem,
  type PermissionRequest,
} from "@compozy/client-core";
import { AppState, type NativeEventSubscription } from "react-native";

import { isSuspended, toComputerApiError } from "@/data/api-error";
import { CONNECTING_COMPUTER_STATUS, type NeedsYouApi, type RequestTarget } from "@/data/needs-you";

/** `watch` reports each change. This slow poll covers a change that it missed. */
export const NEEDS_YOU_POLL_MS = 30_000;
/**
 * The cards below move up when one shrinks or leaves. A tap in this time was meant for the
 * card that was there before, so it does nothing. This also covers a double tap (US-018.EC-3).
 */
export const MOVED_CARDS_GUARD_MS = 400;

/** Why an answer did not apply. The request still waits and the choices stay available. */
export type AnswerProblem = "queue-full" | "access-unconfirmed" | "unreachable" | "refused";

/** What this phone does with one request. */
export type AnswerPhase =
  | { kind: "idle"; problem: AnswerProblem | null }
  /** The biometric check runs (US-008.AC-2). */
  | { kind: "checking"; choice: string }
  | { kind: "sending"; choice: string }
  /** `answer` is the decision or the text that this phone sent. Null when it did not win. */
  | { kind: "settled"; state: InteractionState; answer: string | null };

export type QuestionAnswer = { choiceIndex: number } | { text: string };

/** A request with its transcript details and the state of its answer. */
export interface NeedsYouEntry {
  item: NeedsYouItem;
  permission: PermissionRequest | null;
  phase: AnswerPhase;
  /** Text of the answer field. It stays while the text is sent and after a failure. */
  draft: string;
}

export interface NeedsYouSnapshot {
  status: "loading" | "ready" | "error";
  /** The last load failed, so the requests are the last known ones. */
  stale: boolean;
  /** Oldest first. A request that the user just answered stays until the screen closes. */
  entries: readonly NeedsYouEntry[];
  /** Every request that this phone answers or answered, also after it left the queue. */
  touched: readonly NeedsYouEntry[];
  phases: ReadonlyMap<string, AnswerPhase>;
  /** Unsent answer texts by request. */
  drafts: ReadonlyMap<string, string>;
  offlineComputers: readonly { readonly id: string; readonly name: string }[];
  /** Requests that still wait: the tab badge (US-017.AC-2). */
  count: number;
  loadedAt: number;
}

/** What the request screen shows for one request ID. */
export type RequestLookup =
  | { status: "loading" }
  | { status: "unreachable" }
  | { status: "found"; entry: NeedsYouEntry }
  /** The request left before this phone read it, so only its outcome is known. */
  | { status: "outcome"; state: InteractionState; question: boolean };

/** Runs the biometric check when one is due. False stops the answer. */
export type ConfirmAnswer = () => Promise<boolean>;

export const TEXT_ANSWER_CHOICE = "text";

const IDLE: AnswerPhase = { kind: "idle", problem: null };
/** The computer refused the answer because the request changed first. */
const HTTP_CONFLICT = 409;

/** The ID of a question choice in `AnswerPhase.choice`. */
export function questionChoiceId(index: number): string {
  return `choice:${index}`;
}

export function requestTarget(item: NeedsYouItem): RequestTarget {
  return {
    computerId: item.computerId,
    workspaceId: item.session?.workspace_id ?? "",
    sessionId: item.interaction.session_id,
    requestId: item.interaction.provider_request_id,
  };
}

/** What this phone knows about its answer to one request. */
export function answerStateOf(
  snapshot: Pick<NeedsYouSnapshot, "phases" | "drafts">,
  key: string
): Pick<NeedsYouEntry, "phase" | "draft"> {
  return { phase: snapshot.phases.get(key) ?? IDLE, draft: snapshot.drafts.get(key) ?? "" };
}

/** The request in the queue, or the one that this phone answered. */
export function findEntry(snapshot: NeedsYouSnapshot, target: RequestTarget): NeedsYouEntry | null {
  const matches = ({ item: { computerId, interaction } }: NeedsYouEntry) =>
    computerId === target.computerId &&
    interaction.session_id === target.sessionId &&
    (interaction.provider_request_id === target.requestId ||
      interaction.interaction_id === target.requestId);
  return snapshot.entries.find(matches) ?? snapshot.touched.find(matches) ?? null;
}

function byAge(left: NeedsYouEntry, right: NeedsYouEntry): number {
  const age =
    parseTimestamp(left.item.interaction.created_at) -
    parseTimestamp(right.item.interaction.created_at);
  return age !== 0 ? age : left.item.key.localeCompare(right.item.key);
}

export interface NeedsYouStoreDeps {
  api: NeedsYouApi;
  selfDeviceId: string | null;
  now?: () => number;
}

/**
 * The requests of every computer and the answers of this phone. The queue, the tab badge, the
 * transcript cards, and the request screen share one store, so an answer shows in all of them.
 * It loads while someone listens and the app is in the foreground.
 */
export class NeedsYouStore {
  private readonly listeners = new Set<() => void>();
  private readonly now: () => number;
  private readonly phases = new Map<string, AnswerPhase>();
  private readonly drafts = new Map<string, string>();
  /** Requests with an answer from this phone. They stay visible after they leave the queue. */
  private readonly touched = new Map<string, NeedsYouEntry>();
  private readonly dismissed = new Set<string>();
  /** Answers that wait for the app to return. They get false when the store stops first. */
  private readonly interrupted = new Set<(returned: boolean) => void>();
  private queue: NeedsYouEntry[] = [];
  private offlineComputers: NeedsYouSnapshot["offlineComputers"] = [];
  private movedAt = Number.NEGATIVE_INFINITY;
  private inFlight: Promise<void> | null = null;
  /** The user asked for a refresh. The next load that starts takes it. */
  private readMissing = false;
  private timer: ReturnType<typeof setInterval> | null = null;
  private appState: NativeEventSubscription | null = null;
  private unwatch: (() => void) | null = null;
  private snapshot: NeedsYouSnapshot = {
    status: "loading",
    stale: false,
    entries: [],
    touched: [],
    phases: new Map(),
    drafts: new Map(),
    offlineComputers: [],
    count: 0,
    loadedAt: 0,
  };

  constructor(private readonly deps: NeedsYouStoreDeps) {
    this.now = deps.now ?? Date.now;
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    if (this.listeners.size === 1) this.start();
    return () => {
      this.listeners.delete(listener);
      if (this.listeners.size === 0) this.stop();
    };
  };

  getSnapshot = () => this.snapshot;

  private phaseOf(key: string): AnswerPhase {
    return this.phases.get(key) ?? IDLE;
  }

  /** Keeps the text of the answer field. The queue and the transcript show the same text. */
  setDraft = (entry: NeedsYouEntry, text: string) => {
    this.drafts.set(entry.item.key, text);
    this.publish();
  };

  /** Loads the requests. A second call during a load joins it, so an old list never wins. */
  load = (): Promise<void> => {
    this.inFlight ??= this.fetchList().finally(() => {
      this.inFlight = null;
    });
    return this.inFlight;
  };

  /** Loads again after the current load, for changes that load may have missed. */
  reload = async (): Promise<void> => {
    await this.inFlight;
    await this.load();
  };

  /** The user asks for a new list. It also reads the details that wait for a later read. */
  refresh = (): Promise<void> => {
    this.readMissing = true;
    return this.reload();
  };

  /** Removes the answered requests from the queue. The screen calls it when it opens and closes. */
  dismissSettled = () => {
    let changed = false;
    for (const [key, phase] of this.phases) {
      if (phase.kind !== "settled" || this.dismissed.has(key)) continue;
      this.dismissed.add(key);
      changed = true;
    }
    if (changed) this.publish();
  };

  /** Answers a permission request with one of the choices the agent offers (US-018.AC-2). */
  decide(entry: NeedsYouEntry, decision: string, confirm: ConfirmAnswer): Promise<AnswerPhase> {
    const card = permissionCardModel(entry.item.interaction, entry.permission);
    return this.send(entry, decision, decision, confirm, target =>
      this.deps.api.approve(target, permissionDecisionBody(card, decision))
    );
  }

  /** Answers a question with one choice or one text (US-019). */
  answer(
    entry: NeedsYouEntry,
    answer: QuestionAnswer,
    confirm: ConfirmAnswer
  ): Promise<AnswerPhase> {
    const card = questionCardModel(entry.item.interaction);
    const body = questionAnswerBody(card, answer);
    if (!body) return Promise.resolve(this.phaseOf(entry.item.key));
    const byChoice = "choiceIndex" in answer;
    const choice = byChoice ? questionChoiceId(answer.choiceIndex) : TEXT_ANSWER_CHOICE;
    const text = byChoice
      ? (card.choices.find(option => option.index === answer.choiceIndex)?.label ?? null)
      : answer.text.trim();
    return this.send(entry, choice, text, confirm, target => this.deps.api.answer(target, body));
  }

  /** Reads one request that is not in the queue, for example after a tap on an old notification. */
  async lookUp(target: RequestTarget): Promise<RequestLookup> {
    const known = findEntry(this.snapshot, target);
    if (known?.phase.kind === "settled") return { status: "found", entry: known };
    try {
      const record = await this.deps.api.read(target);
      const state = interactionReadState(record.read, await this.reader(record.read.resolved_by));
      if (state.kind === "pending" && record.interaction) {
        const { interaction, session, computerName, permission } = record;
        const key = needsYouItemKey(target.computerId, interaction);
        const item: NeedsYouItem = {
          key,
          computerId: target.computerId,
          computerName,
          session: {
            ...session,
            id: target.sessionId,
            workspace_id: session?.workspace_id ?? target.workspaceId,
          },
          interaction,
        };
        const answer = answerStateOf(this.snapshot, key);
        return { status: "found", entry: { item, permission, ...answer } };
      }
      const question = record.read.kind === QUESTION_INTERACTION_KIND;
      return { status: "outcome", state, question };
    } catch (error) {
      const state = refusedState(error);
      return state ? { status: "outcome", state, question: false } : { status: "unreachable" };
    }
  }

  /** One answer at a time for each request: check, send, then read the outcome. */
  private async send(
    entry: NeedsYouEntry,
    choice: string,
    answer: string | null,
    confirm: ConfirmAnswer,
    call: (target: RequestTarget) => Promise<InteractionAnswerResult>
  ): Promise<AnswerPhase> {
    const { key } = entry.item;
    const current = this.phaseOf(key);
    const justMoved = this.now() - this.movedAt < MOVED_CARDS_GUARD_MS;
    if (current.kind !== "idle" || justMoved) return current;

    this.touched.set(key, entry);
    this.setPhase(key, { kind: "checking", choice });
    const confirmed = await confirm().catch(() => false);
    if (!confirmed) return this.setPhase(key, IDLE);

    this.setPhase(key, { kind: "sending", choice });
    const phase = await this.outcomeOf(requestTarget(entry.item), call, answer);
    this.setPhase(key, phase);
    void this.reload();
    return phase;
  }

  private async outcomeOf(
    target: RequestTarget,
    call: (target: RequestTarget) => Promise<InteractionAnswerResult>,
    answer: string | null
  ): Promise<AnswerPhase> {
    try {
      const result = await this.deliver(() => call(target));
      const state = interactionAnswerState(result, await this.reader(result.resolved_by));
      if (state.kind === "queue-full") return { kind: "idle", problem: "queue-full" };
      return { kind: "settled", state, answer: state.kind === "answered" ? answer : null };
    } catch (error) {
      const state = refusedState(error) ?? (await this.conflictState(target, error));
      if (state) return { kind: "settled", state, answer: null };
      return { kind: "idle", problem: problemOf(error) };
    }
  }

  /**
   * Sends an answer one more time when the background stopped it. The user already gave it, and the
   * computer knows an answer that it got before.
   */
  private async deliver<T>(call: () => Promise<T>): Promise<T> {
    try {
      return await call();
    } catch (error) {
      if (!isSuspended(error) || !(await this.returned())) throw error;
    }
    return call();
  }

  /** True when the app is active again. The error can arrive after the app is back. */
  private returned(): Promise<boolean> {
    if (!this.appState) return Promise.resolve(false);
    if (AppState.currentState === "active") return Promise.resolve(true);
    return new Promise(resolve => this.interrupted.add(resolve));
  }

  private releaseInterrupted(returned: boolean) {
    for (const release of this.interrupted) release(returned);
    this.interrupted.clear();
  }

  /** After a conflict, the stored outcome says who answered first (US-018.EC-1). */
  private async conflictState(
    target: RequestTarget,
    error: unknown
  ): Promise<InteractionState | null> {
    if (toComputerApiError(error).status !== HTTP_CONFLICT) return null;
    try {
      const { read } = await this.deps.api.read(target);
      const state = interactionReadState(read, await this.reader(read.resolved_by));
      return state.kind === "pending" ? null : state;
    } catch (cause) {
      return refusedState(cause);
    }
  }

  /** Loads the device names only when another device answered. */
  private async reader(resolvedBy: string | null | undefined): Promise<InteractionReader> {
    const { selfDeviceId, api } = this.deps;
    const other = resolvedBy?.startsWith("device:") && resolvedBy !== `device:${selfDeviceId}`;
    if (!other) return { selfDeviceId };
    // Without the names the card says "on another device".
    const names = await api.deviceNames().catch(() => new Map<string, string>());
    return { selfDeviceId, deviceNameOf: id => names.get(id) };
  }

  private async fetchList(): Promise<void> {
    const { readMissing } = this;
    this.readMissing = false;
    try {
      const computers = await this.deps.api.list({ readMissing });
      const queue = buildNeedsYouQueue(computers);
      const permissions = new Map(
        computers.map(({ computer, permissions: requests }) => [computer.id, requests])
      );
      this.queue = queue.items.map(item => ({
        item,
        permission: permissions.get(item.computerId)?.get(item.key) ?? null,
        phase: IDLE,
        draft: "",
      }));
      this.offlineComputers = queue.offlineComputers;
      this.dropGoneProblems();
      // At launch the connections still open. "Nothing needs you" is not known before they do.
      const connecting =
        this.snapshot.status !== "ready" &&
        queue.items.length === 0 &&
        computers.some(({ computer }) => computer.status === CONNECTING_COMPUTER_STATUS);
      const status = connecting ? "loading" : "ready";
      this.publish({ status, stale: false, loadedAt: this.now() });
    } catch (error) {
      // The app went to the background. It loads again when it returns.
      if (isSuspended(error)) return;
      // Keep the last list and mark it as old, so it never looks live.
      this.publish(this.snapshot.status === "ready" ? { stale: true } : { status: "error" });
    }
  }

  /** A failed answer keeps its card while its computer is offline. After that, the queue decides. */
  private dropGoneProblems() {
    const offline = new Set(this.offlineComputers.map(({ id }) => id));
    for (const [key, { item }] of this.touched) {
      if (this.phaseOf(key).kind === "idle" && !offline.has(item.computerId)) {
        this.touched.delete(key);
      }
    }
  }

  private setPhase(key: string, phase: AnswerPhase): AnswerPhase {
    this.phases.set(key, phase);
    if (phase.kind === "settled") {
      this.movedAt = this.now();
      this.drafts.delete(key);
    }
    if (phase.kind === "idle" && !phase.problem) this.touched.delete(key);
    this.publish();
    return phase;
  }

  private withAnswer = (entry: NeedsYouEntry): NeedsYouEntry => ({
    ...entry,
    phase: this.phaseOf(entry.item.key),
    draft: this.drafts.get(entry.item.key) ?? "",
  });

  private publish(patch: Partial<NeedsYouSnapshot> = {}) {
    const listed = new Set(this.queue.map(entry => entry.item.key));
    const kept = [...this.touched.values()].filter(entry => !listed.has(entry.item.key));
    const entries = [...this.queue, ...kept]
      .filter(entry => !this.dismissed.has(entry.item.key))
      .map(this.withAnswer)
      .sort(byAge);
    const moved = this.snapshot.entries.some(
      (entry, index) => entries[index]?.item.key !== entry.item.key
    );
    if (moved) this.movedAt = this.now();
    this.snapshot = {
      ...this.snapshot,
      ...patch,
      entries,
      touched: [...this.touched.values()].map(this.withAnswer),
      phases: new Map(this.phases),
      drafts: new Map(this.drafts),
      offlineComputers: this.offlineComputers,
      count: entries.filter(entry => entry.phase.kind !== "settled").length,
    };
    for (const listener of this.listeners) listener();
  }

  private start() {
    this.resume();
    this.appState = AppState.addEventListener("change", next => {
      if (next === "active") this.resume();
      else if (next === "background") this.pause();
    });
  }

  private stop() {
    this.pause();
    this.appState?.remove();
    this.appState = null;
    this.releaseInterrupted(false);
  }

  private resume() {
    this.unwatch ??= this.deps.api.watch(() => void this.reload());
    this.timer ??= setInterval(() => void this.load(), NEEDS_YOU_POLL_MS);
    this.releaseInterrupted(true);
    void this.load();
  }

  private pause() {
    this.unwatch?.();
    this.unwatch = null;
    if (this.timer) clearInterval(this.timer);
    this.timer = null;
  }
}

/** The state that a refusal proves, such as "no longer available". Null for other errors. */
function refusedState(error: unknown): InteractionState | null {
  const { status, code } = toComputerApiError(error);
  return interactionStateForRefusal({ status, code });
}

function problemOf(error: unknown): AnswerProblem {
  const { status, code } = toComputerApiError(error);
  if (code === "access_unconfirmed") return "access-unconfirmed";
  return status === 0 ? "unreachable" : "refused";
}
