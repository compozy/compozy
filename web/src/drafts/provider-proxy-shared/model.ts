/**
 * The draft's read model of Usage (`_uiux.md` S3–S5): one account is one sign-in, in the proxy or
 * direct, a pool is every account of one provider, and a limit says how much is left and when it
 * comes back.
 */
export type LimitPeriod = "week" | "session" | "month";
/** The two periods the control line offers. */
export type UsagePeriod = Exclude<LimitPeriod, "month">;

export interface AccountLimit {
  id: string;
  label: string;
  period: LimitPeriod;
  /** Percent left; `null` when the provider gave no number, which is never drawn as zero. */
  remaining: number | null;
  /** `null` when the provider gave no reset time. */
  resetsAt: number | null;
  /** The provider's own words, when it gives them in place of a time. */
  resetText?: string;
}

export type AccountState = "available" | "waiting" | "signin" | "off" | "failed" | "blocked";

/** Why a direct provider has no numbers, and the one step that can fix it. */
export interface AccountNotice {
  text: string;
  /** The operator must act; without it, this only informs. */
  warn: boolean;
  action?: string;
}

/** A provider that has no usage to show: unsupported, without a plan, or turned off. */
export interface QuietProvider {
  provider: string;
  reason: string;
  settings: boolean;
}

export interface UsageAccount {
  id: string;
  provider: string;
  name: string;
  plan: string;
  state: AccountState;
  /** `direct` is a provider that still uses its own sign-in, outside the proxy. */
  source: "proxy" | "direct";
  /** When a waiting account returns. */
  returnsAt?: number;
  limits: readonly AccountLimit[];
  /** Present while `state` is `blocked`. */
  notice?: AccountNotice;
  /** The name the operator gave to a second sign-in of a provider, such as "Claude Work". */
  alias?: string;
  /** What is left in money, for a provider that sells credit and not a quota. */
  balance?: string;
  extraUsage?: string;
  facts?: readonly { label: string; value: string }[];
  manualResets?: number;
  readAt: number | null;
  /** Why the last reading failed. */
  error?: string;
}

export interface AccountPool {
  provider: string;
  source: UsageAccount["source"];
  accounts: readonly UsageAccount[];
  available: number;
  /** The earliest return, when no account is available. */
  returnsAt: number | null;
}

/** What the panel can say about the proxy itself. */
export type ProxyState = "connected" | "offline" | "no-key" | "loading";

export type LimitTone = "success" | "warning" | "destructive";

export const PROVIDER_NAME: Record<string, string> = {
  claude: "Claude",
  agy: "Antigravity",
  codex: "Codex",
  cursor: "Cursor",
  gemini: "Gemini",
  openrouter: "OpenRouter",
  copilot: "GitHub Copilot",
  pi: "Pi",
  zai: "Z.ai",
};

export function providerName(provider: string): string {
  return PROVIDER_NAME[provider] ?? provider;
}

/** The limits of the operator's AI Quotas app: 10% or less is out, 35% or less is low. */
export function limitTone(remaining: number): LimitTone {
  if (remaining <= 10) return "destructive";
  if (remaining <= 35) return "warning";
  return "success";
}

/** The limit a row shows for a period; a direct provider without that period shows its own. */
export function rowLimit(account: UsageAccount, period: UsagePeriod): AccountLimit | null {
  const match = account.limits.find(limit => limit.period === period);
  if (match) return match;
  if (account.source !== "direct") return null;
  return account.limits.find(limit => limit.remaining !== null) ?? account.limits[0] ?? null;
}

export interface KnownLimit extends AccountLimit {
  remaining: number;
}

/** The limit that ends first: what the menu bar shows without a proxy. */
export function tightestLimit(account: UsageAccount): KnownLimit | null {
  return account.limits.reduce<KnownLimit | null>((tightest, limit) => {
    if (limit.remaining === null) return tightest;
    if (tightest && tightest.remaining <= limit.remaining) return tightest;
    return { ...limit, remaining: limit.remaining };
  }, null);
}

export function tightestAccount(accounts: readonly UsageAccount[]): UsageAccount | null {
  return accounts.reduce<UsageAccount | null>((current, account) => {
    const limit = tightestLimit(account);
    if (!limit) return current;
    const best = current ? tightestLimit(current) : null;
    return best && best.remaining <= limit.remaining ? current : account;
  }, null);
}

/** What a direct sign-in is called where its login does not fit. */
export function signInName(account: UsageAccount): string {
  return account.alias ?? providerName(account.provider);
}

export function needsAttention(account: UsageAccount): boolean {
  if (account.state === "blocked") return account.notice?.warn ?? false;
  return account.state === "signin" || account.state === "failed";
}

function isAvailable(account: UsageAccount): boolean {
  return account.state === "available" || account.state === "failed";
}

export interface PoolOptions {
  period: UsagePeriod;
  byNextReset: boolean;
  pinnedId: string | null;
}

/** Pools in the order of the proxy, with direct providers last and the pinned account first. */
export function buildPools(
  accounts: readonly UsageAccount[],
  { period, byNextReset, pinnedId }: PoolOptions
): AccountPool[] {
  const groups = new Map<string, UsageAccount[]>();
  for (const account of accounts) {
    const key = `${account.source}:${account.provider}`;
    groups.set(key, [...(groups.get(key) ?? []), account]);
  }
  const resetOf = (account: UsageAccount) =>
    rowLimit(account, period)?.resetsAt ?? Number.POSITIVE_INFINITY;
  return [...groups.values()]
    .map(group => {
      const sorted = group.toSorted((left, right) => {
        if (left.id === pinnedId) return -1;
        if (right.id === pinnedId) return 1;
        if (!byNextReset) return 0;
        const a = resetOf(left);
        const b = resetOf(right);
        return a === b ? 0 : a - b;
      });
      const available = group.filter(isAvailable).length;
      const returns = group.flatMap(account => account.returnsAt ?? []);
      return {
        provider: group[0]!.provider,
        source: group[0]!.source,
        accounts: sorted,
        available,
        returnsAt: available === 0 && returns.length > 0 ? Math.min(...returns) : null,
      } satisfies AccountPool;
    })
    .toSorted(
      (left, right) => Number(left.source === "direct") - Number(right.source === "direct")
    );
}

export function matchesQuery(account: UsageAccount, label: string, query: string): boolean {
  const needle = query.trim().toLowerCase();
  if (!needle) return true;
  return [label, account.alias ?? "", account.plan, providerName(account.provider)].some(text =>
    text.toLowerCase().includes(needle)
  );
}

/** Account names, or "Claude 2" while names are hidden. */
export function accountLabels(
  accounts: readonly UsageAccount[],
  hidden: boolean
): Record<string, string> {
  const seen = new Map<string, number>();
  return Object.fromEntries(
    accounts.map(account => {
      const index = (seen.get(account.provider) ?? 0) + 1;
      seen.set(account.provider, index);
      // A provider that reports no login already has its own name here.
      const masked =
        account.name === providerName(account.provider)
          ? account.name
          : `${providerName(account.provider)} ${index}`;
      return [account.id, hidden ? masked : account.name];
    })
  );
}
