// Suite: Provider usage view model
// Invariant: The daemon envelope maps to truthful presentation — quota that is left with its tone,
// the limit of the period per row, groups with their available count, the menu bar reading, one row
// for each account of the provider proxy with the daemon's own counts and the state of the proxy,
// native-unit money, client-derived reset text, reset windows on one axis, status reasons with only
// the actions the host can honor, and the popover-open refresh set.
// Boundary IN: pure lib, fed `_dx.md`-shaped fixtures.
// Boundary OUT: rendering (components suite), saved preferences and request/stream wiring (hooks suite).
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { describe, expect, it } from "vitest";

import {
  PROVIDER_USAGE_FIXTURE_NOW as NOW,
  balanceTarget,
  claudeAliasTarget,
  claudeOkTarget,
  codexOkTarget,
  defaultUsageEnvelope,
  edgeCaseTarget,
  statusTargets,
  usageEnvelope,
  usageTarget,
  usageTray,
  usageWindow,
} from "../../mocks/fixtures";
import {
  checkingUsageEnvelope,
  claudePoolTarget,
  codexPoolTarget,
  hiddenUsageEnvelope,
  mixedUsageEnvelope,
  offlineUsageEnvelope,
  poolAccount,
  pooledTarget,
  pooledUsageEnvelope,
  unreadPool,
} from "../../mocks/proxy-fixtures";
import type { ProviderUsageTarget } from "../../types";
import { describeProviderUsageRow } from "../account-status";
import { providerUsageReason } from "../error-reason";
import {
  formatAmount,
  formatAmountLeft,
  formatMoment,
  formatPlan,
  formatReadAt,
  formatResetLine,
  formatResetMoment,
  formatResetWait,
  formatResetsIn,
} from "../format";
import { buildProviderUsageGroups, filterProviderUsageGroups, providerUsageTabs } from "../groups";
import {
  distinctLimitName,
  formatRemaining,
  limitForPeriod,
  limitName,
  limitTone,
  remainingPercent,
  targetLimits,
  tightestLimit,
  toProviderUsageLimit,
} from "../limits";
import { needsManagementKey, withProxyCheck } from "../proxy-state";
import { axisShare, buildResetAxis, resetWindowsOnAxis } from "../reset-axis";
import { describeProviderUsageStatus } from "../status";
import { selectTrayCount, selectTrayReading, unreachablePinId, warnsInTray } from "../tray";
import {
  buildProviderUsageViewModel,
  countProviderUsageAttention,
  hasProviderUsageTargets,
  providerUsageRowNames,
  rowLimit,
  rowMoney,
  targetsNeedingOpenRefresh,
} from "../view-model";

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;
const iso = (offsetMs: number) => new Date(NOW + offsetMs).toISOString();
const BY_WEEK = { period: "week", byNextReset: false, pinnedId: null } as const;

const viewModelOf = (targets: ProviderUsageTarget[]) =>
  buildProviderUsageViewModel(usageEnvelope(targets, {}, NOW));

describe("limits", () => {
  it("Should turn percent used into quota left and keep an unknown one unknown", () => {
    expect(remainingPercent(72)).toBe(28);
    expect(remainingPercent(112)).toBe(0);
    expect(remainingPercent(null)).toBeNull();
    expect(formatRemaining(28, "en")).toBe("28%");
    expect(formatRemaining(0.3, "en")).toBe("<1%");
    expect(formatRemaining(0, "en")).toBe("0%");
    expect(formatRemaining(null, "en")).toBe("Unknown");
  });

  it("Should never round a limit in use up to a full one", () => {
    expect(formatRemaining(99.7, "en")).toBe("99%");
    expect(formatRemaining(100, "en")).toBe("100%");
  });

  it("Should band quota left into its three tones", () => {
    expect([0, 10, 10.1, 35, 35.1, 100].map(limitTone)).toEqual([
      "destructive",
      "destructive",
      "warning",
      "warning",
      "success",
      "success",
    ]);
  });

  it("Should pick the lowest known limit and break ties on the earlier reset", () => {
    const limits = [
      usageWindow({ id: "session", label: "Session", used_percent: 40, resets_at: iso(HOUR) }),
      usageWindow({ id: "late", label: "Late", used_percent: 88, resets_at: iso(3 * DAY) }),
      usageWindow({ id: "early", label: "Early", used_percent: 88, resets_at: iso(DAY) }),
      usageWindow({ id: "unknown", label: "Unknown", used_percent: null }),
    ].map(toProviderUsageLimit);
    expect(tightestLimit(limits)?.id).toBe("early");
    expect(tightestLimit(limits.slice(-1))).toBeNull();
    expect(tightestLimit([])).toBeNull();
  });

  it("Should show the limit of the period, else the sign-in's own known limit", () => {
    const claude = targetLimits(claudeOkTarget(NOW));
    expect(limitForPeriod(claude, "week")?.id).toBe("weekly");
    expect(limitForPeriod(claude, "session")?.id).toBe("session");
    const monthly = targetLimits(
      usageTarget({
        provider_id: "cursor",
        provider_name: "Cursor",
        windows: [
          usageWindow({ id: "daily", label: "Daily", kind: "daily" }),
          usageWindow({ id: "monthly", label: "Monthly", kind: "monthly", used_percent: 41 }),
        ],
      })
    );
    const shown = limitForPeriod(monthly, "week");
    expect(shown?.id).toBe("monthly");
    expect(shown && limitName(shown, "en")).toBe("Monthly");
    expect(limitForPeriod([], "week")).toBeNull();
  });

  it("Should name a limit by its model, else by its period, in the operator's language", () => {
    const [session, weekly, opus] = targetLimits(claudeOkTarget(NOW));
    if (!session || !weekly || !opus) throw new Error("the Claude fixture has three limits");
    expect([session, weekly, opus].map(limit => limitName(limit, "en"))).toEqual([
      "5 hours",
      "Weekly",
      "Opus",
    ]);
    expect([session, weekly].map(limit => limitName(limit, "pt-BR"))).toEqual([
      "5 horas",
      "Semanal",
    ]);
    const daily = { ...opus, id: "opus_session", period: "session" as const, durationMs: 5 * HOUR };
    expect(distinctLimitName(opus, [opus, daily], "en")).toBe("Opus · weekly");
    expect(distinctLimitName(opus, [weekly, opus], "en")).toBe("Opus");
  });

  it("Should keep the provider's own name of a limit without a period", () => {
    const [, , , plan] = targetLimits(edgeCaseTarget(NOW));
    expect(plan && limitName(plan, "en")).toBe("Plan");
  });

  it("Should read the rolling hours and other durations as limits of the whole sign-in", () => {
    const [rolling, minute, seconds] = [
      usageWindow({
        id: "rolling",
        label: "Rolling (5 hours)",
        kind: "session",
        duration_seconds: 18_000,
      }),
      usageWindow({ id: "window:60", label: "Usage", kind: "other", duration_seconds: 60 }),
      usageWindow({ id: "window:30", label: "Usage", kind: "other", duration_seconds: 30 }),
    ].map(toProviderUsageLimit);
    if (!rolling || !minute || !seconds) throw new Error("the test gives three limits");
    expect([rolling, minute, seconds].map(limit => limit.scope)).toEqual(["", "", ""]);
    expect([rolling, minute, seconds].map(limit => limitName(limit, "en"))).toEqual([
      "5 hours",
      "1m",
      "30 seconds",
    ]);
  });
});

