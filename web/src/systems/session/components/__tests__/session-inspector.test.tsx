import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { toast, TooltipProvider } from "@compozy/ui";
import { SessionInspector, type InspectorUsage } from "../session-inspector";
import { userEvent } from "@testing-library/user-event";
import { expectFetchRequest } from "@/test/fetch-test-utils";
import { SessionContextControl } from "../session-context-control";
import { SessionContextMeterSection } from "../session-context-meter-section";
import { deriveSessionContext } from "../../lib/session-context";
import { useSessionInspectorState } from "../../hooks/use-session-inspector-state";
import { SESSION_RIGHT_REGION_STORAGE_KEY } from "@/systems/session-panels/right-region";
import { useSubagentRoster } from "../../hooks/use-subagent-roster";
import { sessionKeys } from "../../lib/query-keys";
import { subagentViewFromPayload } from "../../lib/subagent-payload";
import { sessionContextFixture, sessionContextTurnsFixture } from "../../mocks/context-fixtures";
import type { SessionContextPayload, SessionPayload, SessionUsageTurnsResponse } from "../../types";
import {
  continuedSessionFixture,
  deriveSourceSessionFixture,
  forkedSessionFixture,
} from "../../mocks/derive-fixtures";

beforeEach(() => {
  vi.spyOn(toast, "error").mockReturnValue("toast");
  vi.spyOn(toast, "success").mockReturnValue("toast");
});

const ORIGINAL_MATCH_MEDIA = window.matchMedia;

/** The persisted right-region kind of one session (ADR-011). */
function storedRightRegionKind(sessionId: string): unknown {
  const stored = JSON.parse(window.localStorage.getItem(SESSION_RIGHT_REGION_STORAGE_KEY) ?? "{}");
  return stored.context?.bySession?.[sessionId]?.kind;
}

function installMatchMedia(matches: boolean): void {
  Object.defineProperty(window, "matchMedia", {
    writable: true,
    configurable: true,
    value: (query: string) => ({
      matches: query.includes("min-width") && matches,
      media: query,
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: () => false,
    }),
  });
}

beforeEach(() => {
  installMatchMedia(true);
});

afterEach(() => {
  Object.defineProperty(window, "matchMedia", {
    writable: true,
    configurable: true,
    value: ORIGINAL_MATCH_MEDIA,
  });
});

