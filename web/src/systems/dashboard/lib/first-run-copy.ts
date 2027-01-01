import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";

import { formatFileSize } from "@/lib/format-file-size";
import { isSingular } from "@/lib/plural";

import type { FirstTaskGoal, FirstTaskRun } from "../types";

const GOAL_LINE = {
  project: m.dashboard_first_goal_project,
  work: m.dashboard_first_goal_work,
  messages: m.dashboard_first_goal_messages,
} as const satisfies Record<FirstTaskGoal, unknown>;

export function firstRunGoalLine(goal: FirstTaskGoal, locale: Locale = getLocale()): string {
  return GOAL_LINE[goal]({}, { locale });
}

const TASK_LINE = new Map([
  ["project-overview", m.dashboard_first_line_project_overview],
  ["project-next-steps", m.dashboard_first_line_project_next_steps],
  ["project-open-notes", m.dashboard_first_line_project_open_notes],
  ["text-to-plan", m.dashboard_first_line_text_to_plan],
  ["text-to-summary", m.dashboard_first_line_text_to_summary],
  ["text-open-points", m.dashboard_first_line_text_open_points],
  ["draft-reply", m.dashboard_first_line_draft_reply],
  ["summarize-message", m.dashboard_first_line_summarize_message],
  ["unanswered-questions", m.dashboard_first_line_unanswered_questions],
]);

/** One line about a known task. A newer daemon can have a task that this app does not know. */
export function firstTaskLine(taskId: string, locale: Locale = getLocale()): string | null {
  return TASK_LINE.get(taskId)?.({}, { locale }) ?? null;
}

/** What a project task reads: how much of how many files, and the project when it is known. */
export function firstTaskReadsLine(
  {
    count,
    fileBytes,
    projectName,
  }: { count: number; fileBytes: number; projectName: string | null },
  locale: Locale = getLocale()
): string {
  if (count === 0) return m.dashboard_first_no_reads({}, { locale });
  const size = formatFileSize(fileBytes, locale);
  const one = isSingular(count, locale);
  if (projectName === null) {
    return one
      ? m.dashboard_first_one_file({ size }, { locale })
      : m.dashboard_first_many_files({ size, count }, { locale });
  }
  return one
    ? m.dashboard_first_one_file_in_project({ size, project: projectName }, { locale })
    : m.dashboard_first_many_files_in_project({ size, count, project: projectName }, { locale });
}

/** Why the last run has no result. */
export function firstTaskEndedCopy(
  run: Pick<FirstTaskRun, "state" | "failure_code">,
  locale: Locale = getLocale()
): { title: string; detail: string } {
  if (run.state === "interrupted") {
    return {
      title: m.dashboard_first_interrupted({}, { locale }),
      detail: m.dashboard_first_interrupted_detail({}, { locale }),
    };
  }
  const detail = m.dashboard_first_failed_detail({}, { locale });
  if (run.state === "canceled")
    return { title: m.dashboard_first_canceled({}, { locale }), detail };
  return {
    title:
      run.failure_code === "timeout"
        ? m.dashboard_first_timeout({}, { locale })
        : m.dashboard_first_invalid_result({}, { locale }),
    detail,
  };
}
