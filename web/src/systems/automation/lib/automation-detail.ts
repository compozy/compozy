import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/**
 * Detail-page derivations shared by both daemon entities: the Starts row of a
 * schedule (headline, faint line, next runs), the pause line, the delete
 * consequence, and the plain words the head and rail use. Pure derivation.
 */

import { parseCronFields } from "@compozy/ui/lib/schedule-cron";

import {
  formatOnceAt,
  toNextRuns,
  zoneLabel,
  type AutomationNextRun,
} from "./automation-schedule-time";
import { automationStartOf, capitalize, isRetiredAutomationTarget } from "./automation-sentence";
import { isAutomationTrigger, type AutomationEntity } from "./automation-entity";
import type { AutomationDoes, AutomationStart, SentenceContext } from "./automation-sentence";
import { projectAutomationTarget } from "./automation-target";
import { cronNext, humanCron } from "./cron-engine";
import { describeFailurePause, humanizeFireWindow } from "./automation-formatters";
import type { AutomationJob, AutomationRun } from "../types";

export interface ScheduleStarts {
  headline: string;
  /** Faint line: days, zone and the raw expression, or the `every` / past `at` note. */
  sub: string;
  /** Raw cron expression shown as code inside `sub`; absent for `every` / `at`. */
  expression: string | null;
  /** Upcoming fire times; empty when Off, past, or counted from turn-on. */
  nextRuns: AutomationNextRun[];
}

const DETAIL_NEXT_RUNS = 3;

/** `Monday to Friday` / `Saturday and Sunday` for the two day sets that read better spelled out. */
function dayRangePhrase(expr: string, locale = getLocale()): string | null {
  const fields = parseCronFields(expr);
  if (!fields?.domWildcard) return null;
  const days = [...fields.daysOfWeek].sort((left, right) => left - right).join(",");
  if (days === "1,2,3,4,5") return m.automation_monday_to_friday({}, { locale });
  if (days === "0,6") return m.automation_saturday_and_sunday({}, { locale });
  return null;
}

/**
 * The upcoming runs of a cron job. The first run is the run that the daemon holds, and the
 * cron engine adds the runs after it. With an unknown zone the daemon's run stands alone, so
 * the page never shows a time that it cannot back.
 */
function upcomingCronRuns(
  job: AutomationJob,
  expr: string,
  now: number,
  timeZone: string | undefined
): Date[] {
  const held = new Date(job.scheduler?.next_run_at ?? job.next_run ?? Number.NaN);
  const heldRuns = held.getTime() > now ? [held] : [];
  if (!timeZone) return heldRuns;
  const count = DETAIL_NEXT_RUNS - heldRuns.length;
  const after = heldRuns.length > 0 ? held.getTime() : now;
  return [...heldRuns, ...(cronNext(expr, count, after, timeZone) ?? [])];
}

/** The Starts row of a schedule. Every clock is in the zone in which the daemon runs it. */
export function describeScheduleStarts(
  job: AutomationJob,
  ctx: SentenceContext = {},
  now: number = Date.now(),
  locale = getLocale()
): ScheduleStarts {
  const schedule = job.schedule;
  const timeZone = schedule?.timezone?.trim() || ctx.timeZone?.trim() || undefined;
  const effectiveCtx = { ...ctx, timeZone };
  const zone = zoneLabel(effectiveCtx);
  switch (schedule?.mode) {
    case "cron": {
      const expr = schedule.expr ?? "";
      const human = humanCron(expr, locale);
      const days = dayRangePhrase(expr, locale);
      const sub = [days, m.automation_times_in_zone({ zone }, { locale })]
        .filter(Boolean)
        .join(" · ");
      return {
        headline: human ? capitalize(human) : m.automation_on_a_custom_schedule({}, { locale }),
        sub: capitalize(sub),
        expression: expr || null,
        nextRuns: job.enabled
          ? toNextRuns(upcomingCronRuns(job, expr, now, timeZone), now, { timeZone }, locale)
          : [],
      };
    }
    case "every":
      return {
        headline: m.automation_every_value_2(
          { value: humanizeFireWindow(schedule.interval ?? "", locale) },
          { locale }
        ),
        sub: m.automation_starts_counting_from_when_it_was_turned_on({}, { locale }),
        expression: null,
        nextRuns: [],
      };
    case "at": {
      const at = schedule.time ? new Date(schedule.time) : null;
      const past = !at || Number.isNaN(at.getTime()) || at.getTime() <= now;
      return {
        headline: schedule.time
          ? m.automation_once_on_value(
              { value: formatOnceAt(schedule.time, effectiveCtx, locale) },
              { locale }
            )
          : m.automation_once_2({}, { locale }),
        sub: past
          ? m.automation_already_ran({}, { locale })
          : capitalize(m.automation_times_in_zone({ zone }, { locale })),
        expression: null,
        nextRuns:
          !past && job.enabled && at
            ? toNextRuns([at], now, { timeZone, oneTime: true }, locale)
            : [],
      };
    }
    default:
      return {
        headline: m.automation_manual({}, { locale }),
        sub: m.automation_runs_only_when_started_by_hand({}, { locale }),
        expression: null,
        nextRuns: [],
      };
  }
}

