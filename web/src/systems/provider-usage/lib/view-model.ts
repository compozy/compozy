import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import type {
  ProviderUsageEnvelope,
  ProviderUsagePoolAccount,
  ProviderUsagePoolAccountState,
  ProviderUsageTarget,
  ProviderUsageTraySignal,
} from "../types";

import type { ProviderProxyReason } from "./error-reason";
import { formatAmount, formatAmountLeft, formatPlan, isOlderThan, parseTime } from "./format";
import {
  limitForPeriod,
  targetLimits,
  tightestLimit,
  type KnownProviderUsageLimit,
  type ProviderUsageLimit,
  type ProviderUsagePeriod,
} from "./limits";
import { needsProviderUsageAttention, showsUsageData } from "./status";

/** What the proxy says about one of its accounts. */
export interface ProviderUsageProxyAccount {
  state: ProviderUsagePoolAccountState;
  /** When a waiting account returns; `null` when the proxy gives no time. */
  returnsAt: number | null;
  /** The last reading of this account failed. Its target has the daemon's reason, if there is one. */
  failed: boolean;
}

/** One sign-in: a provider, a configured second login of it, or one account of the proxy. */
export interface ProviderUsageRowModel {
  /** Stable across reads. A direct sign-in is its provider; an alias or account has its own ID. */
  id: string;
  providerId: string;
  /** The provider whose usage this sign-in reads: its group, tab and mark. */
  family: string;
  familyName: string;
  /** The login the provider reported. */
  login: string | null;
  /** The configured name of a second login, such as "Claude Work". */
  alias: string | null;
  plan: string;
  /** The reading behind the row. An account of the proxy has the target of its provider here, with
   * the numbers of that account. */
  target: ProviderUsageTarget;
  /** Set for an account of the proxy; `null` for a direct sign-in. */
  account: ProviderUsageProxyAccount | null;
  /** The provider uses the proxy, not its own sign-in. */
  proxied: boolean;
  /** The row has content to open: numbers, or the state of an account. */
  readable: boolean;
  /** Every limit, while the target has numbers to show. */
  limits: ProviderUsageLimit[];
  /** The limit that ends first. */
  tightest: KnownProviderUsageLimit | null;
  /** The last reading failed; the numbers are from an earlier one. */
  stale: boolean;
}

/** How many accounts of one provider can work now, as the daemon counts them. */
export interface ProviderUsagePoolCount {
  family: string;
  name: string;
  available: number;
  /** The accounts that are signed in and on. */
  total: number;
  /** The next return, while no account is available. */
  returnsAt: number | null;
}

export interface ProviderUsageProxyModel {
  /** `hidden`: sessions use the proxy, but CompozyOS cannot read its accounts. `checking`: the
   * daemon has no answer from the proxy yet, which says nothing about the proxy. */
  state: "connected" | "checking" | "offline" | "hidden";
  /** Why the accounts are hidden. */
  reason: ProviderProxyReason | null;
  /** The oldest reading behind the numbers of its accounts. */
  readAt: number | null;
  pools: ProviderUsagePoolCount[];
  /** The providers that use it, also while their accounts are hidden. */
  providers: Array<{ id: string; name: string }>;
}

export interface ProviderUsageViewModel {
  profileId: string;
  revision: number;
  enabled: boolean;
  /** The daemon runs on macOS, where Claude Keychain consent exists. */
  keychainSupported: boolean;
  tray: ProviderUsageTraySignal | null;
  /** Ordered as the daemon returns them: provider catalog order, then the order of the proxy. */
  rows: ProviderUsageRowModel[];
  /** `null` while no provider uses the proxy. */
  proxy: ProviderUsageProxyModel | null;
  /** The oldest reading behind the numbers on screen: what "Updated 11:21" claims. */
  readAt: number | null;
}

function isProxied(target: ProviderUsageTarget): boolean {
  return Boolean(target.pool) || target.source?.kind === "provider_proxy";
}

export function toProviderUsageRow(
  target: ProviderUsageTarget,
  familyName: string = target.provider_name
): ProviderUsageRowModel {
  const proxied = isProxied(target);
  // The one window of a pool counts accounts; it is not a limit of a sign-in.
  const readable = showsUsageData(target) && !proxied;
  const limits = readable ? targetLimits(target) : [];
  const family = target.collector_id || target.provider_id;
  return {
    id: target.provider_id,
    providerId: target.provider_id,
    family,
    familyName,
    login: target.account?.label.trim() || null,
    alias: family === target.provider_id ? null : target.provider_name,
    plan: target.account?.plan ? formatPlan(target.account.plan) : "",
    target,
    account: null,
    proxied,
    readable,
    limits,
    tightest: tightestLimit(limits),
    stale: target.status === "stale",
  };
}

