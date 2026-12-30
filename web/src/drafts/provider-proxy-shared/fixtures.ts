/** Fictional accounts on a fixed clock, so every screen shows the same numbers. */
import type { AccountLimit, LimitPeriod, QuietProvider, UsageAccount } from "./model";

export const NOW = new Date(2026, 11, 30, 11, 21).getTime();
const HOUR = 3_600_000;
const DAY = 24 * HOUR;
const at = (days: number, hours = 0, minutes = 0) =>
  NOW + days * DAY + hours * HOUR + minutes * 60_000;

function limit(
  label: string,
  period: LimitPeriod,
  remaining: number | null,
  resetsAt: number | null
): AccountLimit {
  return { id: `${label}-${period}`, label, period, remaining, resetsAt };
}

const claude = (
  name: string,
  weekly: readonly [left: number, fable: number, resetsAt: number],
  session: readonly [left: number, resetsAt: number],
  rest: Partial<UsageAccount> = {}
): UsageAccount => ({
  id: `claude-${name}`,
  provider: "claude",
  name: `${name}@studio.example`,
  plan: "Max 20×",
  state: "available",
  source: "proxy",
  limits: [
    limit("Weekly", "week", weekly[0], weekly[2]),
    limit("Fable 5", "week", weekly[1], weekly[2]),
    limit("5 hours", "session", session[0], session[1]),
  ],
  extraUsage: "Off",
  manualResets: 0,
  readAt: NOW,
  ...rest,
});

const antigravity = (
  name: string,
  gemini: readonly [week: number, session: number],
  other: readonly [week: number, session: number],
  resetsAt: number,
  sessionAt: number
): UsageAccount => ({
  id: `agy-${name}`,
  provider: "agy",
  name: `${name}@studio.example`,
  plan: "AI Ultra",
  state: "available",
  source: "proxy",
  limits: [
    limit("Gemini", "week", gemini[0], resetsAt),
    limit("Claude and GPT", "week", other[0], resetsAt),
    limit("Gemini", "session", gemini[1], sessionAt),
    limit("Claude and GPT", "session", other[1], sessionAt),
  ],
  readAt: NOW,
});

const codex = (
  name: string,
  weekly: readonly [left: number, resetsAt: number],
  session: readonly [left: number, resetsAt: number] | null,
  rest: Partial<UsageAccount> = {}
): UsageAccount => ({
  id: `codex-${name}`,
  provider: "codex",
  name: `${name}@studio.example`,
  plan: "Pro",
  state: "available",
  source: "proxy",
  limits: [
    limit("Weekly", "week", weekly[0], weekly[1]),
    ...(session ? [limit("5 hours", "session", session[0], session[1])] : []),
  ],
  extraUsage: "$18.40 left",
  readAt: NOW,
  ...rest,
});

/** 11 accounts, 6 of them available: the numbers every screen of the draft repeats. */
export const ACCOUNTS: readonly UsageAccount[] = [
  claude("alex", [66, 58, at(3, 1, 19)], [82, at(0, 3, 40)]),
  claude("noah", [23, 15, at(4, 1, 19)], [41, at(0, 1, 52)]),
  claude("sarah", [0, 0, at(1, 3, 5)], [100, at(0, 4, 10)], {
    state: "waiting",
    returnsAt: at(1, 3, 5),
    manualResets: 1,
  }),
  claude("lab", [48, 44, at(5, 6, 30)], [0, at(0, 0, 41)], {
    state: "waiting",
    returnsAt: at(0, 0, 41),
  }),
  claude("hello", [0, 0, 0], [0, 0], { state: "signin", limits: [], readAt: null }),
  antigravity("me", [99, 96], [91, 88], at(6, 1), at(0, 4, 2)),
  antigravity("team", [71, 64], [34, 52], at(2, 20, 15), at(0, 2, 35)),
  antigravity("studio", [36, 90], [8, 75], at(1, 9, 45), at(0, 4, 48)),
  codex("me", [38, at(2, 5, 10)], [57, at(0, 2, 10)]),
  codex("build", [0, at(2, 0, 28)], null, {
    state: "waiting",
    returnsAt: at(2, 0, 28),
    extraUsage: "None left",
  }),
  codex("old", [0, 0], null, { state: "off", limits: [], extraUsage: undefined, readAt: null }),
];

const CURSOR: UsageAccount = {
  id: "cursor-direct",
  provider: "cursor",
  name: "Cursor",
  plan: "Pro",
  state: "available",
  source: "direct",
  limits: [limit("Monthly", "month", 54, at(16, 12))],
  extraUsage: "$12.60 of $40.00",
  readAt: NOW,
};

const GEMINI: UsageAccount = {
  id: "gemini-direct",
  provider: "gemini",
  name: "Gemini",
  plan: "Code Assist",
  state: "available",
  source: "direct",
  limits: [limit("Weekly", "week", 87, at(4, 13)), limit("5 hours", "session", 100, at(0, 4, 30))],
  readAt: NOW,
};

