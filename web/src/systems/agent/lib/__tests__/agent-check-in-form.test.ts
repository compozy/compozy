import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { weekdayInZone } from "../agent-check-in-preview";
import { describe, expect, it } from "vitest";

import { AgentInstanceApiError } from "../../adapters/agent-instance-error";
import {
  CHECK_IN_WEEKDAYS,
  composeCheckInsFile,
  parseCheckInsFile,
  previewNextCheckIn,
  scheduleSummary,
} from "../agent-check-in-form";
import {
  buildPairedDailyBudgetPatch,
  dailyBudgetDraftFromInstance,
  formatDailyBudgetMeter,
  isBudgetHistoryUncertainError,
} from "../agent-daily-budget";
import {
  createBlankScheduleDraft,
  createJobRequestFromScheduleDraft,
  scheduleDraftFromJob,
  updateJobRequestFromScheduleDraft,
  validateScheduleDraft,
} from "../agent-schedule-draft";
import type { AutomationJob } from "@/systems/automation";

const defaults = { defaultStop: 2, timezone: "UTC" };

describe("Heartbeat weekdays", () => {
  it("translates the preview without changing the weekday in the scheduled zone or the saved settings", () => {
    const previous = getLocalePreference();
    const { settings } = parseCheckInsFile(
      '---\npreferences:\n  active_days: [mon]\n  active_hours:\n    - timezone: UTC\n      start: "08:00"\n      end: "18:00"\n---\nCheck.',
      defaults
    );
    const before = composeCheckInsFile(settings);
    try {
      setLocalePreference("pt-BR");
      const instant = new Date("2026-10-05T02:00:00Z");
      expect(weekdayInZone(instant, "America/Los_Angeles")).toBe("sun");
      expect(weekdayInZone(instant, "Asia/Tokyo")).toBe("mon");
      expect(previewNextCheckIn(settings, 10, false, "sat")).toEqual({
        day: "seg.",
        time: "08:00",
      });
      expect(composeCheckInsFile(settings)).toBe(before);
      setLocalePreference("en");
      expect(previewNextCheckIn(settings, 10, false, "sat")).toEqual({ day: "Mon", time: "08:00" });
    } finally {
      setLocalePreference(previous);
    }
  });

  it("preserves weekday and overnight window scopes through a save", () => {
    const file = `---
preferences:
  active_days: [wed, Tue, wed]
  timezone: America/New_York
  active_hours:
    - timezone: America/New_York
      days: [wed, tue]
      start: "22:00"
      end: "02:00"
  quiet_windows:
    - timezone: America/New_York
      days: [wed]
      start: "12:00"
      end: "13:00"
---
Review pending work.
`;
    const parsed = parseCheckInsFile(file, defaults);
    expect(parsed.block).toBeNull();
    const saved = parseCheckInsFile(composeCheckInsFile(parsed.settings), defaults);
    expect(saved.block).toBeNull();
    expect(saved.settings).toMatchObject({
      activeDays: ["tue", "wed"],
      hours: [22, 2],
      kept: {
        dayTimezone: "America/New_York",
        activeWindowDays: ["tue", "wed"],
        quietWindowDays: ["wed"],
      },
    });
  });

  it("keeps every day implicit and refuses invalid selections", () => {
    const all = parseCheckInsFile("Review pending work.", defaults);
    expect(all.settings.activeDays).toEqual(CHECK_IN_WEEKDAYS);
    expect(composeCheckInsFile(all.settings)).not.toContain("active_days");
    for (const days of ["[]", "[sat, someday]"]) {
      expect(
        parseCheckInsFile("---\npreferences:\n  active_days: " + days + "\n---\nReview.", defaults)
          .block
      ).toBe("settings");
    }
  });

  it("includes custom active days in scheduleSummary and advances previewNextCheckIn across off days", () => {
    const parsed = parseCheckInsFile(
      '---\npreferences:\n  active_days: [mon, tue, wed, thu, fri]\n  active_hours:\n    - timezone: UTC\n      start: "08:00"\n      end: "18:00"\n---\nCheck.',
      defaults
    );
    expect(parsed.block).toBeNull();
    expect(scheduleSummary(parsed.settings, true)).toContain("Weekdays");
    // Saturday 10:00 -> jumps to Monday at 08:00
    expect(previewNextCheckIn(parsed.settings, 10, false, "sat")).toEqual({
      day: "Mon",
      time: "08:00",
    });
    // Friday 19:00 -> skips weekend, jumps to Monday at 08:00
    expect(previewNextCheckIn(parsed.settings, 19, false, "fri")).toEqual({
      day: "Mon",
      time: "08:00",
    });
  });

  it("honors per-window days and overnight shift wraparound in previewNextCheckIn (AOU-17)", () => {
    const overnight = parseCheckInsFile(
      '---\npreferences:\n  active_hours:\n    - timezone: UTC\n      days: [tue, wed]\n      start: "22:00"\n      end: "02:00"\n---\nCheck.',
      defaults
    );
    expect(overnight.block).toBeNull();
    // Wednesday 00:30 is inside Tuesday's 22:00-02:00 overnight carryover.
    expect(previewNextCheckIn(overnight.settings, 0.5, false, "wed")).toEqual({
      day: "Today",
      time: "01:00",
      distance: "in 30 min",
    });
    // Thursday 01:00 is inside Wednesday's 22:00-02:00 overnight carryover even though Thu is off.
    expect(previewNextCheckIn(overnight.settings, 1, false, "thu")).toEqual({
      day: "Today",
      time: "01:30",
      distance: "in 30 min",
    });
    // Thursday 02:00 is after Wednesday's shift ended -> jumps to next Tuesday at 22:00.
    expect(previewNextCheckIn(overnight.settings, 2, false, "thu")).toEqual({
      day: "Tue",
      time: "22:00",
    });
    // Tuesday 23:45 crosses midnight into Wednesday's carryover at 00:00.
    expect(previewNextCheckIn(overnight.settings, 23.75, false, "tue")).toEqual({
      day: "Tomorrow",
      time: "00:00",
    });
  });
});