describe("format", () => {
  it("Should isolate cached currency and unit formats by language", () => {
    const previous = getLocalePreference();
    try {
      const amount = { value: "1234.50", unit: "USD" };
      setLocalePreference("en");
      expect(formatAmount(amount)).toBe("$1,234.50");
      setLocalePreference("pt-BR");
      expect(formatAmount(amount)).toMatch(/US\$\s1\.234,50/);
      expect(formatAmount({ ...amount, unit: "tokens" })).toBe("1.234,5 tokens");
      expect(formatAmountLeft(amount)).toMatch(/US\$\s1\.234,50 restantes/);
      setLocalePreference("en");
      expect(formatAmount(amount)).toBe("$1,234.50");
    } finally {
      setLocalePreference(previous);
    }
  });

  it("Should keep native units and currencies", () => {
    expect(formatAmount({ value: "12.40", unit: "USD" })).toBe("$12.40");
    expect(formatAmount({ value: "120", unit: "credits" })).toBe("120 credits");
    expect(formatAmount({ value: "30", unit: "CNY" })).toBe("CN¥30.00");
    expect(formatAmount({ value: "n/a", unit: "tokens" })).toBe("n/a tokens");
  });

  it("Should derive the wait from the absolute reset time (UT-061)", () => {
    const reset = (resetsAt: number | null, resetText = "") => ({ resetsAt, resetText });
    const wait = (offsetMs: number) => formatResetWait(reset(NOW + offsetMs), NOW, "en");
    expect(wait(2 * DAY + 4 * HOUR)).toBe("2d 4h");
    expect(wait(3 * HOUR)).toBe("3h");
    expect(wait(2 * MINUTE)).toBe("2m");
    expect(wait(-1)).toBe("Resetting…");
    expect(formatResetWait(reset(null), NOW, "en")).toBe("No reset time");
    expect(formatResetWait(reset(null, "tomorrow"), NOW, "en")).toBe("tomorrow");
    expect(formatResetWait(reset(NOW + 3 * HOUR, "tomorrow"), NOW, "en")).toBe("3h");
    expect(formatResetsIn(reset(NOW + 3 * HOUR, "tomorrow"), NOW, "en")).toBe("resets in 3h");
    expect(formatResetsIn(reset(null, "tomorrow"), NOW, "en")).toBe("tomorrow");
    expect(formatResetsIn(reset(null), NOW, "en")).toBeNull();
  });

  it("Should date a reset, and show provider text only when no time exists (UT-059)", () => {
    const now = new Date(2026, 9, 20, 11, 0).getTime();
    const today = new Date(2026, 9, 20, 16, 10).getTime();
    const later = new Date(2026, 9, 28, 12, 41).getTime();
    expect(formatMoment(today, now, "en")).toBe("Today at 16:10");
    expect(formatMoment(later, now, "en")).toBe("Oct 28 at 12:41");
    expect(formatMoment(today, now, "pt-BR")).toBe("Hoje às 16:10");
    expect(formatReadAt(today, now, "en")).toBe("Read at 16:10");
    expect(formatReadAt(later, now, "en")).toBe("Read on Oct 28 at 12:41");
    expect(formatReadAt(later, now, "pt-BR")).toMatch(/^Lido em 28 de out\.? às 12:41$/);
    const own = { resetsAt: null, resetText: "Resets monthly" };
    expect(formatResetMoment(own, now, "en")).toBe("Resets monthly");
    expect(formatResetLine(own, now, "en")).toBe("Resets monthly");
    expect(formatResetMoment({ ...own, resetText: "" }, now, "en")).toBe("No reset time");
    expect(formatResetMoment({ ...own, resetsAt: today }, now, "en")).toBe("Today at 16:10");
  });

  it("Should describe a plan for display", () => {
    expect(formatPlan("max_20x")).toBe("Max 20x");
  });
});

describe("reset axis", () => {
  it.each(["week", "session"] as const)("Should hold now on the first %s page only", period => {
    const first = buildResetAxis(period, 0, NOW);
    const next = buildResetAxis(period, 1, NOW);
    expect(axisShare(first, NOW)).toBeGreaterThan(0);
    expect(axisShare(first, NOW)).toBeLessThan(25);
    expect(axisShare(next, NOW)).toBeLessThan(0);
    expect(next.start).toBeGreaterThan(first.start);
    expect(next.start).toBeLessThan(first.end);
  });

  it("Should repeat a window along the axis and mark the one in use", () => {
    const axis = buildResetAxis("week", 0, NOW);
    const windows = resetWindowsOnAxis(axis, { resetsAt: NOW + 2 * DAY, durationMs: 7 * DAY }, NOW);
    expect(windows.map(window => window.phase)).toEqual(["current", "next", "next"]);
    expect(windows[0]).toMatchObject({ start: axis.start, end: NOW + 2 * DAY });
    expect(windows.at(-1)?.end).toBe(axis.end);
  });

  it.each([60 * MINUTE, 10 * MINUTE, 5 * MINUTE, MINUTE, 1_000])(
    "Should keep the reset times of a period of %d ms with a bounded number of windows",
    durationMs => {
      const axis = buildResetAxis("session", 0, NOW);
      const resetsAt = NOW + durationMs / 2;
      const windows = resetWindowsOnAxis(axis, { resetsAt, durationMs }, NOW);
      expect(windows.filter(window => window.phase === "current")).toEqual([
        { start: resetsAt - durationMs, end: resetsAt, phase: "current" },
      ]);
      expect(windows.length).toBeLessThanOrEqual(62);
      // The windows cover the axis without a gap, and each limit between two of them is a reset.
      expect(windows[0]?.start).toBe(axis.start);
      expect(windows.at(-1)?.end).toBe(axis.end);
      for (const [index, window] of windows.slice(1).entries()) {
        expect(window.start).toBe(windows[index]?.end);
        expect(Math.abs(window.start - resetsAt) % durationMs).toBe(0);
      }
    }
  );

  it.each([
    { name: "before", offset: -30_000 },
    { name: "at", offset: 0 },
    { name: "just after", offset: 30_000 },
    { name: "at the limit of the clock drift after", offset: 2 * MINUTE },
  ])("Should end the window in use at a reset $name one full length from now", ({ offset }) => {
    const axis = buildResetAxis("session", 0, NOW);
    const resetsAt = NOW + 5 * HOUR + offset;
    const windows = resetWindowsOnAxis(axis, { resetsAt, durationMs: 5 * HOUR }, NOW);
    expect(windows.filter(window => window.phase === "current")).toEqual([
      { start: resetsAt - 5 * HOUR, end: resetsAt, phase: "current" },
    ]);
    expect(windows.map(window => window.phase)).toEqual(["past", "current", "next"]);
  });

  it("Should keep an imminent reset, and not take a later one for clock drift", () => {
    const axis = buildResetAxis("session", 0, NOW);
    const current = (resetsAt: number) =>
      resetWindowsOnAxis(axis, { resetsAt, durationMs: 5 * HOUR }, NOW).find(
        window => window.phase === "current"
      );
    expect(current(NOW + 30_000)).toMatchObject({ end: NOW + 30_000 });
    expect(current(NOW + 5 * HOUR + 10 * MINUTE)).toMatchObject({ end: NOW + 10 * MINUTE });
  });

  it("Should show only next windows of a short period on a later page", () => {
    const axis = buildResetAxis("session", 1, NOW);
    expect(resetWindowsOnAxis(axis, { resetsAt: NOW, durationMs: MINUTE }, NOW)).toEqual([
      { start: axis.start, end: axis.end, phase: "next" },
    ]);
  });

  it("Should draw no window without a reset time", () => {
    const axis = buildResetAxis("session", 0, NOW);
    expect(resetWindowsOnAxis(axis, { resetsAt: null, durationMs: 5 * HOUR }, NOW)).toEqual([]);
  });
});

