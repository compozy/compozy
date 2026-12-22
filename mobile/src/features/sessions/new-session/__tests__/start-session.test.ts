import type { PromptSend } from "@compozy/client-core";

import { ComputerApiError } from "@/data/api-error";
import { fixtureSessionOptions, fixtureStudioSessions } from "@/data/fixture-sessions";
import { createMemoryStore } from "@/data/key-value-store";
import type { SessionsApi } from "@/data/sessions";

import { createLastChoices } from "../last-choices";
import {
  chooseAgent,
  newSessionErrorText,
  SessionStarter,
  startSessionError,
} from "../start-session";

const INPUT = {
  computerId: "cmp_studio",
  projectId: "ws_platform",
  agentName: "claude",
  prompt: "Hello",
};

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
    const starter = new SessionStarter(api as SessionsApi, () => `id_${++id}`);

    await expect(starter.start(INPUT)).rejects.toThrow();
    await expect(starter.start(INPUT)).resolves.toMatchObject({ computerId: "cmp_studio" });
    expect(create).toHaveBeenCalledTimes(1);
    expect(sent[1]!.idempotencyKey).toBe(sent[0]!.idempotencyKey);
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
