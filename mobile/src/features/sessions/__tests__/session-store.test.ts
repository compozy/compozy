import type { PromptSend, SendPromptResult, SessionStreamCursor } from "@compozy/client-core";
import { act, renderHook } from "@testing-library/react-native";
import { AppState, type AppStateStatus, type NativeEventSubscription } from "react-native";

import { ComputerApiError, SUSPENDED_CODE } from "@/data/api-error";
import { fixtureStudioSessions } from "@/data/fixture-sessions";
import {
  agentMessage,
  fixtureTranscript,
  textPart,
  userMessage,
  type FixtureEntry,
} from "@/data/fixture-transcripts";
import { createMemoryStore } from "@/data/key-value-store";
import type {
  QueuedInput,
  SessionListChange,
  SessionsApi,
  SessionSummary,
  StreamHandlers,
  TranscriptFrame,
  TranscriptMessagePart,
} from "@/data/sessions";

import { createDraftStorage } from "../composer/draft-storage";
import { useWorktreeRepair, worktreeSendState } from "../composer/use-worktree-repair";
import { forgetOutboxes } from "../session-outbox";
import { openSessionViewReader } from "../open-session-view";
import { sessionScreenModel } from "../session-screen-state";
import { SessionStore } from "../session-store";
import { transcriptRows } from "../transcript/transcript-model";

const REF = { computerId: "cmp_studio", workspaceId: "ws_platform", sessionId: "ses_replay" };
const FENCE = { epoch: 1, generation: 1 };
const RUNNING = fixtureStudioSessions.find(({ id }) => id === REF.sessionId)!;
const HISTORY = fixtureTranscript([
  userMessage("msg_1", "Find the lost events."),
  agentMessage("msg_2", [textPart("I look at the archive.")]),
]);

const appListeners = new Set<(status: AppStateStatus) => void>();

interface Opened {
  cursor: SessionStreamCursor;
  handlers: StreamHandlers<TranscriptFrame>;
}

/** Each call is one launch of the app. A later launch gets the `storage` of the earlier one. */
function setup(storage = createMemoryStore(), entries = HISTORY) {
  const computer = {
    summary: RUNNING as SessionSummary | null,
    queue: [] as QueuedInput[],
    entries,
    send: async (_send: PromptSend): Promise<Partial<SendPromptResult>> => ({}),
  };
  const streams: Opened[] = [];
  const sent: PromptSend[] = [];
  const watches: StreamHandlers<SessionListChange>[] = [];
  const api: Partial<SessionsApi> = {
    async get() {
      if (!computer.summary) throw new ComputerApiError({ status: 404, code: "session_not_found" });
      return computer.summary;
    },
    queuedPrompts: async () => computer.queue,
    markSeen: async () => undefined,
    watchList: (_id, handlers) => {
      watches.push(handlers);
      return { close: () => undefined };
    },
    transcript: async () => ({
      ...FENCE,
      entries: computer.entries,
      has_older: false,
      limit: 80,
      max_sequence: computer.entries.at(-1)?.sequence ?? 0,
    }),
    openTranscript: (_ref, cursor, handlers) => {
      streams.push({ cursor, handlers });
      return { close: () => undefined };
    },
    async sendPrompt(_ref, send) {
      sent.push(send);
      const result = await computer.send(send);
      return { idempotency_key: send.idempotencyKey, ...result } as SendPromptResult;
    },
  };
  let id = 0;
  const discarded: string[] = [];
  /** Opens the screen of the session. */
  const open = () => {
    const store = new SessionStore(REF, {
      api: api as SessionsApi,
      storage,
      createId: () => `id_${++id}`,
      discardImage: uri => discarded.push(uri),
    });
    return { store, stop: store.subscribe(() => undefined) };
  };
  return { ...open(), open, computer, api, streams, watches, sent, storage, discarded };
}

/** The notice in the old copy of a session that moved to another computer. */
const MOVED: FixtureEntry = {
  message: agentMessage("msg_2", [
    {
      type: "data-compozy-event",
      data: {
        type: "session.moved",
        raw: {
          move_id: "mv_1",
          role: "source",
          source: { computer_id: REF.computerId, computer_name: "Studio", session_id: "ses_a" },
          target: { computer_id: "cmp_home", computer_name: "Home iMac", session_id: "ses_b" },
        },
      },
    },
  ]),
  sequence: 21,
  start_sequence: 20,
};

function delta(...entries: FixtureEntry[]): TranscriptFrame {
  const cursor = entries.at(-1)!.sequence;
  return {
    kind: "delta",
    cursor,
    delta: {
      ...FENCE,
      cursor,
      entries,
      has_more: false,
      max_sequence: cursor,
      session_id: REF.sessionId,
    },
  };
}

const answer = (sequence: number, text: string): FixtureEntry => ({
  message: agentMessage("msg_2", [textPart(text)]),
  sequence,
  start_sequence: 20,
});

const advance = (ms: number) => jest.advanceTimersByTimeAsync(ms);
/** Frames wait for the next paint, or for this time when nothing paints. */
const paint = () => advance(100);
const screenState = (store: SessionStore) =>
  sessionScreenModel(openSessionViewReader(store.getSnapshot)()).state;
const texts = (store: SessionStore) => {
  const state = screenState(store);
  if (state.status !== "ready") return state.status;
  const { entries, summary } = store.getSnapshot();
  const rows = transcriptRows(entries, summary?.turn_running ?? false, "en");
  // The actions below a finished answer hold its text again, for a copy.
  return rows.flatMap(row => ("text" in row && row.kind !== "actions" ? [row.text] : []));
};

beforeEach(() => {
  jest.useFakeTimers();
  appListeners.clear();
  jest.spyOn(AppState, "addEventListener").mockImplementation((_event, listener) => {
    appListeners.add(listener);
    return { remove: () => appListeners.delete(listener) } as unknown as NativeEventSubscription;
  });
});

afterEach(() => {
  jest.useRealTimers();
  jest.restoreAllMocks();
});

