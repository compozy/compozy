// Suite: Automation request normalization
// Invariant: Loop-target requests carry the one workspace authorized by their Automation scope.
// Boundary IN: controlled Automation drafts and request projection.
// Boundary OUT: transport and daemon validation, owned by API suites.
import { describe, expect, it } from "vitest";

import { makeDetailJob } from "../../mocks/detail-fixtures";
import { removedPricesTrigger } from "../../mocks/check-fixtures";
import { linkedActionJob } from "../../mocks/linked-action-fixtures";
import {
  automationJobToDraft,
  createAutomationJobDraft,
  createAutomationTriggerDraft,
  setJobTargetMode,
} from "../automation-drafts";
import {
  automationJobToFormDraft,
  automationTriggerToFormDraft,
  buildAutomationFormRequest,
  setAutomationFormEvent,
  setAutomationFormStart,
} from "../automation-form-draft";
import { linkedActionOptions } from "../automation-linked-action";
import {
  buildAutomationJobRequest,
  buildAutomationJobUpdateRequest,
  normalizeAutomationSchedule,
  projectAutomationJobRequest,
  projectAutomationTriggerRequest,
} from "../automation-requests";

function loopJobDraft() {
  return {
    ...setJobTargetMode(createAutomationJobDraft("ws_alpha"), "loop"),
    name: "daily-loop",
    loop_target: {
      workspace_id: "ws_stale",
      loop_name: "implement-tasks",
      inputs: {},
      input_mapping: {},
    },
  };
}

describe("check and source of an automation", () => {
  it("Should keep each parameter of a saved check and send its removal only when a person removes it", () => {
    const saved = makeDetailJob({
      precheck: {
        kind: "http",
        with: { url: "https://status.example.com/orders", pointer: "/orders" },
        filter: [{ field: "title", op: "contains", value: ["late"] }],
      },
    });
    const draft = automationJobToDraft(saved);
    expect(buildAutomationJobUpdateRequest(draft).precheck).toEqual(saved.precheck);

    const removed = buildAutomationJobUpdateRequest({ ...draft, precheck: null });
    expect(removed).toMatchObject({ clear_precheck: true });
    expect(removed).not.toHaveProperty("precheck");

    const older = buildAutomationJobUpdateRequest(automationJobToDraft(makeDetailJob()));
    expect(older).not.toHaveProperty("precheck");
    expect(older).not.toHaveProperty("clear_precheck");
  });

  it("Should read no linked actions from an older CompozyOS that sends null", () => {
    const heartbeat = {
      actions: null,
      authority: { digest: "", status: "none", check_ins: {}, actions: null },
    } as unknown as Parameters<typeof linkedActionOptions>[0];
    expect(linkedActionOptions(heartbeat)).toEqual([]);
  });

  it("Should keep a linked action, and remove it with an empty ID when the mode cannot run it", () => {
    const draft = automationJobToFormDraft(linkedActionJob);
    expect(buildAutomationFormRequest(draft)).toMatchObject({
      create: { action_id: "draft-replies" },
      update: { action_id: "draft-replies" },
    });

    const cleared = [
      { ...draft, action_id: "" },
      { ...draft, delivery_mode: "act" },
      { ...draft, delivery_mode: "report_always" },
    ];
    for (const next of cleared) {
      const request = buildAutomationFormRequest(next);
      expect(request.update).toMatchObject({ action_id: "" });
      expect(request.create).not.toHaveProperty("action_id");
    }
    const event = buildAutomationFormRequest(setAutomationFormStart(draft, "event"));
    expect(JSON.stringify(event)).not.toContain("action_id");

    // A schedule without a link sends no field, so an older CompozyOS accepts the request.
    const plain = automationJobToFormDraft({ ...linkedActionJob, action_id: undefined });
    expect(JSON.stringify(buildAutomationFormRequest(plain))).not.toContain("action_id");
  });

  it("Should send the source and the rules of a ready trigger, and drop them for another event", () => {
    const draft = automationTriggerToFormDraft(removedPricesTrigger);
    expect(buildAutomationFormRequest(draft)).toMatchObject({
      entity: "trigger",
      create: {
        event: "source.changed",
        template_id: "file.changed",
        template_config: { path: "prices/*.csv", every: "5m" },
        filter_rules: [{ field: "change", op: "equals", value: ["deleted"] }],
      },
    });

    const other = buildAutomationFormRequest(setAutomationFormEvent(draft, "session.stopped"));
    expect(JSON.stringify(other)).not.toMatch(/template_id|filter_rules/);
  });
});

