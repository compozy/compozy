import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  apiBaseUrl,
  apiClient,
  apiErrorMessage,
  apiErrorDiagnosticMessage,
  apiRequestFailed,
  daemonFetch,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

const catalogLoaded = vi.hoisted(() => vi.fn());
vi.mock("@compozy/i18n/messages/daemon_errors", async importOriginal => {
  catalogLoaded();
  return importOriginal<typeof import("@compozy/i18n/messages/daemon_errors")>();
});

const TRACEPARENT = /^00-[0-9a-f]{32}-[0-9a-f]{16}-00$/;

function requestUrl(input: RequestInfo | URL): string {
  if (input instanceof Request) {
    return input.url;
  }
  if (input instanceof URL) {
    return input.toString();
  }
  return input;
}

describe("api client", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("keeps the existing compozy client bound to runtime fetch after module import", async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          daemon: {
            status: "ready",
            pid: 42,
            started_at: "2026-04-20T00:00:00Z",
            socket: "/tmp/compozy.sock",
            http_host: "127.0.0.1",
            http_port: 2123,
            user_home_dir: "/tmp/home",
            active_sessions: 0,
            total_sessions: 0,
            version: "1.0.0",
          },
        }),
        {
          status: 200,
          headers: {
            "Content-Type": "application/json",
          },
        }
      )
    );

    vi.stubGlobal("fetch", fetchMock);

    const result = await apiClient.GET("/api/status");

    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(requestUrl(fetchMock.mock.calls[0]?.[0] as RequestInfo | URL)).toBe(
      `${apiBaseUrl}/api/status`
    );
    const clientID = (fetchMock.mock.calls[0]?.[0] as Request | undefined)?.headers.get(
      "X-Compozy-Client-ID"
    );
    expect(clientID).toMatch(/^web-[a-zA-Z0-9_-]{1,76}$/);
    expect(result.response.ok).toBe(true);
    expect(result.data?.daemon.pid).toBe(42);
  });

  it("loads and sends a stable client identifier when randomUUID is unavailable", async () => {
    const getRandomValues = globalThis.crypto.getRandomValues.bind(globalThis.crypto);
    vi.stubGlobal("crypto", { getRandomValues });
    vi.resetModules();
    const { apiClient: client } = await import("@/lib/api-client");
    const fetchMock = vi
      .fn()
      .mockImplementation(() =>
        Promise.resolve(
          new Response(JSON.stringify({}), { headers: { "Content-Type": "application/json" } })
        )
      );
    vi.stubGlobal("fetch", fetchMock);

    await client.GET("/api/status");
    await client.GET("/api/status");

    expect(fetchMock).toHaveBeenCalledTimes(2);
    const first = (fetchMock.mock.calls[0]?.[0] as Request | undefined)?.headers.get(
      "X-Compozy-Client-ID"
    );
    const second = (fetchMock.mock.calls[1]?.[0] as Request | undefined)?.headers.get(
      "X-Compozy-Client-ID"
    );
    expect(first).toMatch(/^web-[a-zA-Z0-9_-]{1,76}$/);
    expect(second).toBe(first);
  });
});

// Invariant: each daemon-bound request starts its own unsampled W3C trace; other origins
// never receive trace context.
describe("api client trace propagation", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  function stubFetch() {
    const fetchMock = vi
      .fn()
      .mockImplementation(() =>
        Promise.resolve(
          new Response(JSON.stringify({}), { headers: { "Content-Type": "application/json" } })
        )
      );
    vi.stubGlobal("fetch", fetchMock);
    return (call: number) =>
      (fetchMock.mock.calls[call]?.[0] as Request | undefined)?.headers.get("traceparent");
  }

  const traceId = (traceparent: string | null | undefined) => traceparent?.split("-")[1];

  it("Should send an unsampled traceparent to the daemon base URL", async () => {
    const traceparent = stubFetch();

    await apiClient.GET("/api/status");
    await apiClient.GET("/api/status");

    expect(traceparent(0)).toMatch(TRACEPARENT);
    expect(traceparent(1)).toMatch(TRACEPARENT);
    expect(traceId(traceparent(1))).not.toBe(traceId(traceparent(0)));
  });

  it("Should not send a traceparent to another origin", async () => {
    const traceparent = stubFetch();

    await apiClient.GET("/api/status", { baseUrl: "https://other.example" });
    await apiClient.GET("/api/status", {
      baseUrl: "https://other.example",
      headers: { traceparent: "kept-out" },
    });

    expect(traceparent(0)).toBeNull();
    expect(traceparent(1)).toBeNull();
  });

  it("Should send an unsampled traceparent with daemon requests outside the typed client", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response("{}"));
    vi.stubGlobal("fetch", fetchMock);

    await daemonFetch(`${apiBaseUrl}/api/sessions/s/prompt`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: "{}",
    });
    await daemonFetch(new Request(`${apiBaseUrl}/api/sessions/s/stop`, { method: "POST" }));
    await daemonFetch("https://other.example/api/status", { headers: { traceparent: "kept-out" } });

    const [prompt, stop, other] = fetchMock.mock.calls as [
      [string, RequestInit],
      [Request],
      [string, RequestInit],
    ];
    const promptHeaders = new Headers(prompt[1].headers);
    expect(promptHeaders.get("traceparent")).toMatch(TRACEPARENT);
    expect(promptHeaders.get("Content-Type")).toBe("application/json");
    expect(stop[0].headers.get("traceparent")).toMatch(TRACEPARENT);
    expect(new Headers(other[1].headers).get("traceparent")).toBeNull();
  });
});

