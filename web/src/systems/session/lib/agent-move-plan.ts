import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_moves";
import { localeFormatter } from "@compozy/ui";

import type {
  AgentMove,
  AgentMoveItem,
  AgentMovePeriodUsage,
} from "@/systems/agent/companion-view";

/** One row of the plan. `kind` selects its icon. */
export interface AgentMovePlanRow {
  id: string;
  kind: AgentMovePlanKind;
  title: string;
  line?: string;
}

export type AgentMovePlanKind =
  | "definition"
  | "skills"
  | "memory"
  | "waits"
  | "schedules"
  | "reports"
  | "records"
  | "usage"
  | "secret"
  | "tool"
  | "browser"
  | "webhook";

/** The label of each part that moves, by its code. A newer daemon can send a code without one. */
const PARTS = (locale: Locale): Readonly<Record<string, string>> => ({
  identity: m.agent_moves_part_identity({}, { locale }),
  definition: m.agent_moves_part_definition({}, { locale }),
  limits: m.agent_moves_part_limits({}, { locale }),
  always_ask: m.agent_moves_part_always_ask({}, { locale }),
  skills: m.agent_moves_part_skills({}, { locale }),
  memory: m.agent_moves_part_memory({}, { locale }),
  follow_ups: m.agent_moves_part_follow_ups({}, { locale }),
  reminders: m.agent_moves_part_reminders({}, { locale }),
  timers: m.agent_moves_part_timers({}, { locale }),
  pull_requests: m.agent_moves_part_pull_requests({}, { locale }),
  checks: m.agent_moves_part_checks({}, { locale }),
  jobs: m.agent_moves_part_jobs({}, { locale }),
  triggers: m.agent_moves_part_triggers({}, { locale }),
  events: m.agent_moves_part_events({}, { locale }),
  reports: m.agent_moves_part_reports({}, { locale }),
  day_cards: m.agent_moves_part_day_cards({}, { locale }),
  deliveries: m.agent_moves_part_deliveries({}, { locale }),
  pace: m.agent_moves_part_pace({}, { locale }),
  picks: m.agent_moves_part_picks({}, { locale }),
  cases: m.agent_moves_part_cases({}, { locale }),
  suspicious_items: m.agent_moves_part_suspicious({}, { locale }),
  uncertain_actions: m.agent_moves_part_uncertain({}, { locale }),
  confirmed_writes: m.agent_moves_part_confirmed({}, { locale }),
});

/** The daemon lists each part of the copy. The plan groups them, so a person reads eight rows. */
const MOVE_ROWS: readonly { kind: AgentMovePlanKind; codes: readonly string[] }[] = [
  { kind: "definition", codes: ["identity", "definition", "limits", "always_ask"] },
  { kind: "skills", codes: ["skills"] },
  { kind: "memory", codes: ["memory"] },
  { kind: "waits", codes: ["follow_ups", "reminders", "timers", "pull_requests"] },
  { kind: "schedules", codes: ["checks", "jobs", "triggers", "events"] },
  { kind: "reports", codes: ["reports", "day_cards", "deliveries", "pace", "picks"] },
  {
    kind: "records",
    codes: ["cases", "suspicious_items", "uncertain_actions", "confirmed_writes"],
  },
];

function listOf(values: readonly string[], locale: Locale): string {
  return new Intl.ListFormat(locale, { type: "conjunction" }).format(values);
}

function capitalized(text: string, locale: Locale): string {
  return text.charAt(0).toLocaleUpperCase(locale) + text.slice(1);
}

/** The sum of a code. The daemon can send one item for each thing, or one item with a count. */
function countOf(items: readonly AgentMoveItem[]): number {
  return items.reduce((sum, item) => sum + (item.count ?? (item.name ? 1 : 0)), 0);
}

function partLabel(code: string, label: string, move: AgentMove, locale: Locale): string | null {
  const items = move.moves.filter(item => item.code === code);
  if (items.length === 0) return null;
  const count = countOf(items);
  return count > 0 ? `${label} (${count.toLocaleString(locale)})` : label;
}