describe("buildProviderUsageViewModel", () => {
  it("Should keep daemon order and claim the oldest measured time", () => {
    const viewModel = buildProviderUsageViewModel(defaultUsageEnvelope(NOW));
    expect(viewModel.rows.map(row => row.providerId)).toEqual(["claude", "codex"]);
    expect(viewModel.readAt).toBe(NOW - 2 * MINUTE);
    expect(viewModel.rows[0]?.tightest).toMatchObject({ id: "weekly_opus", remaining: 12 });
  });

  it("Should not let a failed reading make the fresh ones look old", () => {
    const { stale } = statusTargets(NOW);
    expect(viewModelOf([claudeOkTarget(NOW), stale]).readAt).toBe(NOW - MINUTE);
    expect(viewModelOf([stale]).readAt).toBe(NOW - 18 * MINUTE);
  });

  it("Should draw no limit for rows without usage data", () => {
    const status = statusTargets(NOW);
    const viewModel = viewModelOf([status.unsupported, status.error]);
    expect(viewModel.rows.every(row => row.limits.length === 0 && row.tightest === null)).toBe(
      true
    );
    expect(viewModel.readAt).toBeNull();
  });

  it("Should expose the tray control only while enabled with targets (UT-052)", () => {
    expect(hasProviderUsageTargets(null)).toBe(false);
    expect(
      hasProviderUsageTargets(
        buildProviderUsageViewModel(usageEnvelope([], { enabled: false }, NOW))
      )
    ).toBe(false);
    expect(hasProviderUsageTargets(buildProviderUsageViewModel(usageEnvelope([], {}, NOW)))).toBe(
      false
    );
    expect(hasProviderUsageTargets(buildProviderUsageViewModel(defaultUsageEnvelope(NOW)))).toBe(
      true
    );
  });

  it("Should carry the daemon's Keychain support into the view model", () => {
    const of = (keychain_supported: boolean) =>
      buildProviderUsageViewModel(usageEnvelope([], { keychain_supported }, NOW));
    expect(of(true).keychainSupported).toBe(true);
    expect(of(false).keychainSupported).toBe(false);
  });

  it("Should refresh on open only targets older than 60 s (UT-054)", () => {
    const fresh = { ...codexOkTarget(NOW), measured_at: iso(-30_000) };
    const old = usageTarget({
      provider_id: "claude",
      provider_name: "Claude",
      measured_at: iso(-90_000),
    });
    const status = statusTargets(NOW);
    const envelope = usageEnvelope([fresh, old, status.unsupported, status.refreshing], {}, NOW);
    expect(targetsNeedingOpenRefresh(envelope, NOW)).toEqual(["claude"]);
    const uncollected = { ...status.refreshing, refreshing: false };
    expect(targetsNeedingOpenRefresh(usageEnvelope([uncollected], {}, NOW), NOW)).toEqual([
      uncollected.provider_id,
    ]);
  });
});

