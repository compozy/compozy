// Suite: @agent command composer interceptor
// Invariant: a claimed `@agent:"command"` submission invokes the daemon that owns the session, so
// an online remote session's command never reaches the local daemon, while local sessions keep the
// unprefixed path. An uncertain attempt keeps its admission identity, even when another command
// succeeds meanwhile, and a text-only command refuses an attached file instead of leaving it staged.
// Owning layer: session composer interceptor hook over the real command adapter.
// Boundary IN: the interceptor hook, ComputerScopeContext and a stubbed fetch.
// Boundary OUT: composer trigger/render, toast presentation and daemon semantics.
import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { toast } from "@compozy/ui";
import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { expectFetchRequest, mockJsonResponse } from "@/test/fetch-test-utils";

import { useAgentCommandInterceptor } from "../use-agent-command-interceptor";

vi.mock("@compozy/ui", async importOriginal => ({
  ...(await importOriginal<typeof import("@compozy/ui")>()),
  toast: { error: vi.fn(), success: vi.fn() },
}));

const WORKSPACE_ID = "ws_alpha";
const SESSION_ID = "sess-001";
const AGENT_NAME = "opencode";

const receipt = {
  session_id: SESSION_ID,
  turn_id: "turn-9",
  kind: "agent_command",
  resolved_command: "deploy",
  advertised: true,
  status: "accepted",
};

function acceptedResponse(): Response {
  return new Response(JSON.stringify(receipt), {
    status: 202,
    headers: { "Content-Type": "application/json" },
  });
}

function wrapperFor(ambientComputerId: ComputerId) {
  return ({ children }: { children: ReactNode }) => (
    <ComputerScopeContext value={ambientComputerId}>{children}</ComputerScopeContext>
  );
}

function renderInterceptor(computerId?: ComputerId) {
  return renderHook(
    () =>
      useAgentCommandInterceptor({
        workspaceId: WORKSPACE_ID,
        sessionId: SESSION_ID,
        agentName: AGENT_NAME,
        computerId,
      }),
    { wrapper: wrapperFor(LOCAL_COMPUTER_ID) }
  );
}

