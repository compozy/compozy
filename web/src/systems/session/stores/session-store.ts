import type { SessionPromptRuntimeSnapshot } from "../contexts/session-prompt-runtime-context-value";
import { createStore } from "@xstate/store";
import { z } from "zod";

import type { SessionGoalCommandResult } from "../types";

export interface SessionGoalFeedback {
  command?: string;
  errorVisible: boolean;
  result: SessionGoalCommandResult;
}

/**
 * A message typed before its session existed, waiting for the session to accept
 * prompts. `claimed` is what makes delivery exactly-once: the sender flips it
 * before touching the runtime, so a repeated attempt finds nothing to do.
 */
export interface SessionFirstPrompt {
  text: string;
  claimed: boolean;
  files?: File[];
  runtime?: SessionPromptRuntimeSnapshot;
}

export interface SessionStoreContext {
  drafts: Record<string, string>;
  promptRefusals: Record<string, string>;
  firstPrompts: Record<string, SessionFirstPrompt>;
  goalFeedback: Record<string, SessionGoalFeedback>;
  liveTailSuppressions: Record<string, number>;
}

export const SESSION_DRAFTS_STORAGE_KEY = "compozy:session:drafts:v1";

interface SessionDraftStorageEnvelope {
  drafts: Record<string, string>;
  version: 1;
}

/**
 * Draft slots no surface reads any more. The empty-desktop prompt once shared
 * one slot across projects; it is now kept per project, so the shared slot is
 * dropped on load rather than guessed onto whichever project happens to open.
 */
const RETIRED_DRAFT_SLOTS: ReadonlySet<string> = new Set(["desktop:new-session"]);

function normalizedDrafts(value: object): Record<string, string> {
  return Object.fromEntries(
    Object.entries(value).filter(
      (entry): entry is [string, string] =>
        entry[0].length > 0 &&
        !RETIRED_DRAFT_SLOTS.has(entry[0]) &&
        typeof entry[1] === "string" &&
        entry[1].length > 0
    )
  );
}

/** The drafts of one stored value, or null when the value cannot be read as this version. */
function draftsFromStorageValue(value: string | null): Record<string, string> | null {
  if (!value) return {};

  try {
    const parsed: unknown = JSON.parse(value);
    if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) return null;
    const envelope = parsed as Partial<SessionDraftStorageEnvelope>;
    const { drafts } = envelope;
    if (typeof drafts !== "object" || drafts === null || Array.isArray(drafts)) return null;
    return envelope.version === 1 ? normalizedDrafts(drafts) : null;
  } catch (error) {
    console.error("Failed to read persisted session drafts", error);
    return null;
  }
}

function readPersistedDrafts(): Record<string, string> | null {
  if (typeof window === "undefined") return {};
  try {
    return draftsFromStorageValue(window.localStorage.getItem(SESSION_DRAFTS_STORAGE_KEY));
  } catch (error) {
    console.error("Failed to access persisted session drafts", error);
    return null;
  }
}

/** Returns whether storage now holds `drafts`. */
function writePersistedDrafts(drafts: Record<string, string>): boolean {
  if (typeof window === "undefined") return true;
  try {
    if (Object.keys(drafts).length === 0) {
      window.localStorage.removeItem(SESSION_DRAFTS_STORAGE_KEY);
      return true;
    }
    const envelope: SessionDraftStorageEnvelope = { drafts, version: 1 };
    window.localStorage.setItem(SESSION_DRAFTS_STORAGE_KEY, JSON.stringify(envelope));
    return true;
  } catch (error) {
    console.error("Failed to persist session drafts", error);
    return false;
  }
}

const initialSessionContext: SessionStoreContext = {
  drafts: readPersistedDrafts() ?? {},
  promptRefusals: {},
  firstPrompts: {},
  goalFeedback: {},
  liveTailSuppressions: {},
};

