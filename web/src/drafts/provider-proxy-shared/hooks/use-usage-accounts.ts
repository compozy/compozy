import { useEffect, useRef, useState } from "react";

import { ACCOUNT_SETS, DIRECT_QUIET, NOW, directAccount, type AccountSet } from "../fixtures";
import {
  accountLabels,
  buildPools,
  matchesQuery,
  needsAttention,
  tightestAccount,
  type ProxyState,
  type UsageAccount,
  type UsagePeriod,
} from "../model";

export type UsageView = "accounts" | "windows";
export type EmptyReason = "off" | "no-providers" | "failed";
export type TestState = "running" | "failed";

/** What a gallery state starts from; every control moves on from there. */
export interface UsageScene {
  set: AccountSet;
  /** No proxy is configured: every provider uses its own sign-in. */
  direct?: boolean;
  /** Usage has nothing to list. */
  empty?: EmptyReason;
  proxy?: ProxyState;
  tab?: string;
  view?: UsageView;
  period?: UsagePeriod;
  page?: number;
  openId?: string;
  pinnedId?: string;
  query?: string;
  namesHidden?: boolean;
  test?: { id: string; state: TestState };
}

const TEST_MS = 1_400;
const READ_MS = 450;

/** The scene with a value for everything it leaves out. */
function sceneStart(scene: UsageScene) {
  return {
    direct: scene.direct ?? false,
    empty: scene.empty ?? null,
    proxy: scene.proxy ?? "connected",
    tab: scene.tab ?? "all",
    view: scene.view ?? "accounts",
    period: scene.period ?? "week",
    page: scene.page ?? 0,
    openId: scene.openId ?? null,
    pinnedId: scene.pinnedId ?? null,
    query: scene.query ?? null,
    namesHidden: scene.namesHidden ?? false,
    test: scene.test ?? null,
  };
}

export function useUsageAccounts(scene: UsageScene) {
  const start = sceneStart(scene);
  const { direct, empty } = start;
  const [fixed, setFixed] = useState<ReadonlySet<string>>(new Set());
  const accounts: readonly UsageAccount[] = ACCOUNT_SETS[scene.set].map(account =>
    fixed.has(account.id) ? (directAccount(account.id) ?? account) : account
  );
  const [proxy, setProxy] = useState<ProxyState>(start.proxy);
  const [tab, setTab] = useState(start.tab);
  const [view, setView] = useState<UsageView>(start.view);
  const [period, setPeriod] = useState<UsagePeriod>(start.period);
  const [page, setPage] = useState(start.page);
  const [openId, setOpenId] = useState<string | null>(start.openId);
  const [pinnedId, setPinnedId] = useState<string | null>(start.pinnedId);
  const [query, setQuery] = useState<string | null>(start.query);
  const [namesHidden, setNamesHidden] = useState(start.namesHidden);
  const [byNextReset, setByNextReset] = useState(false);
  const [test, setTest] = useState(start.test);
  const [reading, setReading] = useState(0);
  const testTimer = useRef<ReturnType<typeof setTimeout>>(undefined);

  useEffect(() => () => clearTimeout(testTimer.current), []);
  useEffect(() => {
    if (reading === 0) return;
    const timer = setTimeout(() => setReading(left => left - 1), READ_MS);
    return () => clearTimeout(timer);
  }, [reading]);

  const labels = accountLabels(accounts, namesHidden);
  const quiet = direct ? DIRECT_QUIET : [];
  const pools = buildPools(accounts, { period, byNextReset, pinnedId });
  const shown = pools.flatMap(pool => {
    if (tab !== "all" && pool.provider !== tab) return [];
    const matches = pool.accounts.filter(account =>
      matchesQuery(account, labels[account.id]!, query ?? "")
    );
    return matches.length > 0 ? [{ ...pool, accounts: matches }] : [];
  });
  const proxied = pools.filter(pool => pool.source === "proxy");

  return {
    direct,
    empty,
    quiet,
    tightest: direct ? tightestAccount(accounts) : null,
    accounts,
    proxy,
    pools,
    proxied,
    shown,
    labels,
    tab,
    view,
    period,
    page,
    openId,
    pinned: accounts.find(account => account.id === pinnedId) ?? null,
    query,
    namesHidden,
    byNextReset,
    test,
    reading,
    available: proxied.reduce((sum, pool) => sum + pool.available, 0),
    total: proxied.reduce((sum, pool) => sum + pool.accounts.length, 0),
    attention: accounts.filter(needsAttention).length,
    readAt: proxy === "offline" ? NOW - 19 * 60_000 : NOW,
    setTab: (next: string) => {
      setTab(next);
      setOpenId(null);
    },
    setView,
    setPeriod: (next: UsagePeriod) => {
      setPeriod(next);
      setPage(0);
    },
    setPage,
    toggleRow: (id: string) => setOpenId(current => (current === id ? null : id)),
    /** From a reset window to the account it belongs to. */
    openAccount: (id: string) => {
      setView("accounts");
      setOpenId(id);
    },
    togglePin: (id: string) => setPinnedId(current => (current === id ? null : id)),
    setQuery,
    setNamesHidden,
    setByNextReset,
    refresh: (count?: number) => setReading(count ?? accounts.length),
    /** Allow or Try again on a blocked provider: it reads, and its numbers come. */
    unblock: (id: string) => {
      setFixed(current => new Set([...current, id]));
      setReading(1);
    },
    reconnect: () => setProxy("connected"),
    runTest: (id: string) => {
      clearTimeout(testTimer.current);
      setTest({ id, state: "running" });
      testTimer.current = setTimeout(() => setTest({ id, state: "failed" }), TEST_MS);
    },
  };
}

export type UsageAccountsModel = ReturnType<typeof useUsageAccounts>;
