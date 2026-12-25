import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/**
 * Operator-facing runtime facts for the automation Inspect sheet.
 *
 * The detail page speaks plain language; Inspect keeps the daemon's terms. A
 * job shows its kind, scheduler state and fire bookkeeping (the old job page's
 * advanced details); a trigger shows its dispatch facts and a sample event
 * rebuilt from the definition and the catalog fixture the create flow previews.
 */

import { getEventDef, type TriggerEnvelope } from "./trigger-catalog";
import { parseEventSelection } from "./trigger-event-id";
import { triggerFilterEntries } from "./trigger-filter";
import { projectAutomationTarget } from "./automation-target";
import { isRetiredAutomationTarget } from "./automation-sentence";
import { isAutomationTrigger, type AutomationEntity } from "./automation-entity";
import type { AutomationJob, AutomationRetry, AutomationTrigger } from "../types";

export interface AutomationDiagnosticTile {
  id: string;
  label: string;
  value: string;
  /** Scheduler registration renders a status dot beside the word. */
  tone?: "success" | "faint";
}

function targetTile(entity: AutomationEntity): string {
  if (isRetiredAutomationTarget(entity)) {
    const label = !isAutomationTrigger(entity)
      ? entity.task?.title?.trim() || entity.name
      : entity.name;
    return `retired_target · ${label}`;
  }
  const target = projectAutomationTarget(entity);
  return target.kind === "loop" ? `loop · ${target.loopName}` : `agent · ${target.agentName}`;
}

/** Raw dispatch-retry internals, the shape the inspection surface exists for. */
function retryTile(retry: AutomationRetry): string {
  if (retry.strategy === "none") return "none";
  return `backoff · ${retry.max_retries} · ${retry.base_delay}`;
}

function jobDiagnostics(job: AutomationJob, locale = getLocale()): AutomationDiagnosticTile[] {
  const scheduler = job.scheduler;
  return [
    {
      id: "kind",
      label: m.automation_kind({}, { locale }),
      value: `job · ${job.schedule?.mode ?? "manual"}`,
    },
    {
      id: "source-scope",
      label: m.automation_source_scope({}, { locale }),
      value: `${job.source} · ${job.scope}`,
    },
    {
      id: "scheduler",
      label: m.automation_scheduler({}, { locale }),
      value: scheduler?.registered
        ? m.automation_registered({}, { locale })
        : m.automation_not_registered({}, { locale }),
      tone: scheduler?.registered ? "success" : "faint",
    },
    {
      id: "missed",
      label: m.automation_times_missed({}, { locale }),
      value: String(scheduler?.misfire_count ?? 0),
    },
    {
      id: "last-fire",
      label: m.automation_last_fire_id({}, { locale }),
      value: scheduler?.last_fire_id || "—",
    },
    { id: "target", label: m.automation_target({}, { locale }), value: targetTile(job) },
  ];
}

function triggerDiagnostics(
  trigger: AutomationTrigger,
  locale = getLocale()
): AutomationDiagnosticTile[] {
  const isWebhook = trigger.event === "webhook";
  return [
    { id: "kind", label: m.automation_kind({}, { locale }), value: `trigger · ${trigger.event}` },
    {
      id: "source-scope",
      label: m.automation_source_scope({}, { locale }),
      value: `${trigger.source} · ${trigger.scope}`,
    },
    { id: "id", label: m.automation_id({}, { locale }), value: trigger.id },
    { id: "target", label: m.automation_target({}, { locale }), value: targetTile(trigger) },
    isWebhook
      ? {
          id: "secret",
          label: m.automation_signing_secret({}, { locale }),
          value: trigger.webhook_secret_present
            ? m.automation_secret_present({}, { locale })
            : m.automation_secret_absent({}, { locale }),
        }
      : { id: "retry", label: m.automation_retry({}, { locale }), value: retryTile(trigger.retry) },
  ];
}

/** Six-ish tiles: identity, provenance, and the runtime facts that differ by kind. */
export function buildAutomationDiagnostics(
  entity: AutomationEntity,
  locale = getLocale()
): AutomationDiagnosticTile[] {
  return isAutomationTrigger(entity)
    ? triggerDiagnostics(entity, locale)
    : jobDiagnostics(entity, locale);
}

function jobNote(job: AutomationJob, locale = getLocale()): string[] {
  const schedule = job.schedule;
  const parts: string[] = [];
  if (schedule?.mode === "cron" && schedule.expr)
    parts.push(m.automation_expression_expr({ expr: schedule.expr }, { locale }));
  if (schedule?.mode === "every" && schedule.interval)
    parts.push(m.automation_every_interval({ interval: schedule.interval }, { locale }));
  if (schedule?.mode === "at" && schedule.time)
    parts.push(m.automation_at_time({ time: schedule.time }, { locale }));
  const catchUp = job.scheduler?.catch_up_policy ?? schedule?.catch_up_policy;
  if (catchUp) parts.push(m.automation_catch_up_catchup({ catchUp }, { locale }));
  const grace = job.scheduler?.misfire_grace_seconds ?? schedule?.misfire_grace_seconds;
  if (grace !== undefined) parts.push(m.automation_grace_grace_s({ grace }, { locale }));
  parts.push(
    m.automation_fire_limit_max_window_2(
      { max: job.fire_limit.max, window: job.fire_limit.window },
      { locale }
    )
  );
  return [`${parts.join(" · ")}.`];
}

