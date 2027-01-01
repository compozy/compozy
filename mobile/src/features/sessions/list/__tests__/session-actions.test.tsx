// Invariant: a verb shows only when the session can take it, asks before it ends work, and puts the
// old state back when the computer refuses it (Business Rule 18c). Owning layer: the menu and the
// verbs of a session.
import { act, renderHook, waitFor } from "@testing-library/react-native";
import { Alert } from "react-native";

import { ComputerApiError } from "@/data/api-error";
import type { CompozyDataSource } from "@/data/data-source";
import { DataSourceProvider } from "@/data/data-source-context";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import { fixtureLabelCatalog } from "@/data/fixture-session-details";
import { fixtureSessionSummary, fixtureStudioSessions } from "@/data/fixture-sessions";
import { fixtureComputersByStatus, minutesAgo } from "@/data/fixtures";
import type { SessionRef, SessionsApi, SessionSummary } from "@/data/sessions";

import { shareOpenSession } from "../../details/open-sessions";
import { useOpenSessionActions } from "../../details/use-open-session-actions";
import type { SessionStore } from "../../session-store";
import { actionFailureReason } from "../session-action-failure";
import { sessionChangesStoreFor, withChanges, type SessionChanges } from "../session-changes-store";
import { forkSession } from "../session-fork";
import { labelChange, labelSections, toggledLabels } from "../session-labels-model";
import { formatReturnTime, laterPresetTime } from "../session-later-times";
import { sessionMenu, sessionSwipes } from "../session-menu";
import { sessionNoticeStoreFor } from "../session-notice-store";
import { sessionKey } from "../session-threads";
import { sessionsListStoreFor } from "../sessions-list-store";
import { useSessionActions } from "../use-session-actions";

const mockLock = { available: true, confirm: jest.fn(async () => true) };
const mockRouter = { push: jest.fn() };
let mockKeys = 0;

jest.mock("@/features/lock/app-lock-provider", () => ({ useAppLock: () => mockLock }));
jest.mock("expo-router", () => ({ useRouter: () => mockRouter }));
jest.mock("expo-crypto", () => ({ randomUUID: () => `key_${(mockKeys += 1)}` }));

const session = (change: Partial<SessionSummary> = {}) =>
  fixtureSessionSummary({
    id: "ses_1",
    name: "Fix the report",
    state: "stopped",
    updated_at: minutesAgo(5),
    ...change,
  });
const child = session({ id: "ses_2", name: "Check the totals", tree_parent_session_id: "ses_1" });
const ref: SessionRef = {
  computerId: "cmp_studio",
  workspaceId: "ws_platform",
  sessionId: "ses_1",
};
const refusal = (status: number, code: string | null = null, message = "The disk is full.") =>
  new ComputerApiError({ status, code, message });

/** Taps the button with this text in the next alerts, in order. */
function answer(...texts: string[]) {
  return jest.spyOn(Alert, "alert").mockImplementation((_title, _text, buttons = []) => {
    if (buttons.length === 0) return;
    const text = texts.shift();
    const button = buttons.find(item => item.text === text);
    if (!button) throw new Error(`The alert has no button "${text}".`);
    button.onPress?.();
  });
}

async function setup(patch: Partial<SessionsApi> = {}, children: SessionSummary[] = []) {
  const api = {
    descendants: jest.fn(async () => children),
    setPinned: jest.fn(async () => session()),
    archive: jest.fn(async () => session()),
    unarchive: jest.fn(async () => session()),
    remove: jest.fn(async () => undefined),
    ...patch,
  };
  const sessions = api as unknown as SessionsApi;
  const { result } = await renderHook(() => useSessionActions(), {
    wrapper: ({ children: content }) => (
      <DataSourceProvider value={{ sessions } as CompozyDataSource}>{content}</DataSourceProvider>
    ),
  });
  const run = result.current;
  const notice = () => sessionNoticeStoreFor(sessions).getSnapshot();
  const changes = () => sessionChangesStoreFor(sessions).getSnapshot();
  return { api, run, notice, changes };
}

beforeEach(() => {
  mockLock.available = true;
  mockLock.confirm.mockClear().mockResolvedValue(true);
});

afterEach(() => {
  jest.restoreAllMocks();
});

