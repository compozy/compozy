import { ComputerApiError } from "@/data/api-error";
import { fixtureRuntimeOptions } from "@/data/fixture-session-details";
import { createFixtureSessionsApi } from "@/data/fixture-sessions-source";
import { fixtureSessionSummary } from "@/data/fixture-sessions";
import type { SessionsApi, SessionSummary } from "@/data/sessions";

import { composerAccess } from "../../open-session-view";
import {
  chooseModel,
  chooseProvider,
  effortChoices,
  runtimeProviders,
  runtimeSelection,
  type RuntimeDraft,
} from "../runtime-draft";
import { runtimeErrorText, RuntimeStore } from "../runtime-store";

const REF = { computerId: "cmp_studio", workspaceId: "ws_platform", sessionId: "ses_replay" };
const OPUS: RuntimeDraft = {
  provider: "claude",
  model: "claude-opus-5-6",
  effort: "high",
  fast: true,
};
const model = (id: string) =>
  fixtureRuntimeOptions.providers.flatMap(({ models }) => models).find(item => item.id === id)!;

describe("runtime draft", () => {
  it("Should keep the effort and the speed only when the new model takes them", () => {
    expect(chooseModel(OPUS, model("claude-haiku-5-5"))).toEqual({
      provider: "claude",
      model: "claude-haiku-5-5",
      effort: null,
      fast: false,
    });
    expect(chooseModel(OPUS, model("claude-sonnet-5-6"))).toMatchObject({
      effort: "high",
      fast: false,
    });
  });

  it("Should start another provider with its defaults and give the first one back", () => {
    const codex = chooseProvider(OPUS, "codex");
    // The computer reads an absent speed as normal, so the request always names it.
    expect(runtimeSelection(codex)).toEqual({ provider: "codex", speed: "normal" });
    expect(chooseProvider(OPUS, "claude")).toBe(OPUS);
  });

  it("Should list what the session runs when the computer does not offer it", () => {
    const old = { ...OPUS, model: "claude-opus-4-1" };
    const [claude] = runtimeProviders(fixtureRuntimeOptions, old);
    expect(claude!.models[0]).toMatchObject({ id: "claude-opus-4-1", name: "Opus 4.1" });
    const [gone] = runtimeProviders(fixtureRuntimeOptions, { ...OPUS, provider: "gone" });
    expect(gone).toMatchObject({ id: "gone", models: [{ id: "claude-opus-5-6" }] });
    expect(effortChoices(undefined, "high")).toEqual(["high"]);
    expect(effortChoices({ ...model("gpt-6.3"), efforts: ["none", "low"] }, null)).toEqual(["low"]);
  });
});

describe("effortChoices", () => {
  it("Should go from the least to the most effort, with an unknown one last", () => {
    const opus = { ...model("claude-opus-5-6"), efforts: ["high", "turbo", "low", "xhigh"] };
    expect(effortChoices(opus, "max")).toEqual(["low", "high", "xhigh", "max", "turbo"]);
  });
});