describe("SessionInspector — Usage tab truthful wiring (/ §3.4)", () => {
  it("Should render real aggregated usage values from the daemon summary", () => {
    render(
      <SessionInspector
        usage={{
          tokensIn: 128_400,
          tokensOut: 24_900,
          totalTokens: 153_300,
          costUsd: 18.42,
          costCurrency: "USD",
          costStatus: "actual",
          costSource: "agent_reported",
          turnCount: 12,
        }}
      />
    );

    expect(screen.getByTestId("session-inspector-usage-grid")).toBeInTheDocument();
    expect(screen.queryByTestId("session-inspector-usage-empty")).not.toBeInTheDocument();
    // Cost and total lead; the in/out/cache split ships folded.
    expect(screen.queryByTestId("session-inspector-usage-tokens-in")).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("session-inspector-usage-breakdown-toggle"));
    expect(screen.getByTestId("session-inspector-usage-tokens-in")).toHaveTextContent("128,400");
    expect(screen.getByTestId("session-inspector-usage-tokens-out")).toHaveTextContent("24,900");
    expect(screen.getByTestId("session-inspector-usage-total-tokens")).toHaveTextContent("153,300");
    expect(screen.getByTestId("session-inspector-usage-cost")).toHaveTextContent("$18.42");
    expect(screen.getByTestId("session-inspector-usage-cost")).not.toHaveTextContent("≈");
    expect(screen.getByTestId("session-inspector-usage-cost")).toHaveTextContent(
      "Reported by agent"
    );
    expect(screen.getByTestId("session-inspector-usage-turns")).toHaveTextContent(
      "across 12 turns"
    );
  });

  it("Should format a non-USD cost with its currency code", () => {
    const expectedCost = new Intl.NumberFormat(undefined, {
      style: "currency",
      currency: "EUR",
      minimumFractionDigits: 2,
      maximumFractionDigits: 2,
    }).format(2.5);
    render(
      <SessionInspector
        usage={{
          costUsd: 2.5,
          costCurrency: "EUR",
          costStatus: "actual",
          costSource: "agent_reported",
          turnCount: 1,
        }}
      />
    );

    expect(screen.getByTestId("session-inspector-usage-cost")).toHaveTextContent(expectedCost);
    expect(screen.getByTestId("session-inspector-usage-turns")).toHaveTextContent("across 1 turn");
  });

  it("Should show the truthful empty state when the session reported no usage", () => {
    render(<SessionInspector usage={{ turnCount: 0 }} />);

    expect(screen.queryByTestId("session-inspector-usage-grid")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-inspector-usage-empty")).toHaveTextContent("No usage yet");
    expect(screen.queryByTestId("session-inspector-usage-turns")).not.toBeInTheDocument();
  });

  it("Should open the usage panel for a classification-only summary with no token counters", () => {
    render(
      <SessionInspector usage={{ costStatus: "included", costSource: "none", turnCount: 0 }} />
    );

    expect(screen.getByTestId("session-inspector-usage-grid")).toBeInTheDocument();
    expect(screen.queryByTestId("session-inspector-usage-empty")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-inspector-usage-cost")).toHaveTextContent("Included");
    fireEvent.click(screen.getByTestId("session-inspector-usage-breakdown-toggle"));
    expect(screen.getByTestId("session-inspector-usage-tokens-in")).toHaveTextContent("—");
    expect(screen.queryByTestId("session-inspector-usage-turns")).not.toBeInTheDocument();
  });

  it("Should open the usage panel when only a positive turn count is reported", () => {
    render(<SessionInspector usage={{ turnCount: 2 }} />);

    expect(screen.getByTestId("session-inspector-usage-grid")).toBeInTheDocument();
    expect(screen.queryByTestId("session-inspector-usage-empty")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-inspector-usage-turns")).toHaveTextContent("across 2 turns");
    expect(screen.getByTestId("session-inspector-usage-cost")).toHaveTextContent("—");
  });

  it("Should keep the empty state when only a statusless cost amount is present", () => {
    render(<SessionInspector usage={{ costUsd: 18.42, costCurrency: "USD", turnCount: 0 }} />);

    expect(screen.queryByTestId("session-inspector-usage-grid")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-inspector-usage-empty")).toHaveTextContent("No usage yet");
  });
});

describe("SessionInspector — Usage tab cost provenance (W4)", () => {
  function renderUsage(usage: InspectorUsage) {
    render(<SessionInspector usage={usage} />);
  }

  it("Should mark estimated cost with the ≈ cue and source, never as measured spend", () => {
    renderUsage({
      tokensIn: 1_000,
      costUsd: 0.18,
      costCurrency: "USD",
      costStatus: "estimated",
      costSource: "catalog_config",
      turnCount: 3,
    });
    const cell = screen.getByTestId("session-inspector-usage-cost");
    expect(cell).toHaveTextContent("≈");
    expect(cell).toHaveTextContent("Estimated");
    expect(cell).toHaveTextContent("Catalog rate");
  });

  it("Should render included usage with no monetary amount while tokens stay visible", () => {
    renderUsage({
      tokensIn: 128_400,
      tokensOut: 24_900,
      totalTokens: 153_300,
      costStatus: "included",
      costSource: "none",
      turnCount: 3,
    });
    const cell = screen.getByTestId("session-inspector-usage-cost");
    expect(cell).toHaveTextContent("Included");
    expect(cell).not.toHaveTextContent("$");
    fireEvent.click(screen.getByTestId("session-inspector-usage-breakdown-toggle"));
    expect(screen.getByTestId("session-inspector-usage-tokens-in")).toHaveTextContent("128,400");
    expect(screen.getByTestId("session-inspector-usage-total-tokens")).toHaveTextContent("153,300");
  });

  it("Should render unknown cost with no monetary amount while tokens stay visible", () => {
    renderUsage({ totalTokens: 153_300, costStatus: "unknown", turnCount: 3 });
    const cell = screen.getByTestId("session-inspector-usage-cost");
    expect(cell).toHaveTextContent("Unavailable");
    expect(cell).not.toHaveTextContent("$");
    expect(screen.getByTestId("session-inspector-usage-total-tokens")).toHaveTextContent("153,300");
  });
});

// Invariant: the single Context surface renders reported facts, bounded magnitude, and honest absence.
// Owner: session domain components; canonical suite: SessionInspector.

function ContextJourney() {
  const inspector = useSessionInspectorState("context-journey");
  return (
    <>
      <SessionContextControl
        context={deriveSessionContext(sessionContextFixture)}
        open={inspector.open}
        onToggle={inspector.toggle}
      />
      {inspector.open ? (
        <SessionInspector context={deriveSessionContext(sessionContextFixture)} />
      ) : null}
    </>
  );
}

type UsageTurn = SessionUsageTurnsResponse["turns"][number];
type CompactionMarker = SessionUsageTurnsResponse["compactions"][number];

function contextTurn(turnId: string, sequence: number, used: number): UsageTurn {
  return {
    turn_id: turnId,
    sequence,
    usage: { sequence, timestamp: "2026-09-12T09:00:00Z", context_used: used },
  };
}

function compactionMarker(overrides: Partial<CompactionMarker>): CompactionMarker {
  return {
    compaction_id: `compaction-${overrides.sequence ?? 0}`,
    trigger: "agent",
    status: "completed",
    turn_id: "turn-1",
    sequence: 0,
    at: "2026-09-12T09:20:00Z",
    ...overrides,
  };
}

describe("Session context", () => {
  // #1487: the composer control is the one open/close control for the Context rail.
  it("Should open and close the tab-less sidebar from the keyboard and share its preference", async () => {
    window.localStorage.clear();
    const user = userEvent.setup();
    render(<ContextJourney />);
    const button = screen.getByRole("button", { name: "Context 35% used" });
    await user.tab();
    expect(button).toHaveFocus();
    expect(await screen.findByRole("tooltip")).toHaveTextContent("35% · 89.7K / 256K");
    expect(screen.getByRole("tooltip")).not.toHaveTextContent("as of turn");
    expect(screen.getByRole("tooltip")).not.toHaveTextContent("reported");
    await user.keyboard("{Enter}");
    expect(screen.getByRole("complementary", { name: "Context" })).toBeVisible();
    const meter = screen.getByTestId("session-context-meter");
    expect(meter).toHaveTextContent("35%");
    expect(meter).not.toHaveTextContent("reported");
    expect(meter).not.toHaveTextContent("as of turn");
    expect(meter).not.toHaveTextContent("summarizes older messages");
    expect(screen.queryByRole("tablist")).not.toBeInTheDocument();
    expect(document.querySelector('[data-testid^="session-inspector-tab-"]')).toBeNull();
    expect(screen.getByTestId("session-inspector").children).toHaveLength(5);
    expect(
      Array.from(screen.getByTestId("session-inspector").children).map(element =>
        element.getAttribute("data-testid")
      )
    ).toEqual([
      "session-context-meter",
      "session-context-injected",
      "session-inspector-usage",
      "session-context-turns",
      "session-context-activity",
    ]);
    expect(storedRightRegionKind("context-journey")).toBe("inspector");
    expect(button).toHaveAttribute("aria-pressed", "true");

    await user.keyboard("{Enter}");
    expect(screen.queryByRole("complementary", { name: "Context" })).toBeNull();
    expect(button).toHaveAttribute("aria-pressed", "false");
    expect(storedRightRegionKind("context-journey")).toBe("none");
  });

  it.each([
    {
      context: { state: "unknown" } as SessionContextPayload,
      label: "Context usage unknown",
      copy: "This agent hasn't reported context usage.",
    },
    {
      // The wire shape right after a terminal compaction: the reading is cleared, not zero.
      context: {
        state: "unknown",
        used: null,
        size: null,
        ratio: null,
        injected: sessionContextFixture.injected,
        cleared_by: { compaction_id: "compaction-20", sequence: 20 },
      } as SessionContextPayload,
      label: "Context usage unknown",
      copy: "Context compacted. Waiting for the agent's next usage report.",
    },
    {
      context: { state: "reported", used: 89_700 } as SessionContextPayload,
      label: "Context 89.7K used",
      copy: "89.7K used",
    },
    {
      context: {
        ...sessionContextFixture,
        state: "estimated_size",
        size_source: "catalog",
      } as SessionContextPayload,
      label: "Context 35% used",
      copy: "Size from the model's specs.",
    },
  ])(
    "Should render $label without inventing context or a compaction policy",
    async ({ context, label, copy }) => {
      const user = userEvent.setup();
      // This case owns tooltip content, not the primitive's hover delay.
      render(
        <TooltipProvider delay={0}>
          <SessionContextControl context={deriveSessionContext(context)} onToggle={vi.fn()} />
        </TooltipProvider>
      );
      await user.hover(screen.getByRole("button", { name: label }));
      expect(await screen.findByRole("tooltip")).toHaveTextContent(copy);
      expect(screen.getByRole("tooltip")).not.toHaveTextContent("summarizes older messages");
      if (context.used == null) expect(screen.getByRole("button")).not.toHaveTextContent("0%");
    }
  );

  it("Should retain raw over-capacity values and mark stale", async () => {
    const user = userEvent.setup();
    const context = deriveSessionContext({
      ...sessionContextFixture,
      used: 281_600,
      ratio: 1.1,
      stale: true,
    });
    render(
      <TooltipProvider delay={0}>
        <SessionContextControl context={context} onToggle={vi.fn()} />
      </TooltipProvider>
    );
    await user.hover(screen.getByRole("button"));
    expect(await screen.findByRole("tooltip")).toHaveTextContent("110% · 281.6K / 256K");
    expect(screen.getByRole("tooltip")).toHaveTextContent("Updated a while ago");
    expect(screen.getByRole("tooltip")).not.toHaveTextContent("summarizes older messages");
    expect(screen.getByRole("button").querySelectorAll("circle")[1]).toHaveAttribute(
      "stroke-dasharray",
      "1 1"
    );
    // Freshness is shape: the dotted mask rides the arc and its fill stays the truth.
    expect(screen.getByRole("button")).toHaveAttribute("data-state", "stale");
    expect(screen.getByRole("button").querySelectorAll("circle")[1]).toHaveAttribute(
      "mask",
      expect.stringMatching(/^url\(#/)
    );
    expect(screen.getByRole("button").querySelectorAll("circle")[1]).toHaveAttribute(
      "stroke",
      "var(--color-subtle)"
    );
  });

  it("Should bound the bar to used and size while retaining the raw estimate", () => {
    const context = deriveSessionContext({
      ...sessionContextFixture,
      injected: { ...sessionContextFixture.injected!, tokens: 90_000 },
    });
    expect(context.display).toEqual({ compozy: 89_700, agent: 0, free: 166_300, total: 256_000 });
    render(<SessionInspector context={context} />);
    const meter = screen.getByTestId("session-context-meter");
    expect(meter).toHaveTextContent("estimate exceeds reported");
    expect(meter).toHaveTextContent("90K");
    expect(meter).toHaveTextContent("166.3K");
    expect(within(meter).getByRole("img")).toHaveAccessibleName(
      "Context window: 89.7K of 256K used"
    );
    expect(deriveSessionContext(sessionContextFixture).display).toEqual({
      compozy: 12_400,
      agent: 77_300,
      free: 166_300,
      total: 256_000,
    });
    expect(deriveSessionContext({ ...sessionContextFixture, used: 281_600 }).display?.free).toBe(0);
  });

  it("Should show attribution without an agent report and disclose receipts honestly", async () => {
    const user = userEvent.setup();
    render(
      <SessionInspector
        context={deriveSessionContext({
          state: "unknown",
          injected: {
            ...sessionContextFixture.injected!,
            rows: sessionContextFixture.injected!.rows.map(row => ({ ...row, stale: true })),
          },
        })}
      />
    );
    expect(
      within(screen.getByTestId("session-context-meter")).queryByRole("img")
    ).not.toBeInTheDocument();
    expect(screen.getByTestId("session-context-meter")).toHaveTextContent("Context usage unknown");
    expect(screen.getByTestId("session-context-meter")).not.toHaveTextContent("No context report");
    await user.click(screen.getByRole("button", { name: /CompozyOS context/ }));
    expect(screen.getByTestId("session-context-injected")).toHaveTextContent(
      "The agent hasn't said how much it can hold, so there is nothing to compare these against."
    );
    const rows = screen.getAllByTestId("session-context-injected-row");
    expect(rows).toHaveLength(4);
    expect(
      screen
        .getByTestId("session-context-injected")
        .querySelector('[data-slot="status-breakdown-bar"]')
    ).toBeNull();
    expect(rows[0]).toHaveTextContent("≈ 3.1K");
    expect(rows[0]).toHaveTextContent("unchanged since turn 1 · last seen turn 12");
    expect(rows[1]).toHaveTextContent("modified by a hook");
    expect(rows[2]).toHaveTextContent("architecture.png");
    expect(rows[2]).toHaveTextContent("200 KiB");
    expect(rows[2]).not.toHaveTextContent("≈");
    expect(rows[3]).toHaveTextContent("included in the startup prompt");
    expect(rows[3]).not.toHaveTextContent("≈");
    expect(rows[0]).toHaveTextContent("may have been summarized");
  });

  it("Should keep the last meter with an unavailable chip and omit unreported cache tiles", async () => {
    const user = userEvent.setup();
    const { rerender } = render(
      <SessionInspector
        context={deriveSessionContext(sessionContextFixture, { unavailable: true })}
        usage={{ cacheReadTokens: 12_800, cacheWriteTokens: 400 }}
      />
    );
    expect(screen.getByTestId("session-context-meter")).toHaveTextContent("unavailable");
    expect(screen.getByTestId("session-context-meter")).toHaveTextContent("89.7K");
    await user.click(screen.getByTestId("session-inspector-usage-breakdown-toggle"));
    expect(screen.getByTestId("session-inspector-usage")).toHaveTextContent("Cache read");
    expect(screen.getByTestId("session-inspector-usage")).toHaveTextContent("Cache write");
    rerender(<SessionInspector context={deriveSessionContext(undefined, { unavailable: true })} />);
    expect(screen.getByTestId("session-context-meter")).toHaveTextContent("Usage unavailable");
    expect(screen.queryByText("Cache read")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-context-turns")).not.toHaveTextContent("No turns yet");
    await user.click(screen.getByRole("button", { name: /^Turns/ }));
    expect(screen.getByTestId("session-context-turns")).toHaveTextContent("No turns yet");
    expect(screen.getByTestId("session-context-activity").querySelector("li")).toBeNull();
  });

  it("Should order the union and compaction markers by sequence without claiming completion", async () => {
    const user = userEvent.setup();
    render(
      <SessionInspector
        turns={sessionContextTurnsFixture}
        activity={{ status: "Working for 49m 20s", totalWork: "Total work 2h 14m across 12 turns" }}
      />
    );
    const turnsHead = screen.getByRole("button", { name: /^Turns/ });
    expect(turnsHead).toHaveAttribute("aria-expanded", "false");
    expect(turnsHead).toHaveTextContent("4 turns");
    expect(screen.queryAllByTestId("session-context-turn-row")).toHaveLength(0);
    expect(screen.getByTestId("session-context-turns")).not.toHaveTextContent("newest first");
    await user.click(turnsHead);
    expect(turnsHead).toHaveAttribute("aria-expanded", "true");
    const rows = screen.getAllByTestId("session-context-turn-row");
    expect(rows.map(row => within(row).getByText(/^Turn [0-9]+$/).textContent)).toEqual([
      "Turn 4",
      "Turn 3",
      "Turn 2",
      "Turn 1",
    ]);
    expect(rows[0]).toHaveTextContent("in 1K · out 200 · cache 800");
    expect(rows[1]).toHaveTextContent("≈ 4K injected");
    expect(rows[2]).toHaveTextContent("20K / 256K");
    expect(rows[3]).toHaveTextContent("10K / 256K");
    const markers = screen.getAllByTestId("session-context-compaction-marker");
    expect(markers[0]).toHaveTextContent("Requested compaction · completed · 225.3K");
    expect(markers[1]).toHaveTextContent("Agent compaction · completed · 217.6K");
    expect(
      Array.from(rows[0]!.parentElement!.children).map(row => row.getAttribute("data-testid"))
    ).toEqual([
      "session-context-compaction-marker",
      "session-context-turn-row",
      "session-context-turn-row",
      "session-context-compaction-marker",
      "session-context-turn-row",
      "session-context-turn-row",
    ]);
    expect(screen.getByTestId("session-context-activity")).toHaveTextContent("Working for 49m 20s");
    expect(screen.getByTestId("session-context-activity")).toHaveTextContent(
      "Total work 2h 14m across 12 turns"
    );
  });

  it.each([
    { trigger: "agent", status: "completed", text: "Agent compaction · completed" },
    { trigger: "requested", status: "completed", text: "Requested compaction · completed" },
    { trigger: "agent", status: "in_progress", text: "Agent compaction · in progress" },
    { trigger: "requested", status: "failed", text: "Requested compaction · failed" },
    { trigger: "agent", status: "cancelled", text: "Agent compaction · cancelled" },
    {
      trigger: "requested",
      status: "compaction_paused",
      text: "Requested compaction · compaction_paused",
    },
  ])("Should render a $trigger compaction marker as $text", ({ trigger, status, text }) => {
    render(
      <SessionInspector
        turnsDefaultOpen
        turns={{
          turns: [],
          compactions: [compactionMarker({ trigger, status, sequence: 1 })],
        }}
      />
    );
    const marker = screen.getByTestId("session-context-compaction-marker");
    expect(marker.textContent).toBe(text);
    expect(marker).toHaveAttribute("data-trigger", trigger);
    expect(marker).toHaveAttribute("data-status", status);
  });

  it("Should show tokens before to after only for the figures the daemon recorded", () => {
    render(
      <SessionInspector
        turnsDefaultOpen
        turns={{
          // Later usage rows are context, never an "after": only `context_after` is.
          turns: [
            contextTurn("turn-1", 10, 180_000),
            contextTurn("turn-2", 30, 42_000),
            contextTurn("turn-5", 120, 61_000),
          ],
          compactions: [
            compactionMarker({
              sequence: 20,
              turn_id: "turn-1",
              context_used: 180_000,
              context_after: { used: 42_000, size: 256_000, sequence: 30 },
            }),
            compactionMarker({ sequence: 50, turn_id: "turn-3", context_used: 150_000 }),
            compactionMarker({
              sequence: 70,
              turn_id: "turn-4",
              context_after: { used: 31_000, sequence: 75 },
            }),
            // An observed zero is a reading, not an absent figure.
            compactionMarker({
              sequence: 100,
              turn_id: "turn-4",
              context_used: 90_000,
              context_after: { used: 0, sequence: 101 },
            }),
            compactionMarker({ sequence: 110, turn_id: "turn-4" }),
          ],
        }}
      />
    );
    // Newest first.
    const [fifth, fourth, third, second, first] = screen
      .getAllByTestId("session-context-compaction-marker")
      .map(marker => marker.textContent);
    expect(first).toBe("Agent compaction · completed · 180K → 42K");
    expect(second).toBe("Agent compaction · completed · 150K");
    expect(third).toBe("Agent compaction · completed · → 31K");
    expect(fourth).toBe("Agent compaction · completed · 90K → 0");
    expect(fifth).toBe("Agent compaction · completed");
  });

  it("Should explain an empty meter by the compaction the daemon names, not by a guess", () => {
    const cleared = {
      state: "unknown",
      used: null,
      size: null,
      ratio: null,
      injected: sessionContextFixture.injected,
    } as SessionContextPayload;
    const cause = { compaction_id: "compaction-20", sequence: 20 };
    const { rerender } = render(
      <SessionContextMeterSection
        context={deriveSessionContext({ ...cleared, cleared_by: cause })}
      />
    );
    expect(screen.getByTestId("session-context-meter")).toHaveTextContent(
      "Context compacted. Waiting for the agent's next usage report."
    );
    // No attribution rows to show: the meter still names the compaction, not a first report.
    rerender(
      <SessionContextMeterSection
        context={deriveSessionContext({ state: "unknown", cleared_by: cause })}
      />
    );
    expect(screen.getByTestId("session-context-meter")).toHaveTextContent(
      "Waiting for the agent's next usage report."
    );
    // Without a cause from the daemon the plain wording stays, whatever the turns look like.
    rerender(<SessionContextMeterSection context={deriveSessionContext(cleared)} />);
    expect(screen.getByTestId("session-context-meter")).toHaveTextContent(
      "This agent hasn't reported context usage."
    );
    // A reading the daemon reports is shown as reported; the cause never overrides it.
    rerender(
      <SessionContextMeterSection
        context={deriveSessionContext({ ...sessionContextFixture, cleared_by: cause })}
      />
    );
    expect(screen.getByTestId("session-context-meter")).toHaveTextContent("35%");
    expect(screen.getByTestId("session-context-meter")).not.toHaveTextContent("Context compacted");
  });

  it("Should show the newest fifty turns and reveal earlier turns on demand", async () => {
    const user = userEvent.setup();
    render(
      <SessionInspector
        turns={{
          compactions: [],
          turns: Array.from({ length: 120 }, (_, index) => ({
            turn_id: `turn-${index + 1}`,
            sequence: index + 1,
          })),
        }}
      />
    );
    await user.click(screen.getByRole("button", { name: /^Turns/ }));
    expect(screen.getAllByTestId("session-context-turn-row")).toHaveLength(50);
    expect(screen.getAllByTestId("session-context-turn-row")[0]).toHaveTextContent("Turn 120");
    await user.click(screen.getByRole("button", { name: /^Show earlier turns/ }));
    expect(screen.getAllByTestId("session-context-turn-row")).toHaveLength(120);
  });

  it("Should keep the same Context content in the narrow drawer", () => {
    installMatchMedia(false);
    render(<SessionInspector drawerOpen />);
    expect(screen.getByRole("dialog", { name: "Context" })).toBeInTheDocument();
    expect(screen.getByTestId("session-inspector")).toBeInTheDocument();
  });
});

// Invariant: loading is not a report, a nearly full window shows its fill without a warning state, and per-turn costs preserve absence/currency.
// Owner: session domain surfaces; canonical suite: SessionInspector.
describe("Fable context surface corrections", () => {
  it("Should reserve the loading control without asserting that the agent has not reported", async () => {
    const user = userEvent.setup();
    render(
      <SessionContextControl
        context={deriveSessionContext(undefined, { loading: true })}
        onToggle={vi.fn()}
      />
    );
    const button = screen.getByRole("button", { name: "Context usage loading" });
    expect(button).toHaveAttribute("aria-busy", "true");
    await user.tab();
    expect(await screen.findByRole("tooltip")).toHaveTextContent("Loading context usage");
    expect(screen.getByRole("tooltip")).not.toHaveTextContent("hasn't reported");
    expect(button).toHaveAttribute("aria-describedby", screen.getByRole("tooltip").id);
  });

  // Loading is not an answer: while the reads are in flight each section holds its place with
  // placeholders of its own shape, and never claims there is no usage, report or turn yet.
  it("Should show placeholders, not empty states, while the context, usage and turns reads load", async () => {
    const user = userEvent.setup();
    const loaded = {
      context: deriveSessionContext(sessionContextFixture),
      usage: { turnCount: 2 },
      turns: { turns: [], compactions: [] } as unknown as SessionUsageTurnsResponse,
    };
    const { rerender } = render(
      <SessionInspector
        context={deriveSessionContext(undefined, { loading: true })}
        usage={null}
        turnsLoading
      />
    );

    expect(screen.getByTestId("session-context-meter-skeleton")).toHaveTextContent(
      "Loading context"
    );
    expect(screen.getByTestId("session-inspector-usage-skeleton")).toHaveTextContent(
      "Loading usage"
    );
    await user.click(screen.getByRole("button", { name: /^Turns/ }));
    expect(screen.getByTestId("session-context-turns-skeleton")).toHaveTextContent("Loading turns");
    expect(screen.getByTestId("session-inspector")).not.toHaveTextContent(
      /No context report yet|No usage yet|No turns yet/
    );
    // Each loading area is its own status; none is nested in another.
    expect(screen.getAllByRole("status")).toHaveLength(3);

    rerender(<SessionInspector {...loaded} />);

    expect(screen.queryByTestId("session-context-meter-skeleton")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-inspector-usage-skeleton")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-context-turns-skeleton")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-context-turns")).toHaveTextContent("No turns yet");
  });

  it("Should use the meter empty copy and keep a nearly full window free of warning copy", () => {
    const { rerender } = render(<SessionInspector />);
    expect(screen.getByTestId("session-context-meter")).toHaveTextContent("No context report yet");
    expect(screen.getByTestId("session-context-meter")).toHaveTextContent(
      "The meter fills once the agent reports its first turn."
    );
    rerender(
      <SessionInspector
        context={deriveSessionContext({ ...sessionContextFixture, ratio: 0.88, used: 225_280 })}
      />
    );
    expect(screen.getByTestId("session-context-meter")).toHaveTextContent("88%");
    expect(screen.getByTestId("session-context-meter")).not.toHaveTextContent("almost full");
    expect(screen.getByTestId("session-context-meter")).not.toHaveTextContent(
      "summarizes older messages"
    );
  });

  it("Should show reported per-turn cost and currency while preserving the empty cost cell", () => {
    render(
      <SessionInspector
        turnsDefaultOpen
        turns={{
          compactions: [],
          turns: [
            {
              turn_id: "turn-1",
              sequence: 1,
              usage: { timestamp: "2026-09-12T12:00:00Z", cost_amount: 1.25, cost_currency: "USD" },
            },
            {
              turn_id: "turn-2",
              sequence: 2,
              usage: { timestamp: "2026-09-12T12:01:00Z", cost_amount: 2.5, cost_currency: "EUR" },
            },
            { turn_id: "turn-3", sequence: 3 },
          ],
        }}
        activity={{ tools: "38 tools", thoughts: "12 thoughts", queued: "1 queued" }}
      />
    );
    const rows = screen.getAllByTestId("session-context-turn-row");
    expect(within(rows[0]!).getByRole("definition")).toHaveTextContent("—");
    expect(within(rows[1]!).getByRole("definition")).toHaveTextContent("€2.50");
    expect(within(rows[2]!).getByRole("definition")).toHaveTextContent("$1.25");
    expect(screen.getByTestId("session-context-activity").querySelectorAll("li")).toHaveLength(2);
    expect(screen.getByTestId("session-context-activity")).toHaveTextContent(
      "38 tools · 12 thoughts"
    );
  });
});

// Invariant (UT-100): a derived session's inspector states its origin, the seed the daemon used
// (a failed native clone says the carried context was used, with the redacted error on hover),
// and a bind-time `route_not_found` in the daemon's own words; roots show no Origin section.
// A session that another one started names its creator (US-009): a hidden creator is only "Another
// session", and the record of a deleted one or of one on a device stays without a link.
// A session that runs through the provider proxy says so (US-003) and shows neither the route
// identity nor an account, also when it has no origin. A direct session says nothing about it.
// Owning layer: the inspector Origin section. Canonical suite: this file.
function renderOrigin(ui: Parameters<typeof render>[0]) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={queryClient}>{ui}</QueryClientProvider>);
}

describe("SessionInspector — origin", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should state a failed native clone and the carried context it fell back to", () => {
    const child = continuedSessionFixture();
    renderOrigin(
      <SessionInspector
        session={{
          ...child,
          derivation: {
            ...child.derivation!,
            seed: "native_fork",
            native_state: "failed",
            native_fork_error: "session/load rejected: <redacted>",
          },
        }}
      />
    );

    expect(screen.getByTestId("ledger-origin")).toHaveTextContent("continue · from Claude");
    const seed = screen.getByTestId("ledger-seed");
    expect(seed).toHaveTextContent("native clone · failed — carried context used");
    expect(within(seed).getByTitle("session/load rejected: <redacted>")).toBeInTheDocument();
  });

  it("Should show the replay seed and a fork's anchor", () => {
    const child = continuedSessionFixture();
    renderOrigin(
      <SessionInspector
        session={{
          ...child,
          lineage: { ...child.lineage!, kind: "fork", origin_message_id: "msg_01J9R3ZQ8PVX" },
        }}
      />
    );

    expect(screen.getByTestId("ledger-origin")).toHaveTextContent(
      "fork · through msg_01J9R3ZQ8PVX"
    );
    expect(screen.getByTestId("ledger-seed")).toHaveTextContent("replay");
  });

  it("Should state a clone refused at fork time as failed, with the carried context", () => {
    const child = forkedSessionFixture();
    renderOrigin(
      <SessionInspector
        session={{
          ...child,
          derivation: {
            ...child.derivation!,
            seed: "replay",
            native_fork_error: "session/fork: method not found",
          },
        }}
      />
    );

    expect(screen.getByTestId("ledger-origin")).toHaveTextContent("fork");
    const seed = screen.getByTestId("ledger-seed");
    expect(seed).toHaveTextContent("native clone · failed — carried context used");
    expect(within(seed).getByTitle("session/fork: method not found")).toBeInTheDocument();
  });

  it("Should render a bind-time route_not_found with the daemon message", () => {
    const child = continuedSessionFixture();
    const failure = 'route_not_found: agent "claude" route 2 changed since it was chosen';
    renderOrigin(
      <SessionInspector
        session={{ ...child, runtime: { ...child.runtime, status: "unbound", failure } }}
      />
    );

    expect(screen.getByTestId("ledger-route-failure")).toHaveTextContent(failure);
  });

  const startedBy = (record: SessionPayload["started_by"]) => ({
    ...deriveSourceSessionFixture,
    started_by: record,
  });

  it("Should name the session that started this one and open it", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const { pathname } = new URL(
          input instanceof Request ? input.url : String(input),
          "http://x"
        );
        return pathname === "/api/workspaces/ws_creator/sessions/sess_creator"
          ? Response.json({
              session: {
                ...deriveSourceSessionFixture,
                id: "sess_creator",
                name: "Plan the split",
              },
            })
          : Response.json({ error: "Not found" }, { status: 404 });
      })
    );
    const onOpenSession = vi.fn();
    renderOrigin(
      <SessionInspector
        onOpenSession={onOpenSession}
        session={startedBy({
          kind: "session",
          session_id: "sess_creator",
          workspace_id: "ws_creator",
          title: "Plan",
        })}
      />
    );
    fireEvent.click(await screen.findByRole("button", { name: "Plan the split" }));
    expect(onOpenSession).toHaveBeenCalledWith(
      expect.objectContaining({ sessionId: "sess_creator", workspaceId: "ws_creator" }),
      { newWindow: false }
    );
  });

  it("Should keep the record of a deleted creator without a link", async () => {
    const read = vi.fn(async () =>
      Response.json({ error: "Session not found", code: "session_not_found" }, { status: 404 })
    );
    vi.stubGlobal("fetch", read);
    renderOrigin(
      <SessionInspector
        onOpenSession={vi.fn()}
        session={startedBy({
          kind: "session",
          session_id: "sess_gone",
          workspace_id: "ws_creator",
          title: "Plan the split",
        })}
      />
    );
    const row = screen.getByTestId("ledger-started-by");
    await waitFor(() => expect(within(row).queryByRole("button")).toBeNull());
    expect(read).toHaveBeenCalled();
    expect(row).toHaveTextContent("Plan the split");
  });

  it("Should name the device of a creator without a computer address, with no link", () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => Response.json({ error: "Not found" }, { status: 404 }))
    );
    renderOrigin(
      <SessionInspector
        onOpenSession={vi.fn()}
        session={startedBy({
          kind: "device",
          session_id: "sess_far",
          title: "Plan the split",
          computer_name: "Office phone",
        })}
      />
    );
    const row = screen.getByTestId("ledger-started-by");
    expect(row).toHaveTextContent("Plan the split");
    expect(within(row).getByTestId("ledger-started-by-computer")).toHaveTextContent("Office phone");
    expect(within(row).queryByRole("button")).toBeNull();
  });

  it("Should show a hidden creator as another session only", () => {
    renderOrigin(
      <SessionInspector onOpenSession={vi.fn()} session={startedBy({ hidden: true })} />
    );
    expect(screen.getByTestId("ledger-started-by")).toHaveTextContent("Another session");
    expect(within(screen.getByTestId("ledger-started-by")).queryByRole("button")).toBeNull();
    expect(screen.queryByTestId("ledger-origin")).toBeNull();
  });

  it("shows the stored reason of an Auto session, its starting commit and the fetch warning", () => {
    renderOrigin(
      <SessionInspector
        session={{
          ...deriveSourceSessionFixture,
          placement: {
            reason: "local_full",
            message: "This computer is at its automatic limit (12 of 12 agents).",
            occupied: 12,
            limit: 12,
            from_computer: "office-mac",
            starting_commit: "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678",
            fetch_warning: "Could not update from origin.",
          },
        }}
      />
    );

    const row = screen.getByTestId("inspector-placement");
    expect(within(row).getByText("Runs here because")).toBeInTheDocument();
    expect(row).toHaveTextContent("office-mac was at its automatic limit (12 of 12 agents).");
    expect(within(row).getByTestId("inspector-placement-details")).toHaveTextContent(
      "Starting commit a1b2c3d · Could not update from origin."
    );
  });

  it.each([
    ["local_pressure", "cpu_busy", "office-mac had high CPU load."],
    ["local_pressure", "memory_busy", "office-mac was low on memory."],
    ["local_execution_disabled", undefined, "Running agents on office-mac was off."],
    ["local_unavailable", undefined, "office-mac could not run this work."],
    ["local_on_battery", undefined, "office-mac ran on battery."],
    ["local_low_disk", undefined, "office-mac had little free disk space."],
    ["local_available", undefined, "This computer has room (0 of 8 agents)."],
    [
      "local_checkout_state",
      "no_origin",
      "This repository has no origin that another computer can use.",
    ],
    ["local_checkout_state", "later_cause", "Text of the daemon."],
    ["later_reason", undefined, "Text of the daemon."],
  ])(
    "Should read the placement reason %s with cause %s from its codes",
    (reason, cause, expected) => {
      renderOrigin(
        <SessionInspector
          session={{
            ...deriveSourceSessionFixture,
            placement: {
              reason,
              cause,
              message: "Text of the daemon.",
              occupied: 0,
              limit: 8,
              from_computer: "office-mac",
            },
          }}
        />
      );

      expect(screen.getByTestId("inspector-placement")).toHaveTextContent(expected);
    }
  );

  it("Should name the provider proxy as the account of a routed root session", () => {
    renderOrigin(
      <SessionInspector
        session={{
          ...deriveSourceSessionFixture,
          runtime: { ...deriveSourceSessionFixture.runtime, provider_route: "proxy" },
        }}
      />
    );

    const account = screen.getByTestId("ledger-account");
    expect(within(account).getByText("Account")).toBeInTheDocument();
    expect(within(account).getByText("Through the provider proxy")).toBeInTheDocument();
    expect(screen.queryByTestId("ledger-origin")).toBeNull();
  });

  it("Should name no account for a session that uses the direct sign-in", () => {
    const direct = { ...deriveSourceSessionFixture.runtime, provider_route: "direct" };
    const { unmount } = renderOrigin(
      <SessionInspector session={{ ...deriveSourceSessionFixture, runtime: direct }} />
    );
    expect(screen.queryByTestId("session-inspector-origin")).toBeNull();

    // The section stays for its other facts, without the account.
    unmount();
    renderOrigin(
      <SessionInspector session={{ ...startedBy({ hidden: true }), runtime: direct }} />
    );
    expect(screen.getByTestId("ledger-started-by")).toBeInTheDocument();
    expect(screen.queryByTestId("ledger-account")).toBeNull();
  });

  it("Should show no Origin section for a root session", () => {
    renderOrigin(<SessionInspector session={deriveSourceSessionFixture} />);

    expect(screen.queryByTestId("session-inspector-origin")).not.toBeInTheDocument();
  });
});