describe("sessionMenu", () => {
  const actions = (item: SessionSummary, live = true) =>
    sessionMenu(item, live, "en")
      .flat()
      .map(({ action }) => action);

  it("Should acknowledge a blocker or a whole family independently", () => {
    const item = session({
      attention_acknowledgeable: true,
      children: { total: 1, working: 0, waiting: 1, needs_you: 1, done: 0, in_review: 0 },
    });
    expect(actions(item)).toEqual(expect.arrayContaining(["mark-seen", "mark-family-seen"]));
    expect(
      actions({
        ...item,
        attention_acknowledgeable: false,
        attention_dismissible: false,
        attention_acknowledged: true,
      })
    ).not.toContain("mark-seen");
    expect(actions(item, false)).not.toContain("mark-family-seen");
    const seen = { ...item, children: { ...item.children!, needs_you: 0 } };
    expect(actions(seen)).not.toContain("mark-family-seen");
    expect(actions({ ...item, archived_at: minutesAgo(1) })).not.toContain("mark-family-seen");
  });
  it("Should leave only the verbs of the phone while the computer is offline", () => {
    const [refund] = fixtureStudioSessions;
    expect(actions(refund!, false)).toEqual([
      "open",
      "copy-title",
      "copy-branch",
      "share-pull-request",
    ]);
  });

  it("Should keep only local actions on a session of another profile", () => {
    const work = session({ profile_name: "work", state: "active" });
    expect(actions(work)).toEqual(actions(work, false));
    expect(actions(work)).toContain("open");
  });

  it("Should offer labels only on a top session", () => {
    expect(actions(session())).toContain("labels");
    expect(actions(child)).not.toContain("labels");
  });

  it("Should offer the way back for a pinned, a Later, and an archived session", () => {
    expect(actions(session({ pinned_at: minutesAgo(1) }))).toEqual(
      expect.arrayContaining(["unpin", "later"])
    );
    const parked = actions(session({ later: { parked_at: minutesAgo(1), pending_messages: 0 } }));
    expect(parked).toContain("resume");
    expect(parked).not.toContain("later");
    const archived = actions(session({ archived_at: minutesAgo(1) }));
    expect(archived).toContain("unarchive");
    expect(archived).not.toContain("fork");
    expect(archived).not.toContain("archive");
  });

  it("Should not end a working subagent or an always-on session", () => {
    const subagent = session({
      state: "active",
      turn_running: true,
      lineage: { spawn_role: "subagent" } as SessionSummary["lineage"],
    });
    expect(actions(subagent)).not.toContain("archive");
    const alwaysOn = session({ instance_summary: {} as SessionSummary["instance_summary"] });
    expect(actions(alwaysOn)).toEqual(["open", "labels", "pin", "copy-title"]);
  });

  it("Should say that the archive stops a live session, and offer both on a swipe", () => {
    const menu = sessionMenu(session({ state: "active" }), true, "en");
    expect(menu.flat().find(({ action }) => action === "archive")?.label).toBe(
      "Stop and archive session"
    );
    const { leading, trailing } = sessionSwipes(menu);
    expect(leading.map(({ action }) => action)).toEqual(["pin"]);
    expect(trailing.map(({ action }) => action)).toEqual(["stop", "archive"]);
  });
});

