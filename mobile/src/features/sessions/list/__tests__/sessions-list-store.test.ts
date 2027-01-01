import { AppState, type NativeEventSubscription } from "react-native";

import { ComputerApiError } from "@/data/api-error";
import { fixtureLabelCatalog } from "@/data/fixture-session-details";
import { fixtureAgentSession } from "@/data/fixture-always-on";
import {
  fixtureCommands,
  fixtureHomeSessions,
  fixtureLabels,
  fixtureManySessions,
  fixtureSessionSummary,
  fixtureStudioSessions,
} from "@/data/fixture-sessions";
import { FIXTURE_NOW, fixtureComputersByStatus, minutesAgo } from "@/data/fixtures";
import type {
  CachedSessionList,
  SessionListChange,
  SessionsApi,
  SessionSummary,
  StreamHandlers,
} from "@/data/sessions";
import type { ComputerSnapshot } from "@/data/types";

import type { ComputerSessions } from "../session-list-model";
import { listedSessions } from "../session-threads";
import { DEFAULT_VIEW } from "../session-view";
import { SESSION_READS } from "../session-list-reader";
import {
  CHANGE_INTERVAL_MS,
  COMPLETE_READ_MS,
  PROGRESS_INTERVAL_MS,
  SESSIONS_FALLBACK_POLL_MS,
  SessionsListStore,
} from "../sessions-list-store";

type List = SessionsApi["list"];
type Get = SessionsApi["get"];
type Labels = SessionsApi["labels"];

const { online, offline, notAllowed } = fixtureComputersByStatus;

const changeOf = (...rows: SessionSummary[]): SessionListChange => ({
  sessionIds: rows.map(({ id }) => id),
});
/** A session that the list does not show yet, so only a complete read finds it. */
const NEW_SESSION: SessionListChange = { sessionIds: ["ses_new"] };

const ready = (...snapshots: ComputerSnapshot[]) =>
  ({ status: "ready", snapshots, stale: false }) as const;

function setup(rows: SessionSummary[] = fixtureStudioSessions, cached = [offline.computer]) {
  const computer = { rows, reachable: true, catalog: fixtureLabelCatalog };
  const watches: StreamHandlers<SessionListChange>[] = [];
  const writeCache = jest.fn(async () => undefined);
  const list = jest.fn<ReturnType<List>, Parameters<List>>(async () => {
    if (!computer.reachable) throw new ComputerApiError({ status: 0 });
    return { sessions: computer.rows, nextCursor: null };
  });
  const find = (id: string) => {
    if (!computer.reachable) throw new ComputerApiError({ status: 0 });
    const row = computer.rows.find(session => session.id === id);
    if (!row) throw new ComputerApiError({ status: 404 });
    return row;
  };
  // A session read has the command list and the queue, and only a list read has the labels.
  const get = jest.fn<ReturnType<Get>, Parameters<Get>>(async ({ sessionId }) => ({
    ...find(sessionId),
    session_labels: undefined,
    label_root_id: undefined,
    available_commands: fixtureCommands,
    queue: { entries: 1, cap: 5 },
  }));
  const labels = jest.fn<ReturnType<Labels>, Parameters<Labels>>(async ({ sessionId }) => ({
    root_id: sessionId,
    revision: "r1",
    catalog_revision: computer.catalog.revision,
    label_ids: (find(sessionId).session_labels ?? []).map(({ id }) => id),
  }));
  const labelCatalog = jest.fn(async () => computer.catalog);
  // The read for the names of the profiles has its own mock, so `list` has only the reads of rows.
  const profiles = jest.fn<ReturnType<List>, []>(async () => ({
    sessions: computer.rows,
    nextCursor: null,
  }));
  const api: Partial<SessionsApi> = {
    list: (id, options) => (options?.limit && !options.alwaysOn ? profiles() : list(id, options)),
    get,
    labels,
    writeCache,
    labelCatalog,
    readCache: async () =>
      cached.map(record => ({
        computer: record,
        sessions: fixtureHomeSessions,
        savedAt: FIXTURE_NOW.toISOString(),
      })),
    watchList: (_id, handlers) => {
      watches.push(handlers);
      return { close: () => undefined };
    },
  };
  const store = new SessionsListStore(api as SessionsApi);
  const draw = jest.fn();
  const stop = store.subscribe(draw);
  const hide = store.show();
  /** The order of each list page that the store read. */
  const orders = () =>
    list.mock.calls.flatMap(([, options]) => (readsEveryProfile(options) ? [] : [options?.order]));
  /** The list pages and the single sessions that the store read since the last call. */
  const reads = () => {
    const counts = { list: orders().length, sessions: get.mock.calls.length };
    list.mockClear();
    get.mockClear();
    return counts;
  };
  return {
    store,
    stop,
    hide,
    draw,
    reads,
    orders,
    computer,
    watches,
    list,
    labelCatalog,
    writeCache,
    profiles,
  };
}

/** The first computer, as the list holds it. */
function firstOf(store: SessionsListStore): ComputerSessions | undefined {
  const { list } = store.getSnapshot();
  return list.status === "ready" ? list.computers[0] : undefined;
}

const sessionsOf = (store: SessionsListStore) => firstOf(store)?.sessions ?? [];

/** The read of the active sessions of every profile. It goes with each read of the list. */
const readsEveryProfile = (options: Parameters<List>[1]) =>
  Boolean(options?.active && !options.profile);