describe("automation request normalization", () => {
  it("Should default only a new always-on job to Act", () => {
    const draft = {
      ...createAutomationJobDraft(),
      target_kind: "agent_instance",
      prompt: "Send the report.",
    };
    expect(buildAutomationJobRequest(draft).delivery_mode).toBe("act");
    expect(buildAutomationJobUpdateRequest(draft).delivery_mode).toBe("check");
    expect(buildAutomationJobUpdateRequest({ ...draft, delivery_mode: "act" }).delivery_mode).toBe(
      "act"
    );
  });

  it("Should bind workspace-scoped Job Loop targets to the outer workspace", () => {
    const draft = loopJobDraft();

    const request = buildAutomationJobRequest(draft);

    expect(request.loop_target?.workspace_id).toBe("ws_alpha");
    expect(draft.loop_target.workspace_id).toBe("ws_stale");
  });

  it("Should preserve an explicit global Job Loop target workspace", () => {
    const draft = {
      ...loopJobDraft(),
      scope: "global" as const,
      workspace_id: undefined,
    };

    expect(buildAutomationJobRequest(draft).loop_target?.workspace_id).toBe("ws_stale");
  });

  it("Should project Job edits onto the exact mutable PATCH contract", () => {
    const projection = projectAutomationJobRequest(loopJobDraft(), "edit");

    expect(projection.method).toBe("PATCH");
    expect(projection.path).toBe("/api/automation/jobs/{id}");
    expect(projection.payload).not.toHaveProperty("scope");
    expect(projection.payload).not.toHaveProperty("workspace_id");
    expect(projection.payload).not.toHaveProperty("target_kind");
    expect(projection.payload).not.toHaveProperty("agent_name");
    expect(projection.payload).toMatchObject({
      loop_target: { workspace_id: "ws_alpha" },
      name: "daily-loop",
    });
  });

  it("Should project Trigger edits onto the exact mutable PATCH contract", () => {
    const projection = projectAutomationTriggerRequest(
      {
        ...createAutomationTriggerDraft("ws_alpha"),
        name: "review-completions",
      },
      "edit"
    );

    expect(projection.method).toBe("PATCH");
    expect(projection.path).toBe("/api/automation/triggers/{id}");
    expect(projection.payload).not.toHaveProperty("scope");
    expect(projection.payload).not.toHaveProperty("workspace_id");
    expect(projection.payload).not.toHaveProperty("target_kind");
    expect(projection.payload).not.toHaveProperty("agent_name");
    expect(projection.payload).toMatchObject({ name: "review-completions" });
  });
});

