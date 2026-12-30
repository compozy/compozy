import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import {
  WORK_WEEKDAYS,
  buildCronExpression,
  describeSchedule,
  getLocalTimezone,
  parseCronExpression,
  validateCronExpression,
  type ScheduleValue,
} from "@compozy/ui";

import type {
  AutomationJob,
  CreateAutomationJobRequest,
  UpdateAutomationJobRequest,
} from "@/systems/automation";

import type { AgentInstancePayload, RequiredReadSpec } from "../types";

export interface AgentSchedulePreservedMetadata {
  /** Empty string when the original job had no explicit timezone (so display fallback is not written back). */
  originalTimezone: string;
  /** Display timezone seeded into `schedule.timezone` when editing. */
  displayTimezone: string;
  catchUpPolicy?: CreateAutomationJobRequest["schedule"]["catch_up_policy"];
  misfireGraceSeconds?: number;
}

export interface AgentScheduleDraft {
  name: string;
  schedule: ScheduleValue;
  deliveryMode: "act" | "check" | "report_always";
  respectQuietWindow: boolean;
  prompt: string;
  requiredReads: RequiredReadSpec[];
  /** Tracks whether an edited job originally had an expiration, so clearing sends `clear_expires_at`. */
  hadExpiresAt?: boolean;
  /** Original schedule metadata preserved across edits unless the user explicitly changed it. */
  preservedSchedule?: AgentSchedulePreservedMetadata;
}

function parseIsoDate(value: string | null | undefined): Date | null {
  if (!value) return null;
  const parsed = new Date(value);
  return Number.isNaN(parsed.getTime()) ? null : parsed;
}

function toRfc3339(date: Date): string {
  return date.toISOString().replace(/\.\d{3}Z$/, "Z");
}

export function createBlankScheduleDraft(timezone = getLocalTimezone()): AgentScheduleDraft {
  const defaultDays = [...WORK_WEEKDAYS];
  return {
    name: "",
    schedule: {
      mode: "cron",
      days: defaultDays,
      time: "08:00",
      cronExpr: buildCronExpression(defaultDays, "08:00"),
      interval: "1h",
      onceAt: null,
      expiresAt: null,
      timezone,
    },
    deliveryMode: "act",
    respectQuietWindow: true,
    prompt: "",
    requiredReads: [],
    hadExpiresAt: false,
  };
}

export function scheduleDraftFromJob(
  job: AutomationJob,
  fallbackTimezone = getLocalTimezone()
): AgentScheduleDraft {
  const schedule = job.schedule;
  const originalTimezone = schedule?.timezone?.trim() ?? "";
  const timezone = originalTimezone || fallbackTimezone;
  const parsedCron = schedule?.expr ? parseCronExpression(schedule.expr) : null;
  const days = parsedCron?.days ?? [...WORK_WEEKDAYS];
  const time = parsedCron?.time ?? "08:00";
  const cronExpr = schedule?.expr?.trim() || buildCronExpression(days, time);
  const expiresAt = parseIsoDate(job.expires_at);
  return {
    name: job.name,
    schedule: {
      mode: schedule?.mode ?? "cron",
      days,
      time,
      cronExpr,
      interval: schedule?.interval?.trim() || "1h",
      onceAt: parseIsoDate(schedule?.time),
      expiresAt,
      timezone,
    },
    deliveryMode:
      job.delivery_mode === "act" || job.delivery_mode === "report_always"
        ? job.delivery_mode
        : "check",
    respectQuietWindow: job.respect_quiet_window ?? true,
    prompt: job.prompt ?? "",
    requiredReads: (job.required_reads ?? []).map(item => ({
      ...item,
      ...(item.expected_args ? { expected_args: { ...item.expected_args } } : {}),
    })),
    hadExpiresAt: Boolean(expiresAt),
    preservedSchedule: {
      originalTimezone,
      displayTimezone: timezone,
      ...(schedule?.catch_up_policy ? { catchUpPolicy: schedule.catch_up_policy } : {}),
      ...(schedule?.misfire_grace_seconds !== undefined
        ? { misfireGraceSeconds: schedule.misfire_grace_seconds }
        : {}),
    },
  };
}

const DAY_INTERVAL_RE = /^(\d+)\s*(?:d|day|days)$/i;

/** Converts day-based intervals (`1d`, `2d`) to Go `time.ParseDuration` hours (`24h`, `48h`). */
function normalizeGoDurationInterval(raw: string): string {
  const trimmed = raw.trim();
  const match = DAY_INTERVAL_RE.exec(trimmed);
  if (!match) return trimmed;
  const days = Number(match[1]);
  if (!Number.isSafeInteger(days) || days <= 0) return trimmed;
  return `${days * 24}h`;
}