const startWordsForLocale = (locale = getLocale()) =>
  ({
    schedule: m.automation_on_a_schedule({}, { locale }),
    event: m.automation_on_an_event({}, { locale }),
    webhook: m.automation_from_a_link({}, { locale }),
  }) as const satisfies Record<AutomationStart, string>;

const doesWordsForLocale = (locale = getLocale()) =>
  ({
    agent: m.automation_ask_an_agent_2({}, { locale }),
    "always-on": m.automation_tell_an_always_on_agent_2({}, { locale }),
    loop: m.automation_start_a_loop({}, { locale }),
    retired: m.automation_retired_task_target({}, { locale }),
  }) as const satisfies Record<AutomationDoes, string>;

/** Subhead kind word: `On a schedule` · `On an event` · `From a link`. */
export function automationStartWord(start: AutomationStart, locale = getLocale()): string {
  return startWordsForLocale(locale)[start];
}

/** Rail Details "Does" value. */
export function automationDoesWord(does: AutomationDoes, locale = getLocale()): string {
  return doesWordsForLocale(locale)[does];
}

/** Shown under the sentence while the automation is Off. */
export function automationPauseLine(
  start: AutomationStart,
  pausedAfterFailures: number | undefined,
  locale = getLocale()
): string {
  if (pausedAfterFailures) {
    return m.automation_paused_check_the_last_run(
      { reason: describeFailurePause(pausedAfterFailures, locale) },
      { locale }
    );
  }
  return start === "schedule"
    ? m.automation_off_it_wont_run_on_its_schedule_until({}, { locale })
    : m.automation_off_matching_events_wont_start_it_until_you({}, { locale });
}

/** What stops happening once the automation is deleted; history always stays. */
export function automationDeleteConsequence(
  entity: AutomationEntity,
  agentLabel: (name: string) => string = name => name,
  locale = getLocale()
): string {
  if (isRetiredAutomationTarget(entity)) {
    return m.automation_this_retired_automation_no_longer_runs_past_runs({}, { locale });
  }
  if (automationStartOf(entity) !== "schedule") {
    return m.automation_matching_events_will_stop_starting_it_past_runs({}, { locale });
  }
  const target = projectAutomationTarget(entity);
  const stops =
    target.kind === "loop"
      ? m.automation_starting_the_loop_loopname({ loopName: target.loopName }, { locale })
      : m.automation_asking_value({ value: agentLabel(target.agentName) }, { locale });
  return m.automation_its_schedule_will_stop_stops_past_runs_stay({ stops }, { locale });
}

/** Newest actual run start, excluding scheduled reservations that have not begun. */
export function automationLastRanAt(runs: readonly AutomationRun[]): string | null {
  let newest: string | null = null;
  for (const run of runs) {
    if (run.status === "scheduled" || !run.started_at) continue;
    if (newest === null || run.started_at > newest) newest = run.started_at;
  }
  return newest;
}

/** CLI read of this automation: `compozy automation jobs get morning-digest`. */
export function automationCliHint(entity: AutomationEntity): string {
  return `compozy automation ${isAutomationTrigger(entity) ? "triggers" : "jobs"} get ${entity.id}`;
}