describe("groups (UT-025)", () => {
  const status = statusTargets(NOW);
  const groupsOf = (
    targets: ProviderUsageTarget[],
    options: Partial<Parameters<typeof buildProviderUsageGroups>[1]> = {}
  ) => buildProviderUsageGroups(viewModelOf(targets).rows, { ...BY_WEEK, ...options });
  const empty = (id: string, resets: number | null): ProviderUsageTarget => ({
    ...claudeAliasTarget(NOW),
    provider_id: id,
    windows: [
      usageWindow({
        id: "weekly",
        label: "Weekly",
        kind: "weekly",
        used_percent: 100,
        resets_at: resets === null ? null : iso(resets),
      }),
    ],
  });

  it("Should group a second login under its provider and count the ones that can work", () => {
    const groups = groupsOf([claudeOkTarget(NOW), codexOkTarget(NOW), claudeAliasTarget(NOW)]);
    expect(groups.map(group => [group.name, group.rows.map(row => row.id)])).toEqual([
      ["Claude", ["claude", "claude-work"]],
      ["Codex", ["codex"]],
    ]);
    expect(groups[0]).toMatchObject({ available: 2, total: 2, unreadable: false });
  });

  it("Should give the earliest return while no sign-in is available", () => {
    const [group] = groupsOf([empty("claude-a", 3 * HOUR), empty("claude-b", 41 * MINUTE)]);
    expect(group).toMatchObject({ available: 0, total: 2, returnsAt: NOW + 41 * MINUTE });
    expect(groupsOf([empty("claude-a", null)])[0]).toMatchObject({ available: 0, returnsAt: null });
  });

  it("Should not stop a sign-in for the empty limit of one model", () => {
    const opusEmpty = claudeOkTarget(NOW);
    opusEmpty.windows = opusEmpty.windows.map(window =>
      window.id === "weekly_opus" ? { ...window, used_percent: 100 } : window
    );
    expect(groupsOf([opusEmpty])[0]).toMatchObject({ available: 1, total: 1 });
  });

  it("Should stop a sign-in whose rolling hours are empty", () => {
    const [group] = groupsOf([
      usageTarget({
        provider_id: "opencode",
        provider_name: "OpenCode",
        windows: [
          usageWindow({
            id: "rolling",
            label: "Rolling (5 hours)",
            kind: "session",
            used_percent: 100,
            resets_at: iso(HOUR),
          }),
          usageWindow({ id: "weekly", label: "Weekly", kind: "weekly", used_percent: 20 }),
        ],
      }),
    ]);
    expect(group).toMatchObject({ available: 0, total: 1, returnsAt: NOW + HOUR });
  });

  it.each<[string, Array<[number | null, number | null]>, number, number | null]>([
    [
      "one model has quota",
      [
        [100, HOUR],
        [40, 2 * HOUR],
      ],
      1,
      null,
    ],
    [
      "the quota of one model is unknown",
      [
        [100, HOUR],
        [null, null],
      ],
      1,
      null,
    ],
    [
      "every model is empty",
      [
        [100, 3 * HOUR],
        [100, 2 * HOUR],
      ],
      0,
      NOW + 2 * HOUR,
    ],
    [
      "one return is unknown",
      [
        [100, null],
        [100, 2 * HOUR],
      ],
      0,
      NOW + 2 * HOUR,
    ],
    [
      "no return is known",
      [
        [100, null],
        [100, null],
      ],
      0,
      null,
    ],
  ])(
    "Should count a sign-in with limits only for models when %s",
    (_when, models, available, returnsAt) => {
      const [group] = groupsOf([
        usageTarget({
          provider_id: "gemini",
          provider_name: "Gemini",
          windows: models.map(([used_percent, resets], index) =>
            usageWindow({
              id: `model:gemini-${index}`,
              label: `gemini-${index}`,
              kind: "model",
              used_percent,
              resets_at: resets === null ? null : iso(resets),
            })
          ),
        }),
      ]);
      expect(group).toMatchObject({ available, total: 1, returnsAt });
    }
  );

  it("Should wait for every empty limit of a model before it is usable again", () => {
    const limit = (model: string, period: "Session" | "Weekly", resets: number) =>
      usageWindow({
        id: `bucket:${model}-${period}`,
        label: `${model} · ${period}`,
        kind: period === "Session" ? "session" : "weekly",
        used_percent: 100,
        resets_at: iso(resets),
      });
    const [group] = groupsOf([
      usageTarget({
        provider_id: "agy",
        provider_name: "Antigravity",
        windows: [
          limit("Gemini", "Session", HOUR),
          limit("Gemini", "Weekly", 3 * DAY),
          limit("Claude", "Weekly", 2 * DAY),
        ],
      }),
    ]);
    expect(group).toMatchObject({ available: 0, returnsAt: NOW + 2 * DAY });
  });

  it("Should claim no count for a provider that cannot be read", () => {
    expect(groupsOf([status.needsConsent])[0]).toMatchObject({ unreadable: true });
    expect(groupsOf([status.needsConsent, claudeAliasTarget(NOW)])[0]).toMatchObject({
      unreadable: false,
      available: 1,
      total: 2,
    });
  });

  it("Should lead with the pinned row, then follow the chosen order", () => {
    const targets = [claudeOkTarget(NOW), claudeAliasTarget(NOW)];
    const ids = (options: Parameters<typeof groupsOf>[1]) =>
      groupsOf(targets, options)[0]?.rows.map(row => row.id);
    expect(ids({})).toEqual(["claude", "claude-work"]);
    expect(ids({ byNextReset: true })).toEqual(["claude-work", "claude"]);
    expect(ids({ byNextReset: true, period: "session" })).toEqual(["claude", "claude-work"]);
    expect(ids({ pinnedId: "claude-work" })).toEqual(["claude-work", "claude"]);
  });

  it("Should filter rows by tab and by what they show, and keep each group's count", () => {
    const viewModel = viewModelOf([
      claudeOkTarget(NOW),
      codexOkTarget(NOW),
      claudeAliasTarget(NOW),
    ]);
    const groups = buildProviderUsageGroups(viewModel.rows, BY_WEEK);
    const ids = (tab: string, query: string, hidden = false) =>
      filterProviderUsageGroups(groups, {
        tab,
        query,
        names: providerUsageRowNames(viewModel.rows, hidden),
      }).flatMap(group => group.rows.map(row => row.id));
    expect(ids("codex", "")).toEqual(["codex"]);
    expect(ids("all", " TEAM@ ")).toEqual(["claude-work"]);
    expect(ids("all", "max 20x")).toEqual(["claude"]);
    expect(ids("all", "claude work")).toEqual(["claude-work"]);
    expect(ids("all", "nothing")).toEqual([]);
    // A hidden login cannot be found: a match would reveal it.
    expect(ids("all", "team@", true)).toEqual([]);
    const [found] = filterProviderUsageGroups(groups, {
      tab: "all",
      query: "team@",
      names: providerUsageRowNames(viewModel.rows, false),
    });
    expect(found).toMatchObject({ available: 2, total: 2 });
  });

  it("Should replace each login, and only a login, while names are hidden", () => {
    const { rows } = viewModelOf([
      claudeOkTarget(NOW),
      claudeAliasTarget(NOW),
      balanceTarget(NOW),
      status.signedOut,
    ]);
    expect([...providerUsageRowNames(rows, false).values()]).toEqual([
      "alex@studio.example",
      "team@studio.example",
      "OpenRouter",
      "Cursor",
    ]);
    expect([...providerUsageRowNames(rows, true).values()]).toEqual([
      "Claude 1",
      "Claude 2",
      "OpenRouter",
      "Cursor",
    ]);
  });

  it("Should show money for a sign-in without a percent and count what waits for the operator", () => {
    const { rows } = viewModelOf([
      balanceTarget(NOW),
      status.needsConsent,
      status.error,
      status.stale,
      status.signedOut,
      status.rateLimited,
    ]);
    expect(rows[0]?.tightest).toBeNull();
    expect(rows[0] && rowMoney(rows[0], "en")).toBe("$8.10 left");
    expect(rows[1] && rowMoney(rows[1], "en")).toBeNull();
    expect(countProviderUsageAttention(rows)).toBe(3);
  });
});

