import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import type { ProviderUsageEnvelope, ProviderUsageTarget, ProviderUsageTraySignal } from "../types";

import { formatAmount, formatAmountLeft, formatPlan, isOlderThan, parseTime } from "./format";
import {
  hasKnownRemaining,
  limitForPeriod,
  remainingPercent,
  targetLimits,
  tightestLimit,
  type KnownProviderUsageLimit,
  type ProviderUsageLimit,
  type ProviderUsagePeriod,
} from "./limits";
import { needsProviderUsageAttention, showsUsageData } from "./status";

/** One sign-in: a provider, or a configured second login of it. */
export interface ProviderUsageRowModel {
  /** Stable across reads. A direct sign-in is its provider; an alias keeps its own ID. */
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
  target: ProviderUsageTarget;
  /** Every limit, while the target has numbers to show. */
  limits: ProviderUsageLimit[];
  /** The limit that ends first. */
  tightest: KnownProviderUsageLimit | null;
  /** The last reading failed; the numbers are from an earlier one. */
  stale: boolean;
}

export interface ProviderUsageViewModel {
  profileId: string;
  revision: number;
  enabled: boolean;
  /** The daemon runs on macOS, where Claude Keychain consent exists. */
  keychainSupported: boolean;
  tray: ProviderUsageTraySignal | null;
  /** Ordered as the daemon returns them (provider catalog order). */
  rows: ProviderUsageRowModel[];
  /** The oldest reading behind the numbers on screen: what "Updated 11:21" claims. */
  readAt: number | null;
}

export function toProviderUsageRow(
  target: ProviderUsageTarget,
  familyName: string = target.provider_name
): ProviderUsageRowModel {
  const limits = showsUsageData(target) ? targetLimits(target) : [];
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
    limits,
    tightest: tightestLimit(limits),
    stale: target.status === "stale",
  };
}

function oldestReading(targets: readonly ProviderUsageTarget[]): number | null {
  const of = (status: ProviderUsageTarget["status"]) =>
    targets.flatMap(target =>
      target.status === status ? (parseTime(target.measured_at) ?? []) : []
    );
  // A failed reading says so in its own row; it does not make the others look old.
  const fresh = of("ok");
  const times = fresh.length > 0 ? fresh : of("stale");
  return times.length > 0 ? Math.min(...times) : null;
}

export function buildProviderUsageViewModel(
  envelope: ProviderUsageEnvelope
): ProviderUsageViewModel {
  const names = new Map(envelope.targets.map(target => [target.provider_id, target.provider_name]));
  return {
    profileId: envelope.profile_id,
    revision: envelope.revision,
    enabled: envelope.enabled,
    keychainSupported: envelope.keychain_supported,
    tray: envelope.tray,
    rows: envelope.targets.map(target =>
      toProviderUsageRow(target, names.get(target.collector_id || target.provider_id))
    ),
    readAt: oldestReading(envelope.targets),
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

/** The tray control exists only while the feature is on and the profile has a target. */
export function hasProviderUsageTargets(viewModel: ProviderUsageViewModel | null): boolean {
  return viewModel !== null && viewModel.enabled && viewModel.rows.length > 0;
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
      // Without a login the name is already the configured one: there is nothing to hide.
      if (row.login === null) return [row.id, signInName(row)];
      return [row.id, hidden ? `${row.familyName} ${index}` : row.login];
    })
  );
}

/** The money of a row without a percent: its first balance, or what it spent. */
export function rowMoney(row: ProviderUsageRowModel, locale: Locale = getLocale()): string | null {
  if (!showsUsageData(row.target)) return null;
  const [balance] = row.target.balances;
  if (balance) return formatAmountLeft(balance.remaining, locale);
  const [cap] = row.target.spend_caps;
  return cap
    ? m.web_core_format_amount_spent({ format_amount: formatAmount(cap.used, locale) }, { locale })
    : null;
}

/** When limits that apply together let work continue: undefined now, null at an unknown time. */
function limitsReturnAt(limits: readonly ProviderUsageLimit[]): number | null | undefined {
  const empty = limits.filter(limit => limit.remaining === 0);
  if (empty.length === 0) return undefined;
  const resets = empty.map(limit => limit.resetsAt);
  return resets.includes(null) ? null : Math.max(...resets.flatMap(at => at ?? []));
}

/**
 * A sign-in works until a limit of the whole sign-in is empty; one model's limit does not stop it.
 * A sign-in that has limits only for models works while one model works, and returns with the first.
 */
function returnsAt(row: ProviderUsageRowModel): number | null | undefined {
  const whole = row.limits.filter(limit => limit.scope === "");
  if (whole.length > 0) return limitsReturnAt(whole);
  const waits = [...new Set(row.limits.map(limit => limit.scope))].map(scope =>
    limitsReturnAt(row.limits.filter(limit => limit.scope === scope))
  );
  if (waits.length === 0 || waits.includes(undefined)) return undefined;
  const known = waits.flatMap(wait => wait ?? []);
  return known.length > 0 ? Math.min(...known) : null;
}

