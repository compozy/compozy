// Suite: Automations listing rows, cards and states
// Invariant: a row reads as a sentence with its time and last-run truth, shows only exception
//   badges and supported actions (the automation menu the detail page shares; a lone copy sits at
//   the top level, two go behind Copy ▸), never flips its switch before the daemon answers; the shell
//   tells first run, filtered empty, loading and load error apart.
// Boundary IN: AutomationView (board story fixtures) and row controls.
// Boundary OUT: data loading (use-automations-page suite) and routing.
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { describe, expect, it, onTestFinished, vi } from "vitest";

import { automationStoryJobs, automationStoryTriggers } from "../../mocks/story-fixtures";
import { toAutomationView, type AutomationView } from "../../lib/automation-view";
import type { AutomationJob, AutomationTrigger } from "../../types";
import { AutomationCard } from "../automation-card";
import { AutomationCatalogShell } from "../automation-catalog-shell";
import { AutomationRow, type AutomationItemControls } from "../automation-row";
import { scopedListingScopeFixture, aggregateListingScopeFixture } from "@/systems/profiles/mocks";

vi.mock("@tanstack/react-router", () => ({
  Link: ({
    children,
    params: _params,
    search,
    to,
    ...props
  }: {
    children?: ReactNode;
    params?: Record<string, string>;
    search?: Record<string, string>;
    to?: string;
  }) => (
    <a href={search ? `${to}?${new URLSearchParams(search).toString()}` : to} {...props}>
      {children}
    </a>
  ),
}));

const ctx = { workspaceName: () => "checkout-api" };
const views = new Map(
  [...automationStoryJobs, ...automationStoryTriggers].map(entity => [
    entity.id,
    toAutomationView(entity, ctx),
  ])
);
const view = (id: string) => views.get(id) as AutomationView;
const withEntity = (entity: AutomationJob | AutomationTrigger) => toAutomationView(entity, ctx);

function controls(overrides: Partial<AutomationItemControls> = {}): AutomationItemControls {
  return {
    detailSearch: {},
    unavailable: false,
    isRunPending: () => false,
    isTogglePending: () => false,
    onToggleEnabled: vi.fn(),
    onRunNow: vi.fn(),
    onEdit: vi.fn(),
    onInspect: vi.fn(),
    onDelete: vi.fn(),
    ...overrides,
  };
}

function renderRow(item: AutomationView, rowControls = controls()) {
  render(<AutomationRow controls={rowControls} view={item} />);
  return rowControls;
}