describe("menu bar reading (UT-026)", () => {
  const viewModel = buildProviderUsageViewModel(
    usageEnvelope(
      [claudeOkTarget(NOW), codexOkTarget(NOW), balanceTarget(NOW)],
      { tray: usageTray({}, NOW) },
      NOW
    )
  );

  it("Should show the limit the daemon says ends first (UT-050)", () => {
    expect(selectTrayReading(viewModel, null)).toMatchObject({
      row: { id: "codex" },
      limit: { id: "weekly", remaining: 28 },
      pinned: false,
    });
  });

  it("Should show the pinned sign-in's weekly limit, else its lowest one", () => {
    expect(selectTrayReading(viewModel, "claude")).toMatchObject({
      row: { id: "claude" },
      limit: { id: "weekly", remaining: 39 },
      pinned: true,
    });
    const sessionOnly = codexOkTarget(NOW);
    sessionOnly.windows = sessionOnly.windows.filter(window => window.id === "session");
    expect(selectTrayReading(viewModelOf([sessionOnly]), "codex")).toMatchObject({
      limit: { id: "session", remaining: 77 },
    });
  });

  it.each(["removed-provider", "openrouter"])(
    "Should fall back to the daemon's limit when the pin has no number (%s)",
    pinnedId => {
      expect(selectTrayReading(viewModel, pinnedId)).toMatchObject({
        row: { id: "codex" },
        pinned: false,
      });
    }
  );

  it("Should show no number when no window is known (UT-051)", () => {
    expect(selectTrayReading(viewModelOf([balanceTarget(NOW)]), null)).toBeNull();
  });
});