describe("RuntimeStore", () => {
  const summary = (revision: number, name = "claude-opus-5-6"): SessionSummary => {
    const session = fixtureSessionSummary({
      id: REF.sessionId,
      updated_at: "2026-12-01T10:00:00Z",
    });
    const effective = { provider: "claude", model: name, reasoning_effort: "high" };
    return {
      ...session,
      runtime: { ...session.runtime, effective, selection_revision: revision },
    };
  };

  async function setup(setRuntime: SessionsApi["setRuntime"]) {
    const computer = { session: summary(4) };
    const store = new RuntimeStore(
      {
        get: async () => computer.session,
        runtimeOptions: async () => fixtureRuntimeOptions,
        setRuntime,
        clearRuntime: async () => computer.session,
      },
      REF
    );
    await store.load();
    return { store, computer };
  }

  const sonnet: RuntimeDraft = { ...OPUS, model: "claude-sonnet-5-6", fast: false };

  it("Should offer the agent defaults and remember a change while the session is empty", async () => {
    const api = createFixtureSessionsApi(0);
    const session = await api.create(REF.computerId, {
      workspaceId: REF.workspaceId,
      agentName: "release-watch",
      idempotencyKey: "empty",
    });
    expect(composerAccess(session, "connecting")).toMatchObject({
      canOpenRuntime: true,
      reachable: false,
    });
    expect(composerAccess(summary(1), "connecting").canOpenRuntime).toBe(false);
    const ref = { ...REF, sessionId: session.id };
    const store = new RuntimeStore(api, ref);
    await store.load();
    expect(store.getSnapshot()).toMatchObject({
      current: { provider: "claude", model: "claude-sonnet-5-6", effort: null, fast: false },
      canReset: false,
    });
    store.change(OPUS);
    await expect(store.save()).resolves.toBe(true);
    await store.load();
    expect(store.getSnapshot()).toMatchObject({ current: OPUS, draft: OPUS, canReset: true });
    expect((await api.get(ref)).runtime.status).toBe("unbound");
    expect((await api.transcript(ref)).entries).toEqual([]);
  });

  it("Should save a change with the revision that the user saw", async () => {
    const setRuntime = jest.fn(async () => summary(5));
    const { store } = await setup(setRuntime);
    await expect(store.save()).resolves.toBe(false);
    expect(setRuntime).not.toHaveBeenCalled();

    store.change(sonnet);
    await expect(store.save()).resolves.toBe(true);
    expect(setRuntime).toHaveBeenCalledWith(REF, runtimeSelection(sonnet), 4);
  });

  it("Should show the selection of the computer when it changed there first", async () => {
    const setRuntime = jest
      .fn<Promise<SessionSummary>, unknown[]>()
      .mockRejectedValueOnce(new ComputerApiError({ status: 409 }))
      .mockResolvedValue(summary(8));
    const { store, computer } = await setup(setRuntime);
    store.change(sonnet);
    computer.session = summary(7, "claude-haiku-5-5");
    await expect(store.save()).resolves.toBe(false);
    expect(store.getSnapshot()).toMatchObject({
      draft: { model: "claude-haiku-5-5" },
      error: "conflict",
    });

    store.change(sonnet);
    await store.save();
    expect(setRuntime).toHaveBeenLastCalledWith(REF, runtimeSelection(sonnet), 7);
  });

  it.each([0, 500])(
    "Should show the active selection after an uncertain save (status %i)",
    async status => {
      const { store, computer } = await setup(async () => {
        throw new ComputerApiError({ status });
      });
      store.change(sonnet);
      computer.session = {
        ...computer.session,
        runtime: { status: "unbound", selection_revision: 5, selected: runtimeSelection(sonnet) },
      };
      await expect(store.save()).resolves.toBe(false);
      expect(store.getSnapshot()).toMatchObject({
        current: sonnet,
        draft: sonnet,
        canReset: true,
        saving: false,
        error: "conflict",
      });
    }
  );

  it.each([
    { status: 409, code: null, error: "A prompt is in progress." },
    {
      status: 403,
      code: "runtime_change_widens_permissions",
      error: "This change would remove a permission limit of the session. Make it on the computer.",
    },
    {
      status: 403,
      code: "operation_not_allowed_for_device_kind",
      error: "Update CompozyOS on the computer, then try again.",
    },
  ])("Should keep the choice and say why after $status $code", async ({ status, code, error }) => {
    const { store } = await setup(async () => {
      throw new ComputerApiError({ status, code, message: "A prompt is in progress." });
    });
    store.change(sonnet);
    await expect(store.save()).resolves.toBe(false);
    const state = store.getSnapshot();
    expect(state).toMatchObject({ draft: sonnet, saving: false });
    expect(runtimeErrorText(state.error!, "en")).toBe(error);
  });

  it("Should say that an older computer needs an update when it refuses the options", async () => {
    const store = new RuntimeStore(
      {
        get: async () => summary(4),
        runtimeOptions: async () => {
          throw new ComputerApiError({
            status: 403,
            code: "operation_not_allowed_for_device_kind",
          });
        },
        setRuntime: async () => summary(5),
        clearRuntime: async () => summary(5),
      },
      REF
    );
    await store.load();
    expect(store.getSnapshot()).toMatchObject({
      status: "error",
      error: { code: "operation_not_allowed_for_device_kind" },
    });
  });
});