function triggerNote(trigger: AutomationTrigger, locale = getLocale()): string[] {
  const parts: string[] = [];
  if (trigger.event === "webhook" && trigger.endpoint_slug && trigger.webhook_id) {
    parts.push(
      m.automation_slug_endpoint_slug_id_webhook_id(
        { endpoint_slug: trigger.endpoint_slug, webhook_id: trigger.webhook_id },
        { locale }
      )
    );
  }
  const entries = triggerFilterEntries(trigger);
  if (entries.length > 0) {
    parts.push(
      m.automation_filter_value(
        {
          value: entries
            .map(([key, value]) => `${key}=${value}`)
            .join(m.automation_and_2({}, { locale })),
        },
        { locale }
      )
    );
  }
  const target = projectAutomationTarget(trigger);
  if (target.kind === "loop") {
    const mapping = Object.entries(target.inputMapping);
    if (mapping.length > 0) {
      parts.push(
        m.automation_mapping_value(
          { value: mapping.map(([key, path]) => `${key} ← ${path}`).join(", ") },
          { locale }
        )
      );
    }
  }
  parts.push(
    m.automation_fire_limit_max_window(
      { max: trigger.fire_limit.max, window: trigger.fire_limit.window },
      { locale }
    )
  );
  return parts;
}

/** Optional persisted details plus the target-kind contract, joined into one quiet line. */
export function buildAutomationDiagnosticsNote(
  entity: AutomationEntity,
  locale = getLocale()
): string {
  const parts = isAutomationTrigger(entity) ? triggerNote(entity, locale) : jobNote(entity, locale);
  return [...parts, m.automation_target_kind_cant_change_after_create({}, { locale })].join(" ");
}

/** Sheet description: whose runtime fields these are, in the daemon's noun. */
export function automationInspectDescription(
  entity: AutomationEntity,
  locale = getLocale()
): string {
  const noun = isAutomationTrigger(entity)
    ? m.automation_a_trigger({}, { locale })
    : m.automation_a_job({}, { locale });
  const secret =
    isAutomationTrigger(entity) && entity.event === "webhook"
      ? m.automation_the_signing_secret_is_write_only_so_this({}, { locale })
      : "";
  return m.automation_runtime_fields_for_name_this_is_noun_in(
    { name: entity.name, noun, secret },
    { locale }
  );
}

/** The scheduler state JSON a job's second tab shows; `null` before the scheduler reports. */
export function formatSchedulerState(job: AutomationJob): string {
  return JSON.stringify(job.scheduler ?? null, null, 2);
}

export interface TriggerEnvelopeSample extends Omit<TriggerEnvelope, "data" | "scope" | "source"> {
  data: Record<string, unknown>;
  scope: string;
  source: string;
}

function setNestedValue(target: Record<string, unknown>, path: string[], value: string): void {
  let cursor = target;
  path.forEach((segment, index) => {
    if (index === path.length - 1) {
      cursor[segment] = value;
      return;
    }
    const existing = cursor[segment];
    const next =
      typeof existing === "object" && existing !== null && !Array.isArray(existing)
        ? { ...(existing as Record<string, unknown>) }
        : {};
    cursor[segment] = next;
    cursor = next;
  });
}

/**
 * A sample activation envelope for this trigger: the catalog payload overlaid
 * with every exact-match filter path and the current webhook identity.
 */
export function buildTriggerEnvelopeSample(
  trigger: AutomationTrigger,
  locale = getLocale()
): TriggerEnvelopeSample {
  const selection = parseEventSelection(trigger.event, locale);
  const def = getEventDef(selection.catalogId, locale);
  const envelope: TriggerEnvelopeSample = {
    kind: trigger.event,
    scope: trigger.scope,
    workspace_id: trigger.scope === "workspace" ? (trigger.workspace_id ?? "") : "",
    source: def?.sample.source ?? "observer",
    data: structuredClone(def?.sample.data ?? {}),
  };
  for (const [path, value] of triggerFilterEntries(trigger)) {
    if (path === "kind" || path === "scope" || path === "workspace_id" || path === "source") {
      envelope[path] = value;
      continue;
    }
    if (path.startsWith("data.")) setNestedValue(envelope.data, path.slice(5).split("."), value);
  }
  if (trigger.event === "webhook") {
    if (trigger.endpoint_slug) envelope.data.endpoint_slug = trigger.endpoint_slug;
    if (trigger.webhook_id) envelope.data.webhook_id = trigger.webhook_id;
    if (trigger.endpoint_slug && trigger.webhook_id) {
      envelope.data.endpoint = `${trigger.endpoint_slug}--${trigger.webhook_id}`;
    }
  }
  return envelope;
}

/** Pretty-printed sample for the Sample event pane's code block. */
export function formatTriggerEnvelope(trigger: AutomationTrigger, locale = getLocale()): string {
  return JSON.stringify(buildTriggerEnvelopeSample(trigger, locale), null, 2);
}
