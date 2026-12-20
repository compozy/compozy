import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
/**
 * The decisions behind "Clean up history" (#1717), as pure functions over the daemon's dry run.
 *
 * Every number the dialog shows counts sessions removed: a child session and a subagent are
 * sessions too, so "Everything" is always at least as large as either of its parts.
 */
import type {
  SessionHistoryCleanupPlan,
  SessionHistoryCleanupRequest,
  SessionHistoryCleanupRun,
} from "../adapters/session-history-cleanup-api";

/**
 * What goes, as checks. `everything` deletes each picked main session with all it holds, so it
 * includes the other two; without it, `children` and `subagents` thin the sessions out and keep
 * the main sessions.
 */
export interface CleanupWhat {
  everything: boolean;
  children: boolean;
  subagents: boolean;
}

/**
 * Which threads are picked, by the day their main session was archived: older than N days,
 * archived before a chosen day, or any. Recent history stays unless the person picks Any time.
 */
export type CleanupRange = "7" | "15" | "30" | "before" | "all";

export interface CleanupOptions {
  what: CleanupWhat;
  range: CleanupRange;
  /** The chosen day for `before`; `null` until picked. */
  before: Date | null;
}

export const DEFAULT_CLEANUP_OPTIONS: CleanupOptions = {
  what: { everything: true, children: true, subagents: true },
  range: "7",
  before: null,
};

export interface CleanupProjectImpact {
  project: string;
  sessions: number;
}

export interface CleanupImpact {
  /** Main sessions deleted (Everything only). */
  sessions: number;
  /** Child sessions deleted. */
  children: number;
  /** Subagent sessions deleted. */
  subagents: number;
  /** Every session the run deletes: the one number the dialog leads with. */
  total: number;
  /** Child sessions kept because they are still in the list or in Later. */
  keptLive: number;
  /** Sessions deleted per project, busiest first; only shown across several projects. */
  projects: readonly CleanupProjectImpact[];
}

export type CleanupChoiceCounts = Record<keyof CleanupWhat, number>;

/** Above this many sessions the person types the count to confirm. */
export const TYPED_CONFIRM_THRESHOLD = 100;

export const CLEANUP_RANGE_ITEMS = (
  locale: Locale
): readonly { value: CleanupRange; label: string }[] => [
  {
    value: "7",
    get label() {
      return m.session_list_7_days_ago({}, { locale });
    },
  },
  {
    value: "15",
    get label() {
      return m.session_list_15_days_ago({}, { locale });
    },
  },
  {
    value: "30",
    get label() {
      return m.session_list_30_days_ago({}, { locale });
    },
  },
  {
    value: "before",
    get label() {
      return m.session_list_before_a_date({}, { locale });
    },
  },
  {
    value: "all",
    get label() {
      return m.session_list_any_time({}, { locale });
    },
  },
];

const DAY_MS = 24 * 60 * 60 * 1000;
const RANGE_DAYS = [7, 15, 30] as const;

/** The list's scope the cleanup runs in: one workspace (or `@user`), or every one. */
export type CleanupScope = { workspaceId: string } | { allWorkspaces: true };

/** The dry-run and start body for the checks, the range, and the list's scope. */
export function cleanupRequest(
  options: CleanupOptions,
  scope: CleanupScope,
  sessionIds?: readonly string[]
): SessionHistoryCleanupRequest {
  const request: SessionHistoryCleanupRequest = {
    ...("allWorkspaces" in scope ? { all_workspaces: true } : { workspace_id: scope.workspaceId }),
    delete: options.what.everything
      ? { everything: true, children: true, subagents: true }
      : { ...options.what },
  };
  if (sessionIds && sessionIds.length > 0) request.session_ids = [...sessionIds];
  switch (options.range) {
    case "all":
      return request;
    case "before":
      return options.before
        ? { ...request, archived_before: options.before.toISOString() }
        : request;
    default:
      return { ...request, older_than_days: Number(options.range) };
  }
}

/** What a dry run counted up to, on the daemon's clock. */
export interface CleanupCount {
  /** The range's resolved cutoff; absent for Any time. */
  archivedBefore?: string;
  /** The instant the dry run read the archive. */
  countedAt: string;
}

/**
 * The start request for what the dialog counted. It is fenced to the dry run's count, so a session
 * archived after it stays even when its main session goes; a relative range is pinned to the
 * cutoff the dry run resolved. A picked day is already a fixed cutoff.
 */
export function confirmedRequest(
  options: CleanupOptions,
  scope: CleanupScope,
  count: CleanupCount | undefined
): SessionHistoryCleanupRequest {
  const request = cleanupRequest(options, scope);
  if (!count) return request;
  const fenced: SessionHistoryCleanupRequest = { ...request, counted_at: count.countedAt };
  if (options.range === "before" || options.range === "all" || !count.archivedBefore) return fenced;
  delete fenced.older_than_days;
  return { ...fenced, archived_before: count.archivedBefore };
}