describe("accounts of the provider proxy (UT-025)", () => {
  const pooled = buildProviderUsageViewModel(pooledUsageEnvelope({}, NOW));
  const mixed = buildProviderUsageViewModel(mixedUsageEnvelope(NOW));
  const offline = buildProviderUsageViewModel(offlineUsageEnvelope(NOW));
  const groupsOf = (
    viewModel: typeof mixed,
    options: Partial<Parameters<typeof buildProviderUsageGroups>[1]> = {}
  ) =>
    buildProviderUsageGroups(viewModel.rows, {
      ...BY_WEEK,
      beside: viewModel.proxy !== null,
      ...options,
    });
  const accountOf = (viewModel: typeof mixed, id: string) => {
    const row = viewModel.rows.find(entry => entry.id === id);
    if (!row) throw new Error(`no row for ${id}`);
    return row;
  };
  const words = (viewModel: typeof mixed, id: string) =>
    describeProviderUsageRow(accountOf(viewModel, id), { now: NOW, isMacHost: true, locale: "en" });

  it("Should show one row for each account, with its own numbers and never the window of the pool", () => {
    expect(pooled.rows.map(row => row.id)).toEqual([
      "acc_mira",
      "acc_noor",
      "acc_theo",
      "acc_ines",
      "acc_omar",
      "acc_lena",
      "acc_ravi",
      "acc_june",
    ]);
    expect(accountOf(pooled, "acc_mira")).toMatchObject({
      providerId: "claude",
      login: "mira@studio.example",
      plan: "Max 20x",
      tightest: { id: "weekly_opus", remaining: 8 },
    });
    expect(pooled.rows.flatMap(row => row.limits.map(limit => limit.id))).not.toContain("pool");
  });

  it("Should keep the fraction of an almost empty account and an unknown number apart", () => {
    const week = rowLimit(accountOf(pooled, "acc_noor"), "week");
    expect(week && formatRemaining(week.remaining, "en")).toBe("<1%");
    const unknown = pooledTarget({
      provider_id: "claude",
      provider_name: "Claude",
      pool: { state: "open", accounts_total: 1, accounts_available: 1, reopens_at: null },
      accounts: [
        poolAccount({
          id: "acc_unknown",
          label: "sana@studio.example",
          windows: [usageWindow({ id: "weekly", label: "Weekly", kind: "weekly" })],
        }),
      ],
    });
    const limit = rowLimit(accountOf(viewModelOf([unknown]), "acc_unknown"), "week");
    expect(limit?.remaining).toBeNull();
    expect(selectTrayReading(viewModelOf([unknown]), "acc_unknown")).toBeNull();
  });

  it("Should not lend an account the limit of another period, as a direct sign-in does", () => {
    const june = accountOf(pooled, "acc_june");
    expect(rowLimit(june, "session")).toMatchObject({ id: "session" });
    expect(rowLimit(june, "week")).toBeNull();
    const direct = codexOkTarget(NOW);
    direct.windows = direct.windows.filter(window => window.id === "session");
    const [row] = viewModelOf([direct]).rows;
    expect(row && rowLimit(row, "week")).toMatchObject({ id: "session" });
  });

  it("Should count the accounts as the daemon does, and give its next return", () => {
    expect(groupsOf(pooled)).toMatchObject([
      { family: "claude", available: 3, total: 4, returnsAt: null, direct: false },
      { family: "codex", available: 0, total: 2, returnsAt: NOW + 73 * MINUTE },
    ]);
  });

  it("Should list the accounts first, mark the direct sign-ins, and give a provider one tab", () => {
    const groups = groupsOf(mixed);
    expect(groups.map(({ name, direct, rows }) => [name, direct, rows.length])).toEqual([
      ["Claude", false, 6],
      ["Codex", false, 2],
      ["Claude", true, 1],
      ["OpenRouter", true, 1],
    ]);
    expect(new Set(groups.map(group => group.key)).size).toBe(groups.length);
    expect(providerUsageTabs(groups)).toEqual([
      { family: "claude", name: "Claude", count: 7 },
      { family: "codex", name: "Codex", count: 2 },
      { family: "openrouter", name: "OpenRouter", count: 1 },
    ]);
    const direct = viewModelOf([claudeOkTarget(NOW)]);
    expect(direct.proxy).toBeNull();
    expect(groupsOf(direct)).toMatchObject([{ direct: false, available: 1, total: 1 }]);
  });

  it("Should filter, search and order accounts, and keep the daemon's count of the group", () => {
    const ids = (options: { tab?: string; query?: string; hidden?: boolean }) =>
      filterProviderUsageGroups(groupsOf(mixed), {
        tab: options.tab ?? "all",
        query: options.query ?? "",
        names: providerUsageRowNames(mixed.rows, options.hidden ?? false),
      }).flatMap(group => group.rows.map(row => row.id));
    expect(ids({ tab: "codex" })).toEqual(["acc_ravi", "acc_june"]);
    expect(ids({ query: "NOOR@" })).toEqual(["acc_noor"]);
    expect(ids({ query: "noor@", hidden: true })).toEqual([]);
    expect(ids({ query: "claude 2", hidden: true })).toEqual(["acc_noor"]);
    const [found] = filterProviderUsageGroups(groupsOf(mixed), {
      tab: "all",
      query: "noor@",
      names: providerUsageRowNames(mixed.rows, false),
    });
    expect(found).toMatchObject({ available: 3, total: 4 });

    const [sorted] = groupsOf(pooled, { byNextReset: true, pinnedId: "acc_lena" });
    // The pinned account leads; the ones without a weekly reset come last.
    expect(sorted?.rows.map(row => row.id)).toEqual([
      "acc_lena",
      "acc_noor",
      "acc_theo",
      "acc_mira",
      "acc_ines",
      "acc_omar",
    ]);
  });

  it("Should number every account of a provider while names are hidden", () => {
    const names = providerUsageRowNames(mixed.rows, true);
    expect([...names.values()]).toEqual([
      "Claude 1",
      "Claude 2",
      "Claude 3",
      "Claude 4",
      "Claude 5",
      "Claude 6",
      "Claude 7",
      "Codex 1",
      "Codex 2",
      "OpenRouter",
    ]);
  });

  it("Should say what the proxy says about each account", () => {
    expect(words(pooled, "acc_mira")).toBeNull();
    expect(words(pooled, "acc_theo")).toMatchObject({ warn: false, text: "Back in 41m" });
    expect(words(pooled, "acc_june")).toMatchObject({ warn: false, text: "No return time" });
    expect(words(pooled, "acc_ines")).toMatchObject({
      warn: true,
      text: "Last reading failed",
      note: "Claude did not answer the usage request",
    });
    expect(words(pooled, "acc_omar")).toMatchObject({
      warn: true,
      text: "Sign in again in the proxy",
    });
    expect(words(pooled, "acc_lena")).toMatchObject({ warn: false, text: "Off in the proxy" });
    // One account that fails keeps its last numbers, and the others keep their color.
    expect(accountOf(pooled, "acc_ines").stale).toBe(true);
    expect(accountOf(pooled, "acc_mira").stale).toBe(false);
    expect(countProviderUsageAttention(pooled.rows)).toBe(2);
  });

  it("Should give the reason of a failed account by its code, and keep another text", () => {
    const noteOf = (error: { code: string; message: string }, locale: "en" | "pt-BR") => {
      const pool = claudePoolTarget(NOW);
      const accounts = pool.accounts?.map(entry =>
        entry.id === "acc_ines"
          ? { ...entry, error: { ...error, action: "retry" as const, retry_after: null } }
          : entry
      );
      const row = accountOf(viewModelOf([{ ...pool, accounts }]), "acc_ines");
      return describeProviderUsageRow(row, { now: NOW, isMacHost: true, locale })?.note;
    };
    // The command of a direct sign-in does not repair an account of the proxy.
    const expired = { code: "auth_expired", message: "Run claude /login to sign in again" };
    expect(noteOf(expired, "en")).toBe(
      "Claude refused the sign-in of this account. Sign in again in the proxy."
    );
    expect(noteOf(expired, "pt-BR")).toBe(
      "Claude recusou o login desta conta. Entre novamente no proxy."
    );
    const down = { code: "provider_unavailable", message: "Claude usage service is unavailable" };
    expect(noteOf(down, "en")).toBe(down.message);
    expect(noteOf(down, "pt-BR")).toBe("O serviço de uso de Claude está indisponível");
    const external = { code: "provider_unavailable", message: "Maintenance until 18:00 UTC" };
    expect(noteOf(external, "pt-BR")).toBe(external.message);
  });

  it("Should describe an account in the operator's language", () => {
    const describeIn = (id: string) =>
      describeProviderUsageRow(accountOf(pooled, id), {
        now: NOW,
        isMacHost: true,
        locale: "pt-BR",
      })?.text;
    expect(describeIn("acc_theo")).toBe("Volta em 41 min");
    expect(describeIn("acc_omar")).toBe("Entre novamente no proxy");
    expect(describeIn("acc_lena")).toBe("Desativada no proxy");
  });

  it("Should show what an account spent, and no balance that the daemon did not send", () => {
    const mira = accountOf(pooled, "acc_mira");
    expect(rowMoney(mira, "en")).toBe("$12.40 spent");
    expect(mira.target.balances).toEqual([]);
  });

  it("Should say once that the proxy is offline, and keep the last numbers and counts", () => {
    expect(offline.proxy).toMatchObject({ state: "offline", readAt: NOW - 3 * MINUTE });
    expect(offline.rows.map(row => row.id)).toEqual(mixed.rows.map(row => row.id));
    expect(accountOf(offline, "acc_mira")).toMatchObject({
      stale: true,
      tightest: { remaining: 8 },
    });
    // The notice has the reason, so no account repeats it. A direct sign-in is not affected.
    expect(words(offline, "acc_ines")).toBeNull();
    expect(accountOf(offline, "claude-work").stale).toBe(false);
    expect(groupsOf(offline)[0]).toMatchObject({ available: 3, total: 4 });
  });

  it.each([
    ["provider_proxy_checking", "checking"],
    ["provider_proxy_unreachable", "offline"],
    ["provider_proxy_management_key_missing", "hidden"],
    ["provider_proxy_management_key_refused", "hidden"],
    ["provider_proxy_client_key_refused", "hidden"],
    ["provider_proxy_update_required", "hidden"],
    // The proxy answers, and the usage of its accounts does not.
    ["provider_unavailable", "connected"],
    ["network_error", "connected"],
  ])("Should read the state of the proxy from the code of its providers (%s)", (code, state) => {
    const error = { code, message: "Any text.", action: "retry" as const, retry_after: null };
    const target = { ...claudePoolTarget(NOW), status: "stale" as const, error };
    expect(viewModelOf([target, codexPoolTarget(NOW)]).proxy?.state).toBe(state);
    // The same code on a direct sign-in says nothing about a proxy.
    expect(viewModelOf([{ ...claudeOkTarget(NOW), error }]).proxy).toBeNull();
  });

  it("Should keep the numbers during a check, and warn only about what the operator can repair", () => {
    const envelope = checkingUsageEnvelope(NOW);
    const checking = buildProviderUsageViewModel(envelope);
    expect(
      checking.rows.map(row => [row.id, row.tightest?.remaining, row.account?.failed])
    ).toEqual(offline.rows.map(row => [row.id, row.tightest?.remaining, row.account?.failed]));
    // The check itself is no failed reading of an account. A lost sign-in stays a step to do.
    const warned = (viewModel: typeof mixed) =>
      viewModel.rows.flatMap(({ id }) => (words(viewModel, id)?.warn ? [id] : []));
    expect(warned(mixed)).toEqual(["acc_ines", "acc_omar"]);
    expect(warned(checking)).toEqual(["acc_omar"]);
    expect(countProviderUsageAttention(checking.rows)).toBe(1);
    // The check says nothing about a direct sign-in, so its own failure still counts.
    const directFailed = buildProviderUsageViewModel({
      ...envelope,
      targets: envelope.targets.map(target =>
        target.provider_id === "claude-work" ? { ...target, status: "error" as const } : target
      ),
    });
    expect(warned(directFailed)).toEqual(["acc_omar", "claude-work"]);
    expect(countProviderUsageAttention(directFailed.rows)).toBe(2);
    expect(selectTrayCount(checking.proxy)).toEqual({ available: 3, total: 6 });
    expect(warnsInTray(checking, null)).toBe(false);
  });

  it("Should not call the proxy offline while an operator check runs", () => {
    expect(withProxyCheck(offline, true).proxy?.state).toBe("checking");
    expect(withProxyCheck(offline, false).proxy?.state).toBe("offline");
    // A check behind current numbers, or behind a missing key, does not take them away.
    expect(withProxyCheck(mixed, true).proxy?.state).toBe("connected");
    const hidden = buildProviderUsageViewModel(hiddenUsageEnvelope("no-key", NOW));
    expect(withProxyCheck(hidden, true).proxy?.state).toBe("hidden");
  });

  it("Should tell a missing management key from a refused one", () => {
    const missing = (kind: Parameters<typeof hiddenUsageEnvelope>[0]) =>
      needsManagementKey(buildProviderUsageViewModel(hiddenUsageEnvelope(kind, NOW)).proxy);
    expect(missing("no-key")).toBe(true);
    expect(missing("key-refused")).toBe(false);
    expect(missing("client-key-refused")).toBe(false);
    expect(needsManagementKey(offline.proxy)).toBe(false);
  });

  it("Should claim nothing about a proxy that it never read", () => {
    const targets = [claudePoolTarget(NOW), codexPoolTarget(NOW)];
    const unread = viewModelOf(targets.map(target => unreadPool(target, "offline")));
    expect(unread).toMatchObject({
      rows: [],
      proxy: { state: "offline", pools: [], readAt: null },
    });
    expect(selectTrayCount(unread.proxy)).toBeNull();
    expect(hasProviderUsageTargets(unread)).toBe(true);
  });

  it.each(["no-key", "key-refused"] as const)(
    "Should hide the accounts, and only them, while the daemon cannot read them (%s)",
    kind => {
      const hidden = buildProviderUsageViewModel(hiddenUsageEnvelope(kind, NOW));
      expect(hidden.proxy).toMatchObject({
        state: "hidden",
        pools: [],
        providers: [
          { id: "claude", name: "Claude" },
          { id: "codex", name: "Codex" },
        ],
      });
      expect(hidden.proxy?.reason?.message).toMatch(/management key/);
      expect(hidden.rows.map(row => row.id)).toEqual(["claude-work", "openrouter"]);
      expect(selectTrayCount(hidden.proxy)).toBeNull();
      expect(warnsInTray(hidden, null)).toBe(false);
    }
  );

  it("Should say that the proxy has no account of a provider", () => {
    const viewModel = viewModelOf([
      pooledTarget({
        provider_id: "codex",
        provider_name: "Codex",
        pool: { state: "no_account", accounts_total: 0, accounts_available: 0, reopens_at: null },
        accounts: [],
      }),
    ]);
    expect(viewModel.rows).toMatchObject([{ id: "codex", readable: false }]);
    expect(words(viewModel, "codex")).toMatchObject({ text: "No account in the proxy" });
  });

  it("Should count 1 and 50 accounts", () => {
    const many = (total: number) =>
      viewModelOf([
        pooledTarget({
          provider_id: "claude",
          provider_name: "Claude",
          pool: {
            state: "open",
            accounts_total: total,
            accounts_available: total,
            reopens_at: null,
          },
          accounts: Array.from({ length: total }, (_, index) =>
            poolAccount({ id: `acc_${index}`, label: `person-${index}@studio.example` })
          ),
        }),
      ]);
    for (const total of [1, 50]) {
      const viewModel = many(total);
      expect(viewModel.rows).toHaveLength(total);
      expect(selectTrayCount(viewModel.proxy)).toEqual({ available: total, total });
      expect(groupsOf(viewModel)).toHaveLength(1);
    }
  });
});