/** One account of a pool, as the reading of its provider with the numbers of the account. */
function toAccountRow(
  pool: ProviderUsageTarget,
  account: ProviderUsagePoolAccount,
  proxyAnswers: boolean
): ProviderUsageRowModel {
  const read = account.state === "available" || account.state === "waiting";
  // While the proxy is offline its notice says so once, for every account.
  const failed = proxyAnswers && read && (account.error !== null || pool.status === "stale");
  const target: ProviderUsageTarget = {
    ...pool,
    status: pool.status === "stale" || account.error ? "stale" : "ok",
    account: { label: account.label, plan: account.plan },
    windows: account.windows,
    balances: account.balances,
    spend_caps: account.spend_caps,
    measured_at: account.measured_at,
    refreshing: pool.refreshing && read,
    error: account.error ?? (failed ? pool.error : null),
  };
  const limits = targetLimits(target);
  return {
    id: account.id,
    providerId: pool.provider_id,
    family: pool.provider_id,
    familyName: pool.provider_name,
    login: account.label.trim() || null,
    alias: null,
    plan: account.plan ? formatPlan(account.plan) : "",
    target,
    account: {
      state: account.state,
      returnsAt: account.state === "waiting" ? parseTime(account.available_at) : null,
      failed,
    },
    proxied: true,
    readable: true,
    limits,
    tightest: tightestLimit(limits),
    stale: target.status === "stale",
  };
}

type ProxyState = ProviderUsageProxyModel["state"];

/**
 * The daemon gives one reason to every provider of a proxy that it cannot read. `offline` also
 * covers a proxy that it did not contact yet: `withProxyStatus` tells them apart.
 */
function proxyState(targets: readonly ProviderUsageTarget[]): ProxyState {
  if (targets.some(({ error }) => error?.action === "configure")) return "hidden";
  return targets.some(({ error }) => error?.code === "network_error") ? "offline" : "connected";
}

/** The daemon's own count of the accounts of one provider. */
export function poolCount({
  provider_id,
  provider_name,
  pool,
}: ProviderUsageTarget): ProviderUsagePoolCount {
  const available = pool?.accounts_available ?? 0;
  return {
    family: provider_id,
    name: provider_name,
    available,
    total: pool?.accounts_total ?? 0,
    returnsAt: available === 0 ? parseTime(pool?.reopens_at) : null,
  };
}

function poolRows(target: ProviderUsageTarget, state: ProxyState): ProviderUsageRowModel[] {
  if (state === "hidden") return [];
  const accounts = target.accounts ?? [];
  if (accounts.length > 0) {
    return accounts.map(account => toAccountRow(target, account, state === "connected"));
  }
  return state === "offline" ? [] : [toProviderUsageRow(target)];
}

function oldestReading(
  rows: readonly ProviderUsageRowModel[],
  failed: (row: ProviderUsageRowModel) => boolean = row => row.stale
): number | null {
  const of = (wanted: boolean) =>
    rows.flatMap(row =>
      row.readable && failed(row) === wanted ? (parseTime(row.target.measured_at) ?? []) : []
    );
  // A failed reading says so in its own row; it does not make the others look old.
  const fresh = of(false);
  const times = fresh.length > 0 ? fresh : of(true);
  return times.length > 0 ? Math.min(...times) : null;
}

function toProxyModel(
  targets: readonly ProviderUsageTarget[],
  state: ProxyState,
  rows: readonly ProviderUsageRowModel[]
): ProviderUsageProxyModel | null {
  if (targets.length === 0) return null;
  const message =
    state === "hidden"
      ? targets.find(({ error }) => error?.action === "configure")?.error?.message.trim()
      : undefined;
  return {
    state,
    reason: message ? { code: null, message } : null,
    // Every account is old while the proxy is offline: only its own error makes one a failed one.
    readAt: oldestReading(
      rows.filter(row => row.proxied),
      row => row.target.error !== null
    ),
    // Without a reading there is no count to claim.
    pools:
      state === "hidden"
        ? []
        : targets.flatMap(target =>
            target.pool && target.pool.state !== "unknown" ? [poolCount(target)] : []
          ),
    providers: targets.map(({ provider_id, provider_name }) => ({
      id: provider_id,
      name: provider_name,
    })),
  };
}

export function buildProviderUsageViewModel(
  envelope: ProviderUsageEnvelope
): ProviderUsageViewModel {
  const names = new Map(envelope.targets.map(target => [target.provider_id, target.provider_name]));
  const proxied = envelope.targets.filter(isProxied);
  const state = proxyState(proxied);
  const rows = envelope.targets.flatMap(target =>
    isProxied(target)
      ? poolRows(target, state)
      : [toProviderUsageRow(target, names.get(target.collector_id || target.provider_id))]
  );
  return {
    profileId: envelope.profile_id,
    revision: envelope.revision,
    enabled: envelope.enabled,
    keychainSupported: envelope.keychain_supported,
    tray: envelope.tray,
    rows,
    proxy: toProxyModel(proxied, state, rows),
    readAt: oldestReading(rows),
  };
}

