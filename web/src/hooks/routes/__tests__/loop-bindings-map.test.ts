import { describe, expect, it } from "vitest";

import type { AutomationJob, AutomationTrigger } from "@/systems/automation";

import { buildLoopBindingIndex, jobToBindingRow, triggerToBindingRow } from "../loop-bindings-map";

const WS = "ws_default";
const NOW = Date.parse("2026-07-05T07:00:00Z");

function job(overrides: Partial<AutomationJob>): AutomationJob {
  return {
    id: "job_1",
    name: "nightly",
    agent_name: "",
    prompt: "",
    scope: "workspace",
    source: "dynamic",
    target_kind: "loop",
    enabled: true,
    schedule: { mode: "cron", expr: "0 3 * * *" },
    next_run: "2026-07-05T21:00:00Z",
    retry: { strategy: "none", max_retries: 0, base_delay: "" },
    fire_limit: { max: 12, window: "1h" },
    created_at: "2026-07-05T00:00:00Z",
    updated_at: "2026-07-05T00:00:00Z",
    loop_target: { loop_name: "implement-tasks", workspace_id: WS },
    ...overrides,
  } as AutomationJob;
}

function trigger(overrides: Partial<AutomationTrigger>): AutomationTrigger {
  return {
    id: "trg_1",
    name: "on-push",
    agent_name: "",
    prompt: "",
    event: "hook.review.completed",
    scope: "workspace",
    source: "dynamic",
    target_kind: "loop",
    enabled: true,
    retry: { strategy: "none", max_retries: 0, base_delay: "" },
    fire_limit: { max: 12, window: "1h" },
    webhook_secret_present: false,
    created_at: "2026-07-05T00:00:00Z",
    updated_at: "2026-07-05T00:00:00Z",
    loop_target: { loop_name: "implement-tasks", workspace_id: WS },
    ...overrides,
  } as AutomationTrigger;
}

describe("loop-bindings-map", () => {
  it("Should map a loop-target job to a schedule binding with a cron + next-fire meta line", () => {
    const row = jobToBindingRow(job({}), WS, NOW);
    expect(row).toMatchObject({ id: "job_1", name: "nightly", kind: "schedule", enabled: true });
    expect(row?.meta).toContain("Every day at 03:00 UTC");
    expect(row?.meta).toMatch(/next in 14h$/i);
  });

  it("Should ignore agent-target jobs and cross-workspace loop targets", () => {
    expect(jobToBindingRow(job({ loop_target: null }), WS, NOW)).toBeNull();
    expect(
      jobToBindingRow(job({ loop_target: { loop_name: "x", workspace_id: "other" } }), WS, NOW)
    ).toBeNull();
  });

  it("Should derive the trigger binding kind (webhook vs trigger) from the trigger itself", () => {
    expect(triggerToBindingRow(trigger({}), WS)?.kind).toBe("trigger");
    const webhook = triggerToBindingRow(
      trigger({ webhook_id: "wbh_1", endpoint_slug: "push" }),
      WS
    );
    expect(webhook?.kind).toBe("webhook");
    expect(webhook?.meta).toBe("endpoint push");
  });

  it("Should localize missing metadata and preserve binding kinds and event identifiers", () => {
    const event = trigger({ event: "" });
    const webhook = trigger({ webhook_id: "wbh_1", endpoint_slug: "" });
    expect(triggerToBindingRow(event, WS, "en")).toMatchObject({ kind: "trigger", meta: "event" });
    expect(triggerToBindingRow(event, WS, "pt-BR")).toMatchObject({
      kind: "trigger",
      meta: "evento",
    });
    expect(triggerToBindingRow(webhook, WS, "pt-BR")).toMatchObject({
      kind: "webhook",
      meta: "webhook",
    });
    expect(triggerToBindingRow(trigger({}), WS, "pt-BR")?.meta).toBe("hook.review.completed");
  });

  it("Should index loops by name with distinct sorted kinds and per-loop rows", () => {
    const index = buildLoopBindingIndex(
      [trigger({ webhook_id: "wbh_1", endpoint_slug: "push" })],
      [job({}), job({ id: "job_2", name: "morning" })],
      WS,
      NOW
    );
    const entry = index.get("implement-tasks");
    expect(entry?.kinds).toEqual(["schedule", "webhook"]);
    expect(entry?.rows).toHaveLength(3);
    // A different-workspace loop target must never leak into the index.
    const isolated = buildLoopBindingIndex(
      [],
      [job({ loop_target: { loop_name: "implement-tasks", workspace_id: "other" } })],
      WS,
      NOW
    );
    expect(isolated.size).toBe(0);
  });
});
