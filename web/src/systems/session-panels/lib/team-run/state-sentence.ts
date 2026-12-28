/** The one sentence of a run: is it well, and must the operator act (R3)? State builds it, never agent text. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_overview";

import type { TeamMember, TeamOutcome, TeamPauseCause, TeamRun } from "./types";
import { waitCycle } from "./waits";
import { countWorkStates } from "./work-state";

/** What waits for the operator. `only` describes the item when there is exactly one. */
export interface PendingNeeds {
  count: number;
  only?: { kind: "question" | "approval" | "stopped" | "other"; member?: string };
}

export interface StateSentence {
  text: string;
  /** A member name in the text that the view makes strong. */
  member?: string;
}

const PAUSE_SENTENCE: Partial<Record<TeamPauseCause, (locale: Locale) => string>> = {
  finishing: locale => m.swarm_overview_pause_finishing({}, { locale }),
  lead_archived: locale => m.swarm_overview_pause_lead_archived({}, { locale }),
  lead_unavailable: locale => m.swarm_overview_pause_lead_unavailable({}, { locale }),
  limit: locale => m.swarm_overview_pause_limit({}, { locale }),
  lead_stopped: locale => m.swarm_overview_pause_lead_stopped({}, { locale }),
  manual: locale => m.swarm_overview_pause_manual({}, { locale }),
};

function pauseSentence(run: TeamRun, locale: Locale): string {
  const known = run.pauseCause && PAUSE_SENTENCE[run.pauseCause];
  if (known) return known(locale);
  return run.sentence || m.swarm_overview_pause_manual({}, { locale });
}

/** The end of a sentence about a need: the others do not stop for it. */
function othersWork(run: TeamRun, locale: Locale): string {
  const count = countWorkStates(run.members).working;
  if (count === 0) return "";
  return count === 1
    ? ` ${m.swarm_overview_sentence_one_other_works({}, { locale })}`
    : ` ${m.swarm_overview_sentence_others_work({ count }, { locale })}`;
}

function needsSentence(needs: PendingNeeds, locale: Locale): StateSentence {
  if (needs.count > 1) {
    return { text: needsCountText(needs.count, locale) };
  }
  const member = needs.only?.member;
  if (member !== undefined) {
    switch (needs.only?.kind) {
      case "question":
        return { text: m.swarm_overview_sentence_question({ member }, { locale }), member };
      case "approval":
        return { text: m.swarm_overview_sentence_approval({ member }, { locale }), member };
      case "stopped":
        return { text: m.swarm_overview_sentence_stopped({ member }, { locale }), member };
    }
  }
  return { text: needsCountText(needs.count, locale) };
}

function cycleSentence(names: readonly string[], locale: Locale): string {
  const [first = "", second = ""] = names;
  return names.length === 2
    ? m.swarm_overview_sentence_wait_pair({ first, second }, { locale })
    : m.swarm_overview_sentence_wait_circle({ count: names.length }, { locale });
}

export function needsCountText(count: number, locale: Locale): string {
  return count === 1
    ? m.swarm_overview_sentence_one_need({}, { locale })
    : m.swarm_overview_sentence_needs({ count }, { locale });
}

export function outcomeWord(outcome: TeamOutcome | undefined, locale: Locale): string {
  switch (outcome) {
    case "delivered":
      return m.swarm_overview_outcome_delivered({}, { locale });
    case "partly":
      return m.swarm_overview_outcome_partly({}, { locale });
    case "cancelled":
      return m.swarm_overview_outcome_cancelled({}, { locale });
    case undefined:
      return m.swarm_overview_outcome_none({}, { locale });
  }
}

function nobodyWorks(run: TeamRun): boolean {
  if (run.state === "quiet") return true;
  const open = run.tasks.total - run.tasks.finished - run.tasks.closed;
  // A member that restarts gets its brief next. A member with an unknown state can be at work.
  const mayWork = ({ state }: TeamMember) =>
    state === "working" || state === "restarting" || state === "unknown";
  return open > 0 && !run.members.some(mayWork);
}

/** The first match wins. The text is empty when the tree has too little to tell. */
export function stateSentence(run: TeamRun, needs: PendingNeeds, locale: Locale): StateSentence {
  if (run.state === "finished") {
    return { text: run.result?.sentence || m.swarm_overview_result_no_sentence({}, { locale }) };
  }
  if (run.state === "paused") return { text: pauseSentence(run, locale) };
  // A state that this Web does not know has only the words of the program.
  if (run.sentence) return { text: run.sentence };
  if (needs.count > 0) {
    const sentence = needsSentence(needs, locale);
    return { ...sentence, text: `${sentence.text}${othersWork(run, locale)}` };
  }
  const cycle = waitCycle(run.overview?.waits ?? run.team?.waits ?? []);
  if (cycle.length > 1) {
    return { text: `${cycleSentence(cycle, locale)}${othersWork(run, locale)}` };
  }
  if (!run.members.some(member => member.role === "member")) {
    // With tasks but no members, the program cut the team from the tree, and its notice says so.
    const planning = run.tasks.total === 0;
    return { text: planning ? m.swarm_overview_sentence_planning({}, { locale }) : "" };
  }
  if (nobodyWorks(run)) return { text: m.swarm_overview_sentence_nobody_works({}, { locale }) };
  return { text: m.swarm_overview_sentence_calm({}, { locale }) };
}