const CHECK_TIME = localeFormatter(Intl.DateTimeFormat, {
  weekday: "short",
  month: "short",
  day: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});

/** The next check in the time zone of the person. The daemon sends its time with the checks. */
function nextCheckLine(move: AgentMove, locale: Locale): string | undefined {
  const at = new Date(move.moves.find(item => item.code === "checks")?.detail ?? "");
  if (Number.isNaN(at.getTime())) return undefined;
  return m.agent_moves_next_check({ when: CHECK_TIME(locale).format(at) }, { locale });
}

export function agentMoveRows(move: AgentMove, locale: Locale): AgentMovePlanRow[] {
  const labels = PARTS(locale);
  const rows = MOVE_ROWS.flatMap(({ kind, codes }) => {
    const parts = codes.flatMap(code => partLabel(code, labels[code] ?? "", move, locale) ?? []);
    return parts.length === 0
      ? []
      : [
          {
            id: kind,
            kind,
            title: capitalized(listOf(parts, locale), locale),
            line: kind === "schedules" ? nextCheckLine(move, locale) : undefined,
          },
        ];
  });
  return [...rows, ...usageRows(move, locale)];
}

function money(value: string, locale: Locale): string {
  const amount = Number(value);
  return Number.isFinite(amount)
    ? amount.toLocaleString(locale, { style: "currency", currency: "USD" })
    : value;
}

function tokens(value: number, locale: Locale): string {
  return m.agent_moves_used_tokens({ value: value.toLocaleString(locale) }, { locale });
}

/** What the agent used in a period, in the unit of its limit. */
function periodValue(period: AgentMovePeriodUsage, locale: Locale): string {
  const inTokens = period.token_limit != null && period.usd_limit == null;
  if (inTokens) {
    return m.agent_moves_used_of_limit(
      {
        used: period.tokens.toLocaleString(locale),
        limit: tokens(period.token_limit ?? 0, locale),
      },
      { locale }
    );
  }
  const spent = money(period.usd, locale);
  const used = period.unpriced ? m.agent_moves_used_at_least({ value: spent }, { locale }) : spent;
  return period.usd_limit == null
    ? used
    : m.agent_moves_used_of_limit({ used, limit: money(period.usd_limit, locale) }, { locale });
}

function usageRows(move: AgentMove, locale: Locale): AgentMovePlanRow[] {
  if (!move.usage) return [];
  const { day, month } = move.usage;
  const limited = month.usd_limit != null || month.token_limit != null;
  return [
    {
      id: "usage-day",
      kind: "usage",
      title: m.agent_moves_used_today({ value: periodValue(day, locale) }, { locale }),
    },
    ...(limited
      ? [
          {
            id: "usage-month",
            kind: "usage" as const,
            title: m.agent_moves_used_month({ value: periodValue(month, locale) }, { locale }),
          },
        ]
      : []),
  ];
}

/** The other computer could not tell if it has this item. */
const CHECK_ON_TARGET = "check_on_target";

const CONNECT = (
  locale: Locale
): Readonly<Record<string, { kind: AgentMovePlanKind; label: string; line: string }>> => ({
  vault: {
    kind: "secret",
    label: m.agent_moves_connect_secrets({}, { locale }),
    line: m.agent_moves_connect_save_there({}, { locale }),
  },
  mcp_logins: {
    kind: "tool",
    label: m.agent_moves_connect_tools({}, { locale }),
    line: m.agent_moves_connect_sign_in_there({}, { locale }),
  },
  browser_logins: {
    kind: "browser",
    label: m.agent_moves_connect_browser({}, { locale }),
    line: m.agent_moves_connect_sign_in_there({}, { locale }),
  },
  webhook_addresses: {
    kind: "webhook",
    label: m.agent_moves_connect_webhooks({}, { locale }),
    line: m.agent_moves_connect_new_address({}, { locale }),
  },
});