describe("SessionStore transcript (US-013)", () => {
  it("Should resume from the last applied event and repeat no row", async () => {
    const { store, stop, streams } = setup();
    await advance(0);
    expect(streams[0]!.cursor).toEqual({ ...FENCE, afterSequence: 20 });
    streams[0]!.handlers.onEvent(delta(answer(21, "The archive is in order.")));

    streams[0]!.handlers.onError(new ComputerApiError({ status: 0 }));
    streams[0]!.handlers.onClose();
    expect(screenState(store)).toMatchObject({
      connection: "reconnecting",
    });
    await advance(1_000);
    expect(streams[1]!.cursor).toEqual({ ...FENCE, afterSequence: 21 });

    streams[1]!.handlers.onEvent(
      delta(answer(22, "The archive is in order. The importer is not."))
    );
    await paint();
    expect(texts(store)).toEqual([
      "Find the lost events.",
      "The archive is in order. The importer is not.",
    ]);
    expect(screenState(store)).toMatchObject({
      connection: "live",
    });
    stop();
  });

  // UT-046: a tap on an agent notice can open a session that the user archived after it.
  it("Should show the transcript of an archived session", async () => {
    const { stop: leave, open, computer } = setup();
    leave();
    computer.summary = {
      ...RUNNING,
      state: "stopped",
      turn_running: false,
      archived_at: "2026-12-21T14:00:00Z",
    };
    const { store, stop } = open();
    await advance(0);
    expect(screenState(store).status).toBe("ready");
    expect(texts(store)).toEqual(["Find the lost events.", "I look at the archive."]);
    stop();
  });

  it("Should keep the unchanged parts of a message when the computer sends it again", async () => {
    const { store, stop, streams } = setup();
    await advance(0);
    const call = (toolCallId: string, state: string, extra = {}) => ({
      type: "dynamic-tool",
      toolCallId,
      toolName: "Bash",
      input: { command: "make build" },
      state,
      ...extra,
    });
    const show = async (sequence: number, ...parts: TranscriptMessagePart[]) => {
      const entry = { message: agentMessage("msg_2", parts), sequence, start_sequence: 20 };
      // Each frame comes from JSON, so it has no object of an earlier frame.
      streams[0]!.handlers.onEvent(JSON.parse(JSON.stringify(delta(entry))));
      await paint();
      return store.getSnapshot().entries.at(-1)!.message.parts;
    };
    const running = call("tool_2", "input-available", { preliminary: true });
    const first = await show(21, call("tool_1", "output-available"), running, textPart("One"));
    const next = await show(
      22,
      call("tool_1", "output-available"),
      call("tool_2", "output-available"),
      textPart("One two")
    );

    expect(next[0]).toBe(first[0]);
    // A changed part has the new values only, and the last snapshot stays as it was.
    expect(next.slice(1)).toEqual([call("tool_2", "output-available"), textPart("One two")]);
    expect(first[1]).toEqual(running);

    // The transcript shows the input as JSON, so the order and every field name count.
    const inputs = ['{"a":1,"b":2}', '{"b":2,"a":1}', '{"__proto__":{"c":3},"b":2,"a":4}'];
    for (const [index, input] of inputs.entries()) {
      const [part] = await show(23 + index, { ...call("tool_1", "x"), input: JSON.parse(input) });
      expect(JSON.stringify(part!.input)).toBe(input);
    }
    stop();
  });

  it("Should read the transcript again when a frame belongs to another history", async () => {
    const { store, stop, computer, streams } = setup();
    await advance(0);
    computer.entries = fixtureTranscript([userMessage("msg_9", "Start again.")]);
    const frame = delta(answer(30, "Other history"));
    if (frame.kind === "delta") frame.delta.generation = 2;
    streams[0]!.handlers.onEvent(delta(answer(21, "This history")));
    streams[0]!.handlers.onEvent(frame);
    streams[0]!.handlers.onEvent(delta(answer(31, "A late frame")));
    await paint();

    expect(texts(store)).toEqual(["Start again."]);
    // The late frame did not move the point where the new stream starts.
    expect(streams[1]!.cursor.afterSequence).toBe(computer.entries.at(-1)!.sequence);
    stop();
  });

  it("Should apply the frames of one paint in order with one update", async () => {
    const { store, stop, streams } = setup();
    await advance(0);
    const updates = jest.fn();
    const leave = store.subscribe(updates);
    streams[0]!.handlers.onEvent(delta(answer(21, "One")));
    streams[0]!.handlers.onEvent(delta(answer(22, "One two")));
    streams[0]!.handlers.onEvent(delta(answer(23, "One two three")));
    expect(updates).not.toHaveBeenCalled();

    await paint();
    expect(updates).toHaveBeenCalledTimes(1);
    expect(texts(store)).toEqual(["Find the lost events.", "One two three"]);
    leave();
    stop();
  });

  it("Should keep the view around the transcript until more than text changes", async () => {
    const { store, stop, streams } = setup();
    await advance(0);
    const read = openSessionViewReader(store.getSnapshot);
    streams[0]!.handlers.onEvent(delta(answer(21, "One")));
    await paint();
    const before = read();
    streams[0]!.handlers.onEvent(delta(answer(22, "One two")));
    await paint();
    expect(texts(store)).toContain("One two");
    expect(read()).toBe(before);

    // One update shows the row of a request and tells the composer about it.
    const asked = { type: "data-compozy-permission", data: { request_id: "req_1" } };
    const entry = { message: agentMessage("msg_2", [textPart("One two"), asked]) };
    streams[0]!.handlers.onEvent(delta({ ...entry, sequence: 23, start_sequence: 20 }));
    const seen: number[] = [];
    const leave = store.subscribe(() => seen.push(read().permissions.length));
    await paint();
    expect(seen).toEqual([1]);
    leave();
    stop();
  });

  it("Should keep the waiting frames when an older page arrives", async () => {
    const { stop: leave, open, api, streams } = setup();
    leave();
    const newest = await api.transcript!(REF);
    let answerOlder = () => undefined as void;
    api.transcript = (_ref, query) => {
      if (!query?.beforeSequence) {
        return Promise.resolve({ ...newest, has_older: true, next_before_sequence: 10 });
      }
      const entries = fixtureTranscript([userMessage("msg_0", "The first prompt.")]).map(entry => ({
        ...entry,
        sequence: 5,
        start_sequence: 5,
      }));
      return new Promise(resolve => {
        answerOlder = () => resolve({ ...newest, entries, has_older: false });
      });
    };
    const { store, stop } = open();
    await advance(0);
    const older = store.loadOlder();
    streams.at(-1)!.handlers.onEvent(delta(answer(21, "New text")));
    answerOlder();
    await older;

    expect(texts(store)).toEqual(["The first prompt.", "Find the lost events.", "New text"]);
    stop();
  });

  it("Should apply no frame after the session moved away or the screen closed", async () => {
    const { store, stop, open, streams } = setup();
    await advance(0);
    streams[0]!.handlers.onEvent(delta(MOVED));
    streams[0]!.handlers.onEvent(delta(answer(22, "Too late")));
    await paint();
    expect(screenState(store)).toEqual({ status: "moved", computerName: "Home iMac" });
    expect(JSON.stringify(store.getSnapshot().entries)).not.toContain("Too late");
    stop();

    const next = open();
    await advance(0);
    streams.at(-1)!.handlers.onEvent(delta(answer(21, "Too late")));
    next.stop();
    await paint();
    expect(next.store.getSnapshot().entries).toEqual([]);
  });

  it("Should name the new computer when the old copy is deleted before the next paint", async () => {
    const { store, stop, computer, streams } = setup();
    await advance(0);
    streams[0]!.handlers.onEvent(delta(MOVED));
    computer.summary = null;
    store.refresh();
    await advance(0);
    await paint();
    expect(screenState(store)).toEqual({ status: "moved", computerName: "Home iMac" });
    stop();
  });

  it("Should read its status only for a change that can concern it", async () => {
    const { store, stop, computer, api, watches } = setup();
    await advance(0);
    const get = jest.spyOn(api, "get");

    watches[0]!.onEvent({ sessionIds: ["ses_other"] });
    await advance(2_000);
    expect(get).not.toHaveBeenCalled();

    computer.summary = { ...RUNNING, name: "Renamed" };
    watches[0]!.onEvent({ sessionIds: ["ses_other", REF.sessionId] });
    await advance(500);
    expect(get).toHaveBeenCalledTimes(1);
    expect(store.getSnapshot().summary?.name).toBe("Renamed");

    // A change without a session can concern each one.
    watches[0]!.onEvent({ sessionIds: [] });
    await advance(2_000);
    expect(get).toHaveBeenCalledTimes(2);
    stop();
  });

  it("Should space the reads of a busy session when each read is slow", async () => {
    const { stop, open, api, computer, watches } = setup();
    stop();
    const get = jest.spyOn(api, "get").mockImplementation(async () => {
      await new Promise(resolve => setTimeout(resolve, 1_000));
      return computer.summary!;
    });
    const opened = open();
    await advance(0);

    // The first changes arrive while the read of the start still runs.
    for (let elapsed = 0; elapsed < 9_000; elapsed += 100) {
      watches.at(-1)!.onEvent({ sessionIds: [REF.sessionId] });
      await advance(100);
    }
    // One read each 1.5 seconds, the read of the start, and the one that waited for it.
    expect(get.mock.calls.length).toBeLessThanOrEqual(9_000 / 1_500 + 2);
    expect(get.mock.calls.length).toBeGreaterThanOrEqual(5);
    opened.stop();
  });

  it("Should report a session that no longer exists", async () => {
    const { store, stop, computer, streams } = setup();
    await advance(0);
    computer.summary = null;
    streams[0]!.handlers.onError(new ComputerApiError({ status: 0, code: "session_not_found" }));
    await advance(0);

    expect(texts(store)).toBe("gone");
    stop();
  });

  it("Should not report a session that the user archives or deletes here", async () => {
    const { store, stop, computer } = setup();
    await advance(0);
    store.setLeaving(true);
    computer.summary = null;
    store.refresh();
    await advance(0);
    expect(texts(store)).not.toBe("gone");

    // The action failed or the user stopped it, so the screen follows the computer again.
    store.setLeaving(false);
    store.refresh();
    await advance(0);
    expect(texts(store)).toBe("gone");
    stop();
  });
});