describe("useSessionActions", () => {
  it("Should show the marked and pending counts after the family changes", async () => {
    const markFamilySeen = jest.fn(async () => ({
      marked: 4,
      acknowledged: 2,
      skipped: 0,
      failures: [],
    }));
    const { run, notice } = await setup({ markFamilySeen });
    await run("mark-family-seen", { ref, session: session() });
    expect(markFamilySeen).toHaveBeenCalledWith(ref);
    expect(notice()).toMatchObject({ kind: "seen", marked: 4, acknowledged: 2 });
  });

  it("Should show a pin at once and take it back when the computer refuses it", async () => {
    const alert = answer();
    let refuse: (cause: unknown) => void = () => undefined;
    const setPinned = () =>
      new Promise<SessionSummary>((_resolve, reject) => {
        refuse = reject;
      });
    const { run, changes } = await setup({ setPinned });
    const done = run("pin", { ref, session: session() });
    expect(changes().get(sessionKey(ref))).toEqual([expect.objectContaining({ kind: "pinned" })]);

    refuse(refusal(500));
    await expect(done).resolves.toBe(false);
    expect(changes().size).toBe(0);
    expect(alert).toHaveBeenCalledWith("Couldn't pin the session", "The disk is full.");
  });

  /** What the list draws for these rows of the computer. */
  const drawn = (
    changes: SessionChanges,
    sessions: SessionSummary[],
    ancestors: SessionSummary[] = []
  ) => {
    const entry = { computer: fixtureComputersByStatus.online, sessions, ancestors };
    return withChanges([{ ...entry, live: true, nextCursor: null }], changes)[0]!.sessions;
  };

  it("Should show the confirmed state until the computer answers a read", async () => {
    let answerRead: () => void = () => undefined;
    const read = new Promise<void>(resolve => {
      answerRead = resolve;
    });
    const waiting = session({
      state: "active",
      badge: "needs-attention",
      turn_running: true,
      attention_dismissible: true,
      board_column: "needs_you",
    });
    const interrupted = session({
      badge: "needs-attention",
      attention_dismissible: true,
      board_column: "needs_you",
      restart: { state: "interrupted", can_continue: true, reason: "disabled" },
    });
    const parked = session({ later: { parked_at: minutesAgo(1), pending_messages: 0 } });
    const archived = session({ archived_at: minutesAgo(1) });
    const verbs = [
      { verb: "stop", row: waiting, shown: { state: "stopping", turn_running: true } },
      {
        verb: "mark-seen",
        row: waiting,
        shown: { badge: "idle", attention_dismissible: false, board_column: "done" },
      },
      // The restart closed the session, and the user did not stop it.
      { verb: "mark-seen", row: interrupted, shown: { badge: "idle", board_column: "done" } },
      { verb: "resume", row: parked, shown: { later: undefined } },
      { verb: "unarchive", row: archived, shown: { archived_at: null } },
    ] as const;
    const { api, run, changes } = await setup({
      stop: jest.fn(async () => "stopping" as const),
      markSeen: jest.fn(async () => undefined),
      resumeFromLater: jest.fn(async () => session()),
    });
    const list = sessionsListStoreFor(api as unknown as SessionsApi);
    jest.spyOn(list, "refreshComputer").mockReturnValue(read);
    // The computer brings the parked child back with its parent.
    const parkedChild = { ...child, later: parked.later };
    jest.spyOn(list, "descendantsOf").mockReturnValue([parkedChild]);
    const targets = verbs.map(({ verb, row }, index) => ({
      ref: { ...ref, sessionId: `ses_${verb}_${index}` },
      session: { ...row, id: `ses_${verb}_${index}` },
    }));
    const done = verbs.map(({ verb }, index) => run(verb, targets[index]!));
    await act(async () => undefined);

    verbs.forEach(({ shown }, index) => {
      expect(drawn(changes(), [targets[index]!.session])).toEqual([expect.objectContaining(shown)]);
    });
    expect(drawn(changes(), [parkedChild])).toEqual([
      expect.objectContaining({ later: undefined }),
    ]);
    // A child can keep its archived parent on the screen. The parent comes back to the list.
    expect(drawn(changes(), [], [targets[4]!.session])).toHaveLength(1);
    answerRead();
    await expect(Promise.all(done)).resolves.toEqual([true, true, true, true, true]);
    expect(changes().size).toBe(0);
  });

  it("Should leave the signals that a family mark does not clear", async () => {
    const { api, run, changes } = await setup({
      markFamilySeen: jest.fn(async () => ({
        dry_run: false,
        matched: 1,
        marked: 1,
        acknowledged: 0,
        unchanged: 0,
        skipped: 0,
        skip_counts: {},
        failures: [],
      })),
    });
    let answerRead: () => void = () => undefined;
    jest
      .spyOn(sessionsListStoreFor(api as unknown as SessionsApi), "refreshComputer")
      .mockReturnValue(
        new Promise<void>(resolve => {
          answerRead = resolve;
        })
      );
    // One failed subagent has a session to mark. The one that waits belongs to the provider.
    const main = session({
      badge: "needs-attention",
      board_column: "needs_you",
      attention_dismissible: true,
      attention_changed_at: minutesAgo(5),
      instance_summary: {
        state: "active",
        checks_enabled: true,
      } as SessionSummary["instance_summary"],
      subagent_summary: {
        total: 2,
        live: 1,
        failed: 1,
        attention: 1,
        unseen: 1,
        most_urgent: "attention",
      },
    });
    const done = run("mark-family-seen", { ref, session: main });
    await act(async () => undefined);
    expect(drawn(changes(), [main])).toEqual([
      expect.objectContaining({
        badge: "waiting",
        board_column: "waiting",
        attention_dismissible: false,
        subagent_summary: expect.objectContaining({ attention: 1, unseen: 0 }),
      }),
    ]);
    const newer = { ...main, attention_changed_at: minutesAgo(1) };
    expect(drawn(changes(), [newer])).toEqual([newer]);
    answerRead();
    await done;
  });

  it("Should keep a confirmed stop on the row while another action runs on it", async () => {
    let answerPin: () => void = () => undefined;
    const answers: (() => void)[] = [];
    const { api, run, changes } = await setup({
      stop: jest.fn(async () => "stopped" as const),
      setPinned: () =>
        new Promise<SessionSummary>(resolve => {
          answerPin = () => resolve(session());
        }),
    });
    jest
      .spyOn(sessionsListStoreFor(api as unknown as SessionsApi), "refreshComputer")
      .mockImplementation(() => new Promise<void>(resolve => answers.push(resolve)));
    const working = session({ state: "active", turn_running: true, board_column: "working" });
    const stopped = run("stop", { ref, session: working });
    await act(async () => undefined);
    const pinned = run("pin", { ref, session: working });
    await act(async () => undefined);
    const both = {
      state: "stopped",
      badge: "stopped",
      turn_running: false,
      board_column: "done",
      pinned_at: expect.any(String),
    };
    expect(drawn(changes(), [working])).toEqual([expect.objectContaining(both)]);

    await act(async () => answerPin());
    expect(answers).toHaveLength(2);
    // The read after the pin also covers the stop, so no older change stays on the row.
    answers[1]!();
    await pinned;
    expect(changes().size).toBe(0);
    answers[0]!();
    await stopped;
  });

  it("Should keep the reason of the computer, and ask for another try without one", () => {
    expect(actionFailureReason(refusal(500), "pt-BR")).toBe("The disk is full.");
    expect(actionFailureReason(refusal(500, null, ""), "pt-BR")).toBe("Tente de novo.");
  });

  it("Should archive a quiet session without a question, and undo it", async () => {
    const alert = answer();
    const { api, run, notice } = await setup();
    await expect(run("archive", { ref, session: session() })).resolves.toBe(true);
    expect(alert).not.toHaveBeenCalled();
    expect(api.archive).toHaveBeenCalledWith(ref, { stop: false, withChildren: false });
    expect(notice()).toMatchObject({ kind: "archived", count: 1 });

    notice()!.onUndo!();
    expect(api.unarchive).toHaveBeenCalledWith(ref);
  });

  it("Should ask before an archive stops work", async () => {
    const working = session({ state: "active", turn_running: true });
    answer("Cancel", "Stop and archive");
    const { api, run } = await setup();
    await expect(run("archive", { ref, session: working })).resolves.toBe(false);
    expect(api.archive).not.toHaveBeenCalled();

    await expect(run("archive", { ref, session: working })).resolves.toBe(true);
    expect(api.archive).toHaveBeenCalledWith(ref, { stop: true, withChildren: false });
  });

  it("Should ask to stop a session that the phone took for a stopped one", async () => {
    answer("Stop and archive");
    const archive = jest
      .fn(async () => session())
      .mockRejectedValueOnce(refusal(409, "session_archive_requires_stopped"));
    const { run, notice } = await setup({ archive });
    await expect(run("archive", { ref, session: session() })).resolves.toBe(true);
    expect(archive).toHaveBeenLastCalledWith(ref, { stop: true, withChildren: false });
    expect(notice()).toMatchObject({ kind: "archived", count: 1 });
  });

  it("Should archive the child sessions only when the user says so", async () => {
    answer("Archive this session only", "Also archive 1 child session");
    const { api, run, notice } = await setup({}, [child]);
    await run("archive", { ref, session: session() });
    expect(api.archive).toHaveBeenLastCalledWith(ref, { stop: false, withChildren: false });

    await run("archive", { ref, session: session() });
    expect(api.archive).toHaveBeenLastCalledWith(ref, { stop: true, withChildren: true });
    expect(notice()).toMatchObject({ kind: "archived", count: 2 });
  });

  it("Should delete only after the question and the check of the phone", async () => {
    const alert = answer("Cancel", "Delete", "Delete", "Delete");
    const { api, run } = await setup();
    const target = { ref, session: session() };
    await expect(run("delete", target)).resolves.toBe(false);
    expect(mockLock.confirm).not.toHaveBeenCalled();

    mockLock.confirm.mockResolvedValueOnce(false);
    await expect(run("delete", target)).resolves.toBe(false);
    mockLock.available = false;
    const unlocked = await setup();
    await expect(unlocked.run("delete", target)).resolves.toBe(false);
    expect(alert).toHaveBeenLastCalledWith(
      "Couldn't delete the session",
      "Set a screen lock on this phone to delete a session."
    );
    expect(api.remove).not.toHaveBeenCalled();
    expect(unlocked.api.remove).not.toHaveBeenCalled();

    await expect(run("delete", target)).resolves.toBe(true);
    expect(mockLock.confirm).toHaveBeenLastCalledWith("Delete this session", { always: true });
    expect(api.remove).toHaveBeenCalledWith(ref, { withChildren: false });
  });
});