describe("Paired daily budget helpers", () => {
  it("uses local separators and keeps the same USD and token limits when the language changes", () => {
    const previous = getLocalePreference();
    const daily_budget = { usd: 5, tokens: 100000 };
    const instance: Parameters<typeof formatDailyBudgetMeter>[0] = {
      state: "active",
      pause_reason: "",
      daily_budget,
      daily_budget_usage: {
        day: "2026-10-07",
        tokens: 82400,
        known_usd: "4.12",
        has_unpriced_usage: false,
      },
    };
    try {
      setLocalePreference("pt-BR");
      const meter = formatDailyBudgetMeter(instance);
      expect(meter.primary).toContain(
        (4.12).toLocaleString("pt-BR", { style: "currency", currency: "USD" })
      );
      expect(meter.secondary).toBe("82.400 / 100.000 tokens");
      expect(buildPairedDailyBudgetPatch(dailyBudgetDraftFromInstance(instance))).toEqual({
        usd: 5,
        tokens: 100000,
      });
      setLocalePreference("en");
      expect(formatDailyBudgetMeter(instance).secondary).toBe("82,400 / 100,000 tokens");
    } finally {
      setLocalePreference(previous);
    }
  });

  it("preserves unchanged token or USD caps when building the paired PATCH payload", () => {
    const existing = dailyBudgetDraftFromInstance({
      daily_budget: { usd: 5, tokens: 250000 },
    });
    expect(existing).toEqual({ usd: 5, tokens: 250000 });
    expect(buildPairedDailyBudgetPatch({ ...existing, usd: 10 })).toEqual({
      usd: 10,
      tokens: 250000,
    });
    expect(buildPairedDailyBudgetPatch({ ...existing, tokens: 500000 })).toEqual({
      usd: 5,
      tokens: 500000,
    });
    expect(buildPairedDailyBudgetPatch({ usd: null, tokens: null })).toEqual({
      usd: null,
      tokens: null,
    });
  });

  it("never fakes $0 when daily_budget_usage is omitted and surfaces unpriced usage truthfully", () => {
    const unlimited = formatDailyBudgetMeter({
      state: "active",
      pause_reason: "",
    });
    expect(unlimited.primary).toBe("Unlimited");
    expect(unlimited.secondary).toBe("No token limit");
    expect(unlimited.hasUsage).toBe(false);

    const unpricedPaused = formatDailyBudgetMeter({
      state: "paused",
      pause_reason: "daily_budget",
      daily_budget: { usd: 5, tokens: 100000 },
      daily_budget_usage: {
        day: "2026-10-07",
        tokens: 82400,
        known_usd: "4.12",
        has_unpriced_usage: true,
      },
    });
    expect(unpricedPaused.primary).toBe("$4.12+ est. / $5.00");
    expect(unpricedPaused.secondary).toBe("82,400 / 100,000 tokens");
    expect(unpricedPaused.hasUnpricedUsage).toBe(true);
    expect(unpricedPaused.isPausedByBudget).toBe(true);
    expect(unpricedPaused.tone).toBe("warning");

    expect(isBudgetHistoryUncertainError(new AgentInstanceApiError("uncertain", 409))).toBe(true);
    expect(isBudgetHistoryUncertainError(new AgentInstanceApiError("bad request", 400))).toBe(
      false
    );
  });
});

