import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_subagents";

import { isSingular } from "@/lib/plural";

export interface SubagentStateCounts {
  working: number;
  waiting: number;
  done: number;
  failed: number;
  canceled: number;
  interrupted: number;
  /** On a computer that does not answer: their present state is not known. */
  offline: number;
}

/** `1 subagent`, `3 subagents`. */
export function subagentCountLabel(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.session_subagents_count_subagents_one({ count }, { locale })
    : m.session_subagents_count_subagents_other({ count }, { locale });
}

/** `1 needs you`, `2 need you`. */
export function subagentsNeedYouLabel(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.session_subagents_count_needs_you_one({ count }, { locale })
    : m.session_subagents_count_needs_you_other({ count }, { locale });
}

function doneLabel(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.session_subagents_count_done_one({ count }, { locale })
    : m.session_subagents_count_done_other({ count }, { locale });
}

function canceledLabel(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.session_subagents_count_canceled_one({ count }, { locale })
    : m.session_subagents_count_canceled_other({ count }, { locale });
}

function interruptedLabel(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.session_subagents_count_interrupted_one({ count }, { locale })
    : m.session_subagents_count_interrupted_other({ count }, { locale });
}

function offlineLabel(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.session_subagents_count_offline_one({ count }, { locale })
    : m.session_subagents_count_offline_other({ count }, { locale });
}

/** `2 working · 1 needs you · 1 done · 1 failed`: a state without subagents is not named. */
export function subagentStateCountsLabel(counts: SubagentStateCounts, locale: Locale): string {
  const { working, waiting, done, failed, canceled, interrupted, offline } = counts;
  return [
    working > 0 ? m.session_subagents_working_working({ working }, { locale }) : null,
    waiting > 0 ? subagentsNeedYouLabel(waiting, locale) : null,
    offline > 0 ? offlineLabel(offline, locale) : null,
    done > 0 ? doneLabel(done, locale) : null,
    failed > 0 ? m.session_subagents_failed_failed({ failed }, { locale }) : null,
    canceled > 0 ? canceledLabel(canceled, locale) : null,
    interrupted > 0 ? interruptedLabel(interrupted, locale) : null,
  ]
    .filter(part => part !== null)
    .join(" · ");
}
