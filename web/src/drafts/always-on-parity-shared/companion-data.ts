/** What the Assistant's panel shows in each state: the instance, its proposals, its day and its jobs. */
import { makeDetailJob } from "@/systems/automation/mocks/detail-fixtures";
import type { CompanionProposalItem } from "@/systems/session/components/always-on/companion/always-on-companion-types";

import { busyDay, DAY, incompleteDay, type DayCardData } from "./day";
import type { DraftLocale } from "./locale";
import { assistantInstance, NOW } from "./world";

export type PanelMode =
  | "today"
  | "answers"
  | "add"
  | "incomplete"
  | "limit-notices"
  | "pace"
  | "team"
  | "team-approval"
  | "daily-limit"
  | "moving"
  | "moved"
  | "empty"
  | "loading";

/** Where a move of this agent stands. The row above the message field has the action. */
export interface MoveNotice {
  line: string;
  /** The agent is stopped and waits for the person. */
  attention?: boolean;
  /** The word in the panel header, when it is not "Moving" or "Moved". */
  badge?: string;
}

/** The agent is on its way to another computer, or there already. */
export const isAway = (mode: PanelMode) => mode === "moving" || mode === "moved";

const PROPOSAL: Record<
  DraftLocale,
  Pick<CompanionProposalItem, "title" | "body" | "fact" | "source">
> = {
  en: {
    title: "Answer the two Northwind threads",
    body: "Write both answers as drafts. You send them.",
    fact: "Both threads wait since Friday, 1 January.",
    source: "Support inbox",
  },
  "pt-BR": {
    title: "Responder às duas conversas da Northwind",
    body: "Escrever as duas respostas como rascunho. Você envia.",
    fact: "As duas conversas esperam desde sexta-feira, 1 de janeiro.",
    source: "Caixa de suporte",
  },
};

const JOB_NAMES: Record<DraftLocale, readonly [string, string]> = {
  en: ["Morning brief", "Inbox and calendar"],
  "pt-BR": ["Resumo da manhã", "E-mail e agenda"],
};

export function proposalsOf(mode: PanelMode, locale: DraftLocale): CompanionProposalItem[] {
  if (mode === "empty" || mode === "loading" || isAway(mode)) return [];
  return [
    {
      ...PROPOSAL[locale],
      id: "report-threads:0",
      reportId: "report-threads",
      index: 0,
      createdAt: new Date(NOW.getTime() - 12 * 60_000).toISOString(),
      picksTracked: true,
      state: "pending",
    },
  ];
}

export function instanceOf(mode: PanelMode) {
  const limited = mode === "daily-limit";
  return assistantInstance({
    state: limited ? "paused" : "active",
    pause_reason: limited ? "daily_budget" : "",
    daily_budget_usage: {
      day: "2027-01-04",
      tokens: limited ? 1_184_000 : 412_000,
      known_usd: limited ? "6.00" : "2.35",
      has_unpriced_usage: false,
    },
  });
}

export function jobsOf(locale: DraftLocale, first: boolean) {
  const [brief, inbox] = JOB_NAMES[locale];
  const common = { target_kind: "agent_instance", timezone: "America/Sao_Paulo" } as const;
  return [
    makeDetailJob({
      ...common,
      id: "brief",
      name: brief,
      schedule: { mode: "cron", expr: "30 8 * * 1-5" },
      next_run: "2027-01-05T11:30:00Z",
      last_run: first ? undefined : { id: "run-brief", status: "completed" },
    }),
    makeDetailJob({
      ...common,
      id: "inbox",
      name: inbox,
      schedule: { mode: "every", interval: "30m" },
      next_run: "2027-01-04T19:00:00Z",
      last_run: first ? undefined : { id: "run-inbox", status: "completed" },
    }),
  ];
}

export function dayOf(mode: PanelMode, locale: DraftLocale): DayCardData | undefined {
  if (mode === "empty") return undefined;
  if (mode === "incomplete") return incompleteDay(locale);
  if (mode === "limit-notices") return busyDay(locale);
  return DAY[locale];
}

/** Which block a state opens at, for the ones that sit below the first screen. */
export const FOCUS: Partial<Record<PanelMode, string>> = {
  today: "today",
  "limit-notices": "today",
  answers: "waiting",
  incomplete: "checks",
  pace: "needs",
  team: "team",
  "team-approval": "needs",
};