const advance = (ms: number) => jest.advanceTimersByTimeAsync(ms);

/** The session rows that the user sees, with the text for a computer that does not answer. */
function rowsOf(store: SessionsListStore): Record<string, string | null> {
  const { list } = store.getSnapshot();
  if (list.status !== "ready") return {};
  const { rows } = listedSessions(list.computers, FIXTURE_NOW, "en");
  return Object.fromEntries(rows.map(({ session, staleLabel }) => [session.id, staleLabel]));
}

beforeEach(() => {
  jest.useFakeTimers();
  jest
    .spyOn(AppState, "addEventListener")
    .mockReturnValue({ remove: () => undefined } as unknown as NativeEventSubscription);
});

afterEach(() => {
  jest.useRealTimers();
  jest.restoreAllMocks();
});

describe("SessionsListStore", () => {
  it("Should show live rows with the last known rows of an offline computer", async () => {
    const { store, stop } = setup();
    store.setComputers(ready(online, offline));
    await advance(0);

    const rows = rowsOf(store);
    expect(rows.ses_replay).toBeNull();
    expect(rows.ses_backup).toBe("Offline · last seen 42 min ago");
    stop();
  });

  it("Should show the cached rows when the app starts without the cloud", async () => {
    const { store, stop, list } = setup(fixtureStudioSessions, [online.computer]);
    store.setComputers({ status: "error" });
    await advance(SESSIONS_FALLBACK_POLL_MS);
    expect(rowsOf(store).ses_backup).toBe("Can't connect");
    expect(list).not.toHaveBeenCalled();

    // The cloud answers again, so the rows of the computer replace the cached ones.
    store.setComputers(ready(online));
    await advance(0);
    expect(rowsOf(store).ses_replay).toBeNull();
    expect(rowsOf(store)).not.toHaveProperty("ses_backup");
    stop();
  });

  it("Should show the cached rows until the cloud and the computer answer", async () => {
    const { store, stop, list } = setup(fixtureStudioSessions, [online.computer]);
    await advance(0);
    expect(rowsOf(store).ses_backup).toBe("Connecting");

    // The cloud answers first, and the tunnel to the computer still opens.
    store.setComputers(ready({ ...online, connection: { state: "connecting" } }));
    await advance(0);
    expect(rowsOf(store).ses_backup).toBe("Connecting");
    expect(list).not.toHaveBeenCalled();

    store.setComputers(ready(online));
    await advance(0);
    expect(rowsOf(store).ses_replay).toBeNull();
    expect(rowsOf(store)).not.toHaveProperty("ses_backup");
    stop();
  });

  it("Should drop the cached rows of a computer that the account lost", async () => {
    const { store, stop } = setup(fixtureStudioSessions, [offline.computer]);
    await advance(0);
    expect(rowsOf(store)).toHaveProperty("ses_backup");

    store.setComputers(ready(online));
    await advance(0);
    expect(rowsOf(store)).not.toHaveProperty("ses_backup");
    stop();
  });

  it("Should keep the loading state while a computer without cached rows connects", async () => {
    const { store, stop } = setup(fixtureStudioSessions, []);
    await advance(0);
    expect(store.getSnapshot().list).toEqual({ status: "loading" });

    store.setComputers(ready({ ...online, connection: { state: "connecting" } }));
    await advance(0);
    expect(store.getSnapshot().list).toEqual({ status: "loading" });
    stop();
  });

  it("Should report the failure when no row is cached", async () => {
    const { store, stop } = setup(fixtureStudioSessions, []);
    store.setComputers({ status: "error" });
    await advance(0);
    expect(store.getSnapshot().list).toEqual({ status: "error" });
    stop();
  });

  it("Should show no rows of a computer that refuses this phone", async () => {
    const { store, stop, list } = setup();
    store.setComputers(ready(notAllowed));
    await advance(SESSIONS_FALLBACK_POLL_MS);

    expect(store.getSnapshot().list).toEqual({ status: "ready", computers: [] });
    expect(list).not.toHaveBeenCalled();
    stop();
  });

  it("Should read the list again within 5 seconds of a change", async () => {
    const { store, stop, computer, watches } = setup([fixtureStudioSessions[0]!]);
    store.setComputers(ready(online));
    await advance(0);

    computer.rows = fixtureStudioSessions;
    watches[0]!.onEvent(changeOf(fixtureStudioSessions[1]!));
    await advance(5_000);
    expect(Object.keys(rowsOf(store))).toHaveLength(fixtureStudioSessions.length);

    // The change stream is down, so only the poll can see this change.
    watches.at(-1)!.onError(new ComputerApiError({ status: 0 }));
    computer.rows = [fixtureStudioSessions[0]!];
    await advance(5_000);
    expect(Object.keys(rowsOf(store))).toEqual([fixtureStudioSessions[0]!.id]);
    stop();
  });

  it("Should read only the session that changed, and keep what a list read knows", async () => {
    const [first, second, third] = fixtureStudioSessions;
    const row = { ...first!, label_root_id: first!.id };
    const { store, stop, computer, watches, reads, labelCatalog } = setup([row, second!, third!]);
    store.setComputers(ready(online));
    await advance(0);
    expect(reads()).toEqual({ list: 1, sessions: 0 });
    expect(labelCatalog).toHaveBeenCalledTimes(1);

    const { urgent, release } = fixtureLabels;
    const changed = { ...row, name: "Migrate the refunds", session_labels: [urgent, release] };
    computer.rows = [changed, second!, third!];
    watches[0]!.onEvent(changeOf(row));
    await advance(1_000);
    expect(reads()).toEqual({ list: 0, sessions: 1 });
    expect(labelCatalog).toHaveBeenCalledTimes(1);
    expect(sessionsOf(store)).toEqual([changed, second, third]);
    // The other rows are the same objects, so the screen does not draw them again.
    expect(sessionsOf(store)[1]).toBe(second);

    // The user removes the last labels on the computer.
    computer.rows = [{ ...changed, session_labels: [] }, second!, third!];
    watches[0]!.onEvent(changeOf(row));
    await advance(CHANGE_INTERVAL_MS);
    expect(sessionsOf(store)[0]?.session_labels).toEqual([]);
    stop();
  });

  it("Should read the whole list for a change that one session does not show", async () => {
    const { store, stop, computer, watches, reads, labelCatalog } = setup();
    const [first, second, third, ...rest] = fixtureStudioSessions;
    store.setComputers(ready(online));
    await advance(0);
    reads();
    const report = async (change: SessionListChange) => {
      watches[0]!.onEvent(change);
      await advance(CHANGE_INTERVAL_MS);
      return reads();
    };

    // The labels of the computer changed.
    labelCatalog.mockClear();
    expect(await report({ sessionIds: [], wholeList: true })).toEqual({ list: 1, sessions: 0 });
    expect(labelCatalog).toHaveBeenCalledTimes(1);

    expect(await report(NEW_SESSION)).toEqual({ list: 1, sessions: 0 });
    expect(labelCatalog).toHaveBeenCalledTimes(1);

    computer.rows = [second!, third!, ...rest];
    expect(await report({ ...changeOf(first!), wholeList: true })).toEqual({
      list: 1,
      sessions: 0,
    });
    expect(rowsOf(store)).not.toHaveProperty(first!.id);

    // The session read says that an archived session has no place in the list.
    const archived = { ...second!, archived_at: FIXTURE_NOW.toISOString() };
    computer.rows = [archived, third!, ...rest];
    expect(await report(changeOf(second!))).toEqual({ list: 1, sessions: 1 });

    // The session is gone, and its event did not arrive.
    computer.rows = [archived, ...rest];
    expect(await report(changeOf(third!))).toEqual({ list: 1, sessions: 1 });
    expect(rowsOf(store)).not.toHaveProperty(third!.id);
    stop();
  });

  it("Should space the reads of a busy computer and lose no change", async () => {
    const { store, stop, computer, watches, reads } = setup();
    const [first, second, ...rest] = fixtureStudioSessions;
    store.setComputers(ready(online));
    await advance(0);
    reads();

    const busyMs = 10_000;
    for (let elapsed = 0; elapsed < busyMs; elapsed += 100) {
      watches[0]!.onEvent(changeOf(first!));
      await advance(100);
    }
    const { list, sessions } = reads();
    // The stream is up, so the ticks add no read in this time.
    expect(list).toBe(0);
    expect(sessions).toBeGreaterThanOrEqual(5);
    expect(sessions).toBeLessThanOrEqual(busyMs / CHANGE_INTERVAL_MS + 1);

    computer.rows = [{ ...first!, name: "The last change" }, second!, ...rest];
    watches[0]!.onEvent(changeOf(first!));
    await advance(CHANGE_INTERVAL_MS);
    expect(sessionsOf(store)[0]?.name).toBe("The last change");

    // One read of the list costs less than a read of each changed session.
    reads();
    watches[0]!.onEvent(changeOf(...fixtureStudioSessions.slice(0, SESSION_READS + 1)));
    await advance(CHANGE_INTERVAL_MS);
    expect(reads()).toEqual({ list: 1, sessions: 0 });
    stop();
  });

  it("Should read the progress of a turn less often, and none of a hidden session", async () => {
    const { store, stop, watches, reads } = setup();
    const progress = (...rows: SessionSummary[]) => ({ ...changeOf(...rows), activityOnly: true });
    store.setComputers(ready(online));
    await advance(0);
    reads();

    const busyMs = 2 * PROGRESS_INTERVAL_MS;
    for (let elapsed = 0; elapsed < busyMs; elapsed += 100) {
      watches[0]!.onEvent(progress(fixtureStudioSessions[0]!));
      watches[0]!.onEvent({ ...NEW_SESSION, activityOnly: true });
      await advance(100);
    }
    const { list, sessions } = reads();
    expect(list).toBe(0);
    expect(sessions).toBeGreaterThanOrEqual(2);
    expect(sessions).toBeLessThanOrEqual(busyMs / PROGRESS_INTERVAL_MS + 1);

    // A new state of the same session does not wait for the slower reads.
    await advance(1_000);
    reads();
    watches[0]!.onEvent(progress(fixtureStudioSessions[0]!));
    watches[0]!.onEvent(changeOf(fixtureStudioSessions[0]!));
    await advance(1_000);
    expect(reads().sessions).toBe(1);
    stop();
  });

  it("Should read nothing while no screen shows the list, and catch up after", async () => {
    const { store, stop, hide, computer, watches, reads } = setup();
    const [first, ...rest] = fixtureStudioSessions;
    store.setComputers(ready(online));
    await advance(0);
    reads();
    hide();

    computer.rows = [{ ...first!, name: "Changed below a session" }, ...rest];
    watches[0]!.onEvent(changeOf(first!));
    await advance(CHANGE_INTERVAL_MS);
    expect(reads()).toEqual({ list: 0, sessions: 0 });

    const hideAgain = store.show();
    await advance(CHANGE_INTERVAL_MS);
    expect(sessionsOf(store)[0]?.name).toBe("Changed below a session");
    expect(reads()).toEqual({ list: 0, sessions: 1 });

    hideAgain();
    watches[0]!.onEvent({ sessionIds: [], wholeList: true });
    await advance(2 * COMPLETE_READ_MS);
    expect(reads()).toEqual({ list: 0, sessions: 0 });
    // After a change of the phone itself, the open session needs the list now.
    await store.refreshComputer(online.computer.id);
    expect(reads()).toEqual({ list: 1, sessions: 0 });

    await advance(COMPLETE_READ_MS);
    store.show();
    await advance(0);
    expect(reads()).toEqual({ list: 1, sessions: 0 });
    stop();
  });

  it("Should load the list for an open session, also when no screen shows the list", async () => {
    const { store, stop, hide } = setup();
    hide();
    store.setComputers(ready(online));
    await advance(0);
    expect(rowsOf(store).ses_replay).toBeNull();
    stop();
  });

  it("Should read the whole list from time to time, for changes that no event reports", async () => {
    const { store, stop, computer, reads } = setup();
    store.setComputers(ready(online));
    await advance(0);
    reads();

    computer.rows = [fixtureStudioSessions[0]!];
    await advance(COMPLETE_READ_MS + SESSIONS_FALLBACK_POLL_MS);
    expect(reads()).toEqual({ list: 1, sessions: 0 });
    expect(Object.keys(rowsOf(store))).toEqual([fixtureStudioSessions[0]!.id]);
    stop();
  });

  it("Should ask only for the next page, and start again when its place is too old", async () => {
    const { store, stop, list } = setup();
    const [first, second, third, fourth] = fixtureStudioSessions;
    const pages: Record<string, { sessions: SessionSummary[]; nextCursor: string | null }> = {
      "": { sessions: [first!], nextCursor: "page_2" },
      // The computer moved the first session down between the two reads.
      page_2: { sessions: [first!, second!], nextCursor: "page_3" },
      page_3: { sessions: [third!], nextCursor: null },
    };
    let gone = "";
    list.mockImplementation(async (_id, { pinned, active, alwaysOn, cursor } = {}) => {
      if (pinned || active || alwaysOn) return { sessions: [], nextCursor: null };
      if (cursor && cursor === gone) throw new ComputerApiError({ status: 400 });
      return pages[cursor ?? ""]!;
    });
    const ids = () => sessionsOf(store).map(({ id }) => id);
    store.setComputers(ready(online));
    await advance(0);

    list.mockClear();
    await store.loadMore(null);
    expect(list.mock.calls).toEqual([
      [online.computer.id, { profile: "default", cursor: "page_2", order: { sort: "created" } }],
    ]);
    expect(ids()).toEqual([first!.id, second!.id]);

    gone = "page_3";
    pages.page_2 = { sessions: [second!, fourth!], nextCursor: null };
    await store.loadMore(null);
    expect(ids()).toEqual([first!.id, second!.id, fourth!.id]);
    expect(store.getSnapshot().loadingMore).toBe(false);
    expect(rowsOf(store)[first!.id]).toBeNull();
    stop();
  });

  it("Should not draw again after a read that finds nothing new", async () => {
    const { store, stop, draw, list, computer } = setup();
    list.mockImplementation(async () => ({
      sessions: computer.rows.map(row => ({ ...row, runtime: { ...row.runtime } })),
      nextCursor: null,
    }));
    store.setComputers(ready(online));
    await advance(0);
    const before = sessionsOf(store);
    draw.mockClear();
    await store.refresh();
    await advance(0);
    expect(draw).not.toHaveBeenCalled();

    // A new session moves the others down, and they stay the same objects.
    const added = { ...fixtureStudioSessions[0]!, id: "ses_new" };
    computer.rows = [added, ...fixtureStudioSessions];
    await store.refresh();
    expect(draw).toHaveBeenCalledTimes(1);
    expect(
      sessionsOf(store)
        .slice(1)
        .every((row, index) => row === before[index])
    ).toBe(true);
    stop();
  });

  it("Should show a change within 5 seconds when each read takes 2 seconds", async () => {
    const { store, stop, computer, watches, list } = setup();
    store.setComputers(ready(online));
    await advance(0);
    list.mockImplementation(async () => {
      const sessions = computer.rows;
      await new Promise(resolve => setTimeout(resolve, 2_000));
      return { sessions, nextCursor: null };
    });

    // The change arrives just after a read took the old rows.
    watches[0]!.onEvent(NEW_SESSION);
    await advance(400);
    computer.rows = [fixtureStudioSessions[0]!];
    watches[0]!.onEvent(NEW_SESSION);
    await advance(5_000);
    expect(Object.keys(rowsOf(store))).toEqual([fixtureStudioSessions[0]!.id]);
    stop();
  });

  it("Should keep the rows of a computer that stops answering and mark them", async () => {
    const { store, stop, computer } = setup();
    store.setComputers(ready(online));
    await advance(0);

    computer.reachable = false;
    await store.refresh();
    expect(rowsOf(store).ses_replay).toBe("Can't connect");
    stop();
  });

  /** A store with its rows, and the first of them. */
  async function loaded() {
    const context = setup();
    const { store } = context;
    store.setComputers(ready(online));
    await advance(0);
    const { id, workspace_id } = sessionsOf(store)[0]!;
    const refs = [
      { computerId: online.computer.id, workspaceId: workspace_id, sessionId: id },
    ] as const;
    const listed = () => sessionsOf(store).some(row => row.id === id);
    return { ...context, refs, listed };
  }

  it("Should keep a confirmed change when the computer does not answer the next read", async () => {
    const { store, stop, computer, refs, listed } = await loaded();
    computer.reachable = false;
    store.keep(refs, { kind: "deleted" });
    await store.refreshComputer(online.computer.id);
    expect(listed()).toBe(false);

    // The rows of the computer replace the kept change as soon as it answers.
    computer.reachable = true;
    await store.refreshComputer(online.computer.id);
    expect(listed()).toBe(true);
    stop();
  });

  it("Should bring an archived session back after its undo, also without a read", async () => {
    const { store, stop, computer, refs, listed } = await loaded();
    computer.reachable = false;
    store.keep(refs, { kind: "archived", at: FIXTURE_NOW.toISOString() });
    expect(listed()).toBe(false);
    store.keep(refs, { kind: "unarchived" });
    expect(listed()).toBe(true);
    stop();
  });

  it("Should let only a read that started after a confirmed change replace it", async () => {
    const { store, stop, computer, list, refs, listed } = await loaded();
    const answers: (() => void)[] = [];
    list.mockImplementation(async () => {
      await new Promise<void>(resolve => answers.push(resolve));
      return { sessions: computer.rows, nextCursor: null };
    });
    const answerAll = () => answers.splice(0).forEach(resolve => resolve());
    const before = store.refresh();
    await advance(0);
    store.keep(refs, { kind: "deleted" });
    answerAll();
    await before;
    expect(listed()).toBe(false);

    const after = store.refresh();
    await advance(0);
    answerAll();
    await after;
    expect(listed()).toBe(true);
    stop();
  });

  it("Should keep a returned session when an older answer does not have it", async () => {
    const { store, stop, computer, list, refs, listed } = await loaded();
    store.keep(refs, { kind: "archived", at: FIXTURE_NOW.toISOString() });
    computer.rows = computer.rows.filter(row => row.id !== refs[0].sessionId);
    const answers: (() => void)[] = [];
    list.mockImplementation(async () => {
      await new Promise<void>(resolve => answers.push(resolve));
      return { sessions: computer.rows, nextCursor: null };
    });
    /** One read that answers after these changes. */
    const readAfter = async (...changes: Parameters<typeof store.keep>[1][]) => {
      const read = store.refresh();
      await advance(0);
      for (const change of changes) store.keep(refs, change);
      answers.splice(0).forEach(resolve => resolve());
      await read;
    };
    await readAfter({ kind: "unarchived" });
    expect(listed()).toBe(true);
    await readAfter({ kind: "unarchived" }, { kind: "deleted" });
    expect(listed()).toBe(false);
    stop();
  });

  it("Should show a pinned session that is older than the loaded pages", async () => {
    const { store, stop, list } = setup();
    const [first, second] = fixtureStudioSessions;
    const pinned = { ...second!, pinned_at: FIXTURE_NOW.toISOString() };
    list.mockImplementation(async (_id, options) =>
      options?.pinned
        ? { sessions: [pinned], nextCursor: null }
        : { sessions: [first!], nextCursor: "page_2" }
    );
    store.setComputers(ready(online));
    await advance(0);

    expect(Object.keys(rowsOf(store)).sort()).toEqual([first!.id, pinned.id].sort());
    const state = store.getSnapshot().list;
    expect(state.status === "ready" && state.computers[0]!.nextCursor).toBe("page_2");
    stop();
  });

  it("Should put pinned sessions first and keep the newer values of a session", async () => {
    const { store, stop, list } = setup();
    const [first, second, third] = fixtureStudioSessions;
    const unpinned = { ...first!, pinned_at: null };
    const pinned = { ...first!, pinned_at: FIXTURE_NOW.toISOString() };
    const oldPin = { ...second!, pinned_at: FIXTURE_NOW.toISOString() };
    // The user pins the first session after the page and before the read of the pinned ones.
    list.mockImplementation(async (_id, options) => {
      if (options?.active) return { sessions: [unpinned, third!], nextCursor: null };
      return options?.pinned
        ? { sessions: [oldPin, pinned], nextCursor: null }
        : { sessions: [unpinned], nextCursor: "page_2" };
    });
    store.setComputers(ready(online));
    await advance(0);

    const state = store.getSnapshot().list;
    expect(state.status === "ready" && state.computers[0]!.sessions).toEqual([
      oldPin,
      pinned,
      third,
    ]);
    stop();
  });

  it("Should keep every always-on agent past the loaded pages, and in the cache", async () => {
    const { store, stop, list, watches, writeCache } = setup();
    const agents = Array.from({ length: 3 }, (_, index) =>
      fixtureAgentSession({ id: `ses_agent_${index}`, agent_name: `agent-${index}` })
    );
    const recent = fixtureManySessions.slice(0, 50);
    list.mockImplementation(async (_id, { pinned, active, alwaysOn, cursor } = {}) => {
      if (pinned || active) return { sessions: [], nextCursor: null };
      if (!alwaysOn) return { sessions: recent, nextCursor: "page_2" };
      // A computer that ignores the filter answers with its other sessions too.
      return cursor
        ? { sessions: [agents[2]!], nextCursor: null }
        : { sessions: [recent[0]!, agents[0]!, agents[1]!], nextCursor: "agents_2" };
    });
    store.setComputers(ready(online));
    await advance(1_000);
    const agentIds = agents.map(({ id }) => id);
    expect(Object.keys(rowsOf(store))).toEqual(expect.arrayContaining(agentIds));
    expect(sessionsOf(store)).toHaveLength(53);
    const [saved] = writeCache.mock.calls.at(-1)! as unknown as [CachedSessionList[]];
    expect(saved[0]!.sessions.map(({ id }) => id)).toEqual(expect.arrayContaining(agentIds));

    // The agent got a proposal. Only a read of the list has the new state.
    agents[2] = fixtureAgentSession(
      { id: "ses_agent_2", agent_name: "agent-2" },
      { pending_proposals_count: 1 }
    );
    watches[0]!.onEvent({ ...changeOf(agents[2]), alwaysOn: true });
    await advance(CHANGE_INTERVAL_MS);
    const row = sessionsOf(store).find(({ id }) => id === "ses_agent_2");
    expect(row?.instance_summary?.pending_proposals_count).toBe(1);
    stop();
  });

  it("Should not ask an earlier release for its always-on agents", async () => {
    const { store, stop, list } = setup();
    list.mockResolvedValue({ sessions: [fixtureStudioSessions[0]!], nextCursor: "page_2" });
    const computer = { ...online.computer, version: "0.8.5" };
    store.setComputers(ready({ ...online, computer }));
    await advance(0);
    expect(list.mock.calls.some(([, options]) => options?.alwaysOn)).toBe(false);
    stop();
  });

  it("Should list the default profile, then the chosen one, and keep the activity of the others", async () => {
    const { store, stop, list, computer } = setup();
    const own = fixtureSessionSummary({ id: "ses_own", updated_at: minutesAgo(5) });
    const design = fixtureSessionSummary({
      id: "ses_design",
      profile_name: "design",
      badge: "waiting-for-input",
      updated_at: minutesAgo(1),
    });
    computer.rows = [own, design];
    list.mockImplementation(async (_id, { profile, active } = {}) => ({
      sessions: computer.rows
        .filter(row => !profile || row.profile_name === profile)
        .filter(row => !active || row.badge !== "idle"),
      nextCursor: null,
    }));
    const first = () => {
      const state = store.getSnapshot().list;
      if (state.status !== "ready") throw new Error("The list is not ready.");
      return state.computers[0]!;
    };
    store.setComputers(ready(online));
    await advance(0);
    expect(Object.keys(rowsOf(store))).toEqual(["ses_own"]);
    expect(first().profiles).toEqual(["default", "design"]);
    // The request still waits for the user, so the counts have it.
    expect(first().otherProfiles?.map(({ id }) => id)).toEqual(["ses_design"]);

    store.setProfile("design");
    expect(rowsOf(store)).not.toHaveProperty("ses_own");
    await advance(0);
    expect(Object.keys(rowsOf(store))).toEqual(["ses_design"]);

    store.setProfile(null);
    await advance(0);
    expect(Object.keys(rowsOf(store)).sort()).toEqual(["ses_design", "ses_own"]);
    expect(first().otherProfiles ?? []).toEqual([]);
    stop();
  });

  it("Should count a new session of a profile that the phone does not know yet", async () => {
    const { store, stop, list, watches, computer, profiles } = setup();
    const own = fixtureSessionSummary({ id: "ses_own", updated_at: minutesAgo(5) });
    computer.rows = [own];
    list.mockImplementation(async (_id, { profile } = {}) => ({
      sessions: computer.rows.filter(row => !profile || row.profile_name === profile),
      nextCursor: null,
    }));
    store.setComputers(ready(online));
    await advance(0);
    expect(firstOf(store)).toMatchObject({ profiles: ["default"], otherProfiles: [] });

    const waiting = fixtureSessionSummary({
      id: "ses_new",
      profile_name: "design",
      badge: "waiting-for-input",
      updated_at: minutesAgo(0),
    });
    computer.rows = [own, waiting];
    watches[0]!.onEvent(NEW_SESSION);
    await advance(CHANGE_INTERVAL_MS);
    expect(firstOf(store)?.otherProfiles?.map(({ id }) => id)).toEqual(["ses_new"]);
    expect(firstOf(store)?.profiles).toEqual(["default", "design"]);
    expect(Object.keys(rowsOf(store))).toEqual(["ses_own"]);
    expect(profiles).toHaveBeenCalledTimes(1);
    stop();
  });

  it("Should know the always-on agents of the other profiles, also without an active one", async () => {
    const { store, stop, list, computer } = setup();
    const own = fixtureSessionSummary({ id: "ses_own", updated_at: minutesAgo(5) });
    const paused = fixtureAgentSession(
      { id: "ses_paused", agent_name: "triage", profile_name: "design" },
      { state: "paused", pause_reason: "manual" }
    );
    computer.rows = [own, paused];
    list.mockImplementation(async (_id, { profile, active } = {}) => ({
      sessions: active
        ? []
        : computer.rows.filter(row => !profile || (row.profile_name || "default") === profile),
      nextCursor: null,
    }));
    store.setComputers(ready(online));
    await advance(0);
    expect(Object.keys(rowsOf(store))).toEqual(["ses_own"]);
    expect(firstOf(store)?.otherProfiles?.map(({ id }) => id)).toEqual(["ses_paused"]);
    stop();
  });

  it("Should give the rows of a profile back when no read of another one succeeds", async () => {
    const { store, stop, computer } = setup([
      fixtureSessionSummary({ id: "ses_own", updated_at: minutesAgo(5) }),
    ]);
    store.setComputers(ready(online));
    await advance(0);

    computer.reachable = false;
    store.setProfile("design");
    await advance(0);
    expect(rowsOf(store)).toEqual({});
    store.setProfile("default");
    await advance(0);
    expect(Object.keys(rowsOf(store))).toEqual(["ses_own"]);
    stop();
  });

  it("Should keep the newest profiles when an older read answers last", async () => {
    const { store, stop, profiles } = setup();
    const own = fixtureSessionSummary({ id: "ses_own", updated_at: minutesAgo(5) });
    const design = fixtureSessionSummary({
      id: "ses_design",
      profile_name: "design",
      updated_at: minutesAgo(5),
    });
    let answerFirst: () => void = () => undefined;
    profiles.mockImplementationOnce(
      () =>
        new Promise(resolve => {
          answerFirst = () => resolve({ sessions: [own], nextCursor: null });
        })
    );
    profiles.mockResolvedValue({ sessions: [own, design], nextCursor: null });
    store.setComputers(ready(online));
    await advance(0);
    await store.refresh();
    await advance(0);
    answerFirst();
    await advance(0);
    expect(firstOf(store)?.profiles).toEqual(["default", "design"]);
    stop();
  });

  it("Should keep a profile that a row names while the read of the profiles runs", async () => {
    const { store, stop, list, watches, computer, profiles } = setup();
    const own = fixtureSessionSummary({ id: "ses_own", updated_at: minutesAgo(5) });
    const design = fixtureSessionSummary({
      id: "ses_design",
      profile_name: "design",
      badge: "running",
      updated_at: minutesAgo(1),
    });
    computer.rows = [own];
    list.mockImplementation(async (_id, { profile } = {}) => ({
      sessions: computer.rows.filter(row => !profile || row.profile_name === profile),
      nextCursor: null,
    }));
    let answer: (rows: SessionSummary[]) => void = () => undefined;
    const answerLater = () =>
      new Promise<Awaited<ReturnType<List>>>(resolve => {
        answer = sessions => resolve({ sessions, nextCursor: null });
      });
    profiles.mockImplementationOnce(answerLater);
    store.setComputers(ready(online));
    await advance(0);
    computer.rows = [own, design];
    watches[0]!.onEvent(NEW_SESSION);
    await advance(CHANGE_INTERVAL_MS);
    answer([own]);
    await advance(0);
    expect(firstOf(store)?.profiles).toEqual(["default", "design"]);

    // The next read starts after the last session of the profile is gone, so it removes the name.
    computer.rows = [own];
    await store.refresh();
    await advance(0);
    expect(firstOf(store)?.profiles).toEqual(["default"]);
    stop();
  });

  it("Should say when older sessions can have another profile, and learn its name from a row", async () => {
    const { store, stop, list, profiles } = setup();
    const own = fixtureSessionSummary({ id: "ses_own", updated_at: minutesAgo(5) });
    const old = fixtureSessionSummary({
      id: "ses_old",
      profile_name: "design",
      updated_at: minutesAgo(5),
    });
    profiles.mockResolvedValue({ sessions: [own], nextCursor: "older" });
    const last = fixtureSessionSummary({
      id: "ses_last",
      profile_name: "atlas",
      updated_at: minutesAgo(90),
    });
    list.mockImplementation(async (_id, { profile, active, pinned, alwaysOn, cursor } = {}) => {
      if (active || pinned || alwaysOn) return { sessions: [], nextCursor: null };
      if (profile) return { sessions: [own], nextCursor: null };
      return cursor
        ? { sessions: [last], nextCursor: null }
        : { sessions: [own, old], nextCursor: "page_2" };
    });
    store.setComputers(ready(online));
    await advance(0);
    expect(firstOf(store)).toMatchObject({ profiles: ["default"], moreProfiles: true });

    store.setProfile(null);
    await advance(0);
    expect(firstOf(store)).toMatchObject({ profiles: ["default", "design"], moreProfiles: true });
    await store.loadMore(null);
    expect(firstOf(store)?.profiles).toEqual(["atlas", "default", "design"]);
    stop();
  });

  it("Should read the label groups with each read of the list", async () => {
    const { store, stop, computer } = setup();
    const groups = () => {
      const { list } = store.getSnapshot();
      return list.status === "ready" ? list.computers[0]!.labelCatalog?.groups : undefined;
    };
    store.setComputers(ready(online));
    await advance(0);
    expect(groups()).toEqual(fixtureLabelCatalog.groups);

    computer.catalog = { ...fixtureLabelCatalog, revision: "labels-2", groups: [] };
    await store.refresh();
    await advance(0);
    expect(groups()).toEqual([]);
    stop();
  });

  it("Should keep the newest label catalog when an older read answers last", async () => {
    const { store, stop, computer, labelCatalog } = setup();
    let answerFirst: () => void = () => undefined;
    labelCatalog.mockImplementationOnce(
      () =>
        new Promise(resolve => {
          answerFirst = () => resolve(fixtureLabelCatalog);
        })
    );
    store.setComputers(ready(online));
    await advance(0);
    computer.catalog = { ...fixtureLabelCatalog, revision: "labels-2" };
    await store.refresh();
    await advance(0);
    answerFirst();
    await advance(0);

    const state = store.getSnapshot().list;
    expect(state.status === "ready" && state.computers[0]!.labelCatalog?.revision).toBe("labels-2");
    stop();
  });

  it("Should keep every session that works now, and say when there are more", async () => {
    const { store, stop, list } = setup();
    const [first, second] = fixtureStudioSessions;
    list.mockImplementation(async (_id, options) => {
      if (options?.pinned || options?.alwaysOn) return { sessions: [], nextCursor: null };
      const row = options?.active ? second! : first!;
      return { sessions: [row], nextCursor: "page_2" };
    });
    store.setComputers(ready(online));
    await advance(0);

    expect(Object.keys(rowsOf(store)).sort()).toEqual([first!.id, second!.id].sort());
    const state = store.getSnapshot().list;
    expect(state.status === "ready" && state.computers[0]!.moreActive).toBe(true);
    stop();
  });

  it("Should read the pages in the chosen order and drop the answer of the old one", async () => {
    const { store, stop, list, orders } = setup();
    store.setComputers(ready(online));
    await advance(0);
    expect(orders()).toEqual([{ sort: "created" }]);

    // The change arrives while the computer still answers the read by name.
    const [byName, byActivity] = fixtureStudioSessions;
    let answer: () => void = () => undefined;
    list.mockImplementationOnce(
      () =>
        new Promise(resolve => {
          answer = () => resolve({ sessions: [byName!], nextCursor: null });
        })
    );
    list.mockResolvedValue({ sessions: [byActivity!], nextCursor: null });
    store.setOrder({ ...DEFAULT_VIEW, sort: "name" });
    store.setOrder({ ...DEFAULT_VIEW, sort: "last_activity" });
    answer();
    await advance(0);
    expect(orders().slice(1)).toEqual([{ sort: "name" }, { sort: "last_activity" }]);
    expect(Object.keys(rowsOf(store))).toEqual([byActivity!.id]);
    stop();
  });

  it("Should sort by a label group with the ID of the computer", async () => {
    const { store, stop, orders } = setup();
    store.setOrder({ ...DEFAULT_VIEW, labelSort: "single:priority" });
    store.setComputers(ready(online));
    await advance(0);
    expect(orders().at(-1)).toEqual({ labelGroupId: "grp_priority" });

    // A computer without the group has nothing to sort by it.
    store.setOrder({ ...DEFAULT_VIEW, labelSort: "single:gone" });
    await advance(0);
    expect(orders().at(-1)).toEqual({ sort: "created" });
    stop();
  });

  it("Should use the label groups only for the profile that has them", async () => {
    const { store, stop, orders } = setup();
    store.setOrder({ ...DEFAULT_VIEW, labelSort: "single:priority" });
    store.setComputers(ready(online));
    await advance(0);
    expect(orders().at(-1)).toEqual({ labelGroupId: "grp_priority" });

    // The computer refuses the group for another profile, and for all of them.
    for (const profile of ["design", null]) {
      const before = orders().length;
      store.setProfile(profile);
      await advance(0);
      const next = orders().slice(before);
      expect(next).toContainEqual({ sort: "created" });
      expect(next).not.toContainEqual({ labelGroupId: "grp_priority" });
    }
    store.setProfile("design");
    await advance(0);
    expect(firstOf(store)?.labelCatalog).toBeNull();

    store.setProfile("default");
    await advance(0);
    expect(orders().at(-1)).toEqual({ labelGroupId: "grp_priority" });
    expect(firstOf(store)?.labelCatalog).toEqual(fixtureLabelCatalog);
    stop();
  });

  it("Should recover when the computer deletes the label group that sorts the list", async () => {
    const { store, stop, list, computer, orders } = setup();
    store.setOrder({ ...DEFAULT_VIEW, labelSort: "single:priority" });
    store.setComputers(ready(online));
    await advance(0);

    computer.catalog = { ...fixtureLabelCatalog, revision: "labels-2", groups: [], labels: [] };
    list.mockImplementation(async (_id, options) => {
      if (options?.order && "labelGroupId" in options.order) {
        throw new ComputerApiError({ status: 404 });
      }
      return { sessions: fixtureStudioSessions, nextCursor: null };
    });
    await store.refresh();
    await store.refresh();
    expect(orders().at(-1)).toEqual({ sort: "created" });
    expect(rowsOf(store).ses_replay).not.toBe("Can't connect");
    stop();
  });

  it("Should write nothing to the cache after sign-out", async () => {
    const { store, stop, writeCache } = setup();
    store.setComputers(ready(online));
    await advance(0);
    stop();
    await advance(60_000);

    expect(writeCache).not.toHaveBeenCalled();
    expect(store.getSnapshot().list).toEqual({ status: "loading" });
  });
});
