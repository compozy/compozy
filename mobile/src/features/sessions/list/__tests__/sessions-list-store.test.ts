import { AppState, type NativeEventSubscription } from "react-native";

import { ComputerApiError } from "@/data/api-error";
import { fixtureLabelCatalog } from "@/data/fixture-session-details";
import { fixtureHomeSessions, fixtureStudioSessions } from "@/data/fixture-sessions";
import { FIXTURE_NOW, fixtureComputersByStatus } from "@/data/fixtures";
import type {
  SessionListChange,
  SessionsApi,
  SessionSummary,
  StreamHandlers,
} from "@/data/sessions";
import type { ComputerSnapshot } from "@/data/types";

import { listedSessions } from "../session-threads";
import { DEFAULT_VIEW } from "../session-view";
import {
  CHANGE_INTERVAL_MS,
  SESSIONS_FALLBACK_POLL_MS,
  SessionsListStore,
} from "../sessions-list-store";

type List = SessionsApi["list"];

const { online, offline, notAllowed } = fixtureComputersByStatus;

const CHANGE: SessionListChange = { sessionIds: ["ses_replay"] };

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
  const labelCatalog = jest.fn(async () => computer.catalog);
  const api: Partial<SessionsApi> = {
    list,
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
  const stop = store.subscribe(() => undefined);
  return { store, stop, computer, watches, list, labelCatalog, writeCache };
}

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
    watches[0]!.onEvent(CHANGE);
    await advance(5_000);
    expect(Object.keys(rowsOf(store))).toHaveLength(fixtureStudioSessions.length);

    // The change stream is down, so only the poll can see this change.
    watches.at(-1)!.onError(new ComputerApiError({ status: 0 }));
    computer.rows = [fixtureStudioSessions[0]!];
    await advance(5_000);
    expect(Object.keys(rowsOf(store))).toEqual([fixtureStudioSessions[0]!.id]);
    stop();
  });

  it("Should space the reads of a busy computer and lose no change", async () => {
    const { store, stop, computer, watches, list, labelCatalog } = setup();
    store.setComputers(ready(online));
    await advance(0);
    list.mockClear();
    labelCatalog.mockClear();

    const busyMs = 10_000;
    for (let elapsed = 0; elapsed < busyMs; elapsed += 100) {
      watches[0]!.onEvent(CHANGE);
      await advance(100);
    }
    // The stream is up, so the ticks add no read in this time.
    expect(list.mock.calls.length).toBeGreaterThanOrEqual(5);
    expect(list.mock.calls.length).toBeLessThanOrEqual(busyMs / CHANGE_INTERVAL_MS + 1);
    expect(labelCatalog).toHaveBeenCalledTimes(list.mock.calls.length);

    computer.rows = [fixtureStudioSessions[0]!];
    watches[0]!.onEvent(CHANGE);
    await advance(CHANGE_INTERVAL_MS);
    expect(Object.keys(rowsOf(store))).toEqual([fixtureStudioSessions[0]!.id]);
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
    watches[0]!.onEvent(CHANGE);
    await advance(400);
    computer.rows = [fixtureStudioSessions[0]!];
    watches[0]!.onEvent(CHANGE);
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
      if (options?.pinned) return { sessions: [], nextCursor: null };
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
    const { store, stop, list } = setup();
    const orders = () => list.mock.calls.map(([, options]) => options?.order);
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
    const { store, stop, list } = setup();
    store.setOrder({ ...DEFAULT_VIEW, labelSort: "single:priority" });
    store.setComputers(ready(online));
    await advance(0);
    expect(list.mock.calls.at(-1)![1]?.order).toEqual({ labelGroupId: "grp_priority" });

    // A computer without the group has nothing to sort by it.
    store.setOrder({ ...DEFAULT_VIEW, labelSort: "single:gone" });
    await advance(0);
    expect(list.mock.calls.at(-1)![1]?.order).toEqual({ sort: "created" });
    stop();
  });

  it("Should recover when the computer deletes the label group that sorts the list", async () => {
    const { store, stop, list, computer } = setup();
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
    expect(list.mock.calls.at(-1)![1]?.order).toEqual({ sort: "created" });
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
