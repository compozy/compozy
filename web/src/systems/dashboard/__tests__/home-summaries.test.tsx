// Suite: home outcomes, finished-today projections, and KPI strip rules
// Invariant: Outcomes zero-fills 14 local days from loop-executions/summary; Finished today combines
// sessions and Loop steps without claiming zero on partial failures and omits itself when nothing
// ended today; the Needs you KPI tile appears only when nothing waits; compact figures and counts
// read correctly at their limits.
// Boundary IN: home-summaries projections, home-formatters, HomeOutcomesChart, HomePulseHeatmap, and
// HomeKpiStrip.
// Boundary OUT: dashboard orchestration (use-home-dashboard.test.tsx).
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, renderHook, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

vi.mock("@tanstack/react-router", async importOriginal => {
  const actual = await importOriginal<typeof import("@tanstack/react-router")>();
  return {
    ...actual,
    Link: ({ to, children, ...props }: Record<string, unknown>) => (
      <a href={typeof to === "string" ? to : "#"} {...(props as Record<string, unknown>)}>
        {children as React.ReactNode}
      </a>
    ),
  };
});

vi.mock("@/systems/profiles", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/profiles")>()),
  useProfileReadScope: () => ({
    aggregate: false,
    destination: "default",
    params: { profile: "default" },
  }),
}));

import {
  getHomeFinishedSessionsSummary,
  getHomeLoopExecutionsSummary,
} from "../adapters/home-summary-api";
import { HomeKpiStrip } from "../components/home-kpi-strip";
import { HomeOutcomesChart } from "../components/home-outcomes-chart";
import { HomePulseHeatmap } from "../components/home-pulse-heatmap";
import { useActivityPage } from "../hooks/use-activity-page";
import { formatHomeTokens } from "../lib/home-formatters";
import {
  homeOutcomesWindowStart,
  homeTodayStart,
  localDayKey,
  localTimeZone,
  msUntilNextLocalMidnight,
  projectFinishedToday,
  projectLoopExecutionOutcomes,
} from "../lib/home-summaries";
import { makeHomeOverview } from "../mocks/fixtures";

