import type { InteractionAnswerResult } from "@compozy/client-core";
import { AppState, type AppStateStatus, type NativeEventSubscription } from "react-native";

import { ComputerApiError, SUSPENDED_CODE } from "@/data/api-error";
import { createFixtureNeedsYou } from "@/data/fixture-needs-you";
import { fixtureSession } from "@/data/fixtures";
import {
  CONNECTING_COMPUTER_STATUS,
  type NeedsYouApi,
  type NeedsYouComputer,
} from "@/data/needs-you";
import {
  fixtureHome,
  fixtureRequests,
  fixtureStudio,
  needsYouComputer,
} from "@/data/needs-you-fixtures";

import { heldEntry, heldMailEntry, uncertainMail } from "../held-story-entries";
import {
  MOVED_CARDS_GUARD_MS,
  NeedsYouStore,
  findEntry,
  type NeedsYouEntry,
} from "../needs-you-store";

const pass = async () => true;
const { command, choices } = fixtureRequests;
const twoRequests = [needsYouComputer(fixtureStudio, command, choices)];

/** A loaded store over in-memory computers. `patch` replaces calls of the computer. */
async function loadedStore(
  computers: NeedsYouComputer[] = twoRequests,
  patch: Partial<NeedsYouApi> = {}
) {
  let time = 1_000_000;
  const api: NeedsYouApi = {
    ...createFixtureNeedsYou(computers, { deviceId: fixtureSession.deviceId, latencyMs: 0 }),
    ...patch,
  };
  const store = new NeedsYouStore({ api, selfDeviceId: fixtureSession.deviceId, now: () => time });
  await store.load();
  return {
    store,
    wait: (ms: number) => {
      time += ms;
    },
  };
}

function entryAt(store: NeedsYouStore, index: number): NeedsYouEntry {
  const entry = store.getSnapshot().entries[index];
  if (!entry) throw new Error(`The queue has no request ${index}.`);
  return entry;
}

const refuse = (status: number, code: string) => async (): Promise<InteractionAnswerResult> => {
  throw new ComputerApiError({ status, code });
};

/** The store with a screen that shows it, in an app that is in the background. */
async function storeInBackground(approve: NeedsYouApi["approve"]) {
  const listeners = new Set<(status: AppStateStatus) => void>();
  jest.replaceProperty(AppState, "currentState", "background");
  jest.spyOn(AppState, "addEventListener").mockImplementation((_event, listener) => {
    listeners.add(listener);
    return { remove: () => listeners.delete(listener) } as unknown as NativeEventSubscription;
  });
  const { store } = await loadedStore(twoRequests, { approve });
  const stop = store.subscribe(() => undefined);
  await store.load();
  const returnToApp = () => {
    for (const listener of listeners) listener("active");
  };
  return { store, stop, returnToApp };
}

/** Resolves when the answer is with the computer. No step before it waits for a timer. */
async function sent() {
  for (let turn = 0; turn < 20; turn += 1) await Promise.resolve();
}

afterEach(() => {
  jest.restoreAllMocks();
});

function computerWithHold(entry: NeedsYouEntry): NeedsYouComputer {
  if (!entry.held) throw new Error("The fixture needs a held action.");
  return {
    ...needsYouComputer(fixtureStudio, { interaction: entry.item.interaction }),
    held: new Map([[entry.item.key, entry.held]]),
  };
}