export const sessionStore = createStore({
  schemas: {
    emitted: {
      goalDraftCompleted: z.object({ sessionId: z.string(), text: z.string() }),
      composerTextAppended: z.object({ sessionId: z.string(), text: z.string() }),
      composerSubmissionAccepted: z.object({ sessionId: z.string() }),
    },
  },
  context: initialSessionContext,
  on: {
    /** Forwards the proposal to composer subscribers without persisting draft state. */
    goalDraftCompleted: (context, event: { sessionId: string; text: string }, enqueue) => {
      enqueue.emit.goalDraftCompleted(event);
      return context;
    },
    /** Adds text to the session's composer draft and focuses it ("Send to main", S6). */
    composerTextAppended: (context, event: { sessionId: string; text: string }, enqueue) => {
      enqueue.emit.composerTextAppended(event);
      return context;
    },
    composerPromptRefused: (context, event: { sessionId: string; reason: string }) => ({
      ...context,
      promptRefusals: { ...context.promptRefusals, [event.sessionId]: event.reason },
    }),
    composerPromptRefusalDismissed: (context, event: { sessionId: string }) => {
      const promptRefusals = withoutSessionValue(context.promptRefusals, event.sessionId);
      if (promptRefusals === context.promptRefusals) return;
      return { ...context, promptRefusals };
    },
    allDraftsDiscarded: context => {
      if (
        Object.keys(context.drafts).length === 0 &&
        Object.keys(context.promptRefusals).length === 0
      ) {
        return;
      }
      return { ...context, drafts: {}, promptRefusals: {} };
    },
    composerDraftChanged: (context, event: { sessionId: string; text: string }) => {
      if (!event.text) {
        return discardSessionDraft(context, event.sessionId);
      }
      if (context.drafts[event.sessionId] === event.text) {
        return;
      }
      return { ...context, drafts: { ...context.drafts, [event.sessionId]: event.text } };
    },
    /** Keeps only what the operator typed after the sent text, which must leave storage at once. */
    composerSubmissionAccepted: (
      context,
      event: { sessionId: string; remainder: string },
      enqueue
    ) => {
      enqueue.emit.composerSubmissionAccepted({ sessionId: event.sessionId });
      if (!event.remainder) return discardSessionDraft(context, event.sessionId) ?? context;
      if (context.drafts[event.sessionId] === event.remainder) return context;
      return { ...context, drafts: { ...context.drafts, [event.sessionId]: event.remainder } };
    },
    composerDraftDiscarded: (context, event: { sessionId: string }) =>
      discardSessionDraft(context, event.sessionId),
    firstPromptQueued: (
      context,
      event: {
        sessionId: string;
        text: string;
        files?: File[];
        runtime?: SessionPromptRuntimeSnapshot;
      }
    ) => {
      if (event.text.trim() === "" && !event.files?.length) {
        return;
      }
      return {
        ...context,
        firstPrompts: {
          ...context.firstPrompts,
          [event.sessionId]: {
            text: event.text,
            claimed: false,
            ...(event.files?.length ? { files: event.files } : {}),
            ...(event.runtime ? { runtime: event.runtime } : {}),
          },
        },
      };
    },
    firstPromptClaimed: (context, event: { sessionId: string }) => {
      const prompt = context.firstPrompts[event.sessionId];
      if (!prompt || prompt.claimed) {
        return;
      }
      return {
        ...context,
        firstPrompts: {
          ...context.firstPrompts,
          [event.sessionId]: { ...prompt, claimed: true },
        },
      };
    },
    firstPromptReleased: (context, event: { sessionId: string }) => {
      const prompt = context.firstPrompts[event.sessionId];
      if (!prompt?.claimed) return;
      return {
        ...context,
        firstPrompts: {
          ...context.firstPrompts,
          [event.sessionId]: { ...prompt, claimed: false },
        },
      };
    },
    firstPromptSent: (context, event: { sessionId: string }) =>
      discardFirstPrompt(context, event.sessionId),
    firstPromptRecovered: (context, event: { sessionId: string }) => {
      const prompt = context.firstPrompts[event.sessionId];
      if (!prompt) {
        return;
      }
      // The runtime refused the message, so it becomes an ordinary draft: the
      // operator sees exactly what they typed and decides whether to send it.
      return {
        ...context,
        drafts: { ...context.drafts, [event.sessionId]: prompt.text },
        firstPrompts: withoutSessionValue(context.firstPrompts, event.sessionId),
      };
    },
    persistedDraftsHydrated: (context, event: { drafts: Record<string, string> }) => {
      if (stringRecordsEqual(context.drafts, event.drafts)) return;
      return { ...context, drafts: event.drafts };
    },
    goalCommandReported: (
      context,
      event: { command?: string; result: SessionGoalCommandResult; sessionId: string }
    ) => {
      const previous = context.goalFeedback[event.sessionId];
      const command = event.command ?? previous?.command;
      const feedback: SessionGoalFeedback = {
        errorVisible: event.result.outcome === "error",
        result: event.result,
        ...(command === undefined ? {} : { command }),
      };
      return {
        ...context,
        goalFeedback: { ...context.goalFeedback, [event.sessionId]: feedback },
      };
    },
    goalErrorAcknowledged: (context, event: { sessionId: string }) => {
      const feedback = context.goalFeedback[event.sessionId];
      if (!feedback?.errorVisible) {
        return;
      }
      return {
        ...context,
        goalFeedback: {
          ...context.goalFeedback,
          [event.sessionId]: { ...feedback, errorVisible: false },
        },
      };
    },
    sessionLiveTailResumed: (context, event: { sessionId: string }) => {
      const owners = context.liveTailSuppressions[event.sessionId] ?? 0;
      if (owners === 0) return;
      if (owners > 1) {
        return {
          ...context,
          liveTailSuppressions: {
            ...context.liveTailSuppressions,
            [event.sessionId]: owners - 1,
          },
        };
      }
      return {
        ...context,
        liveTailSuppressions: withoutSessionValue(context.liveTailSuppressions, event.sessionId),
      };
    },
    sessionLiveTailSuspended: (context, event: { sessionId: string }) => {
      return {
        ...context,
        liveTailSuppressions: {
          ...context.liveTailSuppressions,
          [event.sessionId]: (context.liveTailSuppressions[event.sessionId] ?? 0) + 1,
        },
      };
    },
    sessionInteractionRemoved: (context, event: { sessionId: string }) => {
      const drafts = withoutSessionValue(context.drafts, event.sessionId);
      const firstPrompts = withoutSessionValue(context.firstPrompts, event.sessionId);
      const goalFeedback = withoutSessionValue(context.goalFeedback, event.sessionId);
      const promptRefusals = withoutSessionValue(context.promptRefusals, event.sessionId);
      if (
        drafts === context.drafts &&
        firstPrompts === context.firstPrompts &&
        goalFeedback === context.goalFeedback &&
        promptRefusals === context.promptRefusals
      ) {
        return;
      }
      return { ...context, drafts, firstPrompts, goalFeedback, promptRefusals };
    },
  },
});