describe("menu bar count (UT-025)", () => {
  const pooled = buildProviderUsageViewModel(
    pooledUsageEnvelope({ tray: usageTray({ provider_id: "claude", window_id: "pool" }, NOW) }, NOW)
  );

  it("Should count the accounts of every pool in place of the lowest limit", () => {
    expect(selectTrayReading(pooled, null)).toBeNull();
    expect(selectTrayCount(pooled.proxy)).toEqual({ available: 3, total: 6 });
    expect(selectTrayCount(viewModelOf([codexOkTarget(NOW)]).proxy)).toBeNull();
  });

  it("Should warn for a provider without an available account or a proxy that is offline", () => {
    expect(warnsInTray(pooled, null)).toBe(true);
    expect(warnsInTray(viewModelOf([claudePoolTarget(NOW)]), null)).toBe(false);
    expect(warnsInTray(buildProviderUsageViewModel(offlineUsageEnvelope(NOW)), null)).toBe(true);
  });

  it("Should show the pinned account, and the count again when the account leaves", () => {
    expect(selectTrayReading(pooled, "acc_mira")).toMatchObject({
      row: { id: "acc_mira" },
      limit: { id: "weekly", remaining: 39 },
      pinned: true,
    });
    // An account without a weekly limit shows its lowest one.
    expect(selectTrayReading(pooled, "acc_june")).toMatchObject({ limit: { id: "session" } });
    expect(selectTrayReading(pooled, "acc_gone")).toBeNull();
    // An account always opens, so its pin leaves from there and not from the options menu.
    expect(unreachablePinId(pooled.rows, "acc_omar")).toBeNull();
    expect(unreachablePinId(pooled.rows, "acc_gone")).toBe("acc_gone");
    expect(unreachablePinId(pooled.rows, null)).toBeNull();
  });
});

