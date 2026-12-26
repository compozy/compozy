import { createPromptSend } from "@compozy/client-core";
import { act, renderHook, waitFor } from "@testing-library/react-native";
import type { ReactNode } from "react";

import { ComputerApiError } from "@/data/api-error";
import { DataSourceProvider } from "@/data/data-source-context";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import { fixtureSessionOptions, fixtureStudioSessions } from "@/data/fixture-sessions";
import { createMemoryStore } from "@/data/key-value-store";
import type { SessionsApi, SessionSummary } from "@/data/sessions";

import { createDraftStorage } from "../../composer/draft-storage";
import { sessionOutbox } from "../../session-outbox";
import { createLastChoices } from "../last-choices";
import { createAttemptStorage } from "../start-attempt";
import {
  chooseAgent,
  newSessionErrorText,
  SessionStarter,
  startSessionError,
} from "../start-session";
import { useNewSession } from "../use-new-session";

jest.mock("expo-crypto", () => ({ randomUUID: () => "id" }));

const INPUT = {
  computerId: "cmp_studio",
  projectId: "ws_platform",
  agentName: "claude",
};

const NO_ANSWER = new ComputerApiError({ status: 0 });

/** A computer, and one starter for each time that the sheet opens. The phone keeps its store. */
function setup() {
  const create = jest.fn<Promise<SessionSummary>, Parameters<SessionsApi["create"]>>(
    async () => fixtureStudioSessions[0]!
  );
  const sendPrompt = jest.fn(async () => ({}) as Awaited<ReturnType<SessionsApi["sendPrompt"]>>);
  const get = jest.fn(async () => fixtureStudioSessions[0]!);
  const api = { create, sendPrompt, get };
  const store = createMemoryStore();
  let id = 0;
  const openSheet = () => new SessionStarter(api, () => `id_${++id}`, createAttemptStorage(store));
  const keys = () => create.mock.calls.map(([, input]) => input.idempotencyKey);
  return { create, get, store, sendPrompt, openSheet, keys };
}

