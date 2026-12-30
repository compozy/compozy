import { describe, expect, it } from "vitest";

import {
  automationJobToDraft,
  automationJobUpdateFromDraft,
  automationTargetMode,
  automationTriggerToDraft,
  automationTriggerUpdateFromDraft,
  createAutomationJobDraft,
  createAutomationTriggerDraft,
  loopTargetWorkspaceId,
  normalizeAutomationRetry,
  retryDraftForStrategy,
  setJobTargetMode,
  setTriggerTargetMode,
} from "../automation-drafts";

const jobFixture = {
  profile_id: "00000000000000000000000000",
  profile_name: "default",
  id: "job_daily_review",
  name: "daily-review",
  agent_name: "reviewer",
  prompt: "Review recent changes.",
  scope: "workspace" as const,
  workspace_id: "ws_alpha",
  source: "dynamic" as const,
  target_kind: "agent",
  enabled: true,
  schedule: { mode: "cron" as const, expr: "0 9 * * *" },
  retry: { strategy: "backoff" as const, max_retries: 4, base_delay: "5s" },
  fire_limit: { max: 8, window: "30m" },
  next_run: "2026-04-12T09:00:00Z",
  created_at: "2026-04-11T09:00:00Z",
  updated_at: "2026-04-11T09:05:00Z",
};

const triggerFixture = {
  profile_id: "00000000000000000000000000",
  profile_name: "default",
  id: "trg_push_review",
  name: "push-review",
  agent_name: "reviewer",
  prompt: "Review push event {{ .Data.branch }}.",
  event: "webhook",
  filter: { "data.branch": "main" },
  scope: "workspace" as const,
  workspace_id: "ws_alpha",
  source: "dynamic" as const,
  target_kind: "agent",
  enabled: false,
  retry: { strategy: "none" as const, max_retries: 3, base_delay: "2s" },
  fire_limit: { max: 12, window: "1h" },
  endpoint_slug: "push-review",
  webhook_id: "wbh_push_review",
  webhook_secret_present: true,
  created_at: "2026-04-11T08:00:00Z",
  updated_at: "2026-04-11T08:10:00Z",
};

