import {
  hasKnownRemaining,
  limitTone,
  remainingPercent,
  type KnownProviderUsageLimit,
} from "./limits";
import { isProxySilent } from "./proxy-state";
import {
  signInName,
  type ProviderUsageProxyModel,
  type ProviderUsageRowModel,
  type ProviderUsageViewModel,
} from "./view-model";

/** The sign-in and limit the menu bar item shows. */
export interface ProviderUsageTrayReading {
  row: ProviderUsageRowModel;
  limit: KnownProviderUsageLimit;
  pinned: boolean;
}

/** The pin whose row is gone or cannot open, so no detail can offer Unpin. */
export function unreachablePinId(
  rows: readonly ProviderUsageRowModel[],
  pinnedId: string | null
): string | null {
  const pinned = rows.find(row => row.id === pinnedId);
  return pinned?.readable ? null : pinnedId;
}

function pinnedLimit(row: ProviderUsageRowModel): KnownProviderUsageLimit | null {
  const weekly = row.limits.find(limit => limit.period === "week");
  return weekly && hasKnownRemaining(weekly) ? weekly : row.tightest;
}

/**
 * The pinned sign-in's weekly limit (its tightest one when it has none), else the limit the daemon
 * says ends first. A pin whose row is gone, or has no number, does not hold the item. With a proxy
 * the item counts accounts in place of the lowest limit.
 */
export function selectTrayReading(
  viewModel: ProviderUsageViewModel,
  pinnedId: string | null
): ProviderUsageTrayReading | null {
  const pinned = viewModel.rows.find(row => row.id === pinnedId);
  const limit = pinned ? pinnedLimit(pinned) : null;
  if (pinned && limit) return { row: pinned, limit, pinned: true };
  if (viewModel.proxy) return null;
  const { tray } = viewModel;
  const row = tray && viewModel.rows.find(entry => entry.providerId === tray.provider_id);
  if (!row) return null;
  const signalled = row.limits.find(entry => entry.id === tray.window_id);
  const remaining = remainingPercent(tray.used_percent);
  return signalled && remaining !== null
    ? { row, limit: { ...signalled, remaining }, pinned: false }
    : null;
}

/**
 * The last reading of the sign-in failed. An account is also old while its proxy is silent, and
 * that is not a failed reading.
 */
export function lastReadingFailed(row: ProviderUsageRowModel): boolean {
  return row.account ? row.account.failed : row.stale;
}

export interface ProviderUsageTrayCount {
  available: number;
  total: number;
}

/** "6/11": the accounts of the proxy that can work now; `null` while none can be counted. */
export function selectTrayCount(
  proxy: ProviderUsageProxyModel | null
): ProviderUsageTrayCount | null {
  if (!proxy || proxy.pools.length === 0) return null;
  return {
    available: proxy.pools.reduce((sum, pool) => sum + pool.available, 0),
    total: proxy.pools.reduce((sum, pool) => sum + pool.total, 0),
  };
}

/**
 * The mark beside the number: the proxy is offline, one of its providers has no available account,
 * or, without a proxy, the limit on show is almost at its end.
 */
export function warnsInTray(
  { proxy }: ProviderUsageViewModel,
  reading: ProviderUsageTrayReading | null
): boolean {
  if (proxy) {
    // Counts from before a check that still runs do not say what is available now.
    return (
      proxy.state === "offline" ||
      (!isProxySilent(proxy) && proxy.pools.some(pool => pool.available === 0))
    );
  }
  return reading !== null && limitTone(reading.limit.remaining) === "destructive";
}

/** What the item calls a sign-in: an account of the proxy has only its login, or its hidden name. */
export function trayRowName(
  row: ProviderUsageRowModel,
  names: ReadonlyMap<string, string>
): string {
  return (row.account && names.get(row.id)) || signInName(row);
}
