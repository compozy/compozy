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
import { humanizeFireWindow } from "./automation-formatters";
import { scheduleReadout } from "./automation-form-schedule";
import { parseEventSelection } from "./trigger-event-id";

export interface AutomationFormReadinessContext {
  mode: "create" | "edit";
  now: number;
  daysCleared: boolean;
  loopCompatible: boolean;
  /** The one-shot time the edited automation was saved with; unchanged, it may be past. */
  savedAtTime?: string;
}

function locationValid(draft: AutomationFormDraft): boolean {
  return draft.start === "webhook" || draft.scope === "global" || Boolean(draft.workspace_id);
}

function startValid(
  draft: AutomationFormDraft,
  ctx: AutomationFormReadinessContext,
  locale = getLocale()
): boolean {
  if (draft.start === "schedule") {
    const keptPastAt =
      ctx.mode === "edit" &&
      draft.schedule.mode === "at" &&
      ctx.savedAtTime !== undefined &&
      draft.schedule.time === ctx.savedAtTime;
    return (
      keptPastAt ||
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
  if (draft.schedule.mode === "at" && draft.schedule.time) {
    const at = new Date(draft.schedule.time);
    if (!Number.isNaN(at.getTime()) && expires.getTime() <= at.getTime()) return false;
  }
  return true;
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
      (draft.start === "schedule" || (draft.prompt ?? "").trim() !== "") &&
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
    draft.start === "schedule" || incompleteConditionRows(draft.conditions).size === 0;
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