// Invariant (UT-W09): Compact now asks the agent to compact through the command it advertises: it is
// offered only for `compact`/`compress`, inert while a turn runs, sends exactly one request per click,
// and states a refusal in the daemon's words. Owning layer: the rail's meter section. Canonical suite: this file.
describe("SessionInspector — Compact now", () => {
  const compactPath = (session: SessionPayload) =>
    `/api/workspaces/${session.workspace_id}/sessions/${session.id}/compact`;
  const advertising = (...names: string[]): SessionPayload => ({
    ...deriveSourceSessionFixture,
    available_commands: names.map(name => ({ name, description: `${name} the conversation` })),
  });
  const respond = (status: number, body: unknown) =>
    new Response(JSON.stringify(body), {
      headers: { "Content-Type": "application/json" },
      status,
    });
  const receipt = (session: SessionPayload) => ({
    command: "compact",
    prompt_id: "prompt-compact-1",
    session_id: session.id,
    status: "accepted",
  });
  function renderRail(session: SessionPayload) {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const tree = (current: SessionPayload) => (
      <QueryClientProvider client={queryClient}>
        <SessionInspector session={current} />
      </QueryClientProvider>
    );
    const view = render(tree(session));
    return { rerenderSession: (next: SessionPayload) => view.rerender(tree(next)) };
  }

  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it.each([[["compact"]], [["compress"]], [["review", "compress", "compact"]]])(
    "Should offer the action when the agent advertises %j",
    commands => {
      renderRail(advertising(...commands));

      expect(screen.getByRole("button", { name: "Compact now" })).toBeEnabled();
    }
  );

  it.each([[["review", "init"]], [[]]])(
    "Should not offer the action when the agent advertises %j",
    commands => {
      renderRail(advertising(...commands));

      expect(screen.queryByRole("button", { name: "Compact now" })).not.toBeInTheDocument();
    }
  );

  // A stalled prompt keeps its turn while the badge turns hung/unhealthy; the daemon still
  // answers session_busy, so the control reads the turn, not the display badge.
  const activeTurn = { turn_id: "turn_1" } as SessionPayload["activity"];
  const stalled = (badge: "hung" | "unhealthy") => ({ badge, activity: activeTurn });

  it.each([
    { reason: "a turn is running", patch: { badge: "running" as const } },
    { reason: "a prompt is running with its turn open", patch: { activity: activeTurn } },
    { reason: "a prompt is stalled (hung)", patch: stalled("hung") },
    { reason: "a prompt is stalled (unhealthy)", patch: stalled("unhealthy") },
    { reason: "the session is stopped", patch: { state: "stopped" as const } },
  ])("Should keep the action inert when $reason", async ({ patch }) => {
    renderRail({ ...advertising("compact"), ...patch });

    const button = screen.getByRole("button", { name: "Compact now" });
    expect(button).toBeDisabled();
    await userEvent.setup().click(button);
    expect(globalThis.fetch).not.toHaveBeenCalled();
  });

  it("Should send one request per click and hold the button until the request settles", async () => {
    const session = advertising("compact");
    let accept: (response: Response) => void = () => undefined;
    vi.mocked(globalThis.fetch).mockReturnValueOnce(
      new Promise<Response>(resolve => {
        accept = resolve;
      })
    );
    renderRail(session);

    const button = screen.getByRole("button", { name: "Compact now" });
    await userEvent.setup().click(button);

    await expectFetchRequest({ body: {}, method: "POST", path: compactPath(session) });
    await waitFor(() => expect(button).toBeDisabled());
    expect(button).toHaveAttribute("aria-busy", "true");
    fireEvent.click(button);
    expect(globalThis.fetch).toHaveBeenCalledTimes(1);

    accept(respond(202, receipt(session)));
    await waitFor(() => expect(button).toBeEnabled());
    expect(screen.queryByTestId("session-context-compact-error")).not.toBeInTheDocument();
    expect(globalThis.fetch).toHaveBeenCalledTimes(1);
  });

  it.each([
    { code: "session_busy", message: "session: a prompt is already in progress" },
    { code: "compaction_unsupported", message: "session: agent does not advertise compaction" },
  ])(
    "Should state a $code refusal in the daemon's words and clear it on the next attempt",
    async ({ code, message }) => {
      const session = advertising("compact");
      vi.mocked(globalThis.fetch)
        .mockResolvedValueOnce(respond(409, { code, error: message }))
        .mockResolvedValueOnce(respond(202, receipt(session)));
      renderRail(session);

      const user = userEvent.setup();
      await user.click(screen.getByRole("button", { name: "Compact now" }));
      expect(await screen.findByTestId("session-context-compact-error")).toHaveTextContent(message);
      expect(screen.getByRole("button", { name: "Compact now" })).toBeEnabled();

      await user.click(screen.getByRole("button", { name: "Compact now" }));
      await waitFor(() =>
        expect(screen.queryByTestId("session-context-compact-error")).not.toBeInTheDocument()
      );
    }
  );

  it.each([
    { reason: "running", patch: { badge: "running" as const } },
    { reason: "hung", patch: stalled("hung") },
    { reason: "unhealthy", patch: stalled("unhealthy") },
  ])(
    "Should keep a busy refusal while the turn is $reason and drop it once it ends",
    async ({ patch }) => {
      const session = advertising("compact");
      vi.mocked(globalThis.fetch).mockResolvedValueOnce(
        respond(409, { code: "session_busy", error: "session: a prompt is already in progress" })
      );
      const { rerenderSession } = renderRail(session);

      await userEvent.setup().click(screen.getByRole("button", { name: "Compact now" }));
      expect(await screen.findByTestId("session-context-compact-error")).toBeInTheDocument();

      rerenderSession({ ...session, ...patch });
      expect(screen.getByTestId("session-context-compact-error")).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Compact now" })).toBeDisabled();

      rerenderSession(session);
      await waitFor(() =>
        expect(screen.queryByTestId("session-context-compact-error")).not.toBeInTheDocument()
      );
    }
  );

  it("Should use a generic line for a failure the daemon did not classify", async () => {
    const session = advertising("compact");
    vi.mocked(globalThis.fetch).mockResolvedValueOnce(
      respond(500, { error: "internal detail the rail must not echo" })
    );
    renderRail(session);

    await userEvent.setup().click(screen.getByRole("button", { name: "Compact now" }));

    const error = await screen.findByTestId("session-context-compact-error");
    expect(error).toHaveTextContent("Couldn't request compaction. Try again.");
    expect(error).not.toHaveTextContent("internal detail");
  });

  it("Should clear the fallback receipt before another attempt is refused", async () => {
    const session = advertising();
    vi.mocked(globalThis.fetch)
      .mockResolvedValueOnce(
        respond(202, {
          session_id: session.id,
          turn_id: "turn-1",
          kind: "agent_command",
          resolved_command: "compact",
          advertised: false,
          status: "accepted",
        })
      )
      .mockResolvedValueOnce(
        respond(409, {
          code: "command_not_advertised",
          error: "session: command is not advertised",
        })
      );
    renderRail(session);

    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Send /compact anyway" }));
    await waitFor(() =>
      expect(screen.getByTestId("session-context-compact-receipt")).toHaveTextContent(
        "Sent (not advertised)"
      )
    );

    await user.click(screen.getByRole("button", { name: "Send /compact anyway" }));

    await waitFor(() =>
      expect(screen.getByTestId("session-context-compact-error")).toBeInTheDocument()
    );
    expect(screen.queryByTestId("session-context-compact-receipt")).not.toBeInTheDocument();
  });
});