export interface ProviderUsageGroup {
  family: string;
  name: string;
  rows: ProviderUsageRowModel[];
  /** No row of the group can be read, so there is no count to claim. */
  unreadable: boolean;
  available: number;
  total: number;
  /** The earliest known return, while no sign-in is available. */
  returnsAt: number | null;
}

export interface ProviderUsageGroupOptions {
  period: ProviderUsagePeriod;
  byNextReset: boolean;
  pinnedId: string | null;
}

/** Groups in daemon order; in a group the pinned row leads, then daemon order or the next reset. */
export function buildProviderUsageGroups(
  rows: readonly ProviderUsageRowModel[],
  { period, byNextReset, pinnedId }: ProviderUsageGroupOptions
): ProviderUsageGroup[] {
  const resetOf = (row: ProviderUsageRowModel) =>
    limitForPeriod(row.limits, period)?.resetsAt ?? Number.POSITIVE_INFINITY;
  const families = new Map<string, ProviderUsageRowModel[]>();
  for (const row of rows) {
    const group = families.get(row.family);
    if (group) group.push(row);
    else families.set(row.family, [row]);
  }
  return [...families].map(([family, group]) => {
    const readable = group.filter(row => showsUsageData(row.target));
    const waits = readable.map(returnsAt);
    const available = waits.filter(wait => wait === undefined).length;
    const known = waits.flatMap(wait => wait ?? []);
    return {
      family,
      name: group[0]?.familyName ?? family,
      rows: [...group].sort((left, right) => {
        if (left.id === pinnedId) return -1;
        if (right.id === pinnedId) return 1;
        if (!byNextReset) return 0;
        const a = resetOf(left);
        const b = resetOf(right);
        return a === b ? 0 : a - b;
      }),
      unreadable: readable.length === 0,
      available,
      total: group.length,
      returnsAt: available === 0 && known.length > 0 ? Math.min(...known) : null,
    };
  });
}

/** Search over what a row shows: its name, configured name, plan and provider. */
export function matchesProviderUsageQuery(
  row: ProviderUsageRowModel,
  name: string,
  query: string
): boolean {
  const needle = query.trim().toLowerCase();
  if (needle === "") return true;
  return [name, row.alias ?? "", row.plan, row.familyName].some(text =>
    text.toLowerCase().includes(needle)
  );
}

/** Keeps the rows of one tab and search; a group keeps its own count, not the count of the result. */
export function filterProviderUsageGroups(
  groups: readonly ProviderUsageGroup[],
  { tab, query, names }: { tab: string; query: string; names: ReadonlyMap<string, string> }
): ProviderUsageGroup[] {
  return groups.flatMap(group => {
    if (tab !== PROVIDER_USAGE_ALL_TAB && group.family !== tab) return [];
    const rows = group.rows.filter(row =>
      matchesProviderUsageQuery(row, names.get(row.id) ?? "", query)
    );
    return rows.length > 0 ? [{ ...group, rows }] : [];
  });
}

export const PROVIDER_USAGE_ALL_TAB = "all";

export function countProviderUsageAttention(rows: readonly ProviderUsageRowModel[]): number {
  return rows.filter(row => needsProviderUsageAttention(row.target)).length;
}

/** The sign-in and limit the menu bar item shows. */
export interface ProviderUsageTrayReading {
  row: ProviderUsageRowModel;
  limit: KnownProviderUsageLimit;
  pinned: boolean;
}

/** The pinned sign-in while its row cannot open, so its detail cannot offer Unpin. */
export function unreadablePinId(
  rows: readonly ProviderUsageRowModel[],
  pinnedId: string | null
): string | null {
  const pinned = rows.find(row => row.id === pinnedId);
  return pinned && !showsUsageData(pinned.target) ? pinned.id : null;
}

function pinnedLimit(row: ProviderUsageRowModel): KnownProviderUsageLimit | null {
  const weekly = row.limits.find(limit => limit.period === "week");
  return weekly && hasKnownRemaining(weekly) ? weekly : row.tightest;
}

/**
 * The pinned sign-in's weekly limit (its tightest one when it has none), else the limit the daemon
 * says ends first. A pin whose row is gone, or has no number, does not hold the item.
 */
export function selectTrayReading(
  viewModel: ProviderUsageViewModel,
  pinnedId: string | null
): ProviderUsageTrayReading | null {
  const pinned = viewModel.rows.find(row => row.id === pinnedId);
  const limit = pinned ? pinnedLimit(pinned) : null;
  if (pinned && limit) return { row: pinned, limit, pinned: true };
  const { tray } = viewModel;
  const row = tray && viewModel.rows.find(entry => entry.providerId === tray.provider_id);
  if (!row) return null;
  const signalled = row.limits.find(entry => entry.id === tray.window_id);
  const remaining = remainingPercent(tray.used_percent);
  return signalled && remaining !== null
    ? { row, limit: { ...signalled, remaining }, pinned: false }
    : null;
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