describe("home-summaries projections", () => {
  it("Should produce local calendar-day-stable start timestamps for Outcomes and Finished today", () => {
    const localMorning = new Date(2026, 6, 23, 8, 15, 30);
    const localEvening = new Date(2026, 6, 23, 23, 45, 10);
    const expectedWindowStart = new Date(2026, 6, 10, 0, 0, 0, 0).toISOString();

    expect(homeOutcomesWindowStart(localMorning)).toBe(expectedWindowStart);
    expect(homeOutcomesWindowStart(localEvening)).toBe(expectedWindowStart);
    expect(homeTodayStart(localMorning)).toBe(homeTodayStart(localEvening));
    expect(localDayKey(localMorning)).toBe("2026-07-23");
    expect(localDayKey(localEvening)).toBe("2026-07-23");
    expect(msUntilNextLocalMidnight(new Date(2026, 6, 23, 23, 59, 0, 0))).toBe(60_050);
  });

  it("Should resolve the browser IANA timezone and forward tz on both summary endpoints", async () => {
    const resolvedOptionsSpy = vi
      .spyOn(Intl.DateTimeFormat.prototype, "resolvedOptions")
      .mockReturnValueOnce({ timeZone: "America/New_York" } as Intl.ResolvedDateTimeFormatOptions)
      .mockReturnValueOnce({ timeZone: "   " } as Intl.ResolvedDateTimeFormatOptions)
      .mockReturnValueOnce({ timeZone: "Local" } as Intl.ResolvedDateTimeFormatOptions);
    try {
      expect(localTimeZone()).toBe("America/New_York");
      expect(localTimeZone()).toBeUndefined();
      expect(localTimeZone()).toBeUndefined();
    } finally {
      resolvedOptionsSpy.mockRestore();
    }

    const seenUrls: string[] = [];
    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url =
        typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      seenUrls.push(url);
      return new Response(JSON.stringify({ days: [] }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    });
    try {
      await getHomeLoopExecutionsSummary({
        scope: { all_workspaces: true },
        endedSince: "2026-11-25T03:00:00.000Z",
        tz: "America/New_York",
        profileScope: { profile: "default" },
      });
      await getHomeFinishedSessionsSummary({
        scope: { all_workspaces: true },
        endedSince: "2026-12-08T03:00:00.000Z",
        tz: "America/New_York",
        profileScope: { profile: "default" },
      });
      await getHomeLoopExecutionsSummary({
        scope: { all_workspaces: true },
        endedSince: "2026-11-25T03:00:00.000Z",
        profileScope: { profile: "default" },
      });
    } finally {
      fetchSpy.mockRestore();
    }

    expect(seenUrls).toHaveLength(3);
    const loopSummaryUrl = new URL(seenUrls[0] ?? "", "http://localhost");
    expect(loopSummaryUrl.pathname).toBe("/api/loop-executions/summary");
    expect(loopSummaryUrl.searchParams.get("tz")).toBe("America/New_York");
    expect(loopSummaryUrl.searchParams.has("tz_offset_minutes")).toBe(false);

    const sessionsSummaryUrl = new URL(seenUrls[1] ?? "", "http://localhost");
    expect(sessionsSummaryUrl.pathname).toBe("/api/sessions/finished-summary");
    expect(sessionsSummaryUrl.searchParams.get("tz")).toBe("America/New_York");
    expect(sessionsSummaryUrl.searchParams.has("tz_offset_minutes")).toBe(false);

    const defaultTzUrl = new URL(seenUrls[2] ?? "", "http://localhost");
    expect(defaultTzUrl.searchParams.has("tz")).toBe(false);
  });

  it("Should read the activity page in the calendar days of the reader", async () => {
    const until = new Date(2026, 6, 23, 23, 30, 0);
    const resolvedOptionsSpy = vi
      .spyOn(Intl.DateTimeFormat.prototype, "resolvedOptions")
      .mockReturnValue({ timeZone: "America/New_York" } as Intl.ResolvedDateTimeFormatOptions);
    const zones = new Map<string, string | null>();
    const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const href =
        typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      const url = new URL(href, "http://localhost");
      zones.set(url.pathname, url.searchParams.get("tz"));
      const rollup = {
        since: new Date(2026, 6, 10).toISOString(),
        until: until.toISOString(),
        rollups: [{ day: "2026-07-23", agent_name: "coder", decision: "deny", count: 2 }],
      };
      return new Response(
        JSON.stringify(url.pathname === "/api/permissions" ? { entries: [] } : rollup),
        { status: 200, headers: { "Content-Type": "application/json" } }
      );
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    try {
      const { result } = renderHook(() => useActivityPage(), {
        wrapper: ({ children }: { children: ReactNode }) => (
          <QueryClientProvider client={client}>{children}</QueryClientProvider>
        ),
      });
      await waitFor(() => expect(result.current.model).not.toBeNull());

      expect(zones.get("/api/permissions/rollup")).toBe("America/New_York");
      expect(zones.get("/api/permissions")).toBe("America/New_York");
      expect(result.current.model?.days).toHaveLength(14);
      expect(result.current.model?.days.at(-1)).toMatchObject({ date: "Jul 23", declined: 2 });
      expect(result.current.model?.total).toBe(2);
    } finally {
      fetchSpy.mockRestore();
      resolvedOptionsSpy.mockRestore();
    }
  });

  it("Should zero-fill 14 local days and calculate success percentage excluding replaced retries", () => {
    const now = new Date(2026, 6, 23, 23, 30, 0);
    const outcomes = projectLoopExecutionOutcomes(
      {
        days: [
          { date: "2026-07-21", finished: 3, failed: 1, canceled: 0, replaced: 2 },
          { date: "2026-07-23", finished: 5, failed: 0, canceled: 1, replaced: 1 },
        ],
      },
      now
    );

    expect(outcomes.days).toHaveLength(14);
    expect(outcomes.days[0]?.date).toBe("2026-07-10");
    expect(outcomes.days[13]?.date).toBe("2026-07-23");
    expect(outcomes.finished).toBe(8);
    expect(outcomes.failed).toBe(1);
    expect(outcomes.canceled).toBe(1);
    expect(outcomes.replaced).toBe(3);
    expect(outcomes.successPct).toBeCloseTo(80);
    expect(outcomes.hasData).toBe(true);
  });

  it("Should combine today's finished sessions and Loop steps on the same local day, flagging unavailable halves instead of zero", () => {
    const now = new Date(2026, 6, 23, 23, 30, 0);
    const combined = projectFinishedToday({
      sessionsSummary: {
        days: [
          { date: "2026-07-22", finished: 7 },
          { date: "2026-07-23", finished: 3 },
        ],
      },
      loopSummary: {
        days: [
          { date: "2026-07-22", finished: 10, failed: 2, canceled: 0, replaced: 0 },
          { date: "2026-07-23", finished: 4, failed: 1, canceled: 0, replaced: 0 },
        ],
      },
      now,
    });
    expect(combined).toEqual({
      sessions: 3,
      loopSteps: 4,
      failed: 1,
      sessionsKnown: true,
      loopsKnown: true,
      loading: false,
    });

    const partial = projectFinishedToday({
      sessionsSummary: { days: [{ date: "2026-07-23", finished: 2 }] },
      loopError: true,
      now,
    });
    expect(partial).toMatchObject({
      sessions: 2,
      loopSteps: 0,
      sessionsKnown: true,
      loopsKnown: false,
    });
  });
});