describe("NeedsYouStore", () => {
  it.each(["local", "remote", "remote before the first list"])(
    "Should retire the approval after resolution of an uncertain send (%s)",
    async where => {
      const approval = heldMailEntry();
      const source = uncertainMail.held?.operation;
      if (!source) throw new Error("The fixture needs an operation.");
      const operation = { ...source, id: "op_mail", approval_id: "apr_mail" };
      const canonical = heldEntry({ operation });
      let computer = computerWithHold(approval);
      const { store } = await loadedStore([], { list: async () => [computer] });
      computer = { ...needsYouComputer(fixtureStudio), stale: true };
      store.finishHeld(approval, { operation });
      await store.refresh();
      expect(store.getSnapshot().count).toBe(1);
      if (where !== "remote before the first list") {
        computer = computerWithHold(canonical);
        await store.load();
        expect(store.getSnapshot().entries.map(e => e.item.key)).toEqual([canonical.item.key]);
      }
      computer = needsYouComputer(fixtureStudio);
      if (where === "local")
        store.finishHeld(canonical, { operation: { ...operation, state: "resolved", sent: true } });
      await store.refresh();
      expect(store.getSnapshot().count).toBe(0);
      expect(store.getSnapshot().entries.map(e => e.held?.operation?.state)).toEqual(
        where === "local" ? ["resolved"] : []
      );
      store.dismissSettled();
      expect(store.getSnapshot().entries).toHaveLength(0);
    }
  );

  it.each([null, "unreachable", "refused"] as const)(
    "Should keep an uncertain operation when its answer stops (%s)",
    async problem => {
      const entry = heldMailEntry();
      const source = uncertainMail.held?.operation;
      if (!source) throw new Error("The fixture needs an operation.");
      const operation = { ...source, id: "op_mail", approval_id: "apr_mail" };
      let computer = computerWithHold(entry);
      const { store, wait } = await loadedStore([], { list: async () => [computer] });
      computer = { ...needsYouComputer(fixtureStudio), stale: true };
      store.finishHeld(entry, { operation });
      await store.refresh();
      wait(MOVED_CARDS_GUARD_MS);
      const pending = entryAt(store, 0);
      expect(store.beginHeld(pending)).toBe(true);
      store.interruptHeld(pending, problem);
      expect(entryAt(store, 0).held).toEqual({ operation });
      computer = needsYouComputer({ ...fixtureStudio, online: false });
      await store.refresh();
      expect(store.getSnapshot().count).toBe(1);
      const lookup = await store.lookUp({
        computerId: fixtureStudio.id,
        workspaceId: "",
        sessionId: "sess_flaky",
        requestId: "op_mail",
      });
      expect(lookup).toMatchObject({ status: "found", entry: { held: { operation } } });
    }
  );

  it("Should check a complete group once and send a single ordered answer", async () => {
    const answer = jest.fn(refuse(503, "access_unconfirmed"));
    const confirm = jest.fn(pass);
    const { store, wait } = await loadedStore(
      [needsYouComputer(fixtureStudio, fixtureRequests.batch)],
      { canAnswerSet: () => true, answer }
    );
    wait(MOVED_CARDS_GUARD_MS);
    const entry = entryAt(store, 0);
    await store.answer(entry, { answers: [{ text: "main" }] }, confirm);
    expect(confirm).not.toHaveBeenCalled();
    store.setDraft(entry, { step: 2, answers: [{ text: "main" }, { choiceIndex: 0 }] });
    await store.load();
    expect(entryAt(store, 0).draft).toEqual({
      step: 2,
      answers: [{ text: "main" }, { choiceIndex: 0 }],
    });
    await store.answer(
      entry,
      { answers: [{ text: "main" }, { choiceIndex: 0 }, { text: "Iris" }] },
      confirm
    );
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(answer).toHaveBeenCalledWith(
      expect.objectContaining({ computerId: entry.item.computerId }),
      { answers: [{ text: "main" }, { choice_index: 0 }, { text: "Iris" }] }
    );
  });

  it("Should count the waiting requests down to 0 as the user answers (US-017.AC-2)", async () => {
    const { store, wait } = await loadedStore([...twoRequests, needsYouComputer(fixtureHome)]);
    expect(store.getSnapshot().count).toBe(2);
    expect(store.getSnapshot().offlineComputers).toEqual([
      { id: fixtureHome.id, name: fixtureHome.name },
    ]);

    await store.decide(entryAt(store, 0), "allow-once", pass);
    expect(store.getSnapshot().count).toBe(1);
    // The answered card stays, so the next card does not move under the finger.
    expect(store.getSnapshot().entries).toHaveLength(2);

    wait(MOVED_CARDS_GUARD_MS);
    const phase = await store.answer(entryAt(store, 1), { choiceIndex: 0 }, pass);
    expect(phase).toMatchObject({ kind: "settled", answer: "Above the amount" });
    expect(store.getSnapshot().count).toBe(0);

    store.dismissSettled();
    expect(store.getSnapshot().entries).toHaveLength(0);
  });

  it("Should send one decision for a double tap (US-018.EC-3)", async () => {
    const approve = jest.fn(async () => ({ outcome: "applied", decision: "allow-once" }));
    const { store } = await loadedStore(twoRequests, { approve });
    const entry = entryAt(store, 0);
    await Promise.all([
      store.decide(entry, "allow-once", pass),
      store.decide(entry, "reject-once", pass),
    ]);
    // A tap right after the outcome was meant for the card before it changed.
    await store.decide(entryAt(store, 1), "allow-once", pass);

    expect(approve).toHaveBeenCalledTimes(1);
    expect(approve).toHaveBeenCalledWith(
      expect.objectContaining({ computerId: fixtureStudio.id, workspaceId: "ws_northstar" }),
      { request_id: "req_command", turn_id: "turn_command", decision: "allow-once" }
    );
  });

  it("Should send nothing when the user cancels the biometric check (US-008.AC-2)", async () => {
    const approve = jest.fn();
    const { store } = await loadedStore(twoRequests, { approve });
    await store.decide(entryAt(store, 0), "allow-once", async () => false);

    expect(approve).not.toHaveBeenCalled();
    expect(entryAt(store, 0).phase).toEqual({ kind: "idle", problem: null });
    expect(store.getSnapshot().count).toBe(2);
  });

  it("Should only reject a request until its hidden fields arrive (US-018.AC-1)", async () => {
    const approve = jest.fn(async () => ({ outcome: "applied", decision: "reject-once" }));
    const confirm = jest.fn(pass);
    const hidden = {
      interaction: { ...command.interaction, action_hidden_fields: ["env"] },
    };
    const { store } = await loadedStore([needsYouComputer(fixtureStudio, hidden)], { approve });

    await store.decide(entryAt(store, 0), "allow-once", confirm);
    await store.decide(entryAt(store, 0), "allow-always", confirm);
    expect(confirm).not.toHaveBeenCalled();
    expect(approve).not.toHaveBeenCalled();

    await store.decide(entryAt(store, 0), "reject-once", confirm);
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(approve).toHaveBeenCalledWith(
      expect.anything(),
      expect.objectContaining({ decision: "reject-once" })
    );
  });

  it("Should name the device that answered first (US-018.EC-1)", async () => {
    const { store } = await loadedStore(twoRequests, {
      approve: refuse(409, "interaction_conflict"),
      read: async () => ({
        computerName: fixtureStudio.name,
        session: null,
        interaction: null,
        permission: null,
        read: {
          kind: "permission",
          status: "resolved",
          decision: "reject-once",
          resolved_by: "device:dev_01JF8Z6X2N4Q",
        },
      }),
    });
    const phase = await store.decide(entryAt(store, 0), "allow-once", pass);

    expect(phase).toMatchObject({
      kind: "settled",
      answer: null,
      state: {
        kind: "already-answered",
        decision: "reject-once",
        resolvedBy: { deviceName: "Maya's MacBook" },
      },
    });
  });

  it.each([
    ["the session queue is full", async () => ({ outcome: "queue-full" }), "queue-full"],
    ["the computer is unreachable", refuse(0, "network"), "unreachable"],
    ["access is not confirmed", refuse(0, "access_unconfirmed"), "access-unconfirmed"],
  ])("Should keep the request answerable when %s", async (_name, approve, problem) => {
    const { store } = await loadedStore(twoRequests, { approve });
    await store.decide(entryAt(store, 0), "allow-once", pass);

    expect(entryAt(store, 0).phase).toEqual({ kind: "idle", problem });
    expect(store.getSnapshot().count).toBe(2);
  });

  it("Should send a decision again when the app returns from the background", async () => {
    const approve = jest
      .fn<Promise<InteractionAnswerResult>, []>()
      .mockRejectedValueOnce(new ComputerApiError({ status: 0, code: SUSPENDED_CODE }))
      .mockResolvedValueOnce({ outcome: "applied", decision: "allow-once" });
    const { store, stop, returnToApp } = await storeInBackground(approve);
    const decision = store.decide(entryAt(store, 0), "allow-once", pass);
    await sent();
    expect(approve).toHaveBeenCalledTimes(1);
    expect(entryAt(store, 0).phase).toEqual({ kind: "sending", choice: "allow-once" });

    returnToApp();
    expect(await decision).toMatchObject({ kind: "settled", state: { kind: "answered" } });
    expect(approve).toHaveBeenCalledTimes(2);
    stop();
  });

  it("Should say that the computer is unreachable when the second try also stops", async () => {
    const approve = jest.fn(refuse(0, SUSPENDED_CODE));
    const { store, stop, returnToApp } = await storeInBackground(approve);
    const decision = store.decide(entryAt(store, 0), "allow-once", pass);
    await sent();
    returnToApp();

    expect(await decision).toEqual({ kind: "idle", problem: "unreachable" });
    expect(approve).toHaveBeenCalledTimes(2);
    expect(store.getSnapshot().count).toBe(2);
    stop();
  });

  it("Should not send a waiting decision after the store stops, such as at sign-out", async () => {
    const approve = jest.fn(refuse(0, SUSPENDED_CODE));
    const { store, stop, returnToApp } = await storeInBackground(approve);
    const decision = store.decide(entryAt(store, 0), "allow-once", pass);
    await sent();
    stop();
    returnToApp();

    await decision;
    expect(approve).toHaveBeenCalledTimes(1);
  });

  it("Should keep the written answer until the computer accepts it", async () => {
    const answer = jest
      .fn<Promise<InteractionAnswerResult>, []>()
      .mockRejectedValueOnce(new ComputerApiError({ status: 0 }))
      .mockResolvedValueOnce({ outcome: "applied" });
    const { store } = await loadedStore(twoRequests, { answer });
    store.setDraft(entryAt(store, 1), "Next to the amount");

    await store.answer(entryAt(store, 1), { text: "Next to the amount" }, pass);
    expect(entryAt(store, 1)).toMatchObject({
      phase: { kind: "idle", problem: "unreachable" },
      draft: "Next to the amount",
    });

    await store.answer(entryAt(store, 1), { text: "Next to the amount" }, pass);
    expect(entryAt(store, 1)).toMatchObject({ phase: { kind: "settled" }, draft: "" });
  });

  it("Should keep a failed answer on the screen while its computer is offline", async () => {
    const offline = {
      ...needsYouComputer(fixtureStudio),
      computer: { ...fixtureStudio, status: "offline" },
    };
    const list = jest
      .fn<Promise<NeedsYouComputer[]>, []>()
      .mockResolvedValueOnce(twoRequests)
      .mockResolvedValueOnce([offline])
      .mockResolvedValueOnce([needsYouComputer(fixtureStudio)]);
    const { store } = await loadedStore(twoRequests, { list, approve: refuse(0, "network") });
    await store.decide(entryAt(store, 0), "allow-once", pass);
    await store.load();
    expect(store.getSnapshot().entries).toHaveLength(1);
    expect(entryAt(store, 0).phase).toEqual({ kind: "idle", problem: "unreachable" });

    // The computer is back and no longer lists the request.
    await store.load();
    expect(store.getSnapshot().entries).toHaveLength(0);
  });

  it("Should name an online computer that the phone could not read, and keep its requests", async () => {
    const unread = { ...twoRequests[0]!, stale: true };
    const { store } = await loadedStore([unread]);
    expect(store.getSnapshot()).toMatchObject({
      count: 2,
      offlineComputers: [],
      unreadComputers: [{ id: fixtureStudio.id, name: fixtureStudio.name }],
    });
  });

  it("Should keep the requests when the first read after the return to the app fails", async () => {
    // The data source forgot its answers in the background, so it lists no request.
    const unread = { ...needsYouComputer(fixtureStudio), stale: true };
    const list = jest
      .fn<Promise<NeedsYouComputer[]>, []>()
      .mockResolvedValueOnce(twoRequests)
      .mockResolvedValueOnce([unread])
      .mockResolvedValueOnce([needsYouComputer(fixtureStudio)]);
    const { store } = await loadedStore(twoRequests, { list });
    await store.load();
    expect(store.getSnapshot()).toMatchObject({
      count: 2,
      unreadComputers: [{ id: fixtureStudio.id, name: fixtureStudio.name }],
    });

    // A read that works decides again.
    await store.load();
    expect(store.getSnapshot()).toMatchObject({ count: 0, entries: [], unreadComputers: [] });
  });

  it("Should not say that nothing waits before the first connection", async () => {
    const connecting = {
      computer: { ...fixtureStudio, status: CONNECTING_COMPUTER_STATUS },
      interactions: [],
    };
    const list = jest
      .fn<Promise<NeedsYouComputer[]>, []>()
      .mockResolvedValueOnce([connecting])
      .mockResolvedValue(twoRequests);
    const { store } = await loadedStore(twoRequests, { list });
    expect(store.getSnapshot().status).toBe("loading");

    await store.load();
    expect(store.getSnapshot()).toMatchObject({ status: "ready", count: 2 });
  });

  it("Should find a request by the interaction ID of a notification (US-020.AC-2)", async () => {
    const { store } = await loadedStore();
    const { interaction } = command;
    const target = {
      computerId: fixtureStudio.id,
      workspaceId: "ws_northstar",
      sessionId: interaction.session_id,
      requestId: interaction.interaction_id,
    };
    expect(findEntry(store.getSnapshot(), target)?.item.interaction).toBe(interaction);
  });

  it("Should keep the last requests and mark them as old when a load fails", async () => {
    const list = jest
      .fn<Promise<NeedsYouComputer[]>, []>()
      .mockResolvedValueOnce(twoRequests)
      .mockRejectedValueOnce(new ComputerApiError({ status: 0 }));
    const { store } = await loadedStore(twoRequests, { list });
    await store.reload();

    expect(store.getSnapshot()).toMatchObject({ status: "ready", stale: true, count: 2 });
  });
});