describe("Scheduled responsibility draft helpers", () => {
  it("builds create and update requests preserving timezone, expires_at, clear_expires_at, and required_reads", () => {
    const draft = createBlankScheduleDraft("America/Sao_Paulo");
    draft.name = "Morning calendar brief";
    draft.deliveryMode = "report_always";
    draft.respectQuietWindow = false;
    draft.prompt = "Summarize today's meetings.";
    draft.schedule.expiresAt = new Date("2026-12-01T12:00:00Z");
    draft.requiredReads = [
      {
        id: "gcal-today",
        tool: "mcp__gcal__list_events",
        expected_args: { calendarId: "primary" },
        require_complete: true,
      },
    ];

    expect(validateScheduleDraft(draft)).toBeNull();
    const createReq = createJobRequestFromScheduleDraft(draft, "triage", {
      workspace_id: "ws-compozy",
    });
    expect(createReq).toMatchObject({
      name: "Morning calendar brief",
      agent_name: "triage",
      target_kind: "agent_instance",
      target_instance_scope: "ws-compozy",
      scope: "workspace",
      workspace_id: "ws-compozy",
      schedule: { mode: "cron", expr: "0 8 * * 1-5", timezone: "America/Sao_Paulo" },
      delivery_mode: "report_always",
      respect_quiet_window: false,
      expires_at: "2026-12-01T12:00:00Z",
      required_reads: [
        {
          id: "gcal-today",
          tool: "mcp__gcal__list_events",
          expected_args: { calendarId: "primary" },
          require_complete: true,
        },
      ],
    });

    const roundTripped = scheduleDraftFromJob(
      {
        id: "job-1",
        name: "Morning calendar brief",
        enabled: true,
        source: "dynamic",
        scope: "workspace",
        workspace_id: "ws-compozy",
        target_kind: "agent_instance",
        agent_name: "triage",
        schedule: { mode: "cron", expr: "0 8 * * 1-5", timezone: "America/Sao_Paulo" },
        delivery_mode: "report_always",
        respect_quiet_window: false,
        expires_at: "2026-12-01T12:00:00Z",
        required_reads: createReq.required_reads,
        prompt: "Summarize today's meetings.",
        created_at: "2026-10-01T00:00:00Z",
        updated_at: "2026-10-01T00:00:00Z",
      } as AutomationJob,
      "UTC"
    );
    roundTripped.schedule.expiresAt = null;
    expect(updateJobRequestFromScheduleDraft(roundTripped)).toMatchObject({
      clear_expires_at: true,
      delivery_mode: "report_always",
      respect_quiet_window: false,
    });
  });

  it("sends weekdays that the daemon reads, and keeps an expression that it reads already", () => {
    const draft = createBlankScheduleDraft("UTC");
    draft.name = "Weekend review";
    draft.schedule.cronExpr = "0 9 * * 5-7";
    expect(validateScheduleDraft(draft)).toBeNull();
    const target = { workspace_id: "ws-compozy" };
    expect(createJobRequestFromScheduleDraft(draft, "triage", target).schedule).toMatchObject({
      mode: "cron",
      expr: "0 9 * * 0,5,6",
    });

    draft.schedule.cronExpr = "0 9 ? * mon-fri";
    expect(validateScheduleDraft(draft)).toBeNull();
    expect(createJobRequestFromScheduleDraft(draft, "triage", target).schedule).toMatchObject({
      mode: "cron",
      expr: "0 9 ? * mon-fri",
    });
  });

  it("preserves implicit timezone, catch_up_policy, and misfire_grace_seconds on partial edit (AOU-10)", () => {
    const existing: AutomationJob = {
      id: "job-implicit-tz",
      name: "Hourly check",
      enabled: true,
      source: "dynamic",
      scope: "global",
      target_kind: "agent_instance",
      agent_name: "triage",
      profile_id: "default",
      profile_name: "default",
      fire_limit: { max: 12, window: "1h" },
      retry: { strategy: "none", max_retries: 0, base_delay: "" },
      schedule: {
        mode: "every",
        interval: "1h",
        catch_up_policy: "run_once_on_catchup",
        misfire_grace_seconds: 180,
      },
      delivery_mode: "check",
      respect_quiet_window: true,
      prompt: "Check alerts.",
      created_at: "2026-10-01T00:00:00Z",
      updated_at: "2026-10-01T00:00:00Z",
    };

    const draft = scheduleDraftFromJob(existing, "America/Sao_Paulo");
    draft.name = "Hourly alert check";
    const patch = updateJobRequestFromScheduleDraft(draft);
    expect(patch.schedule).toEqual({
      mode: "every",
      interval: "1h",
      catch_up_policy: "run_once_on_catchup",
      misfire_grace_seconds: 180,
    });
    expect(patch.schedule).not.toHaveProperty("timezone");

    draft.schedule.timezone = "America/New_York";
    const changedTz = updateJobRequestFromScheduleDraft(draft);
    expect(changedTz.schedule).toEqual({
      mode: "every",
      interval: "1h",
      timezone: "America/New_York",
      catch_up_policy: "run_once_on_catchup",
      misfire_grace_seconds: 180,
    });
  });

  it("converts day-based intervals like 1d and 2d to Go-compatible hours on create and update", () => {
    const draft = createBlankScheduleDraft("UTC");
    draft.name = "Daily sweep";
    draft.schedule.mode = "every";
    draft.schedule.interval = "1d";
    const created = createJobRequestFromScheduleDraft(draft, "triage", { workspace_id: "" });
    expect(created.schedule).toEqual({
      mode: "every",
      interval: "24h",
      timezone: "UTC",
    });

    draft.schedule.interval = "2d";
    const updated = updateJobRequestFromScheduleDraft(draft);
    expect(updated.schedule).toEqual({
      mode: "every",
      interval: "48h",
      timezone: "UTC",
    });
  });
});