async function submitCommand({
  computerId,
  ambientComputerId = LOCAL_COMPUTER_ID,
}: {
  computerId?: ComputerId;
  ambientComputerId?: ComputerId;
}) {
  const { result } = renderHook(
    () =>
      useAgentCommandInterceptor({
        workspaceId: WORKSPACE_ID,
        sessionId: SESSION_ID,
        agentName: AGENT_NAME,
        computerId,
      }),
    { wrapper: wrapperFor(ambientComputerId) }
  );

  await act(async () => {
    await result.current.submit({
      text: '@opencode:"deploy keep decisions"',
      attachmentCount: 0,
      attachments: [],
      attachmentBlocker: null,
    });
  });
}

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn());
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("useAgentCommandInterceptor", () => {
  it("Should invoke the command on the daemon of the session's remote computer", async () => {
    mockJsonResponse(receipt, { status: 202 });

    await submitCommand({ computerId: "cmp_remote" });

    await expectFetchRequest({
      body: {
        args: "keep decisions",
        message_id: expect.any(String),
        idempotency_key: expect.any(String),
      },
      method: "POST",
      path: "/c/cmp_remote/api/workspaces/ws_alpha/sessions/sess-001/commands/deploy/invoke",
    });
    expect(toast.success).toHaveBeenCalledWith("Command accepted.");
  });

  it("Should keep the unprefixed local path for a session with no computer stamp", async () => {
    mockJsonResponse({ ...receipt, advertised: false }, { status: 202 });

    await submitCommand({});

    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/commands/deploy/invoke",
    });
    expect(toast.success).toHaveBeenCalledWith("Sent (not advertised).");
  });

  it("Should fall back to the ambient computer scope for an unstamped remote window", async () => {
    mockJsonResponse(receipt, { status: 202 });

    await submitCommand({ ambientComputerId: "cmp_ambient" });

    await expectFetchRequest({
      method: "POST",
      path: "/c/cmp_ambient/api/workspaces/ws_alpha/sessions/sess-001/commands/deploy/invoke",
    });
  });

  it("Should refuse a command submission that carries attachments", async () => {
    const { result } = renderInterceptor();

    let claimed: unknown;
    await act(async () => {
      claimed = await result.current.submit({
        text: '@opencode:"deploy keep decisions"',
        attachmentCount: 1,
        attachments: [],
        attachmentBlocker: null,
      });
    });

    expect(claimed).toBe(false);
    expect(globalThis.fetch).not.toHaveBeenCalled();
    expect(toast.error).toHaveBeenCalledWith(
      "Agent commands can't include files. Send the command alone."
    );
  });

  it("Should keep the admission identity of an uncertain attempt across a retry", async () => {
    vi.mocked(globalThis.fetch)
      .mockRejectedValueOnce(new Error("network down"))
      .mockResolvedValueOnce(
        new Response(JSON.stringify(receipt), {
          status: 202,
          headers: { "Content-Type": "application/json" },
        })
      );
    const { result } = renderInterceptor();

    await act(async () => {
      await result.current.submit({
        text: '@opencode:"deploy keep decisions"',
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });
    await act(async () => {
      await result.current.submit({
        text: '@opencode:"deploy keep decisions"',
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });

    const first = await expectFetchRequest({
      callIndex: 0,
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/commands/deploy/invoke",
    });
    const second = await expectFetchRequest({
      callIndex: 1,
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/commands/deploy/invoke",
    });
    const firstBody = (await first.clone().json()) as {
      message_id: string;
      idempotency_key: string;
    };
    const secondBody = (await second.clone().json()) as {
      message_id: string;
      idempotency_key: string;
    };
    expect(secondBody.message_id).toBe(firstBody.message_id);
    expect(secondBody.idempotency_key).toBe(firstBody.idempotency_key);
  });

  it("Should keep an uncertain command's identity when another command succeeds meanwhile", async () => {
    vi.mocked(globalThis.fetch)
      .mockRejectedValueOnce(new Error("network down"))
      .mockResolvedValueOnce(acceptedResponse())
      .mockResolvedValueOnce(acceptedResponse());
    const { result } = renderInterceptor();
    const send = async (text: string) => {
      await act(async () => {
        await result.current.submit({
          text,
          attachmentCount: 0,
          attachments: [],
          attachmentBlocker: null,
        });
      });
    };

    await send('@opencode:"deploy other decisions"');
    await send('@opencode:"deploy keep decisions"');
    await send('@opencode:"deploy other decisions"');

    const bodies = await Promise.all(
      [0, 1, 2].map(async callIndex => {
        const request = await expectFetchRequest({
          callIndex,
          method: "POST",
          path: "/api/workspaces/ws_alpha/sessions/sess-001/commands/deploy/invoke",
        });
        return (await request.clone().json()) as { message_id: string; idempotency_key: string };
      })
    );
    expect(bodies[2]).toEqual(bodies[0]);
    expect(bodies[1]?.idempotency_key).not.toBe(bodies[0]?.idempotency_key);
  });

  it("Should take a new admission identity for a different command", async () => {
    vi.mocked(globalThis.fetch)
      .mockRejectedValueOnce(new Error("network down"))
      .mockResolvedValueOnce(
        new Response(JSON.stringify(receipt), {
          status: 202,
          headers: { "Content-Type": "application/json" },
        })
      );
    const { result } = renderInterceptor();

    await act(async () => {
      await result.current.submit({
        text: '@opencode:"deploy keep decisions"',
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });
    await act(async () => {
      await result.current.submit({
        text: '@opencode:"deploy other decisions"',
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });

    const first = await expectFetchRequest({
      callIndex: 0,
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/commands/deploy/invoke",
    });
    const second = await expectFetchRequest({
      callIndex: 1,
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/commands/deploy/invoke",
    });
    const firstBody = (await first.clone().json()) as { idempotency_key: string };
    const secondBody = (await second.clone().json()) as { idempotency_key: string };
    expect(secondBody.idempotency_key).not.toBe(firstBody.idempotency_key);
  });
});