// Suite: Automation schedule normalization
// Invariant: The request serializes exactly the catch-up/grace fields the daemon
// accepts — recurring-only, target-aware default omitted, jitter default from a
// zero/empty grace, and never carried on a one-shot `at`.
describe("automation schedule normalization", () => {
  it("Should strip catch-up and grace from a one-shot at schedule", () => {
    const schedule = normalizeAutomationSchedule({
      mode: "at",
      time: "2026-04-17T18:20",
      catch_up_policy: "replay",
      misfire_grace_seconds: 45,
    });

    expect(schedule.mode).toBe("at");
    expect(typeof schedule.time).toBe("string");
    expect(schedule).not.toHaveProperty("catch_up_policy");
    expect(schedule).not.toHaveProperty("misfire_grace_seconds");
  });

  it("Should send the time of an edited one-time job as the daemon stored it", () => {
    const draft = {
      ...createAutomationJobDraft("ws_alpha"),
      prompt: "A new prompt",
      schedule: { mode: "at" as const, time: "2026-12-25T09:00:00-03:00" },
    };

    expect(buildAutomationJobUpdateRequest(draft).schedule).toEqual({
      mode: "at",
      time: "2026-12-25T09:00:00-03:00",
    });
  });

  it("Should keep a recurring catch-up policy and a positive grace", () => {
    const schedule = normalizeAutomationSchedule({
      mode: "cron",
      expr: "0 9 * * *",
      catch_up_policy: "skip_missed",
      misfire_grace_seconds: 30,
    });

    expect(schedule.catch_up_policy).toBe("skip_missed");
    expect(schedule.misfire_grace_seconds).toBe(30);
  });

  it("Should drop a zero, negative, or omitted grace so the scheduler default applies", () => {
    expect(
      normalizeAutomationSchedule({ mode: "cron", expr: "0 9 * * *", misfire_grace_seconds: 0 })
        .misfire_grace_seconds
    ).toBeUndefined();
    expect(
      normalizeAutomationSchedule({ mode: "every", interval: "30m", misfire_grace_seconds: -5 })
        .misfire_grace_seconds
    ).toBeUndefined();
    expect(
      normalizeAutomationSchedule({ mode: "every", interval: "30m" }).misfire_grace_seconds
    ).toBeUndefined();
  });

  it("Should drop a fractional or non-finite grace so only whole positive seconds are sent", () => {
    expect(
      normalizeAutomationSchedule({ mode: "cron", expr: "0 9 * * *", misfire_grace_seconds: 3.5 })
        .misfire_grace_seconds
    ).toBeUndefined();
    expect(
      normalizeAutomationSchedule({
        mode: "every",
        interval: "30m",
        misfire_grace_seconds: Number.POSITIVE_INFINITY,
      }).misfire_grace_seconds
    ).toBeUndefined();
    expect(
      normalizeAutomationSchedule({
        mode: "cron",
        expr: "0 9 * * *",
        misfire_grace_seconds: Number.NaN,
      }).misfire_grace_seconds
    ).toBeUndefined();
  });

  it("Should leave an absent catch-up policy omitted for the daemon's target-aware default", () => {
    expect(
      normalizeAutomationSchedule({ mode: "cron", expr: "0 9 * * *" }).catch_up_policy
    ).toBeUndefined();
  });

  it("Should preserve IANA timezone across cron, every, and at schedules and emit agent_instance responsibility fields", () => {
    expect(
      normalizeAutomationSchedule({
        mode: "cron",
        expr: "0 9 * * 1-5",
        timezone: " America/Sao_Paulo ",
      }).timezone
    ).toBe("America/Sao_Paulo");
    expect(
      normalizeAutomationSchedule({
        mode: "every",
        interval: "30m",
        timezone: "Europe/London",
      }).timezone
    ).toBe("Europe/London");
    expect(
      normalizeAutomationSchedule({
        mode: "at",
        time: "2026-10-12T09:00:00Z",
        timezone: "Asia/Tokyo",
      }).timezone
    ).toBe("Asia/Tokyo");

    const draft = {
      ...createAutomationJobDraft("ws_alpha"),
      name: "morning-brief",
      target_kind: "agent_instance" as const,
      target_instance_scope: "",
      agent_name: "triage",
      schedule: { mode: "cron" as const, expr: "0 8 * * 1-5", timezone: "America/New_York" },
      delivery_mode: "report_always" as const,
      expires_at: "2026-11-01T00:00:00Z",
      respect_quiet_window: false,
      required_reads: [
        {
          id: "cal-today",
          tool: "mcp__gcal__list_events",
          expected_args: { calendarId: "primary" },
          require_complete: true,
        },
      ],
    };

    expect(buildAutomationJobRequest(draft)).toMatchObject({
      target_kind: "agent_instance",
      target_instance_scope: "",
      schedule: { mode: "cron", expr: "0 8 * * 1-5", timezone: "America/New_York" },
      delivery_mode: "report_always",
      expires_at: "2026-11-01T00:00:00Z",
      respect_quiet_window: false,
      required_reads: [
        {
          id: "cal-today",
          tool: "mcp__gcal__list_events",
          expected_args: { calendarId: "primary" },
          require_complete: true,
        },
      ],
    });

    const cleared = projectAutomationJobRequest({ ...draft, expires_at: null }, "edit");
    expect(cleared.payload).toMatchObject({
      clear_expires_at: true,
      delivery_mode: "report_always",
      respect_quiet_window: false,
    });
    expect(cleared.payload).not.toHaveProperty("expires_at");

    // AOU-09: POST omits empty required_reads, while PATCH sends explicit empty array to clear rules.
    const emptyCreate = buildAutomationJobRequest({ ...draft, required_reads: [] });
    expect(emptyCreate).not.toHaveProperty("required_reads");
    const emptyPatch = projectAutomationJobRequest({ ...draft, required_reads: [] }, "edit");
    expect(emptyPatch.payload).toMatchObject({ required_reads: [] });

    // Day-based intervals normalize to Go time.ParseDuration hours.
    expect(normalizeAutomationSchedule({ mode: "every", interval: "1d" })).toMatchObject({
      mode: "every",
      interval: "24h",
    });
    expect(normalizeAutomationSchedule({ mode: "every", interval: "3d" })).toMatchObject({
      mode: "every",
      interval: "72h",
    });
  });
});