describe("SessionStore prompts (US-014)", () => {
  const DRAFT = { text: "Continue", attachments: [], imageUris: [] };
  const outgoing = (store: SessionStore) =>
    store.getSnapshot().outgoing.map(({ text, status }) => ({ text, status }));
  const queued = (store: SessionStore) => store.getSnapshot().queued.map(({ preview }) => preview);

  it.each([false, true])(
    "Should only repeat a refused prompt after confirmation (refused %s)",
    async refused => {
      const { store, stop, computer, api, sent } = setup(createMemoryStore(), []);
      await advance(0);
      computer.summary = {
        ...RUNNING,
        worktree_id: "wt_1",
        worktree_name: "topic",
        worktree_missing: !refused,
      };
      store.refresh();
      await advance(0);
      if (refused) {
        computer.summary = { ...computer.summary, worktree_missing: true };
        computer.send = async () => {
          throw new ComputerApiError({
            status: 409,
            message: 'session: resolve resume worktree for "ses_private": worktree_missing',
          });
        };
        store.send(DRAFT);
        store.send({ ...DRAFT, text: "Then review the result" });
        await advance(0);
        expect(store.getSnapshot().feedback?.rest).toBe("worktree_missing");
        expect(outgoing(store)).toEqual([
          { text: DRAFT.text, status: "failed" },
          { text: "Then review the result", status: "failed" },
        ]);
        computer.send = async () => ({ disposition: "direct" });
      }
      const unbind = jest.fn(async () => {
        computer.summary = { ...RUNNING, worktree_id: undefined };
        return computer.summary;
      });
      api.unbindWorktree = unbind;
      const { result, rerender } = await renderHook(() =>
        useWorktreeRepair(
          api as SessionsApi,
          REF,
          store,
          openSessionViewReader(store.getSnapshot)()
        )
      );
      const draft = { text: "A new message", quote: null, editing: null, images: [], notice: null };
      const state = worktreeSendState(draft, result.current, store.getSnapshot().feedback);
      expect(state.worktree?.name).toBe("topic");
      expect(state.feedback).toBeNull();
      expect(state.canSend).toBe(false);
      expect(unbind).not.toHaveBeenCalled();
      await act(async () => {
        result.current?.onContinue?.();
        result.current?.onContinue?.();
        await advance(0);
      });
      expect(unbind).toHaveBeenCalledTimes(1);
      expect(unbind).toHaveBeenCalledWith(REF, "wt_1");
      await rerender(undefined);
      expect(result.current).toBeUndefined();
      expect(worktreeSendState(draft, result.current, store.getSnapshot().feedback).canSend).toBe(
        true
      );
      expect(sent).toHaveLength(refused ? 4 : 0);
      if (refused) {
        const identities = sent.map(({ messageId, idempotencyKey }) => ({
          messageId,
          idempotencyKey,
        }));
        expect(identities.slice(2)).toEqual(identities.slice(0, 2));
      }
      stop();
    }
  );

  it.each([50, 150])(
    "Should retry once when a second worktree refusal arrives at %i ms during or after unbind",
    async delay => {
      const { store, stop, computer, api, sent } = setup();
      await advance(0);
      computer.summary = { ...RUNNING, worktree_id: "wt_old" };
      store.refresh();
      await advance(0);
      computer.send = async send => {
        if (send.attempts > 1 && send.text === DRAFT.text) return { disposition: "direct" };
        if (send.attempts === 1 && send.text === "Second") {
          await new Promise(resolve => setTimeout(resolve, delay));
        }
        // Even a second refusal on the retry must not trigger another send.
        throw new ComputerApiError({ status: 409, code: "worktree_missing" });
      };
      store.send(DRAFT);
      store.send({ ...DRAFT, text: "Second" });
      await advance(0);
      api.unbindWorktree = async () => {
        await new Promise(resolve => setTimeout(resolve, 100));
        computer.summary = RUNNING;
        return RUNNING;
      };
      const { result } = await renderHook(() =>
        useWorktreeRepair(
          api as SessionsApi,
          REF,
          store,
          openSessionViewReader(store.getSnapshot)()
        )
      );
      await act(async () => {
        result.current?.onContinue?.();
        await advance(200);
      });
      expect(sent.map(send => send.attempts)).toEqual([1, 1, 2, 2]);
      expect(sent.slice(2)).toEqual(sent.slice(0, 2).map(send => ({ ...send, attempts: 2 })));
      expect(outgoing(store)).toContainEqual({ text: "Second", status: "failed" });
      stop();
    }
  );

  it.each(["missing", "older", "changed"])(
    "Should use only the first binding when send precedes session detail (%s)",
    async scenario => {
      const { stop, open, computer, api, sent } = setup(createMemoryStore(), []);
      stop();
      const first = {
        ...RUNNING,
        worktree_id: "wt_first",
        worktree_missing: scenario === "older" ? undefined : true,
      };
      computer.summary = scenario === "changed" ? { ...RUNNING, worktree_id: "wt_new" } : first;
      jest.spyOn(api, "get").mockImplementationOnce(async () => {
        await new Promise(resolve => setTimeout(resolve, 100));
        return first;
      });
      const opened = open();
      const { store } = opened;
      await advance(0);
      expect(store.getSnapshot().status).toBe("ready");
      expect(store.getSnapshot().summary).toBeNull();
      computer.send = async () => {
        throw new ComputerApiError({ status: 409, code: "worktree_missing" });
      };
      store.send(DRAFT);
      await advance(100);
      computer.send = async () => ({ disposition: "direct" });
      const unbind = jest.fn(async () => {
        computer.summary = RUNNING;
        return RUNNING;
      });
      api.unbindWorktree = unbind;
      const { result } = await renderHook(() =>
        useWorktreeRepair(
          api as SessionsApi,
          REF,
          store,
          openSessionViewReader(store.getSnapshot)()
        )
      );
      await act(async () => {
        result.current?.onContinue?.();
        await advance(0);
      });
      if (scenario === "missing") {
        expect(unbind).toHaveBeenCalledWith(REF, "wt_first");
        expect(sent).toHaveLength(2);
        expect(sent[1]!.idempotencyKey).toBe(sent[0]!.idempotencyKey);
      } else {
        expect(result.current?.failure).toBe(scenario === "older" ? "computer" : "changed");
        expect(unbind).not.toHaveBeenCalled();
        expect(sent).toHaveLength(1);
      }
      opened.stop();
    }
  );

  it("Should release the prompt for manual retry when the computer restores the same worktree", async () => {
    const { store, stop, computer, api, sent } = setup();
    await advance(0);
    const available = { ...RUNNING, worktree_id: "wt_topic", worktree_missing: false };
    computer.summary = available;
    store.refresh();
    await advance(0);
    // A read that began before the refusal cannot confirm a restore.
    jest.spyOn(api, "get").mockImplementationOnce(async () => {
      await new Promise(resolve => setTimeout(resolve, 100));
      return available;
    });
    store.refresh();
    computer.summary = { ...available, worktree_missing: undefined };
    computer.send = async () => {
      throw new ComputerApiError({ status: 409, code: "worktree_missing" });
    };
    store.send(DRAFT);
    await advance(100);
    const { result, rerender } = await renderHook(() =>
      useWorktreeRepair(api as SessionsApi, REF, store, openSessionViewReader(store.getSnapshot)())
    );
    expect(result.current?.onContinue).toBeDefined();
    expect(screenState(store)).toMatchObject({ outgoing: [{ awaitingRepair: true }] });
    computer.summary = available;
    store.refresh();
    await advance(0);
    await rerender(undefined);
    expect(result.current).toBeUndefined();
    expect(store.getSnapshot().feedback).toBeNull();
    const state = screenState(store);
    if (state.status !== "ready") throw new Error("Expected an open session");
    expect(state.outgoing[0]!.awaitingRepair).toBeFalsy();
    expect(sent).toHaveLength(1);
    computer.send = async () => ({ disposition: "direct" });
    store.retryPrompt(state.outgoing[0]!.id);
    await advance(0);
    expect(sent).toHaveLength(2);
    expect(sent[1]!.idempotencyKey).toBe(sent[0]!.idempotencyKey);
    stop();
  });

  it("Should keep a folder restored before the tap and release the prompt for manual retry", async () => {
    const { store, stop, computer, api, sent } = setup();
    await advance(0);
    computer.summary = { ...RUNNING, worktree_id: "wt_topic" };
    store.refresh();
    await advance(0);
    computer.send = async () => {
      throw new ComputerApiError({ status: 409, code: "worktree_missing" });
    };
    store.send(DRAFT);
    await advance(0);
    const unbind = jest.fn(async () => RUNNING);
    api.unbindWorktree = unbind;
    const { result, rerender } = await renderHook(() =>
      useWorktreeRepair(api as SessionsApi, REF, store, openSessionViewReader(store.getSnapshot)())
    );
    computer.summary = { ...computer.summary, worktree_missing: false };
    await act(async () => {
      result.current?.onContinue?.();
      await advance(0);
    });
    await rerender(undefined);
    expect(result.current).toBeUndefined();
    expect(unbind).not.toHaveBeenCalled();
    expect(sent).toHaveLength(1);
    const state = screenState(store);
    if (state.status !== "ready") throw new Error("Expected an open session");
    expect(state.outgoing[0]!.awaitingRepair).toBeFalsy();
    stop();
  });

  describe("after the computer confirms the folder (#2601)", () => {
    const refuse = async (): Promise<Partial<SendPromptResult>> => {
      throw new ComputerApiError({ status: 409, code: "worktree_missing" });
    };
    const offline = new ComputerApiError({ status: 0 });
    const later = <T>(ms: number, value: T) =>
      new Promise<T>(resolve => setTimeout(() => resolve(value), ms));
    const awaiting = (store: SessionStore) => {
      const state = screenState(store);
      if (state.status !== "ready") throw new Error("Expected an open session");
      return state.outgoing.map(({ awaitingRepair }) => Boolean(awaitingRepair));
    };

    it("Should keep the unbind when an older read answers late and the next read fails", async () => {
      const { store, stop, computer, api, sent } = setup();
      await advance(0);
      const missing = { ...RUNNING, worktree_id: "wt_1", worktree_missing: true };
      computer.summary = missing;
      store.refresh();
      await advance(0);
      computer.send = refuse;
      store.send(DRAFT);
      await advance(0);
      const markSeen = jest.fn(async () => undefined);
      api.markSeen = markSeen;
      const get = jest.spyOn(api, "get");
      // This read began before the unbind, so its answer still has the missing folder.
      get.mockImplementationOnce(() => later(100, { ...missing, badge: "done" as const }));
      store.refresh();
      computer.send = async () => ({ disposition: "direct" });
      api.unbindWorktree = async () => {
        computer.summary = RUNNING;
        return RUNNING;
      };
      const { result, rerender } = await renderHook(() =>
        useWorktreeRepair(
          api as SessionsApi,
          REF,
          store,
          openSessionViewReader(store.getSnapshot)()
        )
      );
      await act(async () => {
        result.current?.onContinue?.();
        await advance(0);
      });
      expect(sent).toHaveLength(2);
      get.mockRejectedValue(offline);
      await act(async () => {
        await advance(100);
      });
      await rerender(undefined);
      expect(get).toHaveBeenCalledTimes(3);
      expect(store.getSnapshot().summary?.worktree_id).toBeUndefined();
      expect(result.current).toBeUndefined();
      expect(markSeen).not.toHaveBeenCalled();
      // A new prompt records the confirmed binding, not the one of the late answer.
      computer.send = refuse;
      store.send({ ...DRAFT, text: "Next" });
      await advance(0);
      const next = store.getSnapshot().outgoing.find(({ text }) => text === "Next");
      expect(next).toMatchObject({ status: "failed", missingWorktreeId: null });
      expect(sent).toHaveLength(3);
      stop();
    });

    it("Should show Retry at once for a confirmed restore when the next read fails", async () => {
      const { store, stop, computer, api, sent, discarded } = setup();
      await advance(0);
      const missing = { ...RUNNING, worktree_id: "wt_topic", worktree_missing: true };
      const restored = { ...missing, worktree_missing: false };
      computer.summary = missing;
      store.refresh();
      await advance(0);
      computer.send = refuse;
      const photo = "file:///cache/shot.jpg";
      store.send({ ...DRAFT, imageUris: [photo] });
      await advance(0);
      const unbind = jest.fn(async () => RUNNING);
      api.unbindWorktree = unbind;
      const get = jest.spyOn(api, "get");
      // This read began before the restore, so its answer still has the missing folder.
      get.mockImplementationOnce(() => later(100, missing));
      store.refresh();
      computer.summary = restored;
      get.mockImplementationOnce(async () => restored).mockRejectedValue(offline);
      const { result, rerender } = await renderHook(() =>
        useWorktreeRepair(
          api as SessionsApi,
          REF,
          store,
          openSessionViewReader(store.getSnapshot)()
        )
      );
      expect(result.current?.onContinue).toBeDefined();
      await act(async () => {
        result.current?.onContinue?.();
        await advance(0);
      });
      await rerender(undefined);
      expect(result.current).toBeUndefined();
      expect(awaiting(store)).toEqual([false]);
      expect(store.getSnapshot().feedback).toBeNull();
      await act(async () => {
        await advance(100);
      });
      await rerender(undefined);
      expect(get).toHaveBeenCalledTimes(3);
      expect(result.current).toBeUndefined();
      expect(awaiting(store)).toEqual([false]);
      expect(store.getSnapshot().outgoing).toMatchObject([{ images: [photo], status: "failed" }]);
      expect(unbind).not.toHaveBeenCalled();
      expect(sent).toHaveLength(1);
      expect(discarded).toEqual([]);
      computer.send = async () => ({ disposition: "direct" });
      store.retryPrompt(sent[0]!.messageId);
      await advance(0);
      expect(sent).toHaveLength(2);
      expect(sent[1]!.idempotencyKey).toBe(sent[0]!.idempotencyKey);
      stop();
    });

    it("Should release only a prompt refused before the check, for the same folder", async () => {
      const { store, stop, computer, sent } = setup();
      await advance(0);
      const missing = { ...RUNNING, worktree_id: "wt_topic", worktree_missing: true };
      const restored = { ...missing, worktree_missing: false };
      computer.summary = missing;
      store.refresh();
      await advance(0);
      computer.send = refuse;
      store.send(DRAFT);
      await advance(0);
      // A restore of another binding cannot release the prompt.
      store.acceptWorktreeRestore(store.checkWorktree(), { ...restored, worktree_id: "wt_other" });
      expect(store.getSnapshot().summary?.worktree_id).toBe("wt_topic");
      expect(awaiting(store)).toEqual([true]);
      const check = store.checkWorktree();
      store.send({ ...DRAFT, text: "Second" });
      await advance(0);
      store.acceptWorktreeRestore(check, restored);
      await advance(0);
      expect(awaiting(store)).toEqual([false, true]);
      // A check that began before a fork changed folders is old. The fork sends nothing.
      const late = store.checkWorktree();
      store.acceptWorktreeChange("wt_topic", RUNNING, "fork");
      store.acceptWorktreeRestore(late, restored);
      await advance(0);
      expect(store.getSnapshot().summary?.worktree_id).toBeUndefined();
      // The latest summary has no binding, so a restore of the old folder cannot return it.
      store.acceptWorktreeRestore(store.checkWorktree(), restored);
      await advance(0);
      expect(store.getSnapshot().summary?.worktree_id).toBeUndefined();
      expect(sent).toHaveLength(2);
      stop();
    });

    it("Should ignore the failure of a read that began before a confirmed change", async () => {
      const { store, stop, computer, api } = setup();
      await advance(0);
      computer.summary = { ...RUNNING, worktree_id: "wt_1", worktree_missing: true };
      store.refresh();
      await advance(0);
      const stream = store.getSnapshot().stream;
      const get = jest.spyOn(api, "get");
      get.mockImplementationOnce(async () => {
        await later(100, null);
        throw new ComputerApiError({ status: 500, code: "internal" });
      });
      store.refresh();
      computer.summary = RUNNING;
      store.acceptWorktreeChange("wt_1", RUNNING, "fork");
      await advance(100);
      expect(store.getSnapshot().stream).toBe(stream);
      expect(store.getSnapshot().summary?.worktree_id).toBeUndefined();
      stop();
    });

    it("Should start no second read after the screen closes during a read", async () => {
      const { store, stop, api } = setup();
      await advance(0);
      const get = jest.spyOn(api, "get");
      get.mockImplementationOnce(() => later(100, RUNNING));
      store.refresh();
      store.refresh();
      stop();
      await advance(100);
      expect(get).toHaveBeenCalledTimes(1);
    });
  });

  it("Should leave a refused prompt for manual retry when a fork changes folders", async () => {
    const { store, stop, computer, api, sent } = setup();
    await advance(0);
    computer.summary = { ...RUNNING, worktree_id: "wt_old" };
    store.refresh();
    await advance(0);
    computer.send = async () => {
      throw new ComputerApiError({ status: 409, code: "worktree_missing" });
    };
    store.send(DRAFT);
    await advance(0);
    store.acceptWorktreeChange("wt_old", RUNNING, "fork");
    const { result } = await renderHook(() =>
      useWorktreeRepair(api as SessionsApi, REF, store, openSessionViewReader(store.getSnapshot)())
    );
    expect(result.current).toBeUndefined();
    expect(store.getSnapshot().feedback).toBeNull();
    expect(sent).toHaveLength(1);
    expect(outgoing(store)).toEqual([{ text: DRAFT.text, status: "failed" }]);
    const state = screenState(store);
    if (state.status !== "ready") throw new Error("Expected an open session");
    expect(state.outgoing[0]!.awaitingRepair).toBeFalsy();
    stop();
  });

  it.each([
    [409, "session_worktree_conflict", "changed"],
    [409, "session_busy", "busy"],
    [403, "operation_not_allowed_for_device_kind", "computer"],
    [0, null, "offline"],
  ] as const)(
    "Should preserve the prompt after a repair refusal (%s, %s)",
    async (status, code, failure) => {
      const { store, stop, computer, api, sent } = setup();
      await advance(0);
      computer.summary = { ...RUNNING, worktree_id: "wt_1" };
      store.refresh();
      await advance(0);
      computer.send = async () => {
        throw new ComputerApiError({ status: 409, code: "worktree_missing" });
      };
      store.send(DRAFT);
      await advance(0);
      api.unbindWorktree = async () => {
        throw new ComputerApiError({ status, code });
      };
      const { result, rerender } = await renderHook(() =>
        useWorktreeRepair(
          api as SessionsApi,
          REF,
          store,
          openSessionViewReader(store.getSnapshot)()
        )
      );
      await act(async () => {
        result.current?.onContinue?.();
        await advance(0);
      });
      expect(result.current?.failure).toBe(failure);
      expect(sent).toHaveLength(1);
      expect(outgoing(store)).toEqual([{ text: DRAFT.text, status: "failed" }]);
      computer.summary = { ...RUNNING, worktree_id: "wt_1", worktree_missing: false };
      store.refresh();
      await advance(0);
      await rerender(undefined);
      expect(result.current).toBeUndefined();
      computer.summary = { ...computer.summary, worktree_missing: true };
      store.refresh();
      await advance(0);
      await rerender(undefined);
      expect(result.current?.onContinue).toBeDefined();
      expect(result.current?.failure).toBeUndefined();
      stop();
    }
  );

  it("Should keep a failed prompt and retry it with the same identity", async () => {
    const { store, stop, computer, sent } = setup();
    await advance(0);
    computer.send = async () => {
      throw new ComputerApiError({ status: 0 });
    };
    store.send(DRAFT);
    await advance(0);
    expect(outgoing(store)).toEqual([{ text: "Continue", status: "failed" }]);

    computer.send = async () => ({ disposition: "direct" });
    store.retryPrompt(sent[0]!.messageId);
    await advance(0);
    expect(sent.map(send => send.idempotencyKey)).toEqual([
      sent[0]!.idempotencyKey,
      sent[0]!.idempotencyKey,
    ]);
    stop();
  });

  it("Should deliver a prompt again after the app returns from the background", async () => {
    jest.replaceProperty(AppState, "currentState", "background");
    const { store, stop, computer, sent } = setup();
    await advance(0);
    computer.send = async () => {
      throw new ComputerApiError({ status: 0, code: SUSPENDED_CODE });
    };
    store.send(DRAFT);
    await advance(0);
    expect(outgoing(store)).toEqual([{ text: "Continue", status: "sending" }]);

    computer.send = async () => ({ disposition: "direct" });
    for (const listener of appListeners) listener("active");
    await advance(0);
    expect(sent).toHaveLength(2);
    expect(sent[1]!.idempotencyKey).toBe(sent[0]!.idempotencyKey);
    stop();
  });

  it("Should deliver again at once when the app is active before the error arrives", async () => {
    jest.replaceProperty(AppState, "currentState", "active");
    const { store, stop, computer, sent } = setup();
    await advance(0);
    computer.send = async () => {
      if (sent.length === 1) throw new ComputerApiError({ status: 0, code: SUSPENDED_CODE });
      return { disposition: "direct" };
    };
    store.send(DRAFT);
    await advance(0);
    expect(sent).toHaveLength(2);
    expect(sent[1]!.messageId).toBe(sent[0]!.messageId);
    stop();
  });

  it("Should show a queued prompt once above the field, until the transcript has it", async () => {
    const { store, stop, computer, streams } = setup();
    await advance(0);
    let messageId = "";
    computer.send = async send => {
      messageId = send.messageId;
      computer.queue = [
        { id: "input_1", message_id: send.messageId, text: send.text } as QueuedInput,
      ];
      return { disposition: "queued", queue_position: 1 };
    };
    store.send(DRAFT);
    await advance(0);
    expect(outgoing(store)).toEqual([]);
    expect(queued(store)).toEqual(["Continue"]);

    streams[0]!.handlers.onEvent(
      delta({ message: userMessage(messageId, "Continue"), sequence: 30, start_sequence: 30 })
    );
    await paint();
    expect(outgoing(store)).toEqual([]);
    expect(queued(store)).toEqual([]);
    expect(texts(store)).toContain("Continue");
    stop();
  });

  it("Should keep a just queued prompt when the read of the queue fails", async () => {
    const { store, stop, computer, api } = setup();
    await advance(0);
    api.queuedPrompts = async () => {
      throw new ComputerApiError({ status: 0 });
    };
    computer.send = async () => ({ disposition: "queued", queue_position: 1 });
    store.send(DRAFT);
    await advance(10_000);
    expect(queued(store)).toEqual(["Continue"]);
    stop();
  });

  it("Should drop a steered prompt that someone removed from the queue", async () => {
    const { store, stop, computer } = setup();
    await advance(0);
    computer.send = async send => {
      computer.queue = [
        { id: "input_1", message_id: send.messageId, text: send.text } as QueuedInput,
      ];
      return { disposition: "steering", steer_delivery: "pending_boundary" };
    };
    store.send(DRAFT, { mode: "steer" });
    await advance(0);
    expect(queued(store)).toEqual(["Continue"]);

    computer.queue = [];
    await advance(10_000);
    expect(queued(store)).toEqual([]);
    expect(outgoing(store)).toEqual([]);
    stop();
  });

  it("Should send the chosen mode and report the result for a short time", async () => {
    const { store, stop, computer, sent } = setup();
    await advance(0);
    computer.send = async () => ({ disposition: "interrupting" });
    store.send(DRAFT, { mode: "interrupt" });
    await advance(0);
    expect(sent[0]!.mode).toBe("interrupt");
    expect(store.getSnapshot().feedback).toMatchObject({ kind: "interrupting" });

    await advance(6_000);
    expect(store.getSnapshot().feedback).toBeNull();
    stop();
  });

  it("Should give a refused draft back to the field and keep the reason", async () => {
    const { store, stop, computer } = setup();
    await advance(0);
    computer.send = async () => {
      throw new ComputerApiError({ status: 409, code: "queue_full" });
    };
    const takeBack = jest.fn(() => true);
    store.send(DRAFT, { mode: "queue", takeBack });
    await advance(60_000);
    expect(takeBack).toHaveBeenCalledWith(DRAFT);
    expect(outgoing(store)).toEqual([]);
    expect(store.getSnapshot().feedback).toMatchObject({ kind: "refused", lead: "not_queued" });
    stop();
  });

  it("Should keep a refused prompt with its retry when the field has another draft", async () => {
    const { store, stop, computer } = setup();
    await advance(0);
    computer.send = async () => {
      throw new ComputerApiError({ status: 409, code: "queue_full" });
    };
    store.send(DRAFT, { takeBack: () => false });
    await advance(0);
    expect(outgoing(store)).toEqual([{ text: "Continue", status: "failed" }]);
    stop();
  });

  it("Should leave no row for a command that the computer runs itself", async () => {
    const { store, stop, computer } = setup();
    await advance(0);
    computer.send = async () => ({ delivery: "none" });
    store.send({ ...DRAFT, text: "/goal Ship the importer" });
    await advance(0);
    expect(outgoing(store)).toEqual([]);
    stop();
  });
});

