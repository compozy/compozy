// Suite: composer agent switch
// Invariant: choosing another on-demand agent in a session window's composer makes the next send
// continue this session with that agent and the typed text, and the new session replaces this one
// in the window; the source gets no prompt. Choosing the session's own agent disarms the switch,
// `/side` keeps first claim, files are refused, a retry of the same send replays its key, and the
// switch is absent where Continue is (remote, always-on main, archived, non-user sessions).
// Owning layer: `useSessionWindowAgentSwitch` over `useSessionComposerAgentSwitch` and MSW.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { HttpHandler } from "msw";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { toast } from "@compozy/ui";
import type { ComputerId } from "@/lib/computer-scope";
import type { AgentPayload } from "@/systems/agent";
import { createMswFetch } from "@/test/msw-fetch";
import type { ContinueSessionRequest } from "@/systems/session/adapters/session-derive-api";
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

import { useSessionWindowAgentSwitch } from "../use-session-window-agent-switch";

const agents = vi.hoisted(() => ({ data: [] as AgentPayload[] }));
vi.mock("@/systems/agent", async importOriginal => ({
  ...(await importOriginal<object>()),
  useAgents: () => ({ data: agents.data, isLoading: false, error: null }),
}));

const source = deriveSourceSessionFixture;
const workspaceId = source.workspace_id ?? "";
const alwaysOnAgent: AgentPayload = {
  ...(deriveAgentsFixture[1] as AgentPayload),
  name: "secretary",
  label: "secretary",
  kind: "always_on",
};
let handlers: HttpHandler[] = [];

interface RenderOptions extends SessionDeriveHandlerOptions {
  session?: SessionPayload;
  computerId?: ComputerId;
  alwaysOnMain?: boolean;
  sideClaims?: (text: string) => boolean;
}

function renderSwitch({
  session = source,
  computerId = "local" as ComputerId,
  alwaysOnMain = false,
  sideClaims = text => text.startsWith("/side"),
  ...deriveOptions
}: RenderOptions = {}) {
  handlers = sessionDeriveHandlers(deriveOptions);
  const openInThisWindow = vi.fn<(child: SessionPayload) => void>();
  const sideSubmit = vi.fn(() => true);
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
  const hook = renderHook(
    () =>
      useSessionWindowAgentSwitch({
        session,
        workspaceId,
        computerId,
        alwaysOnMain,
        sideChatInterceptor: { claims: sideClaims, submit: sideSubmit },
        openInThisWindow,
      }),
    { wrapper }
  );
  return { ...hook, openInThisWindow, sideSubmit };
}

describe("useSessionWindowAgentSwitch", () => {
  beforeEach(() => {
    agents.data = [...deriveAgentsFixture, alwaysOnAgent];
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => handlers)
    );
    vi.spyOn(toast, "error").mockReturnValue("toast");
  });

  afterEach(() => {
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
    expect(result.current.submitInterceptor.claims("   ")).toBe(false);

    let cleared: boolean | undefined;
    await act(async () => {
      cleared = await result.current.submitInterceptor.submit({
        text: "  Implement the spec  ",
        attachmentCount: 0,
      });
    });

    expect(cleared).toBe(true);
    expect(sent).toHaveLength(1);
    expect(sent[0]).toMatchObject({ agent_name: "codex", message: "Implement the spec" });
    expect(sent[0]?.idempotency_key).toMatch(/^web-composer-switch-/);
    expect(sent[0]?.runtime).toBeUndefined();
    expect(openInThisWindow).toHaveBeenCalledExactlyOnceWith(child);
    expect(result.current.agentSwitch.target).toBeNull();
  });

  it("Should disarm the switch when the session's own agent is chosen again", () => {
    const { result } = renderSwitch();

    act(() => result.current.agentSwitch.selectAgent("codex"));
    act(() => result.current.agentSwitch.selectAgent("claude"));

    expect(result.current.agentSwitch.target).toBeNull();
    expect(result.current.submitInterceptor.claims("Implement the spec")).toBe(false);
  });

  it("Should leave a side question to the side chat while a switch is armed", async () => {
    const sent: ContinueSessionRequest[] = [];
    const { result, sideSubmit } = renderSwitch({ onContinue: request => sent.push(request) });

    act(() => result.current.agentSwitch.selectAgent("codex"));
    await act(async () => {
      await result.current.submitInterceptor.submit({ text: "/side why?", attachmentCount: 0 });
    });

    expect(sideSubmit).toHaveBeenCalledExactlyOnceWith({ text: "/side why?", attachmentCount: 0 });
    expect(sent).toHaveLength(0);
  });

  it("Should keep the text and create nothing when the send carries files", async () => {
    const sent: ContinueSessionRequest[] = [];
    const { result, openInThisWindow } = renderSwitch({
      onContinue: request => sent.push(request),
    });

    act(() => result.current.agentSwitch.selectAgent("codex"));
    let cleared: boolean | undefined;
    await act(async () => {
      cleared = await result.current.submitInterceptor.submit({
        text: "Review this",
        attachmentCount: 1,
      });
    });

    expect(cleared).toBe(false);
    expect(sent).toHaveLength(0);
    expect(openInThisWindow).not.toHaveBeenCalled();
    expect(toast.error).toHaveBeenCalledWith(
      "Files can't go to another agent yet. Send the message alone."
    );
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
    let cleared: boolean | undefined;
    await act(async () => {
      cleared = await result.current.submitInterceptor.submit({
        text: "Implement",
        attachmentCount: 0,
      });
    });
    expect(cleared).toBe(false);
    expect(toast.error).toHaveBeenCalledWith("New work is paused.");
    expect(openInThisWindow).not.toHaveBeenCalled();

    await act(async () => {
      cleared = await result.current.submitInterceptor.submit({
        text: "Implement",
        attachmentCount: 0,
      });
    });
    expect(cleared).toBe(true);
    expect(sent).toHaveLength(2);
    expect(sent[1]?.idempotency_key).toBe(sent[0]?.idempotency_key);
    await waitFor(() => expect(openInThisWindow).toHaveBeenCalledExactlyOnceWith(child));
  });

  it.each([
    ["a remote session", { computerId: "cmp_remote" as ComputerId }],
    ["an always-on main", { alwaysOnMain: true }],
    ["an archived session", { session: { ...source, archived_at: "2026-12-01T10:00:00Z" } }],
    ["a spawned session", { session: { ...source, type: "spawned" } as SessionPayload }],
  ])("Should offer no switch on %s", (_label, options) => {
    const { result } = renderSwitch(options);

    act(() => result.current.agentSwitch.selectAgent("codex"));

    expect(result.current.agentSwitch.offered).toBe(false);
    expect(result.current.agentSwitch.agents).toEqual([]);
    expect(result.current.agentSwitch.target).toBeNull();
    expect(result.current.submitInterceptor.claims("Implement the spec")).toBe(false);
  });
});
