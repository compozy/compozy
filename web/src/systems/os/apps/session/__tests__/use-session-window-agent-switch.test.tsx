// Suite: composer agent switch
// Invariant: choosing another on-demand agent in a session window's composer makes the next send
// continue this session with that agent and the typed text plus any staged terminal quote, and the
// new session replaces this one in the window; the source gets no prompt. Choosing the session's
// own agent or Cancel disarms the switch, `/side` keeps first claim, files are refused even without
// text, a retry of the same send replays its key, a session created before a refusal stays
// reachable, only the quote that was sent leaves the composer, the switch is absent where
// required (always-on main or not yet classified, archived, non-user sessions), and a
// chosen switch that stops being offered refuses sends instead of prompting this session.
// Remote sources use their own computer and profile for the catalog, request, and child.
// Owning layer: `useSessionWindowAgentSwitch` over `useSessionComposerAgentSwitch` and MSW.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { toast } from "@compozy/ui";
import type { ComputerId } from "@/lib/computer-scope";
import { agentKeys, type AgentPayload } from "@/systems/agent";
import { ProfilePinContext } from "@/systems/profiles/lib/profile-pin-context";
import { createMswFetch } from "@/test/msw-fetch";
import type { ContinueSessionRequest } from "@/systems/session/adapters/session-derive-api";
import {
  sessionDetailOptions,
  sessionScopedDetailOptions,
} from "@/systems/session/lib/query-options";
import {
  discardSessionTerminalQuote,
  peekSessionTerminalQuote,
  stageSessionTerminalQuote,
} from "@/systems/session/lib/session-terminal-quote";
import {
  continuedSessionFixture,
  deriveAgentsFixture,
  deriveResultFixture,
  deriveSourceSessionFixture,
} from "@/systems/session/mocks/derive-fixtures";
import {
  sessionDeriveHandlers,
  type SessionDeriveHandlerOptions,
} from "@/systems/session/mocks/derive-handlers";
import type { SessionPayload } from "@/systems/session";
import { sessionRowKey } from "@/systems/session/lib/session-row-ref";

import { useSessionWindowAgentSwitch } from "../use-session-window-agent-switch";

const source = { ...deriveSourceSessionFixture, supports_source_replacement: true };
const workspaceId = source.workspace_id ?? "";
const localProfile = "local-profile";
const remoteSourceKey = sessionRowKey({ sessionId: source.id, computerId: "cmp_remote" });
const alwaysOnAgent: AgentPayload = {
  ...(deriveAgentsFixture[1] as AgentPayload),
  name: "secretary",
  label: "secretary",
  kind: "always_on",
};
let handlers: HttpHandler[] = [];

interface RenderOptions extends SessionDeriveHandlerOptions {
  session?: SessionPayload;
  alwaysOnMain?: boolean | null;
  alwaysOnMainReadFailed?: boolean;
  sideClaims?: (text: string) => boolean;
  catalogHandlers?: HttpHandler[];
  localAgents?: readonly AgentPayload[];
}

function renderSwitch({
  session = source,
  computerId = "local" as ComputerId,
  alwaysOnMain = false,
  alwaysOnMainReadFailed = false,
  sideClaims = text => text.startsWith("/side"),
  catalogHandlers = [],
  localAgents = [...deriveAgentsFixture, alwaysOnAgent],
  ...deriveOptions
}: RenderOptions = {}) {
  handlers = [...catalogHandlers, ...sessionDeriveHandlers({ ...deriveOptions, computerId })];
  const openInThisWindow = vi.fn<(child: SessionPayload) => void>();
  const sideSubmit = vi.fn(() => true);
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  queryClient.setQueryData(agentKeys.list(workspaceId, localProfile), localAgents);
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>
      <ProfilePinContext value={localProfile}>{children}</ProfilePinContext>
    </QueryClientProvider>
  );
  const hook = renderHook(
    ({ alwaysOnMain: main }: { alwaysOnMain: boolean | null }) =>
      useSessionWindowAgentSwitch({
        session,
        workspaceId,
        computerId,
        alwaysOnMain: main,
        alwaysOnMainReadFailed,
        sideChatInterceptor: { claims: sideClaims, submit: sideSubmit },
        openInThisWindow,
      }),
    { wrapper, initialProps: { alwaysOnMain } }
  );
  return { ...hook, openInThisWindow, sideSubmit, queryClient };
}

