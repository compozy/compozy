import type { ToolSummariesResponse } from "@compozy/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { expectFetchRequest, mockJsonResponse } from "@/test/fetch-test-utils";

import { AgentDigestConflictError, isAgentDigestConflict } from "../agent-api";
import {
  AgentHeartbeatScriptApprovalError,
  approveAgentHeartbeatScript,
  approveAgentHeartbeatAuthority,
  deleteAgentHeartbeat,
  fetchAgentHeartbeat,
  fetchAgentHeartbeatHistory,
  fetchAgentHeartbeatStatus,
  fetchAgentTools,
  putAgentHeartbeat,
  rollbackAgentHeartbeat,
  validateAgentHeartbeat,
  wakeAgentHeartbeat,
} from "../agent-heartbeat-api";

const heartbeatPayload = {
  active: true,
  present: true,
  enabled: true,
  valid: true,
  validation_status: "valid" as const,
  digest: "b".repeat(64),
  schema_version: 1,
  frontmatter: { enabled: true, version: 1, context: {}, preferences: {} },
  limits: { max_body_bytes: 65536 },
  preferences: { min_interval: "30m", context: {} },
  prompt: {
    active: true,
    context: {},
    max_body_bytes: 65536,
    max_bytes: 65536,
    preferences: { context: {}, min_interval: "30m" },
    truncated: false,
  },
  config_provenance: {
    digest: "b".repeat(64),
    subset: {
      active_session_only: false,
      allow_active_hours_preferences: true,
      context_projection_bytes: 0,
      default_interval: "30m",
      enabled: true,
      max_body_bytes: 65536,
      max_wakes_per_cycle: 1,
      min_interval: "5m",
      session_health_hook_min_interval: "1m",
      session_health_stale_after: "10m",
      wake_cooldown: "1m",
      wake_event_retention: "24h",
    },
  },
};