// Invariant (UT-W19 wiring): the inspector mounts the Subagents roster only for a session whose
// summary reports subagents, reads its direct children from the list route, stops a live
// delegated row through the cancel route (toast on failure), and drills in on row click.
describe("SessionInspector — Subagents", () => {
  const parent: SessionPayload = {
    ...deriveSourceSessionFixture,
    subagent_summary: { live: 1, total: 3, failed: 1, attention: 0, most_urgent: "failed" },
  };
  const listPath = `/api/workspaces/${parent.workspace_id}/sessions/${parent.id}/subagents`;
  const wire = (id: string, status: string, title: string) => ({
    subagent_id: id,
    workspace_id: parent.workspace_id,
    parent_session_id: parent.id,
    parent_turn_id: "turn-1",
    child_session_id: `child-${id}`,
    origin: "delegated",
    provider_tool_call_id: null,
    title,
    role: "",
    status,
    work_state: "working",
    progress: "",
    result: null,
    result_preview: "",
    result_truncated: false,
    error: status === "failed" ? "boom" : null,
    attention_dismissible: status === "failed",
    delivery: "none",
    depth: 1,
    wait_timed_out: false,
    archived_at: null,
    runtime: { agent: "reviewer", provider: "claude", model: "", reasoning_effort: "", speed: "" },
    started_at: "2026-10-08T12:00:00Z",
    settled_at: status === "running" ? null : "2026-10-08T12:05:00Z",
    created_at: "2026-10-08T12:00:00Z",
    updated_at: "2026-10-08T12:05:00Z",
  });
  const json = (status: number, body: unknown) =>
    new Response(JSON.stringify(body), {
      headers: { "Content-Type": "application/json" },
      status,
    });
  function renderInspector(session: SessionPayload, onOpenSubagent = vi.fn()) {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={queryClient}>
        <SessionInspector session={session} onOpenSubagent={onOpenSubagent} />
      </QueryClientProvider>
    );
    return { onOpenSubagent };
  }

  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
    vi.mocked(toast.error).mockClear();
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should stay absent and read nothing when the session has no subagents", () => {
    renderInspector(deriveSourceSessionFixture);

    expect(screen.queryByTestId("session-inspector-subagents")).not.toBeInTheDocument();
    expect(globalThis.fetch).not.toHaveBeenCalled();
  });

  it("Should list direct children, stop through the cancel route, and drill in on click", async () => {
    const user = userEvent.setup();
    vi.mocked(globalThis.fetch).mockImplementation(async input => {
      const request = input as Request;
      if (request.method === "POST") return json(409, { error: "Subagent already settled." });
      if (new URL(request.url).pathname === listPath.replace(/\/subagents$/, "")) {
        return json(200, { session: parent });
      }
      return json(200, {
        subagents: [
          wire("sub-run", "running", "Draft the diff panel"),
          wire("sub-fail", "failed", "Audit tokens"),
          wire("sub-done", "completed", "Read the spec"),
        ],
        next_cursor: null,
      });
    });
    const { onOpenSubagent } = renderInspector(parent);

    // The section keeps its slot while the list loads: the summary's head over placeholder rows,
    // never an absent section that appears and pushes the rail down.
    const section = await screen.findByTestId("session-inspector-subagents");
    expect(within(section).getByText("Subagents · 1 running")).toBeInTheDocument();
    expect(within(section).getByRole("status")).toHaveTextContent("Loading subagents");
    await expectFetchRequest({ path: `${listPath}?all_profiles=true&limit=200` });
    const rows = await within(section).findAllByRole("button", { name: /^Open / });
    expect(within(section).queryByRole("status")).not.toBeInTheDocument();
    expect(rows.map(row => row.getAttribute("aria-label"))).toEqual([
      "Open Audit tokens",
      "Open Draft the diff panel",
    ]);
    expect(within(section).getByText("Previous subagents (1)")).toBeInTheDocument();

    await user.click(within(section).getByRole("button", { name: "Stop subagent" }));
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith("Could not stop subagent"));
    await expectFetchRequest({
      callIndex: 2,
      method: "POST",
      path: `/api/workspaces/${parent.workspace_id}/subagents/sub-run/cancel?profile=${parent.profile_name}`,
      body: { reason: "" },
    });

    await user.click(within(section).getByRole("button", { name: "Open Draft the diff panel" }));
    expect(onOpenSubagent).toHaveBeenCalledWith(
      expect.objectContaining({ id: "sub-run", child_session_id: "child-sub-run" }),
      { newWindow: false }
    );
  });

  // M9: while the parent's thread holds its session stream, the stream-fed roster feeds the
  // section and the list route stays cold.
  it("Should read the live roster instead of the list route while the parent's thread is open", async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const workspaceId = parent.workspace_id ?? "";
    queryClient.setQueryData(sessionKeys.subagentRoster(workspaceId, parent.id), {
      rows: [wire("sub-live", "running", "Live from the stream")].map(row =>
        subagentViewFromPayload(row as never)
      ),
      staleIds: new Set<string>(),
    });
    function ParentThread() {
      useSubagentRoster(workspaceId, parent.id);
      return null;
    }
    const tree = (inspector: boolean) => (
      <QueryClientProvider client={queryClient}>
        <ParentThread />
        {inspector ? <SessionInspector session={parent} /> : null}
      </QueryClientProvider>
    );
    // The thread is mounted before the operator opens the inspector, as in the session window.
    const view = render(tree(false));
    view.rerender(tree(true));

    const section = await screen.findByTestId("session-inspector-subagents");
    expect(within(section).getByText("Live from the stream")).toBeInTheDocument();
    expect(within(section).getByText("Subagents · 1 running")).toBeInTheDocument();
    expect(globalThis.fetch).not.toHaveBeenCalled();
  });
});
