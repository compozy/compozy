import type { ProviderUsageLimit, ProviderUsagePeriod } from "./limits";
import { poolCount, rowLimit, type ProviderUsageRowModel } from "./view-model";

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
  /** One provider can have accounts of the proxy and a direct second login: two groups. */
  key: string;
  family: string;
  name: string;
  rows: ProviderUsageRowModel[];
  /** A direct sign-in beside a proxy: its head says so, in place of a count. */
  direct: boolean;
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
  /** Some provider uses the proxy, so the direct sign-ins are marked. */
  beside?: boolean;
}

/** The accounts of the proxy have the daemon's own count, also for a filtered or hidden row. */
function groupCount(group: readonly ProviderUsageRowModel[]) {
  const [first] = group;
  if (first?.proxied) {
    const { available, total, returnsAt: reopensAt } = poolCount(first.target);
    return { unreadable: !first.target.pool, available, total, returnsAt: reopensAt };
  }
  const readable = group.filter(row => row.readable);
  const waits = readable.map(returnsAt);
  const available = waits.filter(wait => wait === undefined).length;
  const known = waits.flatMap(wait => wait ?? []);
  return {
    unreadable: readable.length === 0,
    available,
    total: group.length,
    returnsAt: available === 0 && known.length > 0 ? Math.min(...known) : null,
  };
}

/**
 * Accounts of the proxy, then direct sign-ins, each in daemon order. In a group the pinned row
 * leads, then daemon order or the next reset.
 */
export function buildProviderUsageGroups(
  rows: readonly ProviderUsageRowModel[],
  { period, byNextReset, pinnedId, beside = false }: ProviderUsageGroupOptions
): ProviderUsageGroup[] {
  const resetOf = (row: ProviderUsageRowModel) =>
    rowLimit(row, period)?.resetsAt ?? Number.POSITIVE_INFINITY;
  const byKey = new Map<string, ProviderUsageRowModel[]>();
  for (const row of [...rows.filter(row => row.proxied), ...rows.filter(row => !row.proxied)]) {
    const key = `${row.proxied ? "proxy" : "direct"}:${row.family}`;
    const group = byKey.get(key);
    if (group) group.push(row);
    else byKey.set(key, [row]);
  }
  return [...byKey].map(([key, group]) => ({
    key,
    family: group[0]?.family ?? key,
    name: group[0]?.familyName ?? key,
    rows: [...group].sort((left, right) => {
      if (left.id === pinnedId) return -1;
      if (right.id === pinnedId) return 1;
      if (!byNextReset) return 0;
      const a = resetOf(left);
      const b = resetOf(right);
      return a === b ? 0 : a - b;
    }),
    direct: beside && group[0]?.proxied === false,
    ...groupCount(group),
  }));
}

export interface ProviderUsageTab {
  family: string;
  name: string;
  count: number;
}

/** One tab for each provider, with the number of its sign-ins. */
export function providerUsageTabs(groups: readonly ProviderUsageGroup[]): ProviderUsageTab[] {
  const tabs = new Map<string, ProviderUsageTab>();
  for (const { family, name, rows } of groups) {
    const count = (tabs.get(family)?.count ?? 0) + rows.length;
    tabs.set(family, { family, name, count });
  }
  return [...tabs.values()];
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

export const PROVIDER_USAGE_ALL_TAB = "all";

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