describe("SessionStarter", () => {
  it("Should open an empty session without sending a prompt", async () => {
    const { create, sendPrompt, openSheet } = setup();
    const ref = await openSheet().start(INPUT);
    expect(create).toHaveBeenCalledWith(INPUT.computerId, {
      workspaceId: INPUT.projectId,
      agentName: INPUT.agentName,
      idempotencyKey: "id_1",
    });
    expect(ref.sessionId).toBe(fixtureStudioSessions[0]!.id);
    expect(sendPrompt).not.toHaveBeenCalled();
  });

  it("Should repeat a start without an answer as the same start, also from a new sheet", async () => {
    const { create, openSheet, keys } = setup();
    create.mockRejectedValueOnce(NO_ANSWER).mockRejectedValueOnce(NO_ANSWER);
    const sheet = openSheet();
    await expect(sheet.start(INPUT)).rejects.toThrow();
    await expect(sheet.start(INPUT)).rejects.toThrow();
    await openSheet().start(INPUT);
    expect(new Set(keys()).size).toBe(1);

    // That start ended, so the same choice now asks for another session.
    await openSheet().start(INPUT);
    expect(new Set(keys()).size).toBe(2);
  });

  it("Should keep separate keys across choices until the computer forgets them", async () => {
    const { create, openSheet, keys } = setup();
    create.mockRejectedValue(NO_ANSWER);
    const now = jest.spyOn(Date, "now").mockReturnValue(0);
    const fail = (input: typeof INPUT) => expect(openSheet().start(input)).rejects.toThrow();
    try {
      await fail(INPUT);
      await fail({ ...INPUT, agentName: "ledger" });
      await fail(INPUT);
      now.mockReturnValue(10 * 60_000);
      await fail(INPUT);
      expect(keys()).toEqual(["id_1", "id_2", "id_1", "id_3"]);
    } finally {
      now.mockRestore();
    }
  });

  const oldRef = { computerId: INPUT.computerId, workspaceId: INPUT.projectId, sessionId: "old" };
  function oldApp(ref: typeof oldRef | null, startedAt = Date.now()) {
    const sheet = setup();
    const ids = ["message", "prompt-key"];
    const send = createPromptSend({ text: "Old draft" }, () => ids.shift()!);
    sheet.store.set(
      "new-session.attempt",
      JSON.stringify({
        choice: JSON.stringify([INPUT.computerId, INPUT.projectId, INPUT.agentName]),
        key: "previous",
        startedAt,
        ref,
        send,
      })
    );
    sheet.store.set("new-session.draft", "Old draft");
    const openSession = () => {
      const { sessions } = createFixtureDataSource({ latencyMs: 0 });
      const deliver = jest.spyOn(sessions, "sendPrompt").mockImplementation(sheet.sendPrompt);
      const outbox = sessionOutbox(oldRef, {
        api: sessions,
        storage: sheet.store,
        createId: () => "fresh",
        discardImage: jest.fn(),
      });
      return { outbox, deliver };
    };
    return { ...sheet, openSession };
  }

  it("Should reconcile an accepted prompt without offering it as a new draft", async () => {
    const { create, get, sendPrompt, openSheet, store, openSession } = oldApp(oldRef);
    await expect(openSheet().start(INPUT)).resolves.toEqual(oldRef);
    expect(get).toHaveBeenCalledWith(oldRef);
    expect(create).not.toHaveBeenCalled();
    const { outbox } = openSession();
    outbox.settle(new Set(["message"]));
    expect(outbox.outgoing([], true)).toEqual([]);
    expect(openSession().outbox.outgoing([], true)).toEqual([]);
    expect(sendPrompt).not.toHaveBeenCalled();
    expect(createDraftStorage(store, oldRef).read()).toBe("");
    expect(store.getString("new-session.draft")).toBeUndefined();
  });

  it("Should keep the session and prompt identity after the creation key expires", async () => {
    const { openSheet, openSession, store, get, keys } = oldApp(oldRef, Date.now() - 600_000);
    const other = await openSheet().start({ ...INPUT, projectId: "ws_docs" });
    expect(createDraftStorage(store, other).read()).toBe("");
    expect(store.getString("new-session.draft")).toBe("Old draft");
    await expect(openSheet().start(INPUT)).resolves.toEqual(oldRef);
    expect(get).toHaveBeenCalledWith(oldRef);
    expect(keys()).toEqual(["id_1"]);
    expect(openSession().outbox.outgoing([], true)).toMatchObject([
      { id: "message", status: "failed" },
    ]);
    const { outbox, deliver } = openSession();
    expect(deliver).not.toHaveBeenCalled();
    outbox.retry("message");
    expect(deliver).toHaveBeenCalledWith(
      oldRef,
      expect.objectContaining({
        text: "Old draft",
        messageId: "message",
        idempotencyKey: "prompt-key",
      })
    );
  });

  it("Should leave a newer global draft unassigned", async () => {
    const { openSheet, openSession, store } = oldApp(oldRef);
    store.set("new-session.draft", "Another project");
    await openSheet().start(INPUT);
    expect(createDraftStorage(store, oldRef).read()).toBe("");
    expect(openSession().outbox.outgoing([], true)).toEqual([]);
    expect(store.getString("new-session.draft")).toBe("Another project");
  });

  it("Should retry an unanswered old create with its key and no prompt", async () => {
    const { keys, openSheet, sendPrompt, store } = oldApp(null);
    const ref = await openSheet().start(INPUT);
    expect(keys()).toEqual(["previous"]);
    expect(sendPrompt).not.toHaveBeenCalled();
    expect(createDraftStorage(store, ref).read()).toBe("Old draft");
  });

  it("Should rotate an expired key without moving the old draft to another session", async () => {
    const { keys, openSheet, store } = oldApp(null, Date.now() - 600_000);
    const ref = await openSheet().start(INPUT);
    expect(keys()).toEqual(["id_1"]);
    expect(createDraftStorage(store, ref).read()).toBe("");
    expect(store.getString("new-session.draft")).toBe("Old draft");
  });

  it("Should replace an old session only after the computer confirms it is gone", async () => {
    const { get, openSheet, keys } = oldApp(oldRef);
    get
      .mockRejectedValueOnce(NO_ANSWER)
      .mockRejectedValueOnce(new ComputerApiError({ status: 404 }));
    await expect(openSheet().start(INPUT)).rejects.toThrow();
    expect(keys()).toEqual([]);
    await openSheet().start(INPUT);
    expect(keys()).toEqual(["id_1"]);
  });
});