describe("useSessionWindowAgentSwitch", () => {
  beforeEach(() => {
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => handlers)
    );
    vi.spyOn(toast, "error").mockReturnValue("toast");
  });

  afterEach(() => {
    discardSessionTerminalQuote(source.id);
    discardSessionTerminalQuote(remoteSourceKey);
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("Should list on-demand agents and send to this session until another agent is chosen", () => {
    const { result } = renderSwitch();

    expect(result.current.agentSwitch.offered).toBe(true);
    expect(result.current.agentSwitch.agents.map(agent => agent.name)).toEqual(["claude", "codex"]);
    expect(result.current.agentSwitch.agentName).toBe("claude");
    expect(result.current.agentSwitch.target).toBeNull();
    expect(result.current.submitInterceptor.claims("Implement the spec")).toBe(false);
  });

  it("Should continue with the chosen agent and the typed text and land the child in this window", async () => {
    const sent: ContinueSessionRequest[] = [];
    const child = continuedSessionFixture(source, "codex");
    const { result, openInThisWindow } = renderSwitch({
      result: deriveResultFixture(child),
      onContinue: request => sent.push(request),
    });

    act(() => result.current.agentSwitch.selectAgent("codex"));
    expect(result.current.agentSwitch.target).toBe("codex");
    expect(result.current.submitInterceptor.claims("  Implement the spec  ")).toBe(true);

    let cleared: unknown;
    await act(async () => {
      cleared = await result.current.submitInterceptor.submit({
        text: "  Implement the spec  ",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });

    expect(cleared).toBe(true);
    expect(sent).toHaveLength(1);
    expect(sent[0]).toMatchObject({
      agent_name: "codex",
      message: "Implement the spec",
      replace_source: true,
    });
    expect(sent[0]?.idempotency_key).toMatch(/^web-composer-switch-/);
    expect(sent[0]?.runtime).toBeUndefined();
    expect(openInThisWindow).toHaveBeenCalledExactlyOnceWith(child);
    expect(result.current.agentSwitch.target).toBeNull();
  });

  // Invariant: the composer can switch on an older remote with a plain Continue.
  // Owner: session-window submit interceptor. Suite: useSessionWindowAgentSwitch.
  it("Should omit replace_source when the remote does not advertise it", async () => {
    const computerId = "cmp_remote";
    const session = { ...source, supports_source_replacement: undefined };
    const child = continuedSessionFixture(session);
    const onContinue = vi.fn<(request: ContinueSessionRequest, url: URL) => void>();
    const { result, openInThisWindow } = renderSwitch({
      session,
      computerId,
      catalogHandlers: [
        http.get("*/c/cmp_remote/api/agents", () =>
          HttpResponse.json({ agents: deriveAgentsFixture })
        ),
      ],
      result: deriveResultFixture(child),
      onContinue,
    });
    await waitFor(() => expect(result.current.agentSwitch.agents.length).toBeGreaterThan(1));
    act(() => result.current.agentSwitch.selectAgent(child.agent_name));
    await act(async () => {
      expect(
        await result.current.submitInterceptor.submit({
          text: "Keep going",
          attachmentCount: 0,
          attachments: [],
          attachmentBlocker: null,
        })
      ).toBe(true);
    });
    expect(onContinue.mock.calls[0]?.[0]).not.toHaveProperty("replace_source");
    expect(openInThisWindow).toHaveBeenCalledExactlyOnceWith({ ...child, computerId });
  });

  it("Should use the remote profile's agents and land the remote child in this window", async () => {
    const computerId = "cmp_remote";
    const session = { ...source, profile_name: "remote-work" };
    const targetAgent = { ...deriveAgentsFixture[1]!, name: "remote-coder" };
    const child = continuedSessionFixture(session, targetAgent.name);
    const onContinue = vi.fn<(request: ContinueSessionRequest, url: URL) => void>();
    const readCatalog = vi.fn<(url: URL) => void>();
    const { result, openInThisWindow, queryClient } = renderSwitch({
      session,
      computerId,
      catalogHandlers: [
        http.get("*/c/cmp_remote/api/agents", ({ request }) => {
          readCatalog(new URL(request.url));
          return HttpResponse.json({
            agents: [deriveAgentsFixture[0], targetAgent, alwaysOnAgent],
          });
        }),
      ],
      result: deriveResultFixture(child),
      onContinue,
    });
    const localQuote = stageSessionTerminalQuote({
      sessionId: source.id,
      terminalId: "term-local",
      fromLine: 1,
      lines: ["local excerpt"],
    });
    const remoteQuote = stageSessionTerminalQuote({
      sessionId: remoteSourceKey,
      terminalId: "term-remote",
      fromLine: 1,
      lines: ["remote excerpt"],
    });

    expect(result.current.agentSwitch.offered).toBe(true);
    await waitFor(() => {
      expect(result.current.agentSwitch.agents.map(agent => agent.name)).toEqual([
        "claude",
        "remote-coder",
      ]);
    });
    expect(readCatalog.mock.calls[0]?.[0].searchParams.get("workspace")).toBe(workspaceId);
    expect(readCatalog.mock.calls[0]?.[0].searchParams.get("profile")).toBe(session.profile_name);

    act(() => result.current.agentSwitch.selectAgent(targetAgent.name));
    await act(async () => {
      const cleared = await result.current.submitInterceptor.submit({
        text: "Implement",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
      expect(cleared).toBe(true);
    });

    expect(onContinue).toHaveBeenCalledOnce();
    const [body, url] = onContinue.mock.calls[0]!;
    expect(url.pathname).toBe(
      `/c/${computerId}/api/workspaces/${workspaceId}/sessions/${source.id}/continue`
    );
    expect(url.searchParams.get("profile")).toBe(session.profile_name);
    expect(body).toMatchObject({
      agent_name: targetAgent.name,
      replace_source: true,
      message: `${remoteQuote.text}\n\nImplement`,
      idempotency_key: expect.stringMatching(/^web-composer-switch-/),
    });
    expect(openInThisWindow).toHaveBeenCalledExactlyOnceWith({ ...child, computerId });
    expect(peekSessionTerminalQuote(remoteSourceKey)).toBeNull();
    expect(peekSessionTerminalQuote(source.id)).toBe(localQuote);
    expect(
      queryClient.getQueryData(
        sessionScopedDetailOptions(child.id, { all_profiles: true }, { computerId }).queryKey
      )
    ).toEqual({ ...child, computerId });
    expect(
      queryClient.getQueryData(sessionDetailOptions(workspaceId, child.id).queryKey)
    ).toBeUndefined();
    expect(
      queryClient.getQueryData(
        sessionScopedDetailOptions(child.id, { profile: child.profile_name }).queryKey
      )
    ).toBeUndefined();
  });

  it("Should expose a remote instance read failure without enabling the switch", () => {
    const { result } = renderSwitch({
      computerId: "cmp_remote",
      alwaysOnMain: null,
      alwaysOnMainReadFailed: true,
    });

    expect(result.current.agentSwitch.remoteError).toBe(
      "Could not check always-on agents on this computer."
    );
    expect(result.current.agentSwitch.offered).toBe(false);
    expect(result.current.submitInterceptor.claims("Keep working")).toBe(false);
  });

  it("Should expose a refused remote agent catalog", async () => {
    const { result } = renderSwitch({
      computerId: "cmp_remote",
      catalogHandlers: [
        http.get("*/c/cmp_remote/api/agents", () =>
          HttpResponse.json({ error: "This device needs settings access." }, { status: 403 })
        ),
      ],
    });

    await waitFor(() =>
      expect(result.current.agentSwitch.remoteError).toContain("This device needs settings access.")
    );
    expect(result.current.agentSwitch.agents).toEqual([]);
  });

  // Invariant: the sessions permission alone is enough to switch agents on a remote computer.
  // Owner: session-window submit interceptor. Suite: useSessionWindowAgentSwitch.
  it("Should switch agents on a remote computer with only the sessions permission", async () => {
    const computerId = "cmp_remote";
    const child = continuedSessionFixture(source, "codex");
    const onContinue = vi.fn<(request: ContinueSessionRequest, url: URL) => void>();
    const { result, openInThisWindow } = renderSwitch({
      computerId,
      catalogHandlers: [
        http.get("*/c/cmp_remote/api/agents", () =>
          HttpResponse.json(
            { error: "This device needs settings access.", code: "remote_scope_denied" },
            { status: 403 }
          )
        ),
        http.get("*/c/cmp_remote/api/sessions/agent-choices", () =>
          HttpResponse.json({
            agents: [
              { name: "claude", label: "claude", appearance: {}, provider: "claude" },
              { name: "codex", label: "codex", appearance: {}, provider: "codex" },
              {
                name: "secretary",
                label: "secretary",
                kind: "always_on",
                appearance: {},
                provider: "claude",
              },
            ],
            instances: [],
          })
        ),
      ],
      result: deriveResultFixture(child),
      onContinue,
    });

    await waitFor(() =>
      expect(result.current.agentSwitch.agents.map(agent => agent.name)).toEqual([
        "claude",
        "codex",
      ])
    );
    expect(result.current.agentSwitch.remoteError).toBeNull();
    act(() => result.current.agentSwitch.selectAgent("codex"));
    await act(async () => {
      expect(
        await result.current.submitInterceptor.submit({
          text: "Keep going",
          attachmentCount: 0,
          attachments: [],
          attachmentBlocker: null,
        })
      ).toBe(true);
    });
    expect(onContinue.mock.calls[0]?.[0]).toMatchObject({ agent_name: "codex" });
    expect(openInThisWindow).toHaveBeenCalledExactlyOnceWith({ ...child, computerId });
  });

  it("Should disarm the switch when the session's own agent is chosen again", () => {
    const { result } = renderSwitch();

    act(() => result.current.agentSwitch.selectAgent("codex"));
    act(() => result.current.agentSwitch.selectAgent("claude"));

    expect(result.current.agentSwitch.target).toBeNull();
    expect(result.current.submitInterceptor.claims("Implement the spec")).toBe(false);
  });

  it("Should disarm the switch with Cancel when the catalog no longer lists the session's agent", () => {
    const { result } = renderSwitch({
      localAgents: deriveAgentsFixture.filter(agent => agent.name !== source.agent_name),
    });

    act(() => result.current.agentSwitch.selectAgent("codex"));
    expect(result.current.agentSwitch.agents.map(agent => agent.name)).not.toContain(
      source.agent_name
    );
    act(() => result.current.agentSwitch.cancelSwitch());

    expect(result.current.agentSwitch.target).toBeNull();
    expect(result.current.submitInterceptor.claims("Implement the spec")).toBe(false);
  });

  it("Should keep a terminal quote staged while the switch request was in flight", async () => {
    const child = continuedSessionFixture(source, "codex");
    stageSessionTerminalQuote({
      sessionId: source.id,
      terminalId: "term-1",
      fromLine: 3,
      lines: ["first excerpt"],
    });
    const { result } = renderSwitch({
      result: deriveResultFixture(child),
      onContinue: () => {
        stageSessionTerminalQuote({
          sessionId: source.id,
          terminalId: "term-1",
          fromLine: 9,
          lines: ["second excerpt"],
        });
      },
    });

    act(() => result.current.agentSwitch.selectAgent("codex"));
    await act(async () => {
      await result.current.submitInterceptor.submit({
        text: "Fix this",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });

    expect(peekSessionTerminalQuote(source.id)?.lines).toEqual(["second excerpt"]);
  });

  it("Should leave a side question to the side chat while a switch is armed", async () => {
    const sent: ContinueSessionRequest[] = [];
    const { result, sideSubmit } = renderSwitch({ onContinue: request => sent.push(request) });

    act(() => result.current.agentSwitch.selectAgent("codex"));
    await act(async () => {
      await result.current.submitInterceptor.submit({
        text: "/side why?",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });

    expect(sideSubmit).toHaveBeenCalledExactlyOnceWith({
      text: "/side why?",
      attachmentCount: 0,
      attachments: [],
      attachmentBlocker: null,
    });
    expect(sent).toHaveLength(0);
  });

  it.each([
    ["with text", "Review this"],
    ["without text", ""],
  ])(
    "Should keep the draft and create nothing when the send carries files %s",
    async (_label, text) => {
      const sent: ContinueSessionRequest[] = [];
      const { result, openInThisWindow } = renderSwitch({
        onContinue: request => sent.push(request),
      });

      act(() => result.current.agentSwitch.selectAgent("codex"));
      expect(result.current.submitInterceptor.claims(text)).toBe(true);
      let cleared: unknown;
      await act(async () => {
        cleared = await result.current.submitInterceptor.submit({
          text,
          attachmentCount: 1,
          attachments: [],
          attachmentBlocker: null,
        });
      });

      expect(cleared).toBe(false);
      expect(sent).toHaveLength(0);
      expect(openInThisWindow).not.toHaveBeenCalled();
      expect(toast.error).toHaveBeenCalledWith(
        "Files can't go to another agent yet. Send the message alone."
      );
    }
  );

  it("Should carry a staged terminal quote into the new session and drop it once the switch lands", async () => {
    const sent: ContinueSessionRequest[] = [];
    const child = continuedSessionFixture(source, "codex");
    const { result, openInThisWindow } = renderSwitch({
      result: deriveResultFixture(child),
      onContinue: request => sent.push(request),
    });
    stageSessionTerminalQuote({
      sessionId: source.id,
      terminalId: "term-1",
      fromLine: 3,
      lines: ["panic: nil map write"],
    });

    act(() => result.current.agentSwitch.selectAgent("codex"));
    expect(result.current.submitInterceptor.claims("")).toBe(true);
    let cleared: unknown;
    await act(async () => {
      cleared = await result.current.submitInterceptor.submit({
        text: "Fix this",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });

    expect(cleared).toBe(true);
    expect(sent[0]?.message).toContain("panic: nil map write");
    expect(sent[0]?.message).toContain("Fix this");
    expect(openInThisWindow).toHaveBeenCalledExactlyOnceWith(child);
    expect(peekSessionTerminalQuote(source.id)).toBeNull();
  });

  it("Should send nothing when the armed composer holds no text, quote, or files", async () => {
    const sent: ContinueSessionRequest[] = [];
    const { result } = renderSwitch({ onContinue: request => sent.push(request) });

    act(() => result.current.agentSwitch.selectAgent("codex"));
    let cleared: unknown;
    await act(async () => {
      cleared = await result.current.submitInterceptor.submit({
        text: "  ",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });

    expect(cleared).toBe(false);
    expect(sent).toHaveLength(0);
    expect(toast.error).not.toHaveBeenCalled();
  });

  it.each([
    ["clears the quote that request carried", null, null],
    ["keeps a quote staged for the retry", ["newer excerpt"], ["newer excerpt"]],
  ])(
    "Should keep a session created before a refusal reachable, and opening it %s",
    async (_label, retryQuote, quoteAfterOpen) => {
      const sent: ContinueSessionRequest[] = [];
      const child = continuedSessionFixture(source, "codex");
      const { result, openInThisWindow } = renderSwitch({
        result: [
          {
            status: 422,
            error: 'acp: model "gone" is unavailable',
            code: "model_unavailable",
            child_session_id: child.id,
          },
          {
            status: 409,
            error: "idempotency key was used with a different request",
            code: "idempotency_conflict",
          },
        ],
        committedChild: child,
        onContinue: request => sent.push(request),
      });

      stageSessionTerminalQuote({
        sessionId: source.id,
        terminalId: "term-1",
        fromLine: 3,
        lines: ["panic: nil map write"],
      });
      act(() => result.current.agentSwitch.selectAgent("codex"));
      for (const text of ["Implement", "Implement the spec"]) {
        if (text === "Implement the spec" && retryQuote) {
          stageSessionTerminalQuote({
            sessionId: source.id,
            terminalId: "term-1",
            fromLine: 9,
            lines: retryQuote,
          });
        }
        let cleared: unknown;
        await act(async () => {
          cleared = await result.current.submitInterceptor.submit({
            text,
            attachmentCount: 0,
            attachments: [],
            attachmentBlocker: null,
          });
        });
        expect(cleared).toBe(false);
      }

      expect(sent).toHaveLength(2);
      expect(sent[1]?.idempotency_key).toBe(sent[0]?.idempotency_key);
      expect(openInThisWindow).not.toHaveBeenCalled();
      const refusal = vi.mocked(toast.error).mock.calls.at(-1);
      expect(refusal?.[0]).toBe("idempotency key was used with a different request");
      const options = refusal?.[1] as {
        description?: string;
        action?: { label: string; onClick: () => void };
      };
      expect(options.description).toBe("The new session was already created.");
      expect(options.action?.label).toBe("Open new session");

      act(() => options.action?.onClick());

      await waitFor(() => expect(openInThisWindow).toHaveBeenCalledTimes(1));
      expect(openInThisWindow.mock.calls[0]?.[0].id).toBe(child.id);
      expect(result.current.agentSwitch.target).toBeNull();
      expect(peekSessionTerminalQuote(source.id)?.lines ?? null).toEqual(quoteAfterOpen);
    }
  );

  it("Should keep offering the created session when a later send is refused for its files", async () => {
    const child = continuedSessionFixture(source, "codex");
    const { result, openInThisWindow } = renderSwitch({
      result: { status: 422, error: "provider not authenticated", child_session_id: child.id },
      committedChild: child,
    });

    act(() => result.current.agentSwitch.selectAgent("codex"));
    await act(async () => {
      await result.current.submitInterceptor.submit({
        text: "Implement",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });
    let cleared: unknown;
    await act(async () => {
      cleared = await result.current.submitInterceptor.submit({
        text: "Implement",
        attachmentCount: 1,
        attachments: [],
        attachmentBlocker: null,
      });
    });

    expect(cleared).toBe(false);
    const refusal = vi.mocked(toast.error).mock.calls.at(-1);
    expect(refusal?.[0]).toBe("Files can't go to another agent yet. Send the message alone.");
    const options = refusal?.[1] as { action?: { label: string; onClick: () => void } } | undefined;
    const action = options?.action;
    expect(action?.label).toBe("Open new session");
    act(() => action?.onClick());
    await waitFor(() => expect(openInThisWindow).toHaveBeenCalledTimes(1));
    expect(openInThisWindow.mock.calls[0]?.[0].id).toBe(child.id);
  });

  it("Should clear only the created session's quote when a retry replays that session", async () => {
    const child = continuedSessionFixture(source, "codex");
    const { result, openInThisWindow } = renderSwitch({
      result: [
        {
          status: 422,
          error: 'acp: model "gone" is unavailable',
          code: "model_unavailable",
          child_session_id: child.id,
        },
        {
          ...deriveResultFixture(child),
          derived: { ...deriveResultFixture(child).derived, replayed: true },
        },
      ],
      committedChild: child,
    });
    const excerpt = {
      sessionId: source.id,
      terminalId: "term-1",
      fromLine: 3,
      lines: ["panic: nil map write"],
    };
    stageSessionTerminalQuote(excerpt);

    act(() => result.current.agentSwitch.selectAgent("codex"));
    await act(async () => {
      await result.current.submitInterceptor.submit({
        text: "Implement",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });
    const restaged = stageSessionTerminalQuote(excerpt);
    await act(async () => {
      await result.current.submitInterceptor.submit({
        text: "Implement",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });

    expect(openInThisWindow).toHaveBeenCalledExactlyOnceWith(child);
    expect(peekSessionTerminalQuote(source.id)).toBe(restaged);
  });

  it("Should keep the text on a refusal and replay the same key when the same send is retried", async () => {
    const sent: ContinueSessionRequest[] = [];
    const child = continuedSessionFixture(source, "codex");
    const { result, openInThisWindow } = renderSwitch({
      result: [
        { status: 503, error: "New work is paused.", code: "new_work_admission_unavailable" },
        deriveResultFixture(child),
      ],
      onContinue: request => sent.push(request),
    });

    act(() => result.current.agentSwitch.selectAgent("codex"));
    let cleared: unknown;
    await act(async () => {
      cleared = await result.current.submitInterceptor.submit({
        text: "Implement",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });
    expect(cleared).toBe(false);
    expect(toast.error).toHaveBeenCalledWith("New work is paused.");
    expect(openInThisWindow).not.toHaveBeenCalled();

    await act(async () => {
      cleared = await result.current.submitInterceptor.submit({
        text: "Implement",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });
    expect(cleared).toBe(true);
    expect(sent).toHaveLength(2);
    expect(sent[1]?.idempotency_key).toBe(sent[0]?.idempotency_key);
    await waitFor(() => expect(openInThisWindow).toHaveBeenCalledExactlyOnceWith(child));
  });

  it.each([
    ["an always-on main", { alwaysOnMain: true }],
    ["a remote always-on main", { computerId: "cmp_remote", alwaysOnMain: true }],
    ["a session not yet classified as an always-on main", { alwaysOnMain: null }],
    ["an archived session", { session: { ...source, archived_at: "2026-12-01T10:00:00Z" } }],
    ["a spawned session", { session: { ...source, type: "spawned" } as SessionPayload }],
  ])("Should offer no switch on %s", (_label, options) => {
    const { result } = renderSwitch(options);

    expect(result.current.agentSwitch.offered).toBe(false);
    expect(result.current.agentSwitch.agents).toEqual([]);
    expect(result.current.agentSwitch.target).toBeNull();
    expect(result.current.agentSwitch.held).toBe(false);
    expect(result.current.submitInterceptor.claims("Implement the spec")).toBe(false);
  });

  it("Should refuse sends, never prompt this session, while a chosen switch is no longer offered", async () => {
    const sent: ContinueSessionRequest[] = [];
    const { result, rerender, sideSubmit } = renderSwitch({
      onContinue: request => sent.push(request),
    });

    act(() => result.current.agentSwitch.selectAgent("codex"));
    rerender({ alwaysOnMain: null });

    expect(result.current.agentSwitch.held).toBe(true);
    expect(result.current.agentSwitch.target).toBeNull();
    expect(result.current.submitInterceptor.claims("Implement the spec")).toBe(true);
    let cleared: unknown;
    await act(async () => {
      cleared = await result.current.submitInterceptor.submit({
        text: "Implement the spec",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });
    expect(cleared).toBe(false);
    expect(sent).toHaveLength(0);
    expect(sideSubmit).not.toHaveBeenCalled();
    expect(toast.error).toHaveBeenCalledWith(
      "Can't switch agents right now. Try again, or cancel the switch."
    );

    rerender({ alwaysOnMain: false });
    expect(result.current.agentSwitch.target).toBe("codex");
    act(() => result.current.agentSwitch.cancelSwitch());
    expect(result.current.agentSwitch.held).toBe(false);
    expect(result.current.submitInterceptor.claims("Implement the spec")).toBe(false);
  });
});
