import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/** The words for what a check found, why a test failed, and why a trigger turned off. */

import { AutomationApiError } from "../adapters/automation-api-error";
import type { AutomationPrecheckTest, AutomationTrigger } from "../types";
import type { AutomationQuietChecks } from "./automation-run-model";
import { readyTriggerOf } from "./automation-trigger-templates";

export interface CheckTestOutcome {
  /** `start`: a run would start. `quiet`: nothing would start. `problem`: the check did not run. */
  kind: "start" | "quiet" | "problem";
  text: string;
  detail?: string;
}

function changedText(count: number, locale = getLocale()): string {
  if (count <= 0) return m.automation_check_test_changed({}, { locale });
  return new Intl.PluralRules(locale).select(count) === "one"
    ? m.automation_check_test_one_change({ count }, { locale })
    : m.automation_check_test_changes({ count }, { locale });
}

/** What the daemon answered to Test now. A result that this version does not know stays neutral. */
export function checkTestOutcome(
  test: Pick<AutomationPrecheckTest, "result" | "change_count">,
  locale = getLocale()
): CheckTestOutcome {
  switch (test.result) {
    case "changed":
      return { kind: "start", text: changedText(test.change_count, locale) };
    case "baseline":
      return { kind: "quiet", text: m.automation_check_test_baseline({}, { locale }) };
    case "no_change":
      return { kind: "quiet", text: m.automation_check_test_no_change({}, { locale }) };
    case "filtered":
      return { kind: "quiet", text: m.automation_check_test_filtered({}, { locale }) };
    case "pending":
      return { kind: "quiet", text: m.automation_check_test_pending({}, { locale }) };
    case "check_failed":
      return { kind: "problem", text: m.automation_check_test_failed({}, { locale }) };
    default:
      return { kind: "quiet", text: m.automation_check_test_other({}, { locale }) };
  }
}

/** Why a test failed. The two refusals that the person can repair say how. */
export function checkTestFailure(error: unknown, locale = getLocale()): CheckTestOutcome {
  const code = error instanceof AutomationApiError ? error.code : undefined;
  if (code === "precheck_private_address") {
    return {
      kind: "problem",
      text: m.automation_check_private_address({}, { locale }),
      detail: m.automation_check_private_address_hint({}, { locale }),
    };
  }
  if (code === "precheck_not_approved") {
    return {
      kind: "problem",
      text: m.automation_check_not_approved({}, { locale }),
      detail: m.automation_check_not_approved_hint({}, { locale }),
    };
  }
  const message = error instanceof Error ? error.message.trim() : "";
  const text = m.automation_check_test_failed({}, { locale });
  return message === "" || message === text
    ? { kind: "problem", text }
    : { kind: "problem", text, detail: message };
}

/** `Checked 47 times since Dec 31, 2026, 15:30`. */
export function describeQuietChecks(quiet: AutomationQuietChecks, locale = getLocale()): string {
  const { count } = quiet;
  const one = new Intl.PluralRules(locale).select(count) === "one";
  const since = quiet.since ? new Date(quiet.since) : null;
  if (!since || Number.isNaN(since.getTime())) {
    return one
      ? m.automation_checked_one_time({ count }, { locale })
      : m.automation_checked_times({ count }, { locale });
  }
  const time = new Intl.DateTimeFormat(locale, {
    dateStyle: "medium",
    timeStyle: "short",
    hourCycle: "h23",
  }).format(since);
  return one
    ? m.automation_checked_one_time_since({ count, time }, { locale })
    : m.automation_checked_times_since({ count, time }, { locale });
}

export interface TriggerOffReason {
  text: string;
  /** The person can add the extension again. */
  needsExtension: boolean;
}

/** Why a trigger turned itself off, or `null` when a person did it. */
export function triggerOffReason(
  trigger: AutomationTrigger,
  locale = getLocale()
): TriggerOffReason | null {
  if (trigger.enabled || !trigger.disabled_reason) return null;
  if (trigger.disabled_reason !== "source_kind_unavailable") {
    return { text: m.automation_off_other_reason({}, { locale }), needsExtension: false };
  }
  return {
    text:
      readyTriggerOf(trigger) === "github.issue_opened"
        ? m.automation_off_github_extension({}, { locale })
        : m.automation_off_extension({}, { locale }),
    needsExtension: true,
  };
}