/** A write serializes every stored draft, so typing waits for this pause before it pays for one. */
const DRAFT_WRITE_DELAY_MS = 300;
/** Typing without a pause still writes this often, which bounds what a crash can lose. */
const DRAFT_WRITE_MAX_WAIT_MS = 2_000;

let observedDrafts = sessionStore.getSnapshot().context.drafts;
/** What storage held when this window last read or wrote it, without the changes that wait here. */
let storedDrafts = observedDrafts;
let draftPauseTimer: ReturnType<typeof setTimeout> | undefined;
let draftMaxWaitTimer: ReturnType<typeof setTimeout> | undefined;
/** Sessions whose draft changed here and is not in storage yet. */
const unwrittenDrafts = new Set<string>();

function flushDraftWrite(): void {
  clearTimeout(draftPauseTimer);
  clearTimeout(draftMaxWaitTimer);
  draftMaxWaitTimer = undefined;
  if (unwrittenDrafts.size === 0) return;
  // Another window may have written since the last `storage` event. Unreadable storage has nothing
  // to keep, so all drafts of this window replace it.
  const drafts = mergeUnwrittenDrafts() ?? observedDrafts;
  // A refused write stays pending, so another window's drafts never replace its text.
  if (!writePersistedDrafts(drafts)) return;
  storedDrafts = drafts;
  unwrittenDrafts.clear();
}

