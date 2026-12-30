import { describe, expect, it } from "vitest";

import type { AgentInstancePayload } from "@/systems/agent";

import {
  buildAutomationFormRequest,
  createAutomationFormDraft,
  setAutomationFormDoes,
  setAutomationFormStart,
} from "../automation-form-draft";
import { alwaysOnTargetModel } from "../automation-always-on-target";
import { webhookUrl } from "../trigger-preview";

function instance(overrides: Partial<AgentInstancePayload>): AgentInstancePayload {
  return {
    id: "ain_1",
    agent_name: "triage",
    label: "Triage Lead",
    provider: "claude",
    resolved_appearance: {} as AgentInstancePayload["resolved_appearance"],
    profile_id: "p1",
    profile_name: "default",
    workspace_id: "ws_alpha",
    scope: "alpha",
    state: "active",
    activity: "idle",
    now: "",
    needs_attention: false,
    pause_reason: "" as AgentInstancePayload["pause_reason"],
    main_session_id: "sess_1",
    checks_enabled: true,
    last_wake_at: "",
    next_wake_at: "",
    quiet_streak: 0,
    failure_streak: 0,
    fatigue_limit: 3,
    created_at: "",
    updated_at: "",
    ...overrides,
  };
}

const GLOBAL = instance({ id: "ain_2", workspace_id: "", scope: "@user" });

// UT-061: the trigger editor's always-on target and its missing-instance error.
describe("alwaysOnTargetModel", () => {
  it("resolves the instance in the trigger's own scope", () => {
    const model = alwaysOnTargetModel({
      instances: [instance({}), GLOBAL],
      agent: "triage",
      workspaceId: "ws_alpha",
    });
    expect(model.agents).toEqual([{ name: "triage", label: "Triage Lead" }]);
    expect(model.scopes.map(scope => scope.label)).toEqual(["Global", "alpha"]);
    expect(model.selectedScope).toBe("ws_alpha");
    expect(model.status).toEqual({ kind: "ready", label: "Triage Lead" });
  });

  it("tells agents that share a display name apart by their name", () => {
    const model = alwaysOnTargetModel({
      instances: [instance({}), instance({ id: "ain_3", agent_name: "triage-web" })],
      agent: "",
      workspaceId: "ws_alpha",
    });
    expect(model.agents.map(option => option.label)).toEqual([
      "Triage Lead (triage)",
      "Triage Lead (triage-web)",
    ]);
  });

  it("reports a missing instance when the agent does not run in that scope", () => {
    const model = alwaysOnTargetModel({
      instances: [GLOBAL],
      agent: "triage",
      workspaceId: "ws_alpha",
    });
    expect(model.selectedScope).toBeNull();
    expect(model.status).toEqual({ kind: "missing", agent: "triage", scope: "this project" });
  });

  it("says when events wait for a resume or no check will read them", () => {
    const paused = alwaysOnTargetModel({
      instances: [instance({ state: "paused" })],
      agent: "triage",
      workspaceId: "ws_alpha",
    });
    expect(paused.status.kind).toBe("paused");
    const unchecked = alwaysOnTargetModel({
      instances: [instance({ checks_enabled: false })],
      agent: "triage",
      workspaceId: "ws_alpha",
    });
    expect(unchecked.status.kind).toBe("no-checks");
  });
});

