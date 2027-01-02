import {
  AGENT_INSTANCE_TARGET_KIND,
  automationJobUpdateFromDraft,
  automationTargetMode,
  automationTriggerUpdateFromDraft,
  normalizeAutomationRetry,
} from "./automation-drafts";
import { scheduleTimeText, toRfc3339 } from "./cron-engine";
import type {
  CreateAutomationJobRequest,
  CreateAutomationTriggerRequest,
  UpdateAutomationJobRequest,
  UpdateAutomationTriggerRequest,
} from "../types";

export type AutomationEditorMode = "create" | "edit";

export interface AutomationRequestProjection<T> {
  method: "PATCH" | "POST";
  path: string;
  payload: T;
}

const REDACTED_AUTOMATION_VALUE = "[redacted]";
const WRITE_ONLY_AUTOMATION_FIELDS = new Set(["webhook_secret_value"]);

/** Produces a JSON-safe display projection without mutating the submitted request. */
export function automationRequestPayloadForDisplay(value: unknown): unknown {
  if (Array.isArray(value)) {
    return value.map(automationRequestPayloadForDisplay);
  }
  if (typeof value !== "object" || value === null) {
    return value;
  }
  const projected: { [key: string]: unknown } = {};
  for (const [key, fieldValue] of Object.entries(value)) {
    projected[key] = WRITE_ONLY_AUTOMATION_FIELDS.has(key)
      ? REDACTED_AUTOMATION_VALUE
      : automationRequestPayloadForDisplay(fieldValue);
  }
  return projected;
}

const DAY_INTERVAL_RE = /^(\d+)\s*(?:d|day|days)$/i;

function normalizeIntervalForDaemon(interval: string | undefined): string | undefined {
  if (interval === undefined) return undefined;
  const trimmed = interval.trim();
  const match = DAY_INTERVAL_RE.exec(trimmed);
  if (!match) return trimmed;
  const days = Number(match[1]);
  if (!Number.isSafeInteger(days) || days <= 0) return trimmed;
  return `${days * 24}h`;
}

function normalizeTimezone(value: string | undefined): string | undefined {
  const trimmed = value?.trim();
  return trimmed ? trimmed : undefined;
}

export function normalizeAutomationSchedule(
  schedule: CreateAutomationJobRequest["schedule"]
): CreateAutomationJobRequest["schedule"] {
  const timezone = normalizeTimezone(schedule.timezone);
  if (schedule.mode === "at") {
    // One-shot fires once at its time; catch-up and grace are recurring-only, so
    // the request carries just the mode, optional timezone, and the RFC-3339 time.
    return {
      mode: "at",
      time: scheduleTimeText(schedule.time ?? ""),
      ...(timezone ? { timezone } : {}),
    };
  }

  // Recurring (cron/every): an absent policy stays omitted so the daemon selects
  // its target-aware default. Grace is sent only as a positive whole number of
  // seconds — a zero, negative, fractional, or non-finite value is dropped so the
  // daemon applies its default jitter grace.
  const grace = schedule.misfire_grace_seconds;
  const graceSeconds =
    typeof grace === "number" && Number.isSafeInteger(grace) && grace > 0 ? grace : undefined;
  const { timezone: _tz, ...rest } = schedule;
  return {
    ...rest,
    ...(schedule.mode === "every" && schedule.interval !== undefined
      ? { interval: normalizeIntervalForDaemon(schedule.interval) }
      : {}),
    ...(timezone ? { timezone } : {}),
    misfire_grace_seconds: graceSeconds,
  };
}

function normalizeRequiredReads(
  reads: CreateAutomationJobRequest["required_reads"]
): CreateAutomationJobRequest["required_reads"] {
  if (!reads || reads.length === 0) return undefined;
  const normalized: NonNullable<CreateAutomationJobRequest["required_reads"]> = [];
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
    normalized.push({
      id,
      tool,
      ...(hasArgs ? { expected_args: expectedArgs } : {}),
      require_complete: item.require_complete ?? true,
    });
  }
  return normalized.length > 0 ? normalized : undefined;
}

function normalizeExpiresAt(value: string | null | undefined): string | null | undefined {
  if (value === null) return null;
  if (!value) return undefined;
  const trimmed = value.trim();
  if (!trimmed) return undefined;
  const parsed = new Date(trimmed);
  return Number.isNaN(parsed.getTime()) ? trimmed : toRfc3339(parsed);
}