describe("useOpenSessionActions", () => {
  /** Archives from a screen that the user closes before the computer answers. */
  async function closeBeforeAnswer(store: SessionStore) {
    let end = () => {};
    const request = new Promise<SessionSummary>(resolve => {
      end = () => resolve(session());
    });
    const source = createFixtureDataSource({ latencyMs: 0 });
    const archive = jest.fn(() => request);
    const sessions: SessionsApi = { ...source.sessions, descendants: async () => [], archive };
    const onClosed = jest.fn();
    const summary = session();
    const { result, unmount } = await renderHook(
      () => useOpenSessionActions({ session: ref, store, summary, onClosed }),
      {
        wrapper: ({ children }) => (
          <DataSourceProvider value={{ ...source, sessions }}>{children}</DataSourceProvider>
        ),
      }
    );
    await act(async () => result.current.onAction("archive"));
    await waitFor(() => expect(archive).toHaveBeenCalledTimes(1));
    await unmount();
    await act(async () => end());
    await waitFor(() =>
      expect(sessionNoticeStoreFor(sessions).getSnapshot()).toMatchObject({ kind: "archived" })
    );
    await act(async () => undefined);
    return onClosed;
  }
  const openStore = () =>
    ({ setLeaving: jest.fn(), refresh: jest.fn() }) as unknown as SessionStore;

  it("Should keep the screen that the user opened before the archive ended", async () => {
    expect(await closeBeforeAnswer(openStore())).not.toHaveBeenCalled();
  });

  it("Should leave the archived session that still shows under its closed details", async () => {
    const store = openStore();
    const stopSharing = shareOpenSession(ref, store);
    try {
      expect(await closeBeforeAnswer(store)).toHaveBeenCalledTimes(1);
    } finally {
      stopSharing();
    }
  });
});