function buildSchedulePayload(
  value: ScheduleValue,
  preserved?: AgentSchedulePreservedMetadata
): CreateAutomationJobRequest["schedule"] {
  const trimmedTimezone = value.timezone.trim();
  const keepImplicitTimezone =
    preserved !== undefined &&
    preserved.originalTimezone === "" &&
    trimmedTimezone === preserved.displayTimezone;
  const timezone = keepImplicitTimezone ? undefined : trimmedTimezone || undefined;
  if (value.mode === "at") {
    return {
      mode: "at",
      time: value.onceAt ? toRfc3339(value.onceAt) : "",
      ...(timezone ? { timezone } : {}),
    };
  }
  const recurringMeta = {
    ...(preserved?.catchUpPolicy ? { catch_up_policy: preserved.catchUpPolicy } : {}),
    ...(typeof preserved?.misfireGraceSeconds === "number" && preserved.misfireGraceSeconds > 0
      ? { misfire_grace_seconds: preserved.misfireGraceSeconds }
      : {}),
  };
  if (value.mode === "every") {
    return {
      mode: "every",
      interval: normalizeGoDurationInterval(value.interval),
      ...(timezone ? { timezone } : {}),
      ...recurringMeta,
    };
  }
  return {
    mode: "cron",
    expr: value.cronExpr.trim() || buildCronExpression(value.days, value.time),
    ...(timezone ? { timezone } : {}),
    ...recurringMeta,
  };
}

function cleanRequiredReads(reads: readonly RequiredReadSpec[]): RequiredReadSpec[] {
  const cleaned: RequiredReadSpec[] = [];
  for (const item of reads) {
    const id = item.id.trim();
    const tool = item.tool.trim();
    if (id === "" || tool === "") continue;
    const expectedArgs: Record<string, string> = {};
    let hasArgs = false;
    for (const [key, value] of Object.entries(item.expected_args ?? {})) {
      const trimmedKey = key.trim();
      if (trimmedKey === "") continue;
      expectedArgs[trimmedKey] = value;
      hasArgs = true;
    }
    cleaned.push({
      id,
      tool,
      ...(hasArgs ? { expected_args: expectedArgs } : {}),
      require_complete: item.require_complete ?? true,
    });
  }
  return cleaned;
}

export function validateScheduleDraft(
  draft: AgentScheduleDraft,
  locale: Locale = getLocale()
): string | null {
  if (!draft.name.trim()) return m.agent_editors_enter_a_name_for_this_schedule({}, { locale });
  if (draft.deliveryMode === "act" && !draft.prompt.trim())
    return m.agent_editors_routine_required({}, { locale });
  const { schedule } = draft;
  if (schedule.mode === "cron") {
    const expr = schedule.cronExpr.trim() || buildCronExpression(schedule.days, schedule.time);
    const error = validateCronExpression(expr);
    if (error) return error;
  } else if (schedule.mode === "every") {
    if (!schedule.interval.trim())
      return m.agent_editors_enter_an_interval_like_30m_or_1h({}, { locale });
  } else if (schedule.mode === "at") {
    if (!schedule.onceAt || Number.isNaN(schedule.onceAt.getTime())) {
      return m.agent_editors_pick_a_date_and_time_for_this_one({}, { locale });
    }
    if (schedule.expiresAt && schedule.expiresAt.getTime() <= schedule.onceAt.getTime()) {
      return m.agent_editors_expiration_must_be_after_the_scheduled_time({}, { locale });
    }
  }
  for (const read of draft.requiredReads) {
    if (!read.id.trim() || !read.tool.trim()) {
      return m.agent_editors_every_required_read_needs_an_id_and_a({}, { locale });
    }
  }
  return null;
}

export function createJobRequestFromScheduleDraft(
  draft: AgentScheduleDraft,
  agentName: string,
  instance: Pick<AgentInstancePayload, "workspace_id">
): CreateAutomationJobRequest {
  const scope = instance.workspace_id ? "workspace" : "global";
  const reads = cleanRequiredReads(draft.requiredReads);
  return {
    name: draft.name.trim(),
    agent_name: agentName,
    target_kind: "agent_instance",
    target_instance_scope: instance.workspace_id || "",
    scope,
    ...(instance.workspace_id ? { workspace_id: instance.workspace_id } : {}),
    schedule: buildSchedulePayload(draft.schedule),
    delivery_mode: draft.deliveryMode,
    respect_quiet_window: draft.respectQuietWindow,
    prompt: draft.prompt.trim(),
    enabled: true,
    ...(draft.schedule.expiresAt ? { expires_at: toRfc3339(draft.schedule.expiresAt) } : {}),
    ...(reads.length > 0 ? { required_reads: reads } : {}),
  };
}

export function updateJobRequestFromScheduleDraft(
  draft: AgentScheduleDraft
): UpdateAutomationJobRequest {
  const reads = cleanRequiredReads(draft.requiredReads);
  const expiresAt = draft.schedule.expiresAt ? toRfc3339(draft.schedule.expiresAt) : undefined;
  return {
    name: draft.name.trim(),
    schedule: buildSchedulePayload(draft.schedule, draft.preservedSchedule),
    delivery_mode: draft.deliveryMode,
    respect_quiet_window: draft.respectQuietWindow,
    prompt: draft.prompt.trim(),
    required_reads: reads,
    ...(expiresAt
      ? { expires_at: expiresAt }
      : draft.hadExpiresAt
        ? { clear_expires_at: true }
        : {}),
  };
}

/**
 * Concise plain-language cadence for a persisted `agent_instance` job row. A schedule without a
 * zone reads in `timeZone`, the zone it inherits.
 */
export function formatJobCadence(
  job: AutomationJob,
  timeZone: string | undefined,
  locale: Locale
): string {
  return describeSchedule(scheduleDraftFromJob(job, timeZone).schedule, locale);
}