describe("automation draft helpers", () => {
  it.each([undefined, "", "act", "check", "report_always"])(
    "Should preserve the effective mode of a saved %s schedule",
    mode => {
      const draft = automationJobToDraft({
        ...jobFixture,
        target_kind: "agent_instance",
        delivery_mode: mode,
      });
      expect(draft.delivery_mode).toBe(mode || "check");
      expect(automationJobUpdateFromDraft(draft).delivery_mode).toBe(mode || "check");
    }
  );

  it("creates a workspace-scoped job draft when an active workspace exists", () => {
    expect(createAutomationJobDraft("ws_alpha")).toEqual({
      name: "",
      agent_name: "",
      prompt: "",
      schedule: { mode: "cron", expr: "0 9 * * *" },
      scope: "workspace",
      target_kind: "agent",
      workspace_id: "ws_alpha",
      enabled: true,
      retry: { strategy: "none", max_retries: 0, base_delay: "" },
      fire_limit: { max: 12, window: "1h" },
      failure_limit: 5,
    });
  });

  it("falls back to a global job draft without an active workspace", () => {
    expect(createAutomationJobDraft()).toMatchObject({
      scope: "global",
      workspace_id: undefined,
    });
  });

  it("maps an existing job back into an editable draft", () => {
    expect(automationJobToDraft(jobFixture)).toEqual({
      name: "daily-review",
      agent_name: "reviewer",
      prompt: "Review recent changes.",
      schedule: { mode: "cron", expr: "0 9 * * *" },
      scope: "workspace",
      target_kind: "agent",
      workspace_id: "ws_alpha",
      enabled: true,
      retry: { strategy: "backoff", max_retries: 4, base_delay: "5s" },
      fire_limit: { max: 8, window: "30m" },
      failure_limit: 0,
    });
  });

  it("keeps the failure limit of an edited job and never gives one to an older job", () => {
    const limited = automationJobToDraft({ ...jobFixture, failure_limit: 3 });

    expect(automationJobUpdateFromDraft(limited)).toMatchObject({ failure_limit: 3 });
    expect(automationJobUpdateFromDraft(automationJobToDraft(jobFixture))).toMatchObject({
      failure_limit: 0,
    });
  });

  it("projects a job draft onto the mutable update contract", () => {
    const update = automationJobUpdateFromDraft(automationJobToDraft(jobFixture));

    expect(update).not.toHaveProperty("scope");
    expect(update).not.toHaveProperty("target_kind");
    expect(update).not.toHaveProperty("agent_name");
    expect(update).not.toHaveProperty("workspace_id");
    expect(update).toMatchObject({
      name: "daily-review",
    });
  });

  it("creates trigger drafts with the expected defaults", () => {
    expect(createAutomationTriggerDraft()).toMatchObject({
      event: "session.stopped",
      filter: {},
      scope: "global",
      target_kind: "agent",
      workspace_id: undefined,
      enabled: true,
      retry: { strategy: "none", max_retries: 0, base_delay: "" },
    });
    expect(createAutomationTriggerDraft("ws_alpha")).toMatchObject({
      scope: "workspace",
      target_kind: "agent",
      workspace_id: "ws_alpha",
      retry: { strategy: "none", max_retries: 0, base_delay: "" },
    });
  });

  it("maps an existing trigger back into an editable draft", () => {
    expect(automationTriggerToDraft(triggerFixture)).toEqual({
      name: "push-review",
      agent_name: "reviewer",
      prompt: "Review push event {{ .Data.branch }}.",
      event: "webhook",
      filter: { "data.branch": "main" },
      scope: "workspace",
      target_kind: "agent",
      workspace_id: "ws_alpha",
      enabled: false,
      retry: { strategy: "none", max_retries: 0, base_delay: "" },
      fire_limit: { max: 12, window: "1h" },
      endpoint_slug: "push-review",
      webhook_id: "wbh_push_review",
    });
  });

  it("projects a trigger draft onto the mutable update contract", () => {
    const update = automationTriggerUpdateFromDraft(automationTriggerToDraft(triggerFixture));

    expect(update).not.toHaveProperty("scope");
    expect(update).not.toHaveProperty("target_kind");
    expect(update).not.toHaveProperty("agent_name");
    expect(update).not.toHaveProperty("workspace_id");
    expect(update).toMatchObject({
      name: "push-review",
    });
  });

  it("normalizes retry payloads for none and backoff strategies", () => {
    expect(normalizeAutomationRetry()).toEqual({
      strategy: "none",
      max_retries: 0,
      base_delay: "",
    });
    expect(
      normalizeAutomationRetry({ strategy: "none", max_retries: 9, base_delay: "7s" })
    ).toEqual({
      strategy: "none",
      max_retries: 0,
      base_delay: "",
    });
    expect(retryDraftForStrategy("backoff")).toEqual({
      strategy: "backoff",
      max_retries: 3,
      base_delay: "2s",
    });
  });
});

describe("automation target mode helpers", () => {
  it("Should derive loop mode from the persisted discriminator before the target payload", () => {
    expect(automationTargetMode({ target_kind: "loop" })).toBe("loop");
    expect(automationTargetMode({ target_kind: "agent" })).toBe("agent");
  });

  it("Should share target-mode switching for trigger and job drafts", () => {
    const trigger = setTriggerTargetMode(createAutomationTriggerDraft("ws_alpha"), "loop");
    expect(trigger.target_kind).toBe("loop");
    expect(trigger.loop_target).toMatchObject({
      workspace_id: "ws_alpha",
      loop_name: "",
    });
    expect(setTriggerTargetMode(trigger, "agent").loop_target).toBeUndefined();

    const job = setJobTargetMode(createAutomationJobDraft("ws_alpha"), "loop");
    expect(job.target_kind).toBe("loop");
    expect(job.loop_target).toMatchObject({
      workspace_id: "ws_alpha",
      loop_name: "",
    });
    expect(setJobTargetMode(job, "agent").loop_target).toBeUndefined();
  });

  it("Should resolve one authoritative Loop workspace from scope and explicit target state", () => {
    const loopDraft = setJobTargetMode(createAutomationJobDraft("ws_alpha"), "loop");
    const workspaceDraft = {
      ...loopDraft,
      loop_target: { ...loopDraft.loop_target!, workspace_id: "ws_stale" },
    };
    expect(loopTargetWorkspaceId(workspaceDraft, "ws_fallback")).toBe("ws_alpha");

    const globalDraft = { ...workspaceDraft, scope: "global" as const, workspace_id: undefined };
    expect(loopTargetWorkspaceId(globalDraft, "ws_fallback")).toBe("ws_stale");
    expect(loopTargetWorkspaceId({ ...globalDraft, loop_target: undefined }, "ws_fallback")).toBe(
      "ws_fallback"
    );
  });
});