describe("withChanges", () => {
  it("Should take an archived parent off the list and keep it over its child", () => {
    const entry = {
      computer: fixtureComputersByStatus.online,
      sessions: [session(), child],
      live: true,
      nextCursor: null,
    };
    const at = minutesAgo(0);
    const [archived] = withChanges(
      [entry],
      new Map([[sessionKey(ref), [{ kind: "archived", at }]]])
    );
    expect(archived!.sessions).toEqual([child]);
    expect(archived!.ancestors).toEqual([{ ...session(), archived_at: at }]);
    const [deleted] = withChanges([entry], new Map([[sessionKey(ref), [{ kind: "deleted" }]]]));
    expect(deleted).toMatchObject({ sessions: [child], ancestors: [] });
  });
});

describe("forkSession", () => {
  it.each([false, true])(
    "Should repeat the same fork only after repair (confirmed %s)",
    async confirmed => {
      const fork = jest
        .fn<ReturnType<SessionsApi["fork"]>, Parameters<SessionsApi["fork"]>>()
        .mockRejectedValueOnce(refusal(409, "worktree_missing"))
        .mockResolvedValue({ ...ref, sessionId: "ses_fork" });
      const repairWorktree = jest.fn(async () => confirmed);
      const result = await forkSession({ fork } as unknown as SessionsApi, ref, {
        messageId: "msg_one",
        repairWorktree,
      });
      expect(repairWorktree).toHaveBeenCalledTimes(1);
      expect(fork).toHaveBeenCalledTimes(confirmed ? 2 : 1);
      if (confirmed) {
        expect(fork.mock.calls[1]).toEqual(fork.mock.calls[0]);
        expect(fork.mock.calls[1]![1].messageId).toBe("msg_one");
        expect(result?.sessionId).toBe("ses_fork");
      } else expect(result).toBeNull();
    }
  );

  it.each([true, false, undefined])(
    "Should keep a restored folder when the fork retries (missing %s)",
    async missing => {
      const target = session({ worktree_id: "wt_old", worktree_name: "topic" });
      const unbindWorktree = jest.fn(async () => session());
      const fork = jest
        .fn<ReturnType<SessionsApi["fork"]>, Parameters<SessionsApi["fork"]>>()
        .mockRejectedValueOnce(refusal(409, "worktree_missing"))
        .mockResolvedValue({ ...ref, sessionId: "ses_fork" });
      const alert = answer("Continue and fork");
      const { run } = await setup({
        ...createFixtureDataSource().sessions,
        get: async () => ({ ...target, worktree_missing: missing }),
        fork,
        unbindWorktree,
      });
      mockRouter.push.mockClear();
      await expect(run("fork", { ref, session: target })).resolves.toBe(true);
      if (missing === false) {
        expect(alert).not.toHaveBeenCalled();
        expect(unbindWorktree).not.toHaveBeenCalled();
      } else {
        expect(alert).toHaveBeenCalledTimes(1);
        expect(unbindWorktree).toHaveBeenCalledTimes(1);
        expect(unbindWorktree).toHaveBeenCalledWith(ref, "wt_old");
      }
      expect(fork).toHaveBeenCalledTimes(2);
      expect(fork.mock.calls[1]).toEqual(fork.mock.calls[0]);
      expect(mockRouter.push).toHaveBeenCalledTimes(1);
    }
  );

  it.each(["wt_old", "wt_new"])(
    "Should check the folder again if the computer restores or replaces it during confirmation (%s)",
    async worktreeId => {
      const target = session({ worktree_id: "wt_old", worktree_missing: true });
      const get = jest
        .fn(async () => session({ worktree_id: worktreeId, worktree_missing: false }))
        .mockResolvedValueOnce(target);
      const unbindWorktree = jest.fn(async () => session());
      const fork = jest
        .fn<ReturnType<SessionsApi["fork"]>, Parameters<SessionsApi["fork"]>>()
        .mockRejectedValueOnce(refusal(409, "worktree_missing"))
        .mockResolvedValue({ ...ref, sessionId: "ses_fork" });
      const alert = answer("Continue and fork");
      const { run } = await setup({
        ...createFixtureDataSource().sessions,
        get,
        fork,
        unbindWorktree,
      });
      const restored = worktreeId === "wt_old";
      await expect(run("fork", { ref, session: target })).resolves.toBe(restored);
      expect(alert).toHaveBeenCalledTimes(restored ? 1 : 2);
      expect(unbindWorktree).not.toHaveBeenCalled();
      expect(fork).toHaveBeenCalledTimes(restored ? 2 : 1);
      if (restored) expect(fork.mock.calls[1]).toEqual(fork.mock.calls[0]);
    }
  );

  it("Should keep a newer worktree when the phone has a stale fork target", async () => {
    const unbindWorktree = jest.fn(async () => session());
    const fork = jest.fn(async () => {
      throw refusal(409, "worktree_missing");
    });
    const alert = answer();
    const { run } = await setup({
      get: async () => session({ worktree_id: "wt_new", worktree_missing: false }),
      fork,
      unbindWorktree,
    });
    await run("fork", { ref, session: session({ worktree_id: "wt_old" }) });
    expect(alert).toHaveBeenCalledTimes(1);
    expect(unbindWorktree).not.toHaveBeenCalled();
    expect(fork).toHaveBeenCalledTimes(1);
  });

  it("Should keep the identity of a fork until the computer answers", async () => {
    const keys: string[] = [];
    const fork = jest.fn<ReturnType<SessionsApi["fork"]>, Parameters<SessionsApi["fork"]>>(
      async (_ref, { idempotencyKey }) => {
        keys.push(idempotencyKey);
        if (keys.length === 1) throw refusal(0);
        return { ...ref, sessionId: "ses_fork" };
      }
    );
    const api = { fork } as unknown as SessionsApi;
    await expect(forkSession(api, ref)).rejects.toThrow();
    const [again, second] = await Promise.all([forkSession(api, ref), forkSession(api, ref)]);
    expect(again?.sessionId).toBe("ses_fork");
    // A second tap during the call does nothing.
    expect(second).toBeNull();
    expect(keys[1]).toBe(keys[0]);

    await forkSession(api, ref);
    expect(keys[2]).not.toBe(keys[0]);
  });
});

