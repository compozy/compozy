import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/**
 * Readiness of an editor draft (the sentence bar's Ready / Needs a fix and the
 * primary action) plus the Options fold summary. Pure: the form hook feeds the
 * clock, the Loop availability and the cleared-days flag.
 */

import type { AutomationCatchUpPolicy } from "../types";
import {
  automationFormDoes,
  automationFormEvent,
  type AutomationFormDraft,
} from "./automation-form-draft";
import { scheduleDeliveryMode } from "./automation-drafts";
import { humanizeFireWindow } from "./automation-formatters";
import { scheduleReadout } from "./automation-form-schedule";
import { incompleteRuleRows } from "./automation-filter-rules";
import { checkProblem } from "./automation-precheck";
import { SOURCE_CHANGED, templateReady } from "./automation-trigger-templates";
import { localInputToDate } from "./cron-engine";
import { parseEventSelection } from "./trigger-event-id";

export interface AutomationFormReadinessContext {
  mode: "create" | "edit";
  now: number;
  daysCleared: boolean;
  loopCompatible: boolean;
  /** The schedule the edited automation was saved with; unchanged, the daemon accepts it again. */
  savedSchedule?: AutomationFormDraft["schedule"];
  /** The linked action is not in HEARTBEAT.md anymore. */
  actionMissing?: boolean;
}

function locationValid(draft: AutomationFormDraft): boolean {
  return draft.start === "webhook" || draft.scope === "global" || Boolean(draft.workspace_id);
}

/** An unchanged schedule stays valid, also when its time is past or the form cannot read it. */
function keepsSavedSchedule(
  draft: AutomationFormDraft,
  ctx: AutomationFormReadinessContext
): boolean {
  const saved = ctx.savedSchedule;
  if (ctx.mode !== "edit" || !saved || ctx.daysCleared) return false;
  const { mode, expr, interval, time } = draft.schedule;
  return (
    mode === saved.mode && expr === saved.expr && interval === saved.interval && time === saved.time
  );
}

function startValid(
  draft: AutomationFormDraft,
  ctx: AutomationFormReadinessContext,
  locale = getLocale()
): boolean {
  if (draft.start === "schedule") {
    return (
      keepsSavedSchedule(draft, ctx) ||
      scheduleReadout(
        draft.schedule,
        ctx.now,
        {
          daysCleared: ctx.daysCleared,
          timeZone: draft.schedule.timezone?.trim() || undefined,
        },
        locale
      ).valid
    );
  }
  if (draft.start === "webhook") {
    const hasIds = Boolean(draft.endpoint_slug?.trim()) && Boolean(draft.webhook_id?.trim());
    return ctx.mode === "create" ? hasIds && Boolean(draft.webhook_secret_value?.trim()) : hasIds;
  }
  const event = automationFormEvent(draft);
  if (event === SOURCE_CHANGED) return templateReady(draft, draft.scope === "workspace");
  const selection = parseEventSelection(event, locale);
  if (selection.catalogId === "" || event !== event.trim()) return false;
  if (selection.family === "hook") {
    return selection.hookName !== "" && selection.hookName === selection.hookName.trim();
  }
  if (selection.family === "ext") {
    return selection.extExt.trim() !== "" && selection.extEvent.trim() !== "";
  }
  return true;
}

export type ConditionProblem = "empty" | "duplicate";

/** Each condition row that can't be saved: a blank field or value, or a field used twice. */
export function incompleteConditionRows(
  conditions: AutomationFormDraft["conditions"]
): Map<number, ConditionProblem> {
  const problems = new Map<number, ConditionProblem>();
  const seen = new Set<string>();
  conditions.forEach((condition, index) => {
    const key = condition.key.trim();
    if (key === "" || condition.value.trim() === "") {
      problems.set(index, "empty");
    } else if (seen.has(key)) {
      problems.set(index, "duplicate");
    }
    if (key !== "") seen.add(key);
  });
  return problems;
}

/** The rules of a ready trigger do not apply to a link, so they cannot block it. */
function rulesValid(draft: AutomationFormDraft): boolean {
  if (!draft.rules || (draft.template_id && draft.start !== "event")) return true;
  return incompleteRuleRows(draft.rules).size === 0;
}