describe("api client helpers", () => {
  it("loads the catalog only for a failure that needs it and keeps provider text", async () => {
    const previous = getLocalePreference();
    const payload = {
      code: "session_not_found",
      error: "Unknown session 27",
      diagnostic: { code: "config_invalid", title: "Configuration", message: "Wrong key" },
    };
    const failure = () => Response.json(payload, { status: 404 });
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce(failure())
        .mockResolvedValueOnce(Response.json({}))
        .mockImplementation(async () => failure())
    );
    try {
      setLocalePreference("en");
      await daemonFetch("/api/status");
      setLocalePreference("pt-BR");
      await daemonFetch("/api/status");
      expect(catalogLoaded).not.toHaveBeenCalled();

      const [typed, raw] = await Promise.all([
        apiClient.GET("/api/status"),
        daemonFetch("/api/status"),
      ]);
      expect(catalogLoaded).toHaveBeenCalledTimes(1);
      expect(apiErrorMessage(typed.error)).toBe("Sessão não encontrada.");
      expect(await raw.json()).toEqual(payload);
      expect(apiErrorMessage(payload)).toBe("Sessão não encontrada.");
      expect(apiErrorDiagnosticMessage(payload)).toBe(
        "A configuração é inválida. Detalhes: Configuration: Wrong key"
      );
      expect(
        apiErrorMessage({ code: "config_invalid", error: "The configuration is invalid." })
      ).toBe("A configuração é inválida.");
      expect(apiErrorMessage({ code: "config_invalid" })).toBe("A configuração é inválida.");
      expect(
        apiErrorMessage({ code: "session_ids_required", error: "Specify at least one session ID." })
      ).toBe("Informe pelo menos um ID de sessão.");
      expect(
        apiErrorMessage({ code: "session_ids_limit", error: "Specify up to 100 session IDs." })
      ).toBe("Informe até 100 IDs de sessão.");
      expect(apiErrorMessage({ ...payload, code: "new_error" })).toBe("Unknown session 27");
      expect(apiErrorMessage({ ...payload, provider_error: "upstream" })).toBe(
        "Unknown session 27"
      );
      expect(apiErrorDiagnosticMessage({ ...payload, provider_error: "upstream" })).toBe(
        "Configuration: Wrong key"
      );
      const upstream = {
        ...payload,
        provider_error: { message: "Provider detail", code: "limit" },
      };
      expect(apiErrorMessage(upstream)).toBe("Unknown session 27");
      expect(apiErrorDiagnosticMessage(upstream)).toBe("Configuration: Wrong key");
      expect(upstream.provider_error.message).toBe("Provider detail");
      setLocalePreference("en");
      expect(apiErrorMessage(payload)).toBe("Unknown session 27");
      expect(apiErrorDiagnosticMessage(payload)).toBe("Configuration: Wrong key");
    } finally {
      vi.unstubAllGlobals();
      setLocalePreference(previous);
    }
  });

  it("translates known refusals and separates an external cause from the sentence", async () => {
    const previous = getLocalePreference();
    const refusal = { code: "agent_has_instances", error: "agent_has_instances" };
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json(refusal, { status: 409 })));
    try {
      setLocalePreference("pt-BR");
      const response = await daemonFetch("/api/agents/reviewer");
      const payload: unknown = await response.json();
      expect(apiErrorMessage(payload)).toBe("Este agente ainda tem instâncias.");
      expect(
        apiErrorMessage({ code: "computers_unavailable", error: "Computers are unavailable." })
      ).toBe("Os computadores estão indisponíveis.");
      expect(
        apiErrorMessage({ code: "invalid_request", error: "Use a file limit from 1 to 500." })
      ).toBe("Use um limite de 1 a 500 arquivos.");
      expect(
        apiErrorMessage({
          code: "invalid_loop_execution_query",
          error: "execution: validation failed: invalid execution cursor",
        })
      ).toBe("O cursor da execução é inválido.");
      expect(
        apiErrorMessage({
          code: "source_unreachable",
          error: "source_unreachable: github.com: ECONNRESET",
        })
      ).toBe("Não foi possível acessar a fonte. Detalhes: github.com: ECONNRESET");
      expect(
        apiErrorMessage({
          code: "source_unreachable",
          error:
            "source_unreachable: authentication_required: the repository requires a sign-in or does not exist",
        })
      ).toBe(
        "Este repositório exige login ou não existe. Confira o endereço ou use um repositório público."
      );
      expect(
        apiErrorMessage({
          error: { code: "extension_unavailable", message: "session panel service is unavailable" },
        })
      ).toBe("O serviço de painéis da sessão está indisponível.");
      const nested = { code: "invalid_input", message: "limit must be a positive integer" };
      expect(apiErrorMessage({ error: nested })).toBe(
        "O valor de limit deve ser um número inteiro positivo."
      );
      expect(apiErrorMessage({ error: { ...nested, provider_error: "upstream" } })).toBe(
        nested.message
      );
      expect(
        apiErrorMessage({
          error: { code: "profile_invalid", message: "target_profile is required" },
        })
      ).toBe("Informe o perfil de destino em target_profile.");
      expect(
        apiErrorMessage({
          code: "request_timed_out",
          error: "The request took too long. Try again.",
        })
      ).toBe("A solicitação demorou demais. Tente novamente.");
      expect(
        apiErrorMessage({
          code: "route_not_found",
          error:
            "The API has no such route. Check the path and the method, and use a client of the same version as the daemon.",
        })
      ).toBe(
        "A API não tem essa rota. Verifique o caminho e o método e use um cliente da mesma versão do CompozyOS."
      );
      expect(
        apiErrorMessage({ error: { code: "extension_custom", message: "not our text" } })
      ).toBe("not our text");
      setLocalePreference("en");
      expect(payload).toEqual(refusal);
    } finally {
      vi.unstubAllGlobals();
      setLocalePreference(previous);
    }
  });

  it.each([
    ["a flat body", { code: "profile_archived", error: "profile_archived" }],
    ["a flat body with a sentence", { code: "profile_archived", error: "Profile p1 is archived." }],
    ["a nested body", { error: { code: "profile_archived", message: "Profile p1 is archived." } }],
    [
      "a body without an envelope",
      { code: "profile_archived", message: "Profile p1 is archived." },
    ],
    ["a code as the error", { error: "profile_archived", message: "Profile p1 is archived." }],
    ["a code with its internal cause", { code: "profile_archived", error: "profile_archived: x" }],
  ])("reads the same localized sentence from %s", async (_shape, body) => {
    const previous = getLocalePreference();
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json(body, { status: 409 })));
    try {
      setLocalePreference("pt-BR");
      await daemonFetch("/api/profiles/p1");
      expect(apiErrorMessage(body)).toBe("Este perfil está arquivado. Desarquive-o primeiro.");
    } finally {
      vi.unstubAllGlobals();
      setLocalePreference(previous);
    }
  });

  it("replaces machine text with a sentence in English and keeps the daemon sentence", async () => {
    const sentence = { code: "agent_has_instances", error: "Agent r1 has 2 instances." };
    const refusal = { code: "agent_has_instances", error: "agent_has_instances" };
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce(Response.json(sentence, { status: 409 }))
        .mockResolvedValueOnce(Response.json(refusal, { status: 409 }))
    );
    // A new page has not loaded the catalog.
    vi.resetModules();
    catalogLoaded.mockClear();
    const i18n = await import("@compozy/i18n");
    const client = await import("@/lib/api-client");
    const previous = i18n.getLocalePreference();
    try {
      i18n.setLocalePreference("en");
      await client.daemonFetch("/api/agents/reviewer");
      expect(catalogLoaded).not.toHaveBeenCalled();
      expect(client.apiErrorMessage(sentence)).toBe("Agent r1 has 2 instances.");

      const response = await client.daemonFetch("/api/agents/reviewer");
      expect(await response.json()).toEqual(refusal);
      expect(client.apiErrorMessage(refusal)).toBe("This agent still has instances.");
      const wrapped = 'session: resolve resume worktree for "ses_private": worktree_missing';
      expect(client.apiErrorMessage({ error: wrapped })).toBe(
        "The folder of this worktree no longer exists."
      );
      expect(client.apiErrorMessage({ error: wrapped, provider_error: { code: "provider" } })).toBe(
        wrapped
      );
      expect(client.apiErrorMessage(sentence)).toBe("Agent r1 has 2 instances.");
      expect(
        client.apiErrorMessage({
          code: "source_unreachable",
          error: "source_unreachable: github.com: ECONNRESET",
        })
      ).toBe("Could not reach the source. Details: github.com: ECONNRESET");
      expect(
        client.apiErrorMessage({
          code: "source_unreachable",
          error:
            "source_unreachable: ref_not_found: the repository does not have the requested branch",
        })
      ).toBe("The repository does not have the requested branch, tag or commit.");
      expect(client.apiErrorMessage({ code: "extension_custom", error: "extension_custom" })).toBe(
        "extension_custom"
      );
    } finally {
      vi.unstubAllGlobals();
      i18n.setLocalePreference(previous);
    }
  });

  it("normalizes api error messages from strings and payload objects", () => {
    expect(apiErrorMessage("  daemon offline  ")).toBe("daemon offline");
    expect(apiErrorMessage({ error: "  typed payload  " })).toBe("typed payload");
  });

  it("ignores empty, missing, and non-string api error messages", () => {
    expect(apiErrorMessage("   ")).toBeUndefined();
    expect(apiErrorMessage({ error: "   " })).toBeUndefined();
    expect(apiErrorMessage({ error: 42 })).toBeUndefined();
    expect(apiErrorMessage({})).toBeUndefined();
    expect(apiErrorMessage(null)).toBeUndefined();
  });

  it.each<[string, object, string]>([
    ["flat", { error: "Session not found", code: "session_not_found" }, "Session not found"],
    ["flat without a code", { error: "Bad slug" }, "Bad slug"],
    [
      "nested",
      {
        error: {
          code: "profile_not_found",
          message: 'Profile "ghost" was not found.',
          action: "list the profiles",
        },
      },
      'Profile "ghost" was not found.',
    ],
    [
      "code and message",
      { code: "browser_unavailable", message: "The browser is unavailable." },
      "The browser is unavailable.",
    ],
    [
      "code in the error field",
      { error: "no_attached_shell", message: "Attach a shell first." },
      "Attach a shell first.",
    ],
  ])("reads the daemon text of the %s error shape", (_shape, body, message) => {
    expect(apiErrorMessage(body)).toBe(message);
  });

  it("prefers a payload message over the fallback response status", () => {
    const response = new Response(null, { status: 422, statusText: "Unprocessable Entity" });

    expect(
      defaultApiErrorMessage("Resolve workspace failed", response, { error: "Bad slug" })
    ).toBe("Bad slug");
  });

  it("builds a fallback api error message when no payload message is available", () => {
    const response = new Response(null, { status: 503, statusText: "Service Unavailable" });

    expect(defaultApiErrorMessage("Resolve workspace failed", response, { reason: "nope" })).toBe(
      "Resolve workspace failed: 503"
    );
  });

  it("treats non-ok responses or returned errors as request failures", () => {
    expect(apiRequestFailed(new Response(null, { status: 200 }), undefined)).toBe(false);
    expect(apiRequestFailed(new Response(null, { status: 500 }), undefined)).toBe(true);
    expect(apiRequestFailed(new Response(null, { status: 200 }), { error: "boom" })).toBe(true);
  });

  it("requires response data for successful typed reads", () => {
    const response = new Response(null, { status: 200 });

    expect(requireResponseData({ ok: true }, response, "Missing payload")).toEqual({ ok: true });
    expect(() => requireResponseData(undefined, response, "Missing payload")).toThrowError(
      "Missing payload: empty response (200)"
    );
  });
});