describe("describeProviderUsageStatus (UT-037, UT-063)", () => {
  const status = statusTargets(NOW);
  const mac = { now: NOW, isMacHost: true };
  const linux = { now: NOW, isMacHost: false };
  const timeout =
    "Background Keychain read timed out; an authorization prompt may have been required";

  it.each([
    [
      "signed_out",
      status.codexAuthExpired,
      mac,
      "Signed out. Run Codex to refresh your login",
      null,
    ],
    ["needs_consent", status.needsConsent, mac, "Needs access to its login in Keychain", "Allow"],
    ["keychain_denied", status.keychainDenied, mac, "Keychain access denied", "Try again"],
    [
      "keychain_read_timeout",
      {
        ...status.keychainDenied,
        error: {
          code: "keychain_read_timeout",
          message: timeout,
          action: "refresh",
          retry_after: null,
        },
      },
      mac,
      timeout,
      "Refresh",
    ],
    [
      "keychain_token_expired",
      status.keychainTokenExpired,
      mac,
      "Refresh to reload your Claude login",
      "Refresh",
    ],
    [
      "rate_limited",
      status.rateLimited,
      mac,
      "The provider limits these readings. Next one in 4m",
      null,
    ],
    [
      "rate_limited without a time",
      { ...status.rateLimited, error: null },
      mac,
      "The provider limits these readings.",
      "Try again",
    ],
    ["error", status.error, mac, "Couldn't load usage", "Try again"],
    ["unsupported", status.unsupported, mac, "Usage not available for this provider", null],
    ["no_plan", status.noPlan, mac, "No coding plan on this key", "Open settings"],
    ["disabled", status.disabled, mac, "Turned off in settings", "Open settings"],
    ["stale", status.stale, mac, "Last reading failed", "Refresh"],
    ["refreshing", status.refreshing, mac, "Loading…", null],
    [
      "needs_consent off macOS",
      status.needsConsent,
      linux,
      "Needs access to its login in Keychain",
      null,
    ],
    ["denied off macOS", status.keychainDenied, linux, "Keychain access denied", null],
  ] as const)("Should describe %s", (_name, target, options, text, actionLabel) => {
    const presentation = describeProviderUsageStatus(target, options, "en");
    expect(presentation?.text).toBe(text);
    expect(presentation?.action?.label ?? null).toBe(actionLabel);
  });

  it("Should keep the provider's own error beside the reason", () => {
    expect(describeProviderUsageStatus(status.error, mac, "en")?.note).toBe(
      "Unexpected response from Cursor"
    );
    expect(describeProviderUsageStatus(status.stale, mac, "en")?.note).toBe(
      "Couldn't reach chatgpt.com"
    );
  });

  it.each([
    ["network_error", "Couldn't reach chatgpt.com", "Não foi possível acessar chatgpt.com"],
    ["parse_error", "Unexpected response from Cursor", "Resposta inesperada de Cursor"],
    [
      "provider_rate_limited",
      "Rate limited by Codex · retry after 15:04",
      "Codex limitou as leituras · tente novamente após 15:04",
    ],
    ["auth_expired", "Run Codex to refresh your login", "Execute Codex para renovar o login"],
    [
      "auth_missing",
      "Sign in to the Antigravity CLI to read usage",
      "Entre com Antigravity CLI para ler o uso",
    ],
    [
      "auth_scope",
      "This Claude login can't read usage. Run claude /login to sign in again.",
      "Este login de Claude não pode ler o uso. Entre com claude /login para permitir a leitura.",
    ],
    ["no_plan", "No coding plan on this key", "Esta chave não tem um plano de programação"],
    [
      "provider_proxy_unreachable",
      "The provider proxy at http://127.0.0.1:8317 does not answer.",
      "O proxy dos provedores não responde.",
    ],
    ["provider_proxy_checking", "CompozyOS is checking the provider proxy.", "Verificando o proxy"],
    // The code is known, but the sentence is not the daemon's own one.
    ["parse_error", "quota field missing", "quota field missing"],
    ["new_code", "Couldn't reach chatgpt.com", "Couldn't reach chatgpt.com"],
  ])(
    "Should give the reason of %s in the operator's language (%s)",
    (code, message, translated) => {
      expect(providerUsageReason({ code, message }, "en")).toBe(message);
      expect(providerUsageReason({ code, message }, "pt-BR")).toBe(translated);
    }
  );

  it("Should describe a status in the operator's language", () => {
    const text = (target: ProviderUsageTarget) =>
      describeProviderUsageStatus(target, mac, "pt-BR")?.text;
    expect(text(status.needsConsent)).toBe("Requer acesso ao login nas Chaves");
    expect(text(status.rateLimited)).toBe("O provedor limita estas leituras. Próxima em 4 min");
  });

  it("Should retry denied Keychain access without saving consent again", () => {
    expect(describeProviderUsageStatus(status.keychainDenied, mac)?.action?.kind).toBe("retry");
  });

  it("Should offer Antigravity consent on a non-Mac host without a Mac approval note", () => {
    const target = usageTarget({
      provider_id: "agy",
      provider_name: "Google Antigravity",
      status: "needs_consent",
      error: {
        code: "keychain_consent_required",
        message: "Needs credential access",
        action: "allow_keychain",
        retry_after: null,
      },
    });
    const presentation = describeProviderUsageStatus(target, { ...linux, remoteClient: true });
    expect(presentation?.text).toBe("Needs credential access");
    expect(presentation?.action?.kind).toBe("allow_keychain");
    expect(presentation?.note).toBeNull();
  });

  it("Should show the Antigravity keyring failure and offer a retry", () => {
    const message =
      "Antigravity cannot read the system keyring. Check D-Bus and Secret Service on the daemon host.";
    const target = usageTarget({
      provider_id: "agy",
      provider_name: "Google Antigravity",
      status: "error",
      error: { code: "provider_unavailable", message, action: "retry", retry_after: null },
    });
    const presentation = describeProviderUsageStatus(target, linux);
    expect(presentation?.text).toBe(message);
    expect(presentation?.action?.kind).toBe("retry");
  });

  it("Should offer a refresh after a Linux keyring timeout without referring to a Mac", () => {
    const message =
      "System keyring read timed out. Check the Secret Service on the daemon host and refresh.";
    const target = usageTarget({
      provider_id: "agy",
      provider_name: "Google Antigravity",
      status: "needs_consent",
      error: { code: "keychain_read_timeout", message, action: "refresh", retry_after: null },
    });
    const presentation = describeProviderUsageStatus(target, { ...linux, remoteClient: true });
    expect(presentation?.text).toBe(message);
    expect(presentation?.action?.kind).toBe("refresh");
    expect(presentation?.note).toBeNull();
  });

  it("Should warn only about a status that waits for the operator", () => {
    const warns = (target: ProviderUsageTarget) => describeProviderUsageStatus(target, mac)?.warn;
    expect([status.needsConsent, status.error, status.stale].map(warns)).toEqual([
      true,
      true,
      true,
    ]);
    expect(
      [status.unsupported, status.disabled, status.signedOut, status.rateLimited].map(warns)
    ).toEqual([false, false, false, false]);
    expect(describeProviderUsageStatus(codexOkTarget(NOW), mac)).toBeNull();
  });

  it.each([status.needsConsent, status.keychainTokenExpired])(
    "Should route remote consent and credential reload to the host Mac",
    target => {
      const presentation = describeProviderUsageStatus(target, {
        ...mac,
        remoteClient: true,
      });
      expect(presentation?.note).toBe("Approve on the host Mac: open CompozyOS there and refresh");
    }
  );
});