describe("SessionStore prompts after the user leaves (US-014.EC-1)", () => {
  const PHOTO = "file:///cache/one.jpg";
  const DRAFT = {
    text: "Continue",
    quote: "The ledger adds first.",
    attachments: [],
    imageUris: [PHOTO],
  };
  const offline = async () => {
    throw new ComputerApiError({ status: 0 });
  };

  const confirmation = (messageId: string) =>
    delta({ message: userMessage(messageId, "Continue"), sequence: 21, start_sequence: 21 });

  /** Sends a prompt and leaves the session before the computer answers. */
  async function leaveInFlight(beforeLeaving?: (launch: ReturnType<typeof setup>) => void) {
    const launch = setup();
    await advance(0);
    let accept: (result: Partial<SendPromptResult>) => void = () => undefined;
    let refuse: (cause: unknown) => void = () => undefined;
    launch.computer.send = () =>
      new Promise((resolve, reject) => {
        accept = resolve;
        refuse = reject;
      });
    launch.store.send(DRAFT, { takeBack: () => true });
    await advance(0);
    beforeLeaving?.(launch);
    launch.stop();
    return {
      ...launch,
      accept: (result: Partial<SendPromptResult>) => accept(result),
      refuse: (cause: unknown) => refuse(cause),
    };
  }

  it("Should show a failed prompt with its image again and retry the same message", async () => {
    const { store, stop, open, computer, sent, discarded } = setup();
    await advance(0);
    computer.send = offline;
    store.send(DRAFT);
    await advance(0);
    stop();

    const next = open();
    await advance(0);
    expect(next.store.getSnapshot().outgoing).toMatchObject([
      { id: sent[0]!.messageId, images: [PHOTO], status: "failed" },
    ]);
    expect(discarded).toEqual([]);

    computer.send = async () => ({ disposition: "direct" });
    next.store.retryPrompt(sent[0]!.messageId);
    await advance(0);
    expect(sent[1]).toMatchObject({
      messageId: sent[0]!.messageId,
      idempotencyKey: sent[0]!.idempotencyKey,
    });
    next.stop();
  });

  it("Should show a prompt that failed after the user left, and keep the newer draft", async () => {
    const { open, refuse, storage } = await leaveInFlight();
    const drafts = createDraftStorage(storage, REF);
    drafts.write("The next message");
    refuse(new ComputerApiError({ status: 0 }));
    await advance(0);

    const { store, stop } = open();
    await advance(0);
    expect(store.getSnapshot().outgoing).toMatchObject([{ images: [PHOTO], status: "failed" }]);
    expect(drafts.read()).toBe("The next message");
    stop();
  });

  it("Should give a prompt that was refused after the user left to the next composer", async () => {
    const { open, refuse, discarded } = await leaveInFlight();
    refuse(new ComputerApiError({ status: 409, code: "queue_full" }));
    await advance(0);

    const { store, stop } = open();
    await advance(0);
    expect(store.outbox.takeRefused()).toEqual([DRAFT]);
    expect(store.getSnapshot().outgoing).toEqual([]);
    expect(discarded).toEqual([]);
    stop();
  });

  it("Should not bring back a prompt that the computer accepted after the user left", async () => {
    const { open, accept, storage, sent, discarded } = await leaveInFlight();
    accept({ disposition: "direct" });
    await advance(0);
    expect(discarded).toEqual([PHOTO]);

    const { store, stop } = open();
    await advance(0);
    expect(store.getSnapshot().outgoing).toEqual([]);
    expect(sent).toHaveLength(1);
    stop();

    setup(storage).stop();
    expect(createDraftStorage(storage, REF).read()).toBe("");
  });

  it("Should not bring back a prompt whose row came just before the user left", async () => {
    const { open, refuse, discarded } = await leaveInFlight(({ streams, sent }) =>
      streams[0]!.handlers.onEvent(confirmation(sent[0]!.messageId))
    );
    refuse(new ComputerApiError({ status: 0 }));
    await advance(0);
    expect(discarded).toEqual([PHOTO]);

    const { store, stop } = open();
    await advance(0);
    expect(store.getSnapshot().outgoing).toEqual([]);
    stop();
  });

  it("Should not bring back a prompt whose row a reset replaced before the next paint", async () => {
    const { store, stop, computer, sent, streams, discarded } = setup();
    await advance(0);
    computer.send = offline;
    store.send(DRAFT);
    await advance(0);
    expect(store.getSnapshot().outgoing).toMatchObject([{ status: "failed" }]);

    streams[0]!.handlers.onEvent(confirmation(sent[0]!.messageId));
    streams[0]!.handlers.onEvent({
      kind: "snapshot",
      cursor: 22,
      snapshot: {
        ...FENCE,
        generation: 2,
        entries: HISTORY,
        has_older: false,
        max_sequence: 20,
        reset: true,
        session_id: REF.sessionId,
      },
    });
    await paint();
    expect(store.getSnapshot().outgoing).toEqual([]);
    expect(discarded).toEqual([PHOTO]);
    stop();
  });

  it("Should deliver an interrupted prompt with no open screen", async () => {
    jest.replaceProperty(AppState, "currentState", "background");
    const { refuse, computer, sent } = await leaveInFlight();
    refuse(new ComputerApiError({ status: 0, code: SUSPENDED_CODE }));
    await advance(0);
    expect(sent).toHaveLength(1);

    computer.send = async () => ({ disposition: "direct" });
    for (const listener of appListeners) listener("active");
    await advance(0);
    expect(sent).toHaveLength(2);
    expect(sent[1]!.messageId).toBe(sent[0]!.messageId);
  });

  it("Should join the unsent text with the draft at the next launch, without the quote", async () => {
    const storage = createMemoryStore();
    const write = jest.spyOn(storage, "set");
    const { store, computer } = setup(storage);
    await advance(0);
    computer.send = offline;
    store.send(DRAFT);
    await advance(0);
    const drafts = createDraftStorage(storage, REF);
    // The field stays empty while the prompt has its own row.
    expect(drafts.read()).toBe("");
    drafts.write("The next message");

    const next = setup(storage);
    await advance(0);
    expect(drafts.read()).toBe("Continue\n\nThe next message");
    expect(next.store.getSnapshot().outgoing).toEqual([]);
    expect(JSON.stringify(write.mock.calls)).not.toContain("ledger");

    // The text joins the draft only once.
    setup(storage);
    expect(drafts.read()).toBe("Continue\n\nThe next message");
  });

  it("Should forget every prompt at sign-out", async () => {
    const { api, open, refuse, storage, discarded } = await leaveInFlight();
    forgetOutboxes(api as SessionsApi);
    refuse(new ComputerApiError({ status: 0 }));
    await advance(0);
    expect(discarded).toEqual([PHOTO]);

    const { store, stop } = open();
    await advance(0);
    expect(store.getSnapshot().outgoing).toEqual([]);
    expect(createDraftStorage(storage, REF).read()).toBe("");
    stop();
  });
});

