import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_composer";
import { mobile_errors_computer_no_answer } from "@compozy/i18n/messages/mobile_errors";

import { toComputerApiError } from "@/data/api-error";
import type { SessionSummary } from "@/data/sessions";

export type RepairFailure = "busy" | "changed" | "offline" | "computer" | "failed";

export function repairFailure(cause: unknown): RepairFailure {
  const { code, status } = toComputerApiError(cause);
  if (status === 0) return "offline";
  if (code === "operation_not_allowed_for_device_kind") return "computer";
  if (code === "session_worktree_conflict") return "changed";
  if (code === "session_busy" || code === "worktree_operation_in_progress") return "busy";
  return "failed";
}

const FAILURE = {
  busy: m.mobile_composer_worktree_busy,
  changed: m.mobile_composer_worktree_changed,
  offline: mobile_errors_computer_no_answer,
  computer: m.mobile_composer_worktree_computer,
  failed: m.mobile_composer_worktree_failed,
};

export function repairFailureText(failure: RepairFailure, locale: Locale) {
  return FAILURE[failure]({}, { locale });
}

export function worktreeName(summary: SessionSummary) {
  const lead = summary.linked_work?.lead;
  const name =
    summary.worktree_name ??
    (lead?.worktree_id === summary.worktree_id ? lead?.worktree_name : undefined);
  return name && name !== summary.worktree_id && !/[\\/]/u.test(name) ? name : undefined;
}

export function missingWorktreeText(name: string | undefined, locale: Locale) {
  return name
    ? m.mobile_composer_worktree_named({ name }, { locale })
    : m.mobile_composer_worktree_missing({}, { locale });
}