/** The run cleaned the list's own scope: the same project, or All projects. */
export function runInScope(run: SessionHistoryCleanupRun, scope: CleanupScope): boolean {
  if ("allWorkspaces" in scope) return Boolean(run.all_workspaces);
  return !run.all_workspaces && run.workspace_id === scope.workspaceId;
}

/** The run's own checks and range, so a dialog reopened mid-run shows what is being deleted. */
export function runCleanupOptions(run: SessionHistoryCleanupRun): CleanupOptions {
  const what = run.delete.everything
    ? { everything: true, children: true, subagents: true }
    : { ...run.delete };
  if (!run.archived_before) return { what, range: "all", before: null };
  const before = new Date(run.archived_before);
  const days = Math.round((new Date(run.started_at).getTime() - before.getTime()) / DAY_MS);
  const preset = RANGE_DAYS.find(value => value === days);
  return preset
    ? { what, range: String(preset) as CleanupRange, before: null }
    : { what, range: "before", before };
}

/** The dry run as the dialog's impact; projects are named, busiest first. */
export function cleanupImpactFromPlan(
  plan: SessionHistoryCleanupPlan,
  projectName: (workspaceId: string) => string
): CleanupImpact {
  return {
    sessions: plan.counts.sessions,
    children: plan.counts.children,
    subagents: plan.counts.subagents,
    total: plan.counts.total,
    keptLive: plan.kept_live,
    projects: plan.workspaces.map(item => ({
      project: projectName(item.workspace_id),
      sessions: item.total,
    })),
  };
}

export const EMPTY_CLEANUP_IMPACT: CleanupImpact = {
  sessions: 0,
  children: 0,
  subagents: 0,
  total: 0,
  keptLive: 0,
  projects: [],
};

export function nothingChecked(what: CleanupWhat): boolean {
  return !what.everything && !what.children && !what.subagents;
}

/** Whether the options can be previewed at all: something checked, and a day when one is due. */
export function cleanupPreviewable(options: CleanupOptions): boolean {
  return !nothingChecked(options.what) && (options.range !== "before" || options.before !== null);
}

export function plural(count: number, one: string, many: string, locale: Locale): string {
  return `${count.toLocaleString(locale)} ${count === 1 ? one : many}`;
}

const DAY_FORMAT = {
  en: new Intl.DateTimeFormat("en", { month: "short", day: "numeric" }),
  "pt-BR": new Intl.DateTimeFormat("pt-BR", { month: "short", day: "numeric" }),
};

export function formatCleanupDay(day: Date, locale: Locale): string {
  return DAY_FORMAT[locale].format(day);
}

/** "Before a date" means before that day starts here, whatever time the picker carried. */
export function cleanupDay(day: Date): Date {
  return new Date(day.getFullYear(), day.getMonth(), day.getDate());
}

/** The range as a sentence's tail: " more than 7 days ago", " before Nov 3", "". */
export function rangePhrase(options: CleanupOptions, locale: Locale): string {
  switch (options.range) {
    case "all":
      return "";
    case "before":
      return options.before
        ? m.session_list_before_value(
            { value: formatCleanupDay(options.before, locale) },
            { locale }
          )
        : "";
    default:
      return m.session_list_more_than_range_days_ago({ range: options.range }, { locale });
  }
}

/** What the range keeps, said plainly under the choice. */
export function rangeKeeps(options: CleanupOptions, locale: Locale): string {
  switch (options.range) {
    case "all":
      return m.session_list_every_archived_session_counts_however_recent({}, { locale });
    case "before":
      return options.before
        ? m.session_list_everything_archived_on_or_after_value_stays(
            {
              value: formatCleanupDay(options.before, locale),
            },
            { locale }
          )
        : m.session_list_sessions_archived_before_the_day_you_pick({}, { locale });
    default:
      return m.session_list_everything_archived_in_the_last_range_days_stays(
        {
          range: options.range,
        },
        { locale }
      );
  }
}

/** The primary action carries the same number as the headline, so it doubles as confirmation. */
export function cleanupActionLabel(impact: Pick<CleanupImpact, "total">, locale: Locale): string {
  return m.session_list_delete_value(
    {
      value: plural(
        impact.total,
        m.session_list_session({}, { locale }),
        m.session_list_sessions({}, { locale }),
        locale
      ),
    },
    { locale }
  );
}

export function cleanupHeadline(impact: CleanupImpact, locale: Locale): string {
  return m.session_list_value_will_be_deleted(
    {
      value: plural(
        impact.total,
        m.session_list_session({}, { locale }),
        m.session_list_sessions({}, { locale }),
        locale
      ),
    },
    { locale }
  );
}