const revision = {
  id: "hb-r1",
  operation: "write" as const,
  actor: { kind: "user" as const },
  agent_name: "coder",
  created_at: "2026-01-01T00:00:00Z",
  source_path: "coder/HEARTBEAT.md",
};

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn());
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("agent-heartbeat-api", () => {
  it("maps tool summaries without full schemas or policy details", async () => {
    const summary = {
      count: 1,
      total: 1,
      has_more: false,
      tools: [
        {
          descriptor: {
            tool_id: "mcp__mail__send",
            display_title: "Send mail",
            access: "write",
            check_in_writable: true,
            source: { kind: "mcp", owner: "mail" },
            backend: { kind: "mcp", mcp_server: "mail" },
          },
          decision: { callable: true },
          availability: {
            authorized: true,
            available: true,
            conflicted: false,
            enabled: true,
            executable: true,
            registered: true,
          },
        },
      ],
    } satisfies ToolSummariesResponse;
    mockJsonResponse(summary, {
      headers: { "Content-Type": "application/vnd.compozy.tool-summary+json" },
    });
    await expect(fetchAgentTools("coder", "ws_alpha", undefined, "design")).resolves.toEqual([
      {
        tool_id: "mcp__mail__send",
        title: "Send mail",
        access: "write",
        check_in_writable: true,
        backend: "mcp",
        server: "mail",
      },
    ]);
    await expectFetchRequest({
      path: "/api/tools?view=summary&agent_name=coder&workspace_id=ws_alpha&profile=design",
    });
  });

  it.each([undefined, "open-design"])(
    "Should fetch heartbeat with workspace_id and profile %s",
    async profile => {
      mockJsonResponse(heartbeatPayload);

      const result = await fetchAgentHeartbeat("coder", "ws_alpha", undefined, profile);

      expect(result).toEqual(heartbeatPayload);
      await expectFetchRequest({
        path: `/api/agents/coder/heartbeat?workspace_id=ws_alpha${profile ? `&profile=${profile}` : ""}`,
      });
    }
  );

  it.each([undefined, "open-design"])(
    "Should put heartbeat and type 409 as digest conflict for profile %s",
    async profile => {
      mockJsonResponse({ heartbeat: heartbeatPayload, revision });

      await putAgentHeartbeat(
        "coder",
        {
          body: "---\nenabled: true\n---\n",
          expected_digest: "b".repeat(64),
        },
        undefined,
        profile
      );

      await expectFetchRequest({
        path: `/api/agents/coder/heartbeat${profile ? `?profile=${profile}` : ""}`,
        method: "PUT",
        body: { body: "---\nenabled: true\n---\n", expected_digest: "b".repeat(64) },
      });

      vi.mocked(globalThis.fetch).mockResolvedValue(
        new Response(JSON.stringify({ error: "heartbeat digest conflict" }), {
          status: 409,
          headers: { "Content-Type": "application/json" },
        })
      );

      await expect(
        putAgentHeartbeat("coder", { body: "x", expected_digest: "stale" })
      ).rejects.toSatisfy(
        (error: unknown) =>
          error instanceof AgentDigestConflictError && isAgentDigestConflict(error)
      );
    }
  );

  it.each([undefined, "open-design"])(
    "Should delete, validate, history, rollback, status, and wake for profile %s",
    async profile => {
      mockJsonResponse({
        heartbeat: { ...heartbeatPayload, active: false, enabled: false },
        revision: { ...revision, operation: "delete" as const },
      });
      await deleteAgentHeartbeat("coder", { expected_digest: "b".repeat(64) }, undefined, profile);
      await expectFetchRequest({
        path: `/api/agents/coder/heartbeat${profile ? `?profile=${profile}` : ""}`,
        method: "DELETE",
        body: { expected_digest: "b".repeat(64) },
      });

      mockJsonResponse(heartbeatPayload);
      await validateAgentHeartbeat(
        "coder",
        { body: "---\nenabled: true\n---\n" },
        undefined,
        profile
      );
      await expectFetchRequest({
        path: `/api/agents/coder/heartbeat/validate${profile ? `?profile=${profile}` : ""}`,
        method: "POST",
        callIndex: 1,
        body: { body: "---\nenabled: true\n---\n" },
      });

      mockJsonResponse({ revisions: [] });
      await fetchAgentHeartbeatHistory("coder", "ws_alpha", undefined, profile);
      await expectFetchRequest({
        path: `/api/agents/coder/heartbeat/history?workspace_id=ws_alpha${profile ? `&profile=${profile}` : ""}`,
        callIndex: 2,
      });

      mockJsonResponse({
        heartbeat: heartbeatPayload,
        revision: { ...revision, operation: "rollback" as const },
      });
      await rollbackAgentHeartbeat(
        "coder",
        {
          revision_id: "hb-r1",
          expected_digest: "b".repeat(64),
        },
        undefined,
        profile
      );
      await expectFetchRequest({
        path: `/api/agents/coder/heartbeat/rollback${profile ? `?profile=${profile}` : ""}`,
        method: "POST",
        callIndex: 3,
        body: { revision_id: "hb-r1", expected_digest: "b".repeat(64) },
      });

      mockJsonResponse({
        agent_name: "coder",
        active: true,
        present: true,
        enabled: true,
        valid: true,
        validation_status: "valid",
        preferences: { min_interval: "30m", context: {} },
      });
      await fetchAgentHeartbeatStatus("coder", { workspaceId: "ws_alpha", profile });
      await expectFetchRequest({
        path: `/api/agents/coder/heartbeat/status?${profile ? `profile=${profile}&` : ""}workspace_id=ws_alpha`,
        callIndex: 4,
      });

      mockJsonResponse({
        decision: { result: "sent", reason: "wake_sent", wake_event_id: "wake-1" },
      });
      await wakeAgentHeartbeat(
        "coder",
        { session_id: "sess-1", source: "manual" },
        undefined,
        profile
      );
      await expectFetchRequest({
        path: `/api/agents/coder/heartbeat/wake${profile ? `?profile=${profile}` : ""}`,
        method: "POST",
        callIndex: 5,
        body: { session_id: "sess-1", source: "manual" },
      });
    }
  );

  it("Should approve check-in authority on a 204 response", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(new Response(null, { status: 204 }));
    const sha256 = `sha256:${"7f".repeat(32)}`;
    await expect(
      approveAgentHeartbeatAuthority("coder", sha256, "ws_alpha", "work")
    ).resolves.toBeUndefined();
    await expectFetchRequest({
      path: "/api/agents/coder/heartbeat/authority/approve?workspace_id=ws_alpha&profile=work",
      method: "POST",
      body: { sha256 },
    });
  });

  it("Should approve the script hash it was given and keep the daemon's refusal code", async () => {
    const sha256 = `sha256:${"7f".repeat(32)}`;
    mockJsonResponse({ script: "failed-deploys", sha256, approved_at: "2026-11-03T12:00:00Z" });

    const approval = await approveAgentHeartbeatScript(
      "issue-watch",
      "failed-deploys",
      sha256,
      "ws_alpha",
      undefined,
      "open-design"
    );

    expect(approval.sha256).toBe(sha256);
    await expectFetchRequest({
      path: "/api/agents/issue-watch/heartbeat/scripts/failed-deploys/approve?workspace_id=ws_alpha&profile=open-design",
      method: "POST",
      body: { sha256 },
    });

    vi.mocked(globalThis.fetch).mockResolvedValue(
      new Response(
        JSON.stringify({ error: "script contents changed", code: "source_script_changed" }),
        { status: 409, headers: { "Content-Type": "application/json" } }
      )
    );
    const refused = await approveAgentHeartbeatScript(
      "issue-watch",
      "failed-deploys",
      sha256
    ).catch((error: unknown) => error);
    expect(refused).toBeInstanceOf(AgentHeartbeatScriptApprovalError);
    expect(refused).toMatchObject({ status: 409, code: "source_script_changed" });
  });

  it("Should throw generic errors for non-conflict failures", async () => {
    vi.mocked(globalThis.fetch).mockResolvedValue(new Response(null, { status: 500 }));
    await expect(fetchAgentHeartbeat("coder")).rejects.toThrow(/Failed to fetch heartbeat/);

    vi.mocked(globalThis.fetch).mockResolvedValue(new Response(null, { status: 500 }));
    await expect(
      putAgentHeartbeat("coder", { body: "x", expected_digest: "b".repeat(64) })
    ).rejects.toThrow(/Failed to update heartbeat/);

    vi.mocked(globalThis.fetch).mockResolvedValue(
      new Response(JSON.stringify({ error: "heartbeat digest conflict" }), {
        status: 409,
        headers: { "Content-Type": "application/json" },
      })
    );
    await expect(
      deleteAgentHeartbeat("coder", { expected_digest: "stale" })
    ).rejects.toBeInstanceOf(AgentDigestConflictError);

    vi.mocked(globalThis.fetch).mockResolvedValue(new Response(null, { status: 500 }));
    await expect(fetchAgentHeartbeatHistory("coder")).rejects.toThrow(
      /Failed to fetch heartbeat history/
    );

    vi.mocked(globalThis.fetch).mockResolvedValue(
      new Response(JSON.stringify({ error: "heartbeat digest conflict" }), {
        status: 409,
        headers: { "Content-Type": "application/json" },
      })
    );
    await expect(
      rollbackAgentHeartbeat("coder", { expected_digest: "stale" })
    ).rejects.toBeInstanceOf(AgentDigestConflictError);

    vi.mocked(globalThis.fetch).mockResolvedValue(new Response(null, { status: 500 }));
    await expect(fetchAgentHeartbeatStatus("coder")).rejects.toThrow(
      /Failed to fetch heartbeat status/
    );

    vi.mocked(globalThis.fetch).mockResolvedValue(new Response(null, { status: 500 }));
    await expect(
      wakeAgentHeartbeat("coder", { session_id: "sess-1", source: "manual" })
    ).rejects.toThrow(/Failed to wake heartbeat/);
  });
});