describe("useNewSession", () => {
  it("Should reload agents when the same project immediately returns after a refusal", async () => {
    const source = createFixtureDataSource({ latencyMs: 0 });
    const options = jest.spyOn(source.sessions, "options").mockResolvedValue(fixtureSessionOptions);
    jest
      .spyOn(source.sessions, "create")
      .mockRejectedValueOnce(new ComputerApiError({ status: 404, code: "agent_not_found" }));
    const { result } = await renderHook(
      () => useNewSession({ preferredComputerId: null, onStarted: jest.fn(), onFailed: jest.fn() }),
      {
        wrapper: ({ children }: { children: ReactNode }) => (
          <DataSourceProvider value={source}>{children}</DataSourceProvider>
        ),
      }
    );
    await waitFor(() => expect(result.current.agentName).toBe("analyst"));
    const projectId = result.current.projectId;
    options.mockImplementation(async (_computer, project) =>
      project
        ? { ...fixtureSessionOptions, agents: fixtureSessionOptions.agents.slice(1) }
        : fixtureSessionOptions
    );
    await act(async () => result.current.onStart());
    await waitFor(() =>
      expect(result.current).toMatchObject({
        projectId,
        agentName: "frontend",
        canStart: true,
        error: { kind: "choice_gone" },
      })
    );
  });

  it("Should open once on a double tap and remember all three choices after a retry", async () => {
    const source = createFixtureDataSource({ latencyMs: 0 });
    const create = jest.spyOn(source.sessions, "create").mockRejectedValueOnce(NO_ANSWER);
    const send = jest.spyOn(source.sessions, "sendPrompt");
    const onStarted = jest.fn();
    const onFailed = jest.fn();
    const wrapper = ({ children }: { children: ReactNode }) => (
      <DataSourceProvider value={source}>{children}</DataSourceProvider>
    );
    const openSheet = () =>
      renderHook(() => useNewSession({ preferredComputerId: null, onStarted, onFailed }), {
        wrapper,
      });
    const first = await openSheet();
    await waitFor(() => expect(first.result.current.canStart).toBe(true));
    await act(async () => first.result.current.onSelectProject("ws_docs"));
    await waitFor(() => expect(first.result.current.canStart).toBe(true));
    await act(async () => first.result.current.onSelectAgent("ledger"));
    await act(async () => first.result.current.onStart());
    await waitFor(() => expect(onFailed).toHaveBeenCalledTimes(1));
    await act(async () => {
      first.result.current.onStart();
      first.result.current.onStart();
    });
    await waitFor(() => expect(onStarted).toHaveBeenCalledTimes(1));
    expect(create).toHaveBeenCalledTimes(2);
    expect(send).not.toHaveBeenCalled();
    await first.unmount();

    const second = await openSheet();
    await waitFor(() => expect(second.result.current.canStart).toBe(true));
    expect(second.result.current).toMatchObject({
      computerId: INPUT.computerId,
      projectId: "ws_docs",
      agentName: "ledger",
    });
  });
});

describe("startSessionError (US-016)", () => {
  const errorText = (error: ComputerApiError, locale: "en" | "pt-BR" = "en") =>
    newSessionErrorText(startSessionError(error, "Home iMac")!, locale);

  it("Should name the computer that did not answer", () => {
    expect(errorText(new ComputerApiError({ status: 0 }))).toEqual({
      title: "Couldn't start the session on Home iMac.",
      detail: null,
    });
  });

  it("Should explain a missing choice in both languages without the field name", () => {
    const error = new ComputerApiError({
      status: 403,
      code: "field_not_allowed_for_device_kind",
      field: "agent_name",
    });
    expect(errorText(error).detail).toContain("project or agent");
    expect(errorText(error, "pt-BR").detail).toContain("projeto ou agente");
  });

  it("Should show the provider error and where to sign in", () => {
    const error = new ComputerApiError({
      status: 409,
      code: "provider_not_authenticated",
      providerError: "Claude is signed out.",
    });
    expect(errorText(error)).toEqual({
      title: "Claude is signed out.",
      detail: "Sign in on Home iMac.",
    });
    // The text of the provider stays in its language.
    expect(errorText(error, "pt-BR")).toEqual({
      title: "Claude is signed out.",
      detail: "Faça login em Home iMac.",
    });
    const silent = new ComputerApiError({ status: 409, code: "provider_not_authenticated" });
    expect(errorText(silent, "pt-BR")).toEqual({
      title: "Não foi possível iniciar a sessão em Home iMac.",
      detail: "Faça login em Home iMac.",
    });
  });
});

describe("chooseAgent", () => {
  const { agents } = fixtureSessionOptions;
  const ready = { status: "ready" as const, items: agents };

  it("Should keep the selected agent only when the project has it", () => {
    expect(chooseAgent(ready, ["ledger", "frontend"])?.name).toBe("ledger");
    expect(chooseAgent(ready, ["other-project-agent", "frontend"])?.name).toBe("frontend");
    expect(chooseAgent(ready, ["other-project-agent", null])?.isDefault).toBe(true);
  });

  it("Should choose no agent before the list of the project arrives", () => {
    expect(chooseAgent({ status: "loading" }, ["ledger"])).toBeUndefined();
  });
});

describe("createLastChoices", () => {
  it("Should remember the project of each computer and the agent of each project", () => {
    const store = createMemoryStore();
    const save = (computerId: string, projectId: string, agentName: string) =>
      createLastChoices(store).save(computerId, { projectId, agentName });
    save("cmp_studio", "ws_platform", "analyst");
    save("cmp_studio", "ws_docs", "writer");
    save("cmp_home", "ws_homelab", "keeper");

    const last = createLastChoices(store);
    expect(last.computerId()).toBe("cmp_home");
    expect(last.projectId("cmp_studio")).toBe("ws_docs");
    expect(last.agentName("cmp_studio", "ws_platform")).toBe("analyst");
    expect(last.agentName("cmp_studio", "ws_homelab")).toBeNull();
    expect(last.projectId("cmp_office")).toBeNull();
  });

  it("Should ignore a copy that it cannot read", () => {
    const store = createMemoryStore();
    store.set("new-session.last-choices", "{broken");
    expect(createLastChoices(store).computerId()).toBeNull();
  });
});