/** The view with the complete names of its proxy accounts, where they are known. */
export function withAccountNames(
  viewModel: ProviderUsageViewModel,
  names: Readonly<Record<string, string>>
): ProviderUsageViewModel {
  return {
    ...viewModel,
    rows: viewModel.rows.map(row => {
      const login = row.account ? names[row.id]?.trim() : undefined;
      return login ? { ...row, login } : row;
    }),
  };
}

/**
 * Splits rows, each half in catalog order: those with usage data or a status
 * to act on, and the quiet ones the panel folds into one trailing group.
 */
export function partitionProviderUsageRows(rows: readonly ProviderUsageRowModel[]): {
  measured: ProviderUsageRowModel[];
  quiet: ProviderUsageRowModel[];
} {
  const quiet = (row: ProviderUsageRowModel) =>
    row.target.status === "unsupported" || row.target.status === "disabled";
  return { measured: rows.filter(row => !quiet(row)), quiet: rows.filter(quiet) };
}

export function quietGroupLabel(count: number, locale: Locale = getLocale()): string {
  return count === 1
    ? m.web_core_no_usage_one({}, { locale })
    : m.web_core_no_usage_many({ count: count.toLocaleString(locale) }, { locale });
}

/** The profile has a provider that Usage can speak about, also while its accounts are hidden. */
export function listsProviderUsage({ rows, proxy }: ProviderUsageViewModel): boolean {
  return rows.length > 0 || proxy !== null;
}

/** The tray control exists only while the feature is on and the profile has a target. */
export function hasProviderUsageTargets(viewModel: ProviderUsageViewModel | null): boolean {
  return viewModel !== null && viewModel.enabled && listsProviderUsage(viewModel);
}

/** What a sign-in is called where its login does not fit. */
export function signInName(row: ProviderUsageRowModel): string {
  return row.alias ?? row.familyName;
}

/** The name of each row: its login, or "Claude 2" while names are hidden. */
export function providerUsageRowNames(
  rows: readonly ProviderUsageRowModel[],
  hidden: boolean
): Map<string, string> {
  const seen = new Map<string, number>();
  return new Map(
    rows.map(row => {
      const index = (seen.get(row.family) ?? 0) + 1;
      seen.set(row.family, index);
      const numbered = `${row.familyName} ${index}`;
      // Without a login the name is already the configured one: there is nothing to hide. Accounts
      // of the proxy have no configured name, so their number tells them apart.
      if (row.login === null) return [row.id, row.account ? numbered : signInName(row)];
      return [row.id, hidden ? numbered : row.login];
    })
  );
}

/**
 * The limit a row shows for a period. A direct sign-in without that period shows its own one; an
 * account of the proxy says that it has none, so its group stays comparable.
 */
export function rowLimit(
  { account, limits }: ProviderUsageRowModel,
  period: ProviderUsagePeriod
): ProviderUsageLimit | null {
  return account
    ? (limits.find(limit => limit.period === period) ?? null)
    : limitForPeriod(limits, period);
}

/** The money of a row without a percent: its first balance, or what it spent. */
export function rowMoney(row: ProviderUsageRowModel, locale: Locale = getLocale()): string | null {
  if (!row.readable) return null;
  const [balance] = row.target.balances;
  if (balance) return formatAmountLeft(balance.remaining, locale);
  const [cap] = row.target.spend_caps;
  return cap
    ? m.web_core_format_amount_spent({ format_amount: formatAmount(cap.used, locale) }, { locale })
    : null;
}

export function countProviderUsageAttention(rows: readonly ProviderUsageRowModel[]): number {
  return rows.filter(({ account, target }) =>
    account
      ? account.state === "needs_sign_in" || account.failed
      : needsProviderUsageAttention(target)
  ).length;
}

export const PROVIDER_USAGE_OPEN_MAX_AGE_SECONDS = 60;

/**
 * Targets a popover open should refresh: data older than the open threshold.
 * Rows with nothing to collect (unsupported, disabled) or already collecting
 * are left alone.
 */
export function targetsNeedingOpenRefresh(
  envelope: ProviderUsageEnvelope,
  now: number,
  maxAgeSeconds = PROVIDER_USAGE_OPEN_MAX_AGE_SECONDS
): string[] {
  const ids: string[] = [];
  for (const target of envelope.targets) {
    if (
      target.status !== "unsupported" &&
      target.status !== "disabled" &&
      !target.refreshing &&
      isOlderThan(target.measured_at, now, maxAgeSeconds * 1_000)
    ) {
      ids.push(target.provider_id);
    }
  }
  return ids;
}