/** A machine without a proxy: one row for each provider, and one for a second Claude login. */
const DIRECT: readonly UsageAccount[] = [
  {
    ...claude("direct", [39, 12, at(3, 1, 19)], [66, at(0, 2, 12)]),
    id: "claude",
    name: "alex@studio.example",
    source: "direct",
    extraUsage: "$12.40 of $50.00",
    manualResets: undefined,
  },
  {
    ...claude("work", [74, 70, at(5, 6, 30)], [91, at(0, 3, 40)]),
    id: "claude-work",
    name: "alex@company.example",
    alias: "Claude Work",
    plan: "Team",
    source: "direct",
    manualResets: undefined,
  },
  {
    ...codex("direct", [48, at(2, 5, 10)], [77, at(0, 2, 10)]),
    id: "codex",
    name: "alex@studio.example",
    source: "direct",
    extraUsage: undefined,
    facts: [{ label: "Credits", value: "120 left" }],
  },
  CURSOR,
  {
    id: "openrouter",
    provider: "openrouter",
    name: "OpenRouter",
    plan: "API key",
    state: "available",
    source: "direct",
    limits: [
      {
        ...limit("Monthly", "month", null, null),
        resetText: "Resets with your billing cycle",
      },
    ],
    balance: "$8.10 left",
    facts: [
      { label: "Prepaid", value: "$8.10 left" },
      { label: "Key spend", value: "$8.10, no limit" },
    ],
    readAt: at(0, 0, -4),
  },
];

export const directAccount = (id: string) => DIRECT.find(account => account.id === id);

const blocked = (
  id: string,
  provider: string,
  name: string,
  notice: UsageAccount["notice"]
): UsageAccount => ({
  id,
  provider,
  name,
  plan: "",
  state: "blocked",
  source: "direct",
  notice,
  limits: [],
  readAt: null,
});

/** One row for each reason a direct provider has no fresh number. */
const DIRECT_BLOCKED: readonly UsageAccount[] = [
  blocked("claude", "claude", "Claude", {
    text: "Needs access to its login in Keychain",
    warn: true,
    action: "Allow",
  }),
  {
    ...DIRECT[2]!,
    state: "failed",
    readAt: at(0, 0, -18),
    error: "CompozyOS could not reach the provider. These numbers are from 11:03.",
  },
  blocked("cursor-direct", "cursor", "Cursor", {
    text: "Couldn't load usage",
    warn: true,
    action: "Try again",
  }),
  blocked("copilot", "copilot", "GitHub Copilot", {
    text: "The provider limits these readings. Next one in 4m",
    warn: false,
  }),
  blocked("gemini", "gemini", "Gemini", {
    text: "Signed out. Sign in with the gemini command to see its usage",
    warn: false,
  }),
];

export const DIRECT_QUIET: readonly QuietProvider[] = [
  { provider: "pi", reason: "This provider gives no usage", settings: false },
  { provider: "zai", reason: "No coding plan on this key", settings: true },
];

const replace = (id: string, patch: Partial<UsageAccount>) =>
  ACCOUNTS.map(account => (account.id === id ? { ...account, ...patch } : account));

const NAMES = ["alex", "noah", "sarah", "lab", "team", "ops", "design", "research", "mobile", "qa"];
const PLAN: Record<string, string> = { claude: "Max 20×", agy: "AI Ultra", codex: "Pro" };

function volume(provider: string, count: number): UsageAccount[] {
  return Array.from({ length: count }, (_, index) => {
    const left = (index * 37 + count * 11) % 101;
    const waiting = left <= 16;
    const resetsAt = at((index * 5) % 7, 1 + ((index * 7) % 22), (index * 13) % 59);
    return {
      id: `${provider}-many-${index}`,
      provider,
      name:
        index === 3
          ? "platform-engineering-shared-automation@studio.example"
          : `${NAMES[index % NAMES.length]}${index >= NAMES.length ? index : ""}@studio.example`,
      plan: PLAN[provider]!,
      state: waiting ? "waiting" : "available",
      source: "proxy",
      returnsAt: waiting ? resetsAt : undefined,
      limits: [
        limit("Weekly", "week", waiting ? 0 : left, resetsAt),
        limit(
          "5 hours",
          "session",
          (index * 53 + 40) % 101,
          at(0, index % 5, 5 + ((index * 17) % 50))
        ),
      ],
      extraUsage: "Off",
      readAt: NOW,
    } satisfies UsageAccount;
  });
}

export const ACCOUNT_SETS = {
  all: ACCOUNTS,
  mixed: [...ACCOUNTS, CURSOR, GEMINI],
  directOnly: [CURSOR, GEMINI],
  direct: DIRECT,
  directBlocked: DIRECT_BLOCKED,
  directLow: DIRECT.map(account =>
    account.id === "codex"
      ? {
          ...account,
          limits: [
            limit("Weekly", "week", 48, at(2, 5, 10)),
            limit("5 hours", "session", 4, at(0, 2, 10)),
          ],
        }
      : account
  ),
  one: [ACCOUNTS[0]!],
  many: [...volume("claude", 22), ...volume("agy", 12), ...volume("codex", 16)],
  failed: replace("agy-team", {
    state: "failed",
    readAt: at(0, -1, -9),
    error: "The provider did not answer the last reading.",
  }),
  codexEmpty: replace("codex-me", {
    state: "waiting",
    returnsAt: at(0, 0, 41),
    limits: [
      limit("Weekly", "week", 38, at(2, 5, 10)),
      limit("5 hours", "session", 0, at(0, 0, 41)),
    ],
  }),
  allEmpty: ACCOUNTS.map(account =>
    account.limits.length === 0
      ? account
      : {
          ...account,
          state: "waiting" as const,
          returnsAt: account.returnsAt ?? account.limits[0]!.resetsAt!,
          limits: account.limits.map(item => ({ ...item, remaining: 0 })),
        }
  ),
  noReset: replace("codex-me", {
    limits: [limit("Weekly", "week", 38, null)],
  }),
} satisfies Record<string, readonly UsageAccount[]>;

export type AccountSet = keyof typeof ACCOUNT_SETS;