describe("session labels", () => {
  const named = (name: string) => fixtureLabelCatalog.labels.find(label => label.name === name)!;
  const urgent = named("Urgent");
  const high = named("High");
  const release = named("Release");

  it("Should replace the label of a single group and keep the others", () => {
    const before = new Set([urgent.id, release.id]);
    const next = toggledLabels(fixtureLabelCatalog, before, high);
    expect([...next].sort()).toEqual([high.id, release.id].sort());
    const assigned = {
      root_id: "ses_1",
      revision: "root-3",
      catalog_revision: fixtureLabelCatalog.revision,
      label_ids: [...before],
    };
    expect(labelChange(fixtureLabelCatalog, assigned, next)).toEqual({
      expected_revision: "root-3",
      catalog_revision: fixtureLabelCatalog.revision,
      add: [high.id],
      remove: [urgent.id],
    });
    expect(toggledLabels(fixtureLabelCatalog, before, urgent)).toEqual(new Set([release.id]));
  });

  it("Should show an archived label only while the session has it", () => {
    const labels = fixtureLabelCatalog.labels.map(label =>
      label === release ? { ...label, archived: true } : label
    );
    const titles = (assigned: string[]) =>
      labelSections({ ...fixtureLabelCatalog, labels }, new Set(assigned), "", "en").map(
        ({ title }) => title
      );
    expect(titles([])).toEqual(["Priority", "Area"]);
    expect(titles([release.id])).toEqual(["Priority", "Area", "Ungrouped"]);
  });

  it("Should find a label without its accents and capital letters, as the list search does", () => {
    const labels = [{ ...release, name: "Revisão" }, urgent];
    const found = (search: string) =>
      labelSections({ ...fixtureLabelCatalog, labels }, new Set(), search, "en").flatMap(section =>
        section.labels.map(label => label.name)
      );
    expect(found("revisao")).toEqual(["Revisão"]);
    expect(found(" REVISÃO ")).toEqual(["Revisão"]);
  });
});

