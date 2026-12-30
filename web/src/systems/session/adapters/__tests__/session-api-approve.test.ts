import { QueryClient } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  expectFetchRequest,
  fetchRequest,
  mockEmptyResponse,
  mockJsonResponse,
} from "@/test/fetch-test-utils";

import { answerSessionAsk } from "../../lib/session-ask-answer";
import { primarySessionFixture } from "../../mocks/fixtures";
import { approveSession } from "../session-api";

const WORKSPACE_ID = "ws_alpha";

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn());
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("approveSession", () => {
  it("Sends a remote permission decision to the owner of the session and request", async () => {
    mockEmptyResponse();
    const body = { request_id: "req-123", turn_id: "turn-1", decision: "allow-once" } as const;
    await approveSession(WORKSPACE_ID, "sess-001", body, undefined, "cmp_remote");
    await expectFetchRequest({
      body,
      method: "POST",
      path: "/c/cmp_remote/api/workspaces/ws_alpha/sessions/sess-001/approve",
    });
  });

  it("sends correct POST body with request_id, turn_id, and decision", async () => {
    mockEmptyResponse();

    await approveSession(WORKSPACE_ID, "sess-001", {
      request_id: "req-123",
      turn_id: "turn-1",
      decision: "allow-once",
    });

    await expectFetchRequest({
      body: {
        request_id: "req-123",
        turn_id: "turn-1",
        decision: "allow-once",
      },
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/approve",
    });
  });

  it("sends allow-always decision", async () => {
    mockEmptyResponse();

    await approveSession(WORKSPACE_ID, "sess-001", {
      request_id: "req-123",
      turn_id: "",
      decision: "allow-always",
    });

    const request = await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/approve",
    });

    expect((await request.clone().json()).decision).toBe("allow-always");
  });

  it("sends reject-once decision", async () => {
    mockEmptyResponse();

    await approveSession(WORKSPACE_ID, "sess-001", {
      request_id: "req-123",
      turn_id: "",
      decision: "reject-once",
    });

    const request = await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/approve",
    });

    expect((await request.clone().json()).decision).toBe("reject-once");
  });

  it("sends reject-always decision", async () => {
    mockEmptyResponse();

    await approveSession(WORKSPACE_ID, "sess-001", {
      request_id: "req-123",
      turn_id: "",
      decision: "reject-always",
    });

    const request = await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/approve",
    });

    expect((await request.clone().json()).decision).toBe("reject-always");
  });

  it("throws 404 for unknown session", async () => {
    mockJsonResponse({ error: "Session not found", code: "session_not_found" }, { status: 404 });

    await expect(
      approveSession(WORKSPACE_ID, "unknown", {
        request_id: "req-1",
        turn_id: "",
        decision: "allow-once",
      })
    ).rejects.toThrow("Session not found: unknown");
  });

  it("throws generic error for other failures", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(new Response(null, { status: 500 }));

    await expect(
      approveSession(WORKSPACE_ID, "sess-001", {
        request_id: "req-1",
        turn_id: "",
        decision: "allow-once",
      })
    ).rejects.toThrow("Failed to approve permission: 500");
  });

  it("passes abort signal to fetch", async () => {
    mockEmptyResponse();

    const controller = new AbortController();
    await approveSession(
      WORKSPACE_ID,
      "sess-001",
      {
        request_id: "req-1",
        turn_id: "",
        decision: "allow-once",
      },
      controller.signal
    );

    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/sess-001/approve",
      signal: controller.signal,
    });
  });

  it("encodes session id in URL", async () => {
    mockEmptyResponse();

    await approveSession(WORKSPACE_ID, "id with spaces", {
      request_id: "req-1",
      turn_id: "",
      decision: "allow-once",
    });

    await expectFetchRequest({
      method: "POST",
      path: "/api/workspaces/ws_alpha/sessions/id%20with%20spaces/approve",
    });
  });
});

// Invariant (UT-019, safety invariant 13): a decision from the map goes to the computer of its
// session, never to the computer of the window.
describe("answerSessionAsk for an approval", () => {
  const session = {
    ...primarySessionFixture,
    id: "sess-001",
    workspace_id: WORKSPACE_ID,
    pending_interactions: [
      {
        interaction_id: "int-1",
        session_id: "sess-001",
        kind: "permission",
        provider_request_id: "req-123",
        turn_id: "turn-1",
        title: "Bash",
        action: { command: "make fmt" },
        action_complete: true,
        decisions: ["allow-once", "reject-once"],
        status: "pending",
        created_at: "2026-11-18T22:00:00Z",
      },
    ],
  };

  function mockResponses(...responses: { status?: number; body: unknown }[]) {
    for (const { status = 200, body } of responses) {
      vi.mocked(globalThis.fetch).mockResolvedValueOnce(
        new Response(JSON.stringify(body), {
          status,
          headers: { "Content-Type": "application/json" },
        })
      );
    }
  }

  const decide = () =>
    answerSessionAsk(new QueryClient(), {
      computerId: "cmp_remote",
      sessionId: "sess-001",
      interactionId: "int-1",
      choiceId: "allow-once",
    });

  it("Should send the request and turn of the ask to the computer of the session", async () => {
    mockResponses(
      { body: { session } },
      { body: { outcome: "applied", decision: "allow-once", request_id: "req-123" } }
    );

    await expect(decide()).resolves.toEqual({ outcome: "answered" });

    expect(new URL(fetchRequest(0).url).pathname).toBe("/c/cmp_remote/api/sessions/sess-001");
    await expectFetchRequest({
      body: { request_id: "req-123", turn_id: "turn-1", decision: "allow-once" },
      callIndex: 1,
      method: "POST",
      path: "/c/cmp_remote/api/workspaces/ws_alpha/sessions/sess-001/approve",
    });
    expect(globalThis.fetch).toHaveBeenCalledTimes(2);
  });

  it("Should report the decision of the client that answered first", async () => {
    mockResponses(
      { body: { session } },
      {
        body: {
          outcome: "already-resolved",
          decision: "allow-once",
          request_id: "req-123",
          resolved_decision: "reject-once",
          resolved_by: "device:phone",
        },
      }
    );

    await expect(decide()).resolves.toEqual({
      outcome: "answered_elsewhere",
      answer: "reject-once",
    });
  });

  it("Should fail as closed when the approval expired before the decision", async () => {
    mockResponses(
      { body: { session } },
      { status: 409, body: { error: "permission request expired" } },
      { body: { status: "timed_out", kind: "permission", request_id: "req-123" } }
    );

    await expect(decide()).resolves.toMatchObject({ outcome: "failed", reason: "closed" });
    await expectFetchRequest({
      callIndex: 2,
      path: "/c/cmp_remote/api/workspaces/ws_alpha/sessions/sess-001/interactions/int-1",
    });
  });

  it("Should not allow an action that the computer does not report as complete", async () => {
    const [ask] = session.pending_interactions;
    const older = { ...ask, action_complete: undefined };
    mockResponses({ body: { session: { ...session, pending_interactions: [older] } } });

    await expect(decide()).resolves.toMatchObject({ outcome: "failed", reason: "needs_session" });
    expect(globalThis.fetch).toHaveBeenCalledTimes(1);
  });

  it("Should fail as not sent when the queue of the session is full", async () => {
    mockResponses(
      { body: { session } },
      { body: { outcome: "queue-full", decision: "allow-once", request_id: "req-123" } }
    );

    await expect(decide()).resolves.toMatchObject({ outcome: "failed", reason: "not_sent" });
  });
});
