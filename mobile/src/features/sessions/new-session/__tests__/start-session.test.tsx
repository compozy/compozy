import type { PromptSend } from "@compozy/client-core";
import { act, renderHook, waitFor } from "@testing-library/react-native";
import type { ReactNode } from "react";

import { ComputerApiError } from "@/data/api-error";
import { DataSourceProvider } from "@/data/data-source-context";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import { fixtureSessionOptions, fixtureStudioSessions } from "@/data/fixture-sessions";
import { createMemoryStore } from "@/data/key-value-store";
import type { SessionsApi, SessionSummary } from "@/data/sessions";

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
  prompt: "Hello",
};

const NO_ANSWER = new ComputerApiError({ status: 0 });

/** A computer, and one starter for each time that the sheet opens. The phone keeps its store. */
function setup() {
  const create = jest.fn<Promise<SessionSummary>, Parameters<SessionsApi["create"]>>(
    async () => fixtureStudioSessions[0]!
  );
  const sendPrompt = jest.fn(async () => ({}) as Awaited<ReturnType<SessionsApi["sendPrompt"]>>);
  const api: Partial<SessionsApi> = { create, sendPrompt };
  const store = createMemoryStore();
  let id = 0;
  const openSheet = () =>
    new SessionStarter(api as SessionsApi, () => `id_${++id}`, createAttemptStorage(store));
  const keys = () => create.mock.calls.map(([, input]) => input.idempotencyKey);
  return { create, sendPrompt, openSheet, keys };
}

describe("SessionStarter", () => {
  it("Should reuse the session and the prompt identity after a failed prompt", async () => {
    const sent: PromptSend[] = [];
    const create = jest.fn(async () => fixtureStudioSessions[0]!);
    const api: Partial<SessionsApi> = {
      create,
      sendPrompt: jest.fn(async (_ref, send) => {
        sent.push(send);
        if (sent.length === 1) throw new ComputerApiError({ status: 0 });
        return {} as Awaited<ReturnType<SessionsApi["sendPrompt"]>>;
      }),
    };
    let id = 0;
    const starter = new SessionStarter(
      api as SessionsApi,
      () => `id_${++id}`,
      createAttemptStorage(createMemoryStore())
    );

    await expect(starter.start(INPUT)).rejects.toThrow();
    await expect(starter.start(INPUT)).resolves.toMatchObject({ computerId: "cmp_studio" });
    expect(create).toHaveBeenCalledTimes(1);
    expect(sent[1]!.idempotencyKey).toBe(sent[0]!.idempotencyKey);
  });

  it("Should repeat a start without an answer as the same start, also from a new sheet", async () => {
    const { create, openSheet, keys } = setup();
    create.mockRejectedValueOnce(NO_ANSWER).mockRejectedValueOnce(NO_ANSWER);
    const sheet = openSheet();
    await expect(sheet.start(INPUT)).rejects.toThrow();
    await expect(sheet.start(INPUT)).rejects.toThrow();
    await openSheet().start(INPUT);
    expect(new Set(keys()).size).toBe(1);

    // That start ended, so the same text now asks for another session.
    await openSheet().start(INPUT);
    expect(new Set(keys()).size).toBe(2);
  });

  it("Should not continue the start of another choice, another text, or an old one", async () => {
    const { create, openSheet, keys } = setup();
    create.mockRejectedValue(NO_ANSWER);
    const now = jest.spyOn(Date, "now").mockReturnValue(0);
    const fail = (input: typeof INPUT) => expect(openSheet().start(input)).rejects.toThrow();
    await fail(INPUT);
    await fail({ ...INPUT, agentName: "ledger" });
    await fail({ ...INPUT, agentName: "ledger", prompt: "Hello again" });
    // The computer forgets the key after ten minutes.
    now.mockReturnValue(10 * 60_000);
    await fail({ ...INPUT, agentName: "ledger", prompt: "Hello again" });
    now.mockRestore();
    expect(new Set(keys()).size).toBe(4);
  });

  it("Should create a new session when the one of the last attempt is gone", async () => {
    const { create, sendPrompt, openSheet } = setup();
    sendPrompt.mockRejectedValueOnce(NO_ANSWER);
    await expect(openSheet().start(INPUT)).rejects.toThrow();
    sendPrompt.mockRejectedValueOnce(
      new ComputerApiError({ status: 404, code: "session_not_found" })
    );
    await openSheet().start(INPUT);
    expect(create).toHaveBeenCalledTimes(2);
    expect(sendPrompt).toHaveBeenCalledTimes(3);
  });
});

describe("useNewSession", () => {
  it("Should keep the text for the next sheet until its session starts", async () => {
    const source = createFixtureDataSource({ latencyMs: 0 });
    jest.spyOn(source.sessions, "create").mockRejectedValueOnce(NO_ANSWER);
    jest
      .spyOn(source.sessions, "sendPrompt")
      .mockResolvedValue({} as Awaited<ReturnType<SessionsApi["sendPrompt"]>>);
    const onStarted = jest.fn();
    const onFailed = jest.fn();
    const wrapper = ({ children }: { children: ReactNode }) => (
      <DataSourceProvider value={source}>{children}</DataSourceProvider>
    );
    const openSheet = () =>
      renderHook(
        () => useNewSession({ preferredComputerId: INPUT.computerId, onStarted, onFailed }),
        { wrapper }
      );
    const start = async ({ result }: Awaited<ReturnType<typeof openSheet>>) => {
      await waitFor(() => expect(result.current.canStart).toBe(true));
      await act(async () => result.current.onStart());
    };

    const first = await openSheet();
    await act(async () => first.result.current.onChangePrompt("Fix the report"));
    await start(first);
    await waitFor(() => expect(onFailed).toHaveBeenCalledTimes(1));
    await first.unmount();

    const second = await openSheet();
    expect(second.result.current.prompt).toBe("Fix the report");
    await start(second);
    await waitFor(() => expect(onStarted).toHaveBeenCalledTimes(1));
    await second.unmount();

    expect((await openSheet()).result.current.prompt).toBe("");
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