/** Things without a name are one row for each code, with their sum. */
function unnamedTogether(items: readonly AgentMoveItem[]): AgentMoveItem[] {
  const codes = new Set(items.flatMap(item => (item.name ? [] : item.code)));
  const sums = [...codes].map(code => {
    const same = items.filter(item => item.code === code && !item.name);
    return { code, count: countOf(same), detail: same.find(item => item.detail)?.detail };
  });
  return [...items.filter(item => item.name), ...sums];
}

/** What a person connects again on the other computer. The daemon sends names, never values. */
export function agentMoveConnectRows(move: AgentMove, locale: Locale): AgentMovePlanRow[] {
  const copy = CONNECT(locale);
  return unnamedTogether(move.missing).flatMap((item, index) => {
    const entry = copy[item.code];
    if (!entry && !item.name) return [];
    const label = entry?.label ?? "";
    const counted = item.count ? `${label} (${item.count.toLocaleString(locale)})` : label;
    return [
      {
        id: `${item.code}:${item.resource_id ?? item.name ?? index}`,
        kind: entry?.kind ?? "tool",
        title: item.name || counted,
        line:
          item.detail === CHECK_ON_TARGET
            ? m.agent_moves_connect_check_there({}, { locale })
            : entry?.line,
      },
    ];
  });
}

/** "Gmail and SENTRY_TOKEN": the names to connect again, or null when nothing has a name. */
export function agentMoveConnectNames(move: AgentMove, locale: Locale): string | null {
  const names = move.missing.flatMap(item => item.name || []);
  return names.length === 0 ? null : listOf([...new Set(names)], locale);
}

const STAYS: readonly {
  id: string;
  codes: readonly string[];
  text: (locale: Locale, names: readonly string[]) => string;
}[] = [
  {
    id: "transcripts",
    codes: ["transcripts"],
    text: locale => m.agent_moves_stays_transcripts({}, { locale }),
  },
  {
    id: "secrets",
    codes: ["vault", "mcp_logins", "browser_logins"],
    text: locale => m.agent_moves_stays_secrets({}, { locale }),
  },
  {
    id: "approvals",
    codes: ["tool_permissions", "script_approvals", "authority_approvals", "desktop_permissions"],
    text: locale => m.agent_moves_stays_approvals({}, { locale }),
  },
  {
    id: "webhooks",
    codes: ["webhook_addresses"],
    text: locale => m.agent_moves_stays_webhooks({}, { locale }),
  },
  {
    id: "schedules",
    codes: ["static_jobs"],
    text: (locale, names) =>
      names.length === 0
        ? m.agent_moves_stays_schedules({}, { locale })
        : m.agent_moves_stays_schedules_named({ names: listOf(names, locale) }, { locale }),
  },
  {
    id: "receipts",
    codes: ["receipts", "notice_pushes"],
    text: locale => m.agent_moves_stays_receipts({}, { locale }),
  },
];

export function agentMoveStaysLines(
  move: AgentMove,
  locale: Locale
): { id: string; text: string }[] {
  return STAYS.flatMap(({ id, codes, text }) => {
    const items = move.stays.filter(item => codes.includes(item.code));
    if (items.length === 0) return [];
    return [
      {
        id,
        text: text(
          locale,
          items.flatMap(item => item.name || [])
        ),
      },
    ];
  });
}

/** A file that differs between the two agents with the same name. */
export interface AgentMoveDefinitionFile {
  path: string;
  state: string;
}

export function agentMoveDefinitionFiles(
  move: AgentMove,
  locale: Locale
): AgentMoveDefinitionFile[] {
  const states: Readonly<Record<string, string>> = {
    changed: m.agent_moves_file_changed({}, { locale }),
    source_only: m.agent_moves_file_source_only({ source: move.source.computer_name }, { locale }),
    target_only: m.agent_moves_file_target_only({ target: move.target.computer_name }, { locale }),
  };
  return move.blockers.flatMap(item =>
    item.code === "definition_conflict" && item.name
      ? [{ path: item.name, state: states[item.detail ?? ""] ?? "" }]
      : []
  );
}