describe("SessionStore queue actions", () => {
  const ENTRY = {
    id: "input_1",
    message_id: "msg_9",
    text: "Then the docs",
    status: "queued",
    mode: "queue",
  } as QueuedInput;

  async function withQueue() {
    const setupResult = setup();
    await advance(0);
    setupResult.computer.queue = [ENTRY];
    setupResult.store.refresh();
    await advance(0);
    expect(setupResult.store.getSnapshot().queued).toMatchObject([{ entryId: ENTRY.id }]);
    return setupResult;
  }

  it("Should hide a removed message at once and keep it hidden during the next reads", async () => {
    const { store, stop, computer, api } = await withQueue();
    let confirm = () => undefined as void;
    const removeQueued = jest.fn(() => new Promise<void>(resolve => (confirm = resolve)));
    api.removeQueued = removeQueued;

    void store.queueActions.remove("input_1");
    expect(removeQueued).toHaveBeenCalledWith(REF, "input_1");
    store.refresh();
    await advance(0);
    expect(store.getSnapshot().queued).toEqual([]);

    computer.queue = [];
    confirm();
    await advance(0);
    expect(store.getSnapshot().queued).toEqual([]);
    stop();
  });

  it("Should put a message back and say why when the computer refuses", async () => {
    const { store, stop, api } = await withQueue();
    api.removeQueued = () => Promise.reject(new ComputerApiError({ status: 0 }));
    await store.queueActions.remove("input_1");
    expect(store.getSnapshot()).toMatchObject({
      queued: [{ entryId: "input_1", actions: ["edit", "steer", "remove"] }],
      feedback: { kind: "refused", lead: "not_removed", rest: "no_answer" },
    });

    api.replaceQueued = () => Promise.reject(new ComputerApiError({ status: 404 }));
    await expect(store.queueActions.replace("input_1", "New text")).resolves.toBe("gone");
    expect(store.getSnapshot().feedback).toMatchObject({
      lead: "not_saved",
      rest: "left_queue",
    });
    stop();
  });
});
