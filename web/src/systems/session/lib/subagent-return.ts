import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_subagents";
import { localeFormatter } from "@compozy/ui";

import type {
  SubagentCodeReturnView,
  SubagentFileReturnView,
  SubagentView,
} from "../components/subagents/types";
import { formatFileSize } from "@/lib/format-file-size";
import { isSingular } from "@/lib/plural";

/** `warning`: the operator has something to do or to know. `pending`: the part is on its way. */
export type SubagentReturnTone = "plain" | "warning" | "pending";

export interface SubagentReturnLine {
  text: string;
  tone: SubagentReturnTone;
}

/** One part of a result, as the detail of the subagent shows it. */
export interface SubagentReturnGroupView {
  /** The state of the part, then what else the operator must know. */
  lines: SubagentReturnLine[];
  /** The first names and the count of all files; `null` without files. */
  files: { names: readonly string[]; total: number } | null;
  skipped: { path: string; reason: string }[];
  /** Where the part is now, with a copy control; `null` when nothing came back. */
  location: { label: string; copyLabel: string; value: string } | null;
  /** `Until {date}` beside Try again; `null` when no other try is possible. */
  retryUntil: string | null;
}

const dayFormatter = localeFormatter(Intl.DateTimeFormat, {
  month: "short",
  day: "numeric",
});

const plain = (text: string): SubagentReturnLine => ({ text, tone: "plain" });
const warning = (text: string): SubagentReturnLine => ({ text, tone: "warning" });
const pending = (text: string): SubagentReturnLine => ({ text, tone: "pending" });

function commitsText(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.session_subagents_count_commits_one({ count }, { locale })
    : m.session_subagents_count_commits_other({ count }, { locale });
}

function changedFilesText(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.session_subagents_count_changed_files_one({ count }, { locale })
    : m.session_subagents_count_changed_files_other({ count }, { locale });
}

function filesText(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.session_subagents_count_files_one({ count }, { locale })
    : m.session_subagents_count_files_other({ count }, { locale });
}

function uncommittedText(count: number, computer: string, locale: Locale): string {
  return isSingular(count, locale)
    ? m.session_subagents_uncommitted_stayed_one({ count, computer }, { locale })
    : m.session_subagents_uncommitted_stayed_other({ count, computer }, { locale });
}

/** The daemon sends the last day only while another try is possible. After that day, none is. */
function retryState(expiresAt: string | null, now: number, computer: string, locale: Locale) {
  const last = expiresAt ? Date.parse(expiresAt) : Number.NaN;
  if (!Number.isFinite(last)) return { retryUntil: null, lines: [] };
  if (last <= now) {
    const text = m.session_subagents_return_expired({ computer }, { locale });
    return { retryUntil: null, lines: [plain(text)] };
  }
  const date = dayFormatter(locale).format(last);
  return { retryUntil: m.session_subagents_until_date({ date }, { locale }), lines: [] };
}

function codeStateLines(code: SubagentCodeReturnView, locale: Locale): SubagentReturnLine[] {
  switch (code.state) {
    case "pending":
      return [pending(m.session_subagents_returning_commits({}, { locale }))];
    case "no_commits":
      return [plain(m.session_subagents_no_commits({}, { locale }))];
    case "too_large":
      return [warning(m.session_subagents_code_too_large({}, { locale }))];
    case "failed":
      return [warning(m.session_subagents_code_return_failed({}, { locale }))];
    case "returned": {
      const counts = [
        commitsText(code.commits, locale),
        changedFilesText(code.changed_files_total, locale),
      ].join(" · ");
      return [plain(counts), ...mergeLines(code.merge, locale)];
    }
  }
}

function mergeLines(merge: SubagentCodeReturnView["merge"], locale: Locale): SubagentReturnLine[] {
  if (merge === "conflicts") {
    return [warning(m.session_subagents_conflicts_with_checkout({}, { locale }))];
  }
  return merge === "clean" ? [plain(m.session_subagents_merges_cleanly({}, { locale }))] : [];
}

/** The **Code** group, or `null` for a subagent that sent no commits back. */
export function subagentCodeReturnGroup(
  { code_return: code, computer }: SubagentView,
  now: number,
  locale: Locale
): SubagentReturnGroupView | null {
  if (!code || !computer) return null;
  const retry = retryState(code.expires_at, now, computer.name, locale);
  const returned = code.state === "returned";
  const lines = [...codeStateLines(code, locale), ...retry.lines];
  if (code.uncommitted_files > 0) {
    lines.push(plain(uncommittedText(code.uncommitted_files, computer.name, locale)));
  }
  return {
    lines,
    files:
      returned && code.changed_files.length > 0
        ? { names: code.changed_files, total: code.changed_files_total }
        : null,
    skipped: [],
    location:
      returned && code.ref
        ? {
            label: m.session_subagents_ref({}, { locale }),
            copyLabel: m.session_subagents_copy_ref({}, { locale }),
            value: code.ref,
          }
        : null,
    retryUntil: retry.retryUntil,
  };
}

function fileStateLines(
  files: SubagentFileReturnView,
  computer: string | null,
  locale: Locale
): SubagentReturnLine[] {
  switch (files.state) {
    case "pending":
      return [pending(m.session_subagents_returning_files({}, { locale }))];
    case "no_files":
      return [plain(m.session_subagents_no_files({}, { locale }))];
    case "too_large":
      return [
        warning(
          computer === null
            ? m.session_subagents_files_too_large({}, { locale })
            : m.session_subagents_files_stayed({ computer }, { locale })
        ),
      ];
    case "failed":
      return [warning(m.session_subagents_file_return_failed({}, { locale }))];
    case "returned": {
      const size = formatFileSize(files.bytes, locale);
      return [plain(`${filesText(files.files_total, locale)} · ${size}`)];
    }
  }
}

/** A reason that this app does not know shows as the daemon sent it. */
function skippedReasonText(reason: string, locale: Locale): string {
  switch (reason) {
    case "credential":
      return m.session_subagents_skipped_credential({}, { locale });
    case "link":
      return m.session_subagents_skipped_link({}, { locale });
    case "not_ignored":
      return m.session_subagents_skipped_not_ignored({}, { locale });
    case "agent_configuration":
      return m.session_subagents_skipped_agent_configuration({}, { locale });
    case "committed":
      return m.session_subagents_skipped_committed({}, { locale });
    case "not_requested":
      return m.session_subagents_skipped_not_requested({}, { locale });
    default:
      return reason;
  }
}

/** The **Files** group, or `null` when the call listed no files. A local subagent can have it. */
export function subagentFileReturnGroup(
  { computer, file_return: files }: SubagentView,
  now: number,
  locale: Locale
): SubagentReturnGroupView | null {
  if (!files) return null;
  const name = computer?.name ?? null;
  const retry = retryState(files.expires_at, now, name ?? "", locale);
  return {
    lines: [...fileStateLines(files, name, locale), ...(name === null ? [] : retry.lines)],
    files: files.files.length > 0 ? { names: files.files, total: files.files_total } : null,
    skipped: files.skipped.map(({ path, reason }) => ({
      path,
      reason: skippedReasonText(reason, locale),
    })),
    location: files.path
      ? {
          label: m.session_subagents_folder({}, { locale }),
          copyLabel: m.session_subagents_copy_folder({}, { locale }),
          value: files.path,
        }
      : null,
    retryUntil: retry.retryUntil,
  };
}

/** `3 files skipped`. */
export function skippedFilesText(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.session_subagents_count_skipped_one({ count }, { locale })
    : m.session_subagents_count_skipped_other({ count }, { locale });
}