/**
 * Reads storage and puts the changes this window has not written yet on top, or returns null when
 * storage cannot be read. Text that waits here wins over another window's text, which can be older.
 * It also stays when another window removes the draft, because that window sent or discarded the
 * stored text and never saw this one. Only the stored text itself must not come back.
 */
function mergeUnwrittenDrafts(): Record<string, string> | null {
  const persisted = readPersistedDrafts();
  if (!persisted) return null;
  for (const [sessionId, stored] of Object.entries(storedDrafts)) {
    if (!(sessionId in persisted) && observedDrafts[sessionId] === stored) {
      unwrittenDrafts.delete(sessionId);
    }
  }
  storedDrafts = persisted;
  const drafts = { ...persisted };
  for (const sessionId of unwrittenDrafts) {
    const text = observedDrafts[sessionId];
    if (text === undefined) delete drafts[sessionId];
    else drafts[sessionId] = text;
  }
  return drafts;
}

sessionStore.subscribe(snapshot => {
  const { drafts } = snapshot.context;
  if (drafts === observedDrafts) return;
  const previous = observedDrafts;
  observedDrafts = drafts;
  let discarded = false;
  for (const sessionId of Object.keys(previous)) {
    if (sessionId in drafts) continue;
    unwrittenDrafts.add(sessionId);
    discarded = true;
  }
  for (const [sessionId, text] of Object.entries(drafts)) {
    if (previous[sessionId] !== text) unwrittenDrafts.add(sessionId);
  }
  // A sent or discarded draft must not come back after a reload.
  if (discarded) {
    flushDraftWrite();
    return;
  }
  clearTimeout(draftPauseTimer);
  draftPauseTimer = setTimeout(flushDraftWrite, DRAFT_WRITE_DELAY_MS);
  draftMaxWaitTimer ??= setTimeout(flushDraftWrite, DRAFT_WRITE_MAX_WAIT_MS);
});

sessionStore.on("composerSubmissionAccepted", flushDraftWrite);

/** Takes the drafts that another window wrote. */
function hydrateStoredDrafts(): void {
  const drafts = mergeUnwrittenDrafts();
  if (!drafts) return;
  // Storage already holds what the other window wrote: observing it here schedules no write.
  observedDrafts = drafts;
  sessionStore.trigger.persistedDraftsHydrated({ drafts });
}

if (typeof window !== "undefined") {
  window.addEventListener("storage", event => {
    // A cleared storage has no key. The event can be older than a write of this window, so storage
    // itself is the source.
    if (event.key === null || event.key === SESSION_DRAFTS_STORAGE_KEY) hydrateStoredDrafts();
  });
  // A page that the browser kept for Back or Forward received no storage event while it was away.
  window.addEventListener("pageshow", event => {
    if (event.persisted) hydrateStoredDrafts();
  });
  window.addEventListener("pagehide", flushDraftWrite);
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "hidden") flushDraftWrite();
  });
}

export type SessionStore = typeof sessionStore;

function discardSessionDraft(
  context: SessionStoreContext,
  sessionId: string
): SessionStoreContext | undefined {
  const drafts = withoutSessionValue(context.drafts, sessionId);
  return drafts === context.drafts ? undefined : { ...context, drafts };
}

function discardFirstPrompt(
  context: SessionStoreContext,
  sessionId: string
): SessionStoreContext | undefined {
  const firstPrompts = withoutSessionValue(context.firstPrompts, sessionId);
  return firstPrompts === context.firstPrompts ? undefined : { ...context, firstPrompts };
}

function withoutSessionValue<T>(values: Record<string, T>, sessionId: string): Record<string, T> {
  if (!(sessionId in values)) {
    return values;
  }
  const { [sessionId]: _removed, ...rest } = values;
  return rest;
}

function stringRecordsEqual(left: Record<string, string>, right: Record<string, string>): boolean {
  const leftEntries = Object.entries(left);
  return (
    leftEntries.length === Object.keys(right).length &&
    leftEntries.every(([key, value]) => right[key] === value)
  );
}