describe("AutomationRow", () => {
  it("Should read a schedule as glyph, sentence, meta and next-run stat", () => {
    renderRow(view("morning-digest"));
    const row = screen.getByTestId("automation-row-job-morning-digest");
    expect(row.querySelector('[data-start="schedule"]')).not.toBeNull();
    expect(screen.getByTestId("automation-sentence-morning-digest")).toHaveTextContent(
      "Every weekday at 09:00 UTC, ask summarizer to summarize yesterday's sessions."
    );
    expect(row).toHaveTextContent("Project checkout-api");
    expect(screen.getByTestId("automation-last-run-morning-digest")).toHaveTextContent(
      /Last run completed 1[45]h ago/
    );
    expect(screen.getByTestId("automation-stat-morning-digest")).toHaveTextContent(
      /In 1[34]hnext run/
    );
    expect(within(row).queryByTestId("automation-off-badge")).toBeNull();
    expect(within(row).queryByTestId("automation-source-badge")).toBeNull();
  });

  it("Should count the next run down while the listing stays open", () => {
    vi.useFakeTimers();
    onTestFinished(() => {
      vi.useRealTimers();
    });
    const nextRun = new Date(Date.now() + 14 * 3_600_000 + 60_000).toISOString();
    const item = withEntity({ ...automationStoryJobs[1], id: "soon", next_run: nextRun });
    render(<AutomationCard controls={controls()} view={item} />);
    renderRow(item);
    const row = screen.getByTestId("automation-row-job-soon");
    const card = screen.getByTestId("automation-card-job-soon");
    expect(row).toHaveTextContent(/in 14h/i);
    expect(card).toHaveTextContent(/in 14h/i);

    act(() => {
      vi.advanceTimersByTime(5 * 3_600_000);
    });
    expect(row).toHaveTextContent(/in 9h/i);
    expect(card).toHaveTextContent(/in 9h/i);
  });

  it("Should carry the listing search into the detail link so Back restores it (UT-062)", () => {
    const detailSearch = { start: "schedule", q: "digest", view: "cards" } as const;
    render(<AutomationRow controls={controls({ detailSearch })} view={view("morning-digest")} />);
    render(<AutomationCard controls={controls({ detailSearch })} view={view("morning-digest")} />);

    for (const link of screen.getAllByRole("link", { name: "Open morning-digest" })) {
      expect(link).toHaveAttribute(
        "href",
        "/automations/jobs/$jobId?start=schedule&q=digest&view=cards"
      );
    }
  });

  it("Should show event and webhook glyphs with the last-ran stat", () => {
    renderRow(view("summarize-failures"));
    renderRow(view("deploy-webhook"));
    expect(
      screen
        .getByTestId("automation-row-trigger-summarize-failures")
        .querySelector('[data-start="event"]')
    ).not.toBeNull();
    expect(screen.getByTestId("automation-stat-summarize-failures")).toHaveTextContent(
      "2h agolast ran"
    );
    const webhook = screen.getByTestId("automation-row-trigger-deploy-webhook");
    expect(webhook.querySelector('[data-start="webhook"]')).not.toBeNull();
    expect(webhook).toHaveTextContent("Public link live");
  });

  it("Should mark a failed last run in danger and keep skips neutral", () => {
    renderRow(view("nightly-delivery"));
    renderRow(view("release-checklist"));
    const failed = screen.getByTestId("automation-last-run-nightly-delivery");
    expect(failed).toHaveTextContent(/Last run failed 7h ago/);
    expect(failed).toHaveAttribute("data-tone", "destructive");
    const skipped = screen.getByTestId("automation-last-run-release-checklist");
    expect(skipped).toHaveTextContent("Last run skipped — the one before was still going");
    expect(skipped).toHaveAttribute("data-tone", "neutral");
  });

  it("Should say that failed runs paused a schedule until it is on again", () => {
    const job = {
      ...automationStoryJobs[0],
      id: "paused-by-failures",
      last_run: {
        id: "run_5",
        status: "failed" as const,
        started_at: new Date().toISOString(),
        failure_streak: 5,
        paused_job: true,
      },
    };
    const { unmount } = render(
      <AutomationRow controls={controls()} view={withEntity({ ...job, enabled: false })} />
    );
    const paused = screen.getByTestId("automation-last-run-paused-by-failures");
    expect(paused).toHaveTextContent("Paused after 5 failed runs");
    expect(paused).toHaveAttribute("data-tone", "destructive");
    unmount();

    renderRow(withEntity({ ...job, enabled: true }));
    expect(screen.getByTestId("automation-last-run-paused-by-failures")).toHaveTextContent(
      "Last run failed"
    );
  });

  it("Should render nothing for a never-run automation and a faint dash for its stat", () => {
    const { last_run: _lastRun, ...neverRan } = automationStoryTriggers[0];
    renderRow(withEntity(neverRan));
    expect(screen.queryByTestId("automation-last-run-summarize-failures")).toBeNull();
    expect(screen.getByTestId("automation-stat-summarize-failures")).toHaveTextContent("—");
  });

  it("Should show Running now, Off, Retired and the config lock as exceptions only", () => {
    renderRow(
      withEntity({
        ...automationStoryJobs[0],
        id: "busy",
        last_run: { id: "run_1", status: "running", started_at: new Date().toISOString() },
      })
    );
    expect(screen.getByTestId("automation-last-run-busy")).toHaveTextContent("Running now");

    renderRow(
      withEntity({
        ...automationStoryJobs[0],
        id: "paused-digest",
        name: "paused-digest",
        enabled: false,
        next_run: null,
        scheduler: null,
      })
    );
    const off = screen.getByTestId("automation-row-job-paused-digest");
    expect(within(off).getByTestId("automation-off-badge")).toHaveTextContent("Off");
    expect(screen.getByTestId("automation-stat-paused-digest")).toHaveTextContent("—");

    renderRow(view("dependency-review"));
    const retired = screen.getByTestId("automation-row-job-dependency-review");
    expect(within(retired).getByTestId("automation-retired-badge")).toHaveTextContent("Retired");
    expect(within(retired).queryByTestId("automation-off-badge")).toBeNull();
    expect(within(retired).queryByRole("switch")).toBeNull();
    expect(screen.getByTestId("automation-sentence-dependency-review")).toHaveTextContent(
      "Retired task target — no longer runs. Switch to an agent or Loop target."
    );
    expect(screen.getByTestId("automation-stat-dependency-review")).toHaveTextContent("—");

    renderRow(view("release-checklist"));
    expect(
      within(screen.getByTestId("automation-row-job-release-checklist")).getByTestId(
        "automation-source-badge"
      )
    ).toHaveTextContent("From config");
  });

  it("Should keep the switch on its confirmed state while a flip is pending", () => {
    renderRow(view("morning-digest"), controls({ isTogglePending: () => true }));
    const toggle = screen.getByRole("switch", { name: "Turn morning-digest on or off" });
    expect(toggle).toHaveAttribute("aria-checked", "true");
    expect(toggle).toHaveAttribute("aria-disabled", "true");
  });

  it("Should flip from the keyboard through the named switch", async () => {
    const user = userEvent.setup();
    const rowControls = renderRow(view("morning-digest"));
    screen.getByRole("switch", { name: "Turn morning-digest on or off" }).focus();
    await user.keyboard(" ");
    expect(rowControls.onToggleEnabled).toHaveBeenCalledWith(view("morning-digest"), false);
  });

  it("Should disable the switch and Run now while automations are unavailable", async () => {
    const user = userEvent.setup();
    renderRow(view("morning-digest"), controls({ unavailable: true }));
    expect(screen.getByRole("switch", { name: "Turn morning-digest on or off" })).toHaveAttribute(
      "aria-disabled",
      "true"
    );
    await user.click(screen.getByRole("button", { name: "More actions for morning-digest" }));
    expect(await screen.findByTestId("automation-run-now-morning-digest")).toHaveAttribute(
      "aria-disabled",
      "true"
    );
  });

  it.each([
    ["morning-digest", ["Run now", "Edit", "Inspect", "Copy automation ID", "Delete automation…"]],
    ["dependency-review", ["Inspect", "Copy automation ID", "Delete automation…"]],
    ["summarize-failures", ["Edit", "Inspect", "Copy automation ID", "Delete automation…"]],
    ["deploy-webhook", ["Edit", "Inspect", "Copy", "Delete automation…"]],
    ["release-checklist", ["Run now", "Edit in config.toml", "Inspect", "Copy automation ID"]],
  ])("Should offer only supported actions for %s", async (id, labels) => {
    const user = userEvent.setup();
    renderRow(view(id));
    await user.click(screen.getByRole("button", { name: `More actions for ${id}` }));
    const items = await screen.findAllByRole("menuitem");
    expect(items.map(item => item.textContent?.trim())).toEqual(labels);
  });

  it("Should keep a webhook's two copies behind Copy", async () => {
    const user = userEvent.setup();
    renderRow(view("deploy-webhook"));
    await user.click(screen.getByRole("button", { name: "More actions for deploy-webhook" }));
    // Keyboard, not pointer: jsdom has no geometry for the submenu's hover guard, so a pointer
    // crossing from Copy to its items may close the submenu before the click lands.
    const copy = await screen.findByRole("menuitem", { name: "Copy" });
    copy.focus();
    await user.keyboard("{ArrowRight}");
    const copyId = await screen.findByRole("menuitem", { name: "Copy automation ID" });
    const submenu = copyId.closest<HTMLElement>('[role="menu"]')!;
    expect(
      within(submenu)
        .getAllByRole("menuitem")
        .map(item => item.textContent?.trim())
    ).toEqual(["Copy link", "Copy automation ID"]);
    await waitFor(() => expect(submenu).toContainElement(document.activeElement as HTMLElement));
    const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
    within(submenu).getByRole("menuitem", { name: "Copy link" }).focus();
    await user.keyboard("{Enter}");
    // The published public link, never the app's own origin joined to the webhook path.
    expect(writeText).toHaveBeenCalledWith(view("deploy-webhook").publicUrl);
    expect(view("deploy-webhook").publicUrl).toMatch(/^https:\/\/northstar\.gateway\.test\//);
  });

  it("Should not offer a link to copy while the public link is off", async () => {
    const user = userEvent.setup();
    const trigger = automationStoryTriggers.find(entity => entity.id === "deploy-webhook")!;
    renderRow(withEntity({ ...trigger, ingress: { ...trigger.ingress!, reachability: "off" } }));
    await user.click(screen.getByRole("button", { name: "More actions for deploy-webhook" }));
    expect(await screen.findByRole("menuitem", { name: "Copy automation ID" })).toBeVisible();
    expect(screen.queryByRole("menuitem", { name: /Copy link|^Copy$/ })).not.toBeInTheDocument();
  });

  it("Should inspect the row's automation from its menu", async () => {
    const user = userEvent.setup();
    const rowControls = renderRow(view("summarize-failures"));
    await user.click(screen.getByRole("button", { name: "More actions for summarize-failures" }));
    await user.click(await screen.findByRole("menuitem", { name: "Inspect" }));
    expect(rowControls.onInspect).toHaveBeenCalledWith(view("summarize-failures"));
  });
});

describe("AutomationRow last-run instant", () => {
  it("Should date the last-ran stat and the last-run truth line by the same instant", () => {
    const startedAt = new Date(Date.now() - 150_000).toISOString();
    const endedAt = new Date(Date.now() - 90_000).toISOString();
    renderRow(
      withEntity({
        ...automationStoryTriggers[2],
        last_run: { id: "run_x", status: "failed", started_at: startedAt, ended_at: endedAt },
      })
    );
    const stat = screen.getByTestId("automation-stat-deploy-webhook").querySelector("time");
    const truth = screen.getByTestId("automation-last-run-deploy-webhook").querySelector("time");
    expect(stat).toHaveAttribute("datetime", startedAt);
    expect(truth).toHaveAttribute("datetime", startedAt);
    expect(stat?.textContent).toBe(truth?.textContent);
  });
});

describe("AutomationCard", () => {
  it("Should caption the start kind and exceptions without an overflow", () => {
    for (const id of ["morning-digest", "summarize-failures", "deploy-webhook"]) {
      render(<AutomationCard controls={controls()} view={view(id)} />);
    }
    render(
      <AutomationCard
        controls={controls()}
        view={withEntity({
          ...automationStoryJobs[0],
          id: "paused-digest",
          name: "paused-digest",
          enabled: false,
          next_run: null,
          scheduler: null,
        })}
      />
    );
    render(<AutomationCard controls={controls()} view={view("dependency-review")} />);
    render(<AutomationCard controls={controls()} view={view("release-checklist")} />);
    expect(screen.getByTestId("automation-card-caption-morning-digest")).toHaveTextContent(
      "Scheduled"
    );
    expect(screen.getByTestId("automation-card-caption-summarize-failures")).toHaveTextContent(
      "On an event"
    );
    expect(screen.getByTestId("automation-card-caption-deploy-webhook")).toHaveTextContent(
      "Webhook"
    );
    expect(screen.getByTestId("automation-card-caption-paused-digest")).toHaveTextContent(
      "Scheduled · Off"
    );
    expect(screen.getByTestId("automation-card-caption-dependency-review")).toHaveTextContent(
      "Scheduled · Retired"
    );
    expect(screen.getByTestId("automation-card-caption-release-checklist")).toHaveTextContent(
      "Scheduled · From config"
    );
    expect(screen.queryByRole("button", { name: /More actions/ })).toBeNull();
    // Retired cards omit the switch; the five active/off cards keep theirs.
    expect(screen.getAllByRole("switch")).toHaveLength(5);
    expect(screen.getByTestId("automation-card-foot-morning-digest")).toHaveTextContent(
      /^Next run in 1[34]h$/
    );
    expect(screen.getByTestId("automation-card-foot-summarize-failures")).toHaveTextContent(
      /^Last ran 2h ago$/
    );
    expect(screen.getByTestId("automation-card-foot-dependency-review")).toHaveTextContent("—");
  });
});

describe("AutomationCatalogShell", () => {
  const base = {
    view: "rows" as const,
    isLoading: false,
    loadError: null,
    hasActiveFilters: false,
    pagination: { hasNextPage: false, isFetchingNextPage: false },
    onClearFilters: vi.fn(),
    firstRunActions: <button type="button">On a schedule</button>,
    profileScope: scopedListingScopeFixture,
    children: null,
  };

  it("Should teach the model on first run", () => {
    render(<AutomationCatalogShell {...base} itemCount={0} />);
    const empty = screen.getByTestId("automations-list-empty");
    expect(empty).toHaveTextContent("No automations in");
    expect(empty).toHaveTextContent(
      "An automation runs an agent or a Loop on a schedule, or when something happens."
    );
    expect(screen.getByRole("button", { name: "On a schedule" })).toBeVisible();
  });

  it("Should name every profile in aggregate mode", () => {
    render(
      <AutomationCatalogShell {...base} itemCount={0} profileScope={aggregateListingScopeFixture} />
    );
    expect(screen.getByTestId("automations-list-empty")).toHaveTextContent("in any profile yet");
  });

  it("Should name the empty catalog in the language of the interface", () => {
    const previous = getLocalePreference();
    try {
      setLocalePreference("pt-BR");
      const { unmount } = render(<AutomationCatalogShell {...base} itemCount={0} />);
      expect(screen.getByTestId("automations-list-empty")).toHaveTextContent(
        "Ainda não há automações em default"
      );
      unmount();
    } finally {
      setLocalePreference(previous);
    }
  });

  it("Should offer Clear filters when filters empty the list", async () => {
    const onClearFilters = vi.fn();
    render(
      <AutomationCatalogShell
        {...base}
        hasActiveFilters
        itemCount={0}
        onClearFilters={onClearFilters}
      />
    );
    expect(screen.getByTestId("automations-list-filtered-empty")).toHaveTextContent(
      "No automations match"
    );
    await userEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(onClearFilters).toHaveBeenCalledOnce();
  });

  it("Should show skeleton rows while loading and Try again on a load error", async () => {
    const { unmount } = render(<AutomationCatalogShell {...base} isLoading itemCount={0} />);
    expect(screen.getByTestId("automations-list-loading")).toHaveAttribute("aria-busy", "true");
    unmount();

    // The cards view holds placeholder cards, not rows.
    const cards = render(<AutomationCatalogShell {...base} isLoading itemCount={0} view="cards" />);
    const loading = screen.getByTestId("automations-list-loading");
    expect(loading).toHaveTextContent("Loading automations as cards");
    expect(loading.querySelectorAll('[data-slot="catalog-card"]').length).toBeGreaterThan(0);
    expect(loading.querySelectorAll('[data-slot="listing-row"]')).toHaveLength(0);
    cards.unmount();

    const onRetry = vi.fn();
    render(
      <AutomationCatalogShell
        {...base}
        itemCount={0}
        loadError={{ message: "daemon down", onRetry }}
      />
    );
    expect(screen.getByTestId("automations-list-error")).toHaveTextContent(
      "Unable to load automations"
    );
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(onRetry).toHaveBeenCalledOnce();
  });
});