function requiredReadsValid(draft: AutomationFormDraft): boolean {
  if (draft.start !== "schedule" || !draft.required_reads || draft.required_reads.length === 0) {
    return true;
  }
  return draft.required_reads.every(read => read.id.trim() !== "" && read.tool.trim() !== "");
}

function expiresAtValid(draft: AutomationFormDraft): boolean {
  if (draft.start !== "schedule" || !draft.expires_at) return true;
  const expires = new Date(draft.expires_at);
  if (Number.isNaN(expires.getTime())) return false;
  const at = draft.schedule.mode === "at" ? localInputToDate(draft.schedule.time ?? "") : null;
  return !at || expires.getTime() > at.getTime();
}

function targetValid(draft: AutomationFormDraft, ctx: AutomationFormReadinessContext): boolean {
  const does = automationFormDoes(draft);
  if (does === "loop") {
    const loopWorkspaceId = draft.loop_target?.workspace_id ?? "";
    const loopWorkspaceValid =
      loopWorkspaceId !== "" &&
      (draft.scope === "global" ||
        draft.start === "webhook" ||
        loopWorkspaceId === (draft.workspace_id ?? ""));
    return Boolean(draft.loop_target?.loop_name.trim()) && ctx.loopCompatible && loopWorkspaceValid;
  }
  if (does === "always-on") {
    return (
      draft.agent_name.trim() !== "" &&
      ((draft.start === "schedule" && scheduleDeliveryMode(draft.delivery_mode) !== "act") ||
        (draft.prompt ?? "").trim() !== "") &&
      !ctx.actionMissing &&
      requiredReadsValid(draft) &&
      expiresAtValid(draft)
    );
  }
  return draft.agent_name.trim() !== "" && (draft.prompt ?? "").trim() !== "";
}

/** True when the draft can be saved as written. */
export function automationFormReady(
  draft: AutomationFormDraft,
  ctx: AutomationFormReadinessContext,
  locale = getLocale()
): boolean {
  const conditionsValid =
    draft.start === "schedule"
      ? checkProblem(draft.precheck, draft.scope === "workspace") === null
      : incompleteConditionRows(draft.conditions).size === 0 && rulesValid(draft);
  return (
    draft.name.trim() !== "" &&
    locationValid(draft) &&
    startValid(draft, ctx, locale) &&
    conditionsValid &&
    targetValid(draft, ctx)
  );
}

const missedRunsSummaryForLocale = (
  locale = getLocale()
): Record<AutomationCatchUpPolicy, string> => ({
  skip_missed: m.automation_skip_missed_2({}, { locale }),
  coalesce: m.automation_catch_up_once_2({}, { locale }),
  replay: m.automation_run_every_missed({}, { locale }),
  run_once_on_catchup: m.automation_run_once_then_continue_2({}, { locale }),
});

/** Options fold summary: `No retries · up to 12/hour · skip missed · on`. */
export function automationOptionsSummary(draft: AutomationFormDraft, locale = getLocale()): string {
  const retry =
    draft.retry?.strategy !== "backoff"
      ? m.automation_no_retries({}, { locale })
      : m.automation_up_to_max_retries_value(
          {
            max_retries: draft.retry.max_retries,
            value:
              draft.retry.max_retries === 1
                ? m.automation_retry_2({}, { locale })
                : m.automation_retries({}, { locale }),
          },
          { locale }
        );
  const limit = draft.fire_limit ?? { max: 12, window: "1h" };
  const parts = [
    retry,
    m.automation_up_to_max_value(
      { max: limit.max, value: humanizeFireWindow(limit.window, locale) },
      { locale }
    ),
  ];
  if (draft.start === "schedule" && draft.schedule.mode !== "at") {
    const policy = draft.schedule.catch_up_policy;
    const loopDefault = automationFormDoes(draft) === "loop" && !policy;
    parts.push(
      loopDefault
        ? m.automation_loop_default_for_missed({}, { locale })
        : missedRunsSummaryForLocale(locale)[policy ?? "skip_missed"]
    );
  }
  parts.push(
    (draft.enabled ?? true) ? m.automation_on_3({}, { locale }) : m.automation_off_2({}, { locale })
  );
  return parts.join(" · ");
}