/** The parts behind the headline, what stays, and the one warning; zero parts never pad it. */
export function cleanupDetail(
  what: CleanupWhat,
  impact: CleanupImpact,
  kept = "",
  locale: Locale
): string {
  const parts: string[] = [];
  if (impact.sessions > 0) {
    parts.push(
      plural(
        impact.sessions,
        m.session_list_archived_session({}, { locale }),
        m.session_list_archived_sessions({}, { locale }),
        locale
      )
    );
  }
  if (impact.children > 0)
    parts.push(
      plural(
        impact.children,
        m.session_list_child_session({}, { locale }),
        m.session_list_child_sessions({}, { locale }),
        locale
      )
    );
  if (impact.subagents > 0)
    parts.push(
      plural(
        impact.subagents,
        m.session_list_subagent({}, { locale }),
        m.session_list_subagents({}, { locale }),
        locale
      )
    );
  const sentences: string[] = [];
  if (parts.length > 1) {
    sentences.push(
      m.session_list_items_and_last(
        {
          items: parts.slice(0, -1).join(", "),
          last: parts.at(-1) ?? "",
        },
        { locale }
      )
    );
  }
  if (!what.everything) {
    sentences.push(
      what.children
        ? m.session_list_the_main_sessions_stay({}, { locale })
        : m.session_list_the_main_sessions_and_child_sessions_stay({}, { locale })
    );
  }
  if (kept) sentences.push(kept);
  sentences.push(m.session_list_deleted_sessions_cant_be_brought_back({}, { locale }));
  return sentences.join(" ");
}

/** Why nothing matches, in the person's own terms. */
export function emptyReason(options: CleanupOptions, locale: Locale): string {
  if (nothingChecked(options.what)) return m.session_list_choose_what_to_delete({}, { locale });
  if (options.range === "before" && !options.before)
    return m.session_list_pick_a_date_to_see_what_goes({}, { locale });
  const range = rangePhrase(options, locale);
  if (options.what.everything) {
    return range
      ? m.session_list_no_sessions_were_archived_range({ range }, { locale })
      : m.session_list_nothing_is_archived_yet({}, { locale });
  }
  const has =
    options.what.children && options.what.subagents
      ? m.session_list_child_sessions_or_subagents({}, { locale })
      : options.what.children
        ? m.session_list_child_sessions({}, { locale })
        : m.session_list_subagents({}, { locale });
  return range
    ? m.session_list_no_session_archived_range_has_has({ range, has }, { locale })
    : m.session_list_no_archived_session_has_has({ has }, { locale });
}

/** The success toast: what went, in one sentence. */
export function deletedSentence(deleted: number, scopeName: string, locale: Locale): string {
  return m.session_list_deleted_value_from_scope_name(
    {
      value: plural(
        deleted,
        m.session_list_session({}, { locale }),
        m.session_list_sessions({}, { locale }),
        locale
      ),
      scope_name: scopeName,
    },
    { locale }
  );
}

/** The toast after a stop: what went before it stopped. */
export function stoppedSentence(
  run: Pick<SessionHistoryCleanupRun, "deleted" | "total">,
  locale: Locale
): string {
  return m.session_list_stopped_after_deleting_value_of_detail1(
    {
      value: run.deleted.toLocaleString(locale),
      detail1: plural(
        run.total,
        m.session_list_session({}, { locale }),
        m.session_list_sessions({}, { locale }),
        locale
      ),
    },
    { locale }
  );
}

/** The typed confirmation matches when its digits spell the count, separators aside. */
export function typedMatches(value: string, total: number): boolean {
  return value.replace(/\D/g, "") === String(total);
}

/** Where the run is: choosing, deleting, or how a failed run ended. Success closes the dialog. */
export type CleanupPhase =
  | { kind: "form" }
  | { kind: "deleting"; done: number; total: number }
  | {
      kind: "partial";
      /** Sessions the run set out to delete, and how many went. */
      total: number;
      deleted: number;
      /** Every thread that kept sessions; `failed` lists the first 100 of them. */
      failedThreads: number;
      failed: readonly CleanupFailure[];
    }
  | { kind: "failed"; reason: string };

export interface CleanupFailure {
  sessionId: string;
  title: string;
  reason: string;
}

/**
 * The dialog's phase for the profile's latest run. A finished run only shows when it kept
 * sessions it meant to delete, stopped or not; otherwise it ended in a toast and the dialog
 * returns to its form.
 */
export function cleanupPhase(
  run: SessionHistoryCleanupRun | null | undefined,
  locale: Locale = getLocale()
): CleanupPhase {
  if (!run) return { kind: "form" };
  switch (run.state) {
    case "running":
      return { kind: "deleting", done: run.done, total: run.total };
    case "partial":
    case "stopped":
      if (run.failures.length === 0) return { kind: "form" };
      return {
        kind: "partial",
        total: run.total,
        deleted: run.deleted,
        failedThreads: Math.max(run.failed_threads, run.failures.length),
        failed: run.failures.map(failure => ({
          sessionId: failure.session_id,
          title: failure.title || failure.session_id,
          reason: failure.message,
        })),
      };
    case "failed":
      return {
        kind: "failed",
        reason:
          run.failures[0]?.message ??
          m.session_list_the_sessions_couldnt_be_deleted({}, { locale }),
      };
    default:
      return { kind: "form" };
  }
}