describe("always-on trigger request", () => {
  it("Should reserve Act for scheduled work on an always-on target", () => {
    const schedule = setAutomationFormDoes(
      {
        ...createAutomationFormDraft("ws_alpha"),
        agent_name: "triage",
        prompt: "Send the report.",
      },
      "always-on",
      "ws_alpha"
    );
    const job = buildAutomationFormRequest(schedule);
    expect(job.create).toMatchObject({ delivery_mode: "act", target_kind: "agent_instance" });
    expect(job.update).toMatchObject({ delivery_mode: "act" });
    for (const start of ["event", "webhook"] as const) {
      const trigger = setAutomationFormStart(schedule, start);
      expect(trigger.delivery_mode).toBeUndefined();
      const request = buildAutomationFormRequest(trigger);
      expect(request.create).not.toHaveProperty("delivery_mode");
      expect(request.update).not.toHaveProperty("delivery_mode");
    }
    for (const target of ["agent", "loop"] as const) {
      const request = buildAutomationFormRequest(
        setAutomationFormDoes(schedule, target, "ws_alpha")
      );
      expect(request.create).not.toHaveProperty("delivery_mode");
      expect(request.update).not.toHaveProperty("delivery_mode");
    }
  });
  it("saves an event trigger with the agent_instance target and its scope", () => {
    const draft = setAutomationFormDoes(
      { ...createAutomationFormDraft("ws_alpha", { start: "event" }), agent_name: "triage" },
      "always-on",
      "ws_alpha"
    );
    const request = buildAutomationFormRequest({ ...draft, prompt: "Which deploy failed?" });
    expect(request.entity).toBe("trigger");
    expect(request.create).toMatchObject({
      target_kind: "agent_instance",
      target_instance_scope: "",
      agent_name: "triage",
    });
  });

  it("keeps a link's project when it tells an always-on agent there", () => {
    const draft = setAutomationFormDoes(
      {
        ...createAutomationFormDraft("ws_alpha", { start: "webhook" }),
        agent_name: "triage",
        endpoint_slug: "deploy-failed",
        webhook_id: "wbh_1",
      },
      "always-on",
      "ws_alpha"
    );
    const request = buildAutomationFormRequest({ ...draft, prompt: "Which deploy failed?" });
    expect(request.create).toMatchObject({
      event: "webhook",
      scope: "workspace",
      workspace_id: "ws_alpha",
      target_kind: "agent_instance",
    });
    expect(webhookUrl(request.create as Parameters<typeof webhookUrl>[0])).toBe(
      "/api/webhooks/workspaces/ws_alpha/deploy-failed--wbh_1"
    );
    // Any other link still lives in User.
    const plain = buildAutomationFormRequest(
      setAutomationFormDoes({ ...draft, prompt: "Summarize." }, "agent", "ws_alpha")
    );
    expect(plain.create).toMatchObject({ scope: "global" });
    expect(plain.create).not.toHaveProperty("workspace_id", "ws_alpha");
  });

  it("IT-008 preserves always-on target, timezone, responsibility fields and required reads across Trigger <-> Schedule switches", () => {
    const initial = setAutomationFormDoes(
      {
        ...createAutomationFormDraft("ws_alpha", { start: "schedule" }),
        name: "ana-reply-watch",
        agent_name: "triage",
        target_instance_scope: "ws_alpha",
        prompt: "Check whether Ana replied to the Q3 contract thread.",
        schedule: { mode: "every", interval: "30m", timezone: "America/Sao_Paulo" },
        delivery_mode: "report_always",
        expires_at: "2026-10-15T18:00:00Z",
        respect_quiet_window: false,
        required_reads: [
          {
            id: "ana-thread",
            tool: "mcp__gmail__get_thread",
            expected_args: { threadId: "18f2a9c" },
            require_complete: true,
          },
        ],
      },
      "always-on",
      "ws_alpha"
    );

    const asEvent = setAutomationFormStart(initial, "event");
    expect(asEvent.target_kind).toBe("agent_instance");
    expect(asEvent.workspace_id).toBe("ws_alpha");
    expect(asEvent.target_instance_scope).toBe("ws_alpha");
    expect(asEvent.schedule.timezone).toBe("America/Sao_Paulo");
    expect(asEvent.delivery_mode).toBe("report_always");
    expect(asEvent.expires_at).toBe("2026-10-15T18:00:00Z");
    expect(asEvent.respect_quiet_window).toBe(false);
    expect(asEvent.required_reads).toEqual(initial.required_reads);

    const backToSchedule = setAutomationFormStart(asEvent, "schedule");
    expect(backToSchedule.target_kind).toBe("agent_instance");
    expect(backToSchedule.workspace_id).toBe("ws_alpha");
    expect(backToSchedule.target_instance_scope).toBe("ws_alpha");
    expect(backToSchedule.schedule.timezone).toBe("America/Sao_Paulo");
    expect(backToSchedule.delivery_mode).toBe("report_always");
    expect(backToSchedule.expires_at).toBe("2026-10-15T18:00:00Z");
    expect(backToSchedule.respect_quiet_window).toBe(false);
    expect(backToSchedule.required_reads).toEqual(initial.required_reads);

    const request = buildAutomationFormRequest(backToSchedule);
    expect(request.entity).toBe("job");
    expect(request.create).toMatchObject({
      target_kind: "agent_instance",
      target_instance_scope: "ws_alpha",
      agent_name: "triage",
      schedule: { mode: "every", interval: "30m", timezone: "America/Sao_Paulo" },
      delivery_mode: "report_always",
      expires_at: "2026-10-15T18:00:00Z",
      respect_quiet_window: false,
      required_reads: [
        {
          id: "ana-thread",
          tool: "mcp__gmail__get_thread",
          expected_args: { threadId: "18f2a9c" },
          require_complete: true,
        },
      ],
    });
  });
});