describe("laterPresetTime", () => {
  // Local time, as the user reads it. December 21, 2026 is a Monday.
  const monday = new Date(2026, 11, 21, 14, 10);

  it.each([
    ["three-hours", new Date(2026, 11, 21, 17, 30)],
    ["tomorrow", new Date(2026, 11, 22, 9, 0)],
    ["monday", new Date(2026, 11, 28, 9, 0)],
    ["two-weeks", new Date(2027, 0, 4, 9, 0)],
  ] as const)("Should offer %s as the desktop does", (preset, time) => {
    expect(laterPresetTime(preset, monday)).toEqual(time);
  });

  it("Should write the return time as each language does", () => {
    const at = laterPresetTime("tomorrow", monday);
    expect(formatReturnTime(at, monday, "en")).toMatch(/^Tue, Dec 22, 9:00\sAM$/);
    expect(formatReturnTime(at, monday, "pt-BR")).toMatch(/^ter\., 22 de dez\., 0?9:00$/);

    const nextYear = laterPresetTime("two-weeks", monday);
    expect(formatReturnTime(nextYear, monday, "en")).toMatch(/^Mon, Jan 4, 2027, 9:00\sAM$/);
    expect(formatReturnTime(nextYear, monday, "pt-BR")).toMatch(/ de 2027, 0?9:00$/);
  });
});