describe("home figures", () => {
  it("Should move token totals to the next unit before they round to a thousand", () => {
    const labels = [
      950, 1_000, 999_499, 999_500, 1_400_000, 999_949_999, 999_950_000, 1_234_567_890,
    ];

    expect(labels.map(total => formatHomeTokens(total, "en"))).toEqual([
      "950",
      "1K",
      "999K",
      "1M",
      "1.4M",
      "999.9M",
      "1B",
      "1.2B",
    ]);
    expect(formatHomeTokens(1_234_567_890, "pt-BR")).toBe("1,2 bi");
  });

  it("Should count one event in the singular in the heatmap and its busiest hour", () => {
    render(
      <HomePulseHeatmap
        pulse={{
          window_days: 14,
          buckets: [{ weekday: 2, hour: 14, events: 1 }],
          busiest: { weekday: 2, hour: 14, events: 1 },
        }}
      />
    );

    expect(screen.getByText("1 event")).toBeInTheDocument();
    expect(screen.getByTitle(/14:00 · 1 event$/)).toBeInTheDocument();
    expect(screen.getAllByTitle(/ · 0 events$/)).toHaveLength(7 * 24 - 1);
  });
});

describe("HomeOutcomesChart", () => {
  it("Should render Loop step counts, replaced retry note, empty state, and error state", () => {
    const now = new Date(2026, 6, 23, 12, 0, 0);
    const populated = projectLoopExecutionOutcomes(
      { days: [{ date: "2026-07-23", finished: 4, failed: 1, canceled: 0, replaced: 2 }] },
      now
    );
    const { rerender } = render(<HomeOutcomesChart outcomes={populated} status="ready" />);

    expect(screen.getByText("80%")).toBeInTheDocument();
    expect(screen.getByText("finished — 4 of 5 Loop steps")).toBeInTheDocument();
    expect(
      screen.getByText("Each bar counts Loop steps that ended that day. 2 replaced on retry.")
    ).toBeInTheDocument();

    const empty = projectLoopExecutionOutcomes({ days: [] }, now);
    rerender(<HomeOutcomesChart outcomes={empty} status="ready" />);
    expect(screen.getByText("No Loop steps ended in the last 14 days")).toBeInTheDocument();

    rerender(
      <HomeOutcomesChart errorMessage="Summary unavailable" outcomes={empty} status="error" />
    );
    expect(screen.getByText("Couldn't load Loop outcomes")).toBeInTheDocument();
    expect(screen.getByText("Summary unavailable")).toBeInTheDocument();
  });
});

describe("HomeKpiStrip", () => {
  it("Should show the empty Needs you tile only when nothing waits, and never link to /tasks", () => {
    const overview = makeHomeOverview();
    const { container, rerender } = render(
      <HomeKpiStrip
        finishedToday={{
          sessions: 2,
          loopSteps: 3,
          failed: 1,
          sessionsKnown: true,
          loopsKnown: true,
          loading: false,
        }}
        overview={overview}
        showEmptyNeedsYou={false}
        workingNowDetail="1 session · 2 Loops"
        workingNowTotal={3}
      />
    );

    expect(container.querySelector('[data-slot="home-kpi-needs-you"]')).toBeNull();
    expect(screen.getByText("Finished today")).toBeInTheDocument();
    expect(screen.getByText("2 sessions · 3 Loop steps · 1 failed")).toBeInTheDocument();
    expect(container.querySelector('a[href*="/tasks"]')).toBeNull();

    rerender(
      <HomeKpiStrip
        finishedToday={{
          sessions: 0,
          loopSteps: 0,
          failed: 0,
          sessionsKnown: true,
          loopsKnown: true,
          loading: false,
        }}
        overview={overview}
        showEmptyNeedsYou
        workingNowDetail="2 Loops"
        workingNowLoopsOnly
        workingNowTotal={2}
      />
    );

    expect(container.querySelector('[data-slot="home-kpi-needs-you"]')).not.toBeNull();
    expect(screen.getByText("nothing waiting")).toBeInTheDocument();
    expect(screen.queryByText("Finished today")).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Working now/i })).toHaveAttribute(
      "href",
      "/loop-runs"
    );
  });

  it("Should link Finished today to /loop-runs when only Loop steps ended and report partial errors", () => {
    const overview = makeHomeOverview();
    const { rerender } = render(
      <HomeKpiStrip
        finishedToday={{
          sessions: 0,
          loopSteps: 5,
          failed: 0,
          sessionsKnown: true,
          loopsKnown: true,
          loading: false,
        }}
        overview={overview}
        workingNowDetail="no live work"
        workingNowTotal={0}
      />
    );

    expect(screen.getByRole("link", { name: /Finished today/i })).toHaveAttribute(
      "href",
      "/loop-runs"
    );

    rerender(
      <HomeKpiStrip
        finishedToday={{
          sessions: 2,
          loopSteps: 0,
          failed: 0,
          sessionsKnown: true,
          loopsKnown: false,
          loading: false,
        }}
        overview={overview}
        workingNowDetail="no live work"
        workingNowTotal={0}
      />
    );

    expect(screen.getByText("2 sessions · Loop steps unavailable")).toBeInTheDocument();
  });
});