type LoopTargetRequest = Pick<
  CreateAutomationTriggerRequest,
  "loop_target" | "scope" | "target_kind" | "workspace_id"
>;

function normalizedAutomationLoopTarget(draft: LoopTargetRequest) {
  if (automationTargetMode(draft) !== "loop" || !draft.loop_target) {
    return draft.loop_target;
  }
  return {
    ...draft.loop_target,
    workspace_id:
      draft.scope === "workspace" ? (draft.workspace_id ?? "") : draft.loop_target.workspace_id,
  };
}

/** Exact Job request normalization shared by displayed preview and route submission. */
export function buildAutomationJobRequest(
  draft: CreateAutomationJobRequest
): CreateAutomationJobRequest {
  const isAgentInstance = draft.target_kind === AGENT_INSTANCE_TARGET_KIND;
  const expiresAt = normalizeExpiresAt(draft.expires_at);
  const requiredReads = isAgentInstance ? normalizeRequiredReads(draft.required_reads) : undefined;
  const {
    expires_at: _expires,
    delivery_mode: _delivery,
    respect_quiet_window: _quiet,
    required_reads: _reads,
    target_instance_scope: _instanceScope,
    action_id: actionId,
    precheck,
    ...base
  } = draft;
  return {
    ...base,
    ...(precheck ? { precheck } : {}),
    loop_target: normalizedAutomationLoopTarget(draft),
    retry: normalizeAutomationRetry(draft.retry ?? undefined),
    schedule: normalizeAutomationSchedule(draft.schedule),
    ...(expiresAt ? { expires_at: expiresAt } : {}),
    ...(isAgentInstance
      ? {
          target_instance_scope: draft.target_instance_scope ?? "",
          delivery_mode: draft.delivery_mode || "act",
          respect_quiet_window: draft.respect_quiet_window ?? true,
          ...(requiredReads ? { required_reads: requiredReads } : {}),
          ...(actionId ? { action_id: actionId } : {}),
        }
      : {}),
  };
}

/** Exact Trigger request normalization shared by displayed preview and route submission. */
export function buildAutomationTriggerRequest(
  draft: CreateAutomationTriggerRequest
): CreateAutomationTriggerRequest {
  return {
    ...draft,
    loop_target: normalizedAutomationLoopTarget(draft),
    retry: normalizeAutomationRetry(draft.retry ?? undefined),
  };
}

/** Exact PATCH payload for an edited job: preserves explicit empty `required_reads: []` on agent_instance jobs. */
export function buildAutomationJobUpdateRequest(
  draft: CreateAutomationJobRequest
): UpdateAutomationJobRequest {
  const normalizedDraft = buildAutomationJobRequest({
    ...draft,
    delivery_mode: draft.delivery_mode || "check",
  });
  const isAgentInstance = draft.target_kind === AGENT_INSTANCE_TARGET_KIND;
  const updateInput: CreateAutomationJobRequest = {
    ...normalizedDraft,
    ...(draft.expires_at === null ? { expires_at: null } : {}),
    ...(draft.precheck === null ? { precheck: null } : {}),
    ...(isAgentInstance ? { required_reads: normalizedDraft.required_reads ?? [] } : {}),
    // An empty ID removes the saved link. An absent key keeps it.
    ...(isAgentInstance && draft.action_id === "" ? { action_id: "" } : {}),
  };
  return automationJobUpdateFromDraft(updateInput);
}

export function projectAutomationJobRequest(
  draft: CreateAutomationJobRequest,
  mode: AutomationEditorMode
): AutomationRequestProjection<CreateAutomationJobRequest | UpdateAutomationJobRequest> {
  return {
    method: mode === "create" ? "POST" : "PATCH",
    path: mode === "create" ? "/api/automation/jobs" : "/api/automation/jobs/{id}",
    payload:
      mode === "create" ? buildAutomationJobRequest(draft) : buildAutomationJobUpdateRequest(draft),
  };
}

export function projectAutomationTriggerRequest(
  draft: CreateAutomationTriggerRequest,
  mode: AutomationEditorMode
): AutomationRequestProjection<CreateAutomationTriggerRequest | UpdateAutomationTriggerRequest> {
  const normalizedDraft = buildAutomationTriggerRequest(draft);
  return {
    method: mode === "create" ? "POST" : "PATCH",
    path: mode === "create" ? "/api/automation/triggers" : "/api/automation/triggers/{id}",
    payload:
      mode === "create" ? normalizedDraft : automationTriggerUpdateFromDraft(normalizedDraft),
  };
}
