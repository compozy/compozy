import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

vi.mock("@tanstack/react-router", async importOriginal => {
  const actual = await importOriginal<typeof import("@tanstack/react-router")>();
  return {
    ...actual,
    Link: ({ to, params, search, children, ...props }: Record<string, unknown>) => (
      <a
        href={typeof to === "string" ? to : "#"}
        data-params={JSON.stringify(params)}
        data-search={JSON.stringify(search)}
        {...(props as Record<string, unknown>)}
      >
        {children as React.ReactNode}
      </a>
    ),
  };
});

const { LoopCatalog } = await import("../catalog/loop-catalog");
const { LoopCatalogSkeleton } = await import("../catalog/loop-catalog-skeleton");
const { loopCatalogFixtures } = await import("../../mocks/fixtures");
const reviewCatalogEntry = loopCatalogFixtures.find(entry => entry.name === "review-and-fix")!;
type LoopCatalogEntry = import("../../types").LoopCatalogEntry;
type ListingViewMode = import("@compozy/ui").ListingViewMode;

function Harness({
  onRun,
  onClearFilters = () => {},
  entries = loopCatalogFixtures,
  facets,
  hasActiveFilters = false,
  hasNextPage = false,
  isFetchingNextPage = false,
  onLoadMore,
  view = "rows",
}: {
  onRun: (entry: LoopCatalogEntry) => void;
  onClearFilters?: () => void;
  entries?: readonly LoopCatalogEntry[];
  facets?: import("../../types").LoopsListResponse["facets"];
  hasActiveFilters?: boolean;
  hasNextPage?: boolean;
  isFetchingNextPage?: boolean;
  onLoadMore?: () => void;
  view?: ListingViewMode;
}) {
  return (
    <LoopCatalog
      entries={entries}
      facets={facets}
      hasActiveFilters={hasActiveFilters}
      hasNextPage={hasNextPage}
      isFetchingNextPage={isFetchingNextPage}
      onClearFilters={onClearFilters}
      onLoadMore={onLoadMore}
      onRun={onRun}
      view={view}
    />
  );
}

describe("LoopCatalog", () => {
  it("Should render the bundled group with success rate and the last-outcome pill", () => {
    render(<Harness onRun={() => {}} />);
    expect(screen.getByTestId("loop-group-read-only")).toHaveTextContent("Built-in");
    expect(screen.queryByTestId("loop-group-workspace")).not.toBeInTheDocument();
    expect(screen.getByText("90% success")).toBeInTheDocument();
    expect(screen.getByText("100% success")).toBeInTheDocument();
    expect(screen.getAllByText("Running")).toHaveLength(2);
    expect(screen.queryByTestId("loop-catalog-best")).not.toBeInTheDocument();
  });

  it("Should claim no success rate for a loop with no runs this month", () => {
    const idleEntry: LoopCatalogEntry = {
      ...loopCatalogFixtures[0],
      aggregate_30d: { ...loopCatalogFixtures[0].aggregate_30d, runs: 0 },
      success_rate_30d: 0,
    };
    render(<Harness entries={[idleEntry]} onRun={() => {}} />);
    const activity = screen.getByTestId("loop-catalog-row-activity");
    expect(activity).toHaveTextContent("No runs this month");
    expect(activity).not.toHaveTextContent(/success|%/);
  });

  it("Should show the canceled terminal on a roster row without offering a stop control", () => {
    const canceledEntry: LoopCatalogEntry = {
      ...loopCatalogFixtures[0],
      last_run: { ...loopCatalogFixtures[0].last_run!, status: "canceled" },
    };
    render(<Harness entries={[canceledEntry]} onRun={() => {}} />);
    const row = screen.getByTestId("loop-catalog-row");
    expect(within(row).getByText("Canceled")).toBeInTheDocument();
    expect(within(row).queryByText(/stop/i)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /stop/i })).not.toBeInTheDocument();
  });

  it("Should not claim sampled catalog-wide automation bindings", () => {
    render(<Harness onRun={() => {}} />);
    expect(screen.queryByTestId("loop-binding-badge")).not.toBeInTheDocument();
  });

  it("Should render exactly the server-filtered entries it receives", () => {
    render(<Harness entries={[reviewCatalogEntry]} onRun={() => {}} />);
    expect(screen.queryByTestId("loop-group-workspace")).not.toBeInTheDocument();
    expect(screen.getByTestId("loop-group-read-only")).toBeInTheDocument();
    expect(screen.getByText("review-and-fix")).toBeInTheDocument();
    expect(screen.queryByText("implement-tasks")).not.toBeInTheDocument();
  });

  it("Should offer clear filters when a server-filtered page is empty", () => {
    const onClearFilters = vi.fn();
    render(
      <Harness entries={[]} hasActiveFilters onClearFilters={onClearFilters} onRun={() => {}} />
    );
    expect(screen.getByTestId("loop-catalog-empty")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("loop-catalog-clear-filters"));
    expect(onClearFilters).toHaveBeenCalledTimes(1);
  });

  it("Should render the cards grid inside the same groups when view is cards", () => {
    render(<Harness onRun={() => {}} view="cards" />);
    expect(screen.getAllByTestId("loop-catalog-card-grid")).toHaveLength(1);
    expect(screen.getByTestId("loop-catalog-card-implement-tasks")).toBeInTheDocument();
    expect(screen.queryByTestId("loop-group-workspace")).not.toBeInTheDocument();
    expect(screen.queryByTestId("loop-catalog-row")).not.toBeInTheDocument();
  });

  it("Should launch a run from the card without navigating to the detail link", () => {
    const onRun = vi.fn();
    render(<Harness onRun={onRun} view="cards" />);
    const card = screen.getByTestId("loop-catalog-card-implement-tasks");
    const link = within(card).getByRole("link", { name: "Open implement-tasks" });
    const runButton = within(card).getByTestId("loop-catalog-run-implement-tasks");
    expect(link).not.toContainElement(runButton);
    expect(runButton).toHaveAccessibleDescription("implement-tasks");
    fireEvent.click(runButton);
    expect(onRun).toHaveBeenCalledTimes(1);
    expect(onRun.mock.calls[0][0].name).toBe("implement-tasks");
  });

  it("Should launch a run inline without navigating to the detail row", () => {
    const onRun = vi.fn();
    render(<Harness onRun={onRun} />);
    const deliveryRow = screen
      .getByText("implement-tasks")
      .closest("[data-testid='loop-catalog-row']");
    const runButton = within(deliveryRow as HTMLElement).getByTestId(
      "loop-catalog-run-implement-tasks"
    );
    const link = within(deliveryRow as HTMLElement).getByRole("link", {
      name: "Open implement-tasks",
    });
    expect(link).not.toContainElement(runButton);
    expect(runButton).toHaveAccessibleDescription("implement-tasks");
    fireEvent.click(runButton);
    expect(onRun).toHaveBeenCalledTimes(1);
    expect(onRun.mock.calls[0][0].name).toBe("implement-tasks");
  });

  it("Should expose a loading-aware control for the next server page", () => {
    const onLoadMore = vi.fn();
    const { rerender } = render(<Harness hasNextPage onLoadMore={onLoadMore} onRun={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Load more loops" }));
    expect(onLoadMore).toHaveBeenCalledOnce();

    rerender(<Harness hasNextPage isFetchingNextPage onLoadMore={onLoadMore} onRun={() => {}} />);
    expect(screen.getByTestId("loop-catalog-load-more")).toBeDisabled();
    expect(screen.getByTestId("loop-catalog-load-more")).toHaveAttribute("aria-busy", "true");
  });

  it("Should state category and last-run recency as plain facts in both views", () => {
    const { rerender } = render(<Harness onRun={() => {}} />);
    const row = screen.getAllByTestId("loop-catalog-row")[0];
    expect(within(row).getByText("Engineering")).toBeInTheDocument();
    expect(within(row).getByText(/Last run/)).toBeInTheDocument();
    expect(within(row).queryByText("9 inputs")).not.toBeInTheDocument();
    expect(within(row).queryByText("iteration cap 50")).not.toBeInTheDocument();
    expect(within(row).queryByText("looprun_running")).not.toBeInTheDocument();
    expect(row.querySelector('time[datetime="2026-07-05T12:00:00Z"]')).not.toBeNull();
    expect(within(row).queryByText("Built-in")).not.toBeInTheDocument();
    expect(within(row).queryByText("∞ cap")).not.toBeInTheDocument();

    rerender(<Harness onRun={() => {}} view="cards" />);
    const card = screen.getByTestId("loop-catalog-card-implement-tasks");
    expect(within(card).getByText("Engineering")).toBeInTheDocument();
    expect(within(card).getByText(/Last run/)).toBeInTheDocument();
    expect(within(card).queryByText("looprun_running")).not.toBeInTheDocument();
    expect(card.querySelector('time[datetime="2026-07-05T12:00:00Z"]')).not.toBeNull();
    expect(screen.queryByTestId("loop-catalog-card-stat-implement-tasks")).not.toBeInTheDocument();
  });

  it("Should keep the best score off the catalog instead of a success-toned pill", () => {
    const withBest: LoopCatalogEntry = {
      ...loopCatalogFixtures[0],
      last_run: { ...loopCatalogFixtures[0].last_run!, best_generation: 2, best_score: 0.92 },
    };
    render(<Harness entries={[withBest]} onRun={() => {}} />);
    const row = screen.getByTestId("loop-catalog-row");
    expect(within(row).queryByText(/0\.92/)).not.toBeInTheDocument();
    expect(screen.queryByTestId("loop-catalog-best")).not.toBeInTheDocument();
  });

  it("Should use server kind facets in the group header and still drop empty groups", () => {
    render(
      <Harness
        facets={{ categories: {}, kinds: { read_only: 80, workspace: 5 }, statuses: {} }}
        onRun={() => {}}
      />
    );
    expect(within(screen.getByTestId("loop-group-read-only")).getByText("80")).toBeInTheDocument();
    expect(screen.queryByTestId("loop-group-workspace")).not.toBeInTheDocument();
  });

  it("Should keep the roster empty inside the catalog when there are no loops", () => {
    render(<Harness entries={[]} onRun={() => {}} />);
    expect(screen.getByTestId("loop-catalog-empty")).toBeInTheDocument();
    expect(screen.getByText("No loops yet")).toBeInTheDocument();
    expect(screen.queryByTestId("loop-catalog-clear-filters")).not.toBeInTheDocument();
  });

  // All projects: one row per (project, name), each naming its project and opening bound to it;
  // a project whose definitions failed gets its own inline row while healthy rows still render.
  it("Should name each All projects row's project, bind its link, and isolate failed projects", () => {
    const onRetry = vi.fn();
    const projectOf = (id: string | undefined) =>
      id ? { kind: "project" as const, name: "beta" } : userIdentity;
    const userIdentity = { kind: "user" as const, name: "User" };
    render(
      <LoopCatalog
        aggregate={{
          projectOf,
          errors: [{ workspaceId: "ws_c", label: "gamma", message: "loop config invalid" }],
          truncated: true,
          onRetry,
        }}
        entries={[
          { ...reviewCatalogEntry, workspace_id: "" },
          { ...reviewCatalogEntry, workspace_id: "ws_b" },
        ]}
        hasActiveFilters={false}
        onClearFilters={() => {}}
        onRun={() => {}}
        view="rows"
      />
    );

    const rows = screen.getAllByTestId("loop-catalog-row");
    expect(rows).toHaveLength(2);
    expect(within(rows[0]!).getByTestId("loop-catalog-row-project")).toHaveTextContent("User");
    expect(within(rows[1]!).getByTestId("loop-catalog-row-project")).toHaveTextContent("beta");
    expect(within(rows[0]!).getByRole("link", { name: "Open review-and-fix" })).toHaveAttribute(
      "data-search",
      JSON.stringify({ workspace: "@user" })
    );
    expect(within(rows[1]!).getByRole("link", { name: "Open review-and-fix" })).toHaveAttribute(
      "data-search",
      JSON.stringify({ workspace: "ws_b" })
    );
    const failed = screen.getByTestId("loop-catalog-project-error");
    expect(failed).toHaveTextContent("Couldn't load gamma");
    fireEvent.click(within(failed).getByRole("button", { name: "Retry" }));
    expect(onRetry).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("loop-catalog-truncated")).toHaveTextContent(
      "Showing the first 2,000 definitions"
    );
  });
});

describe("LoopCatalogSkeleton", () => {
  // Invariant: before the first read the catalog area holds the loaded catalog's own shape (its
  // heading, static sentence and one group of rows or cards) in one named status region. It never
  // claims an empty catalog and offers nothing that could be used before there is a Loop to use.
  it.each([
    ["rows", '[data-slot="listing-row"]'],
    ["cards", '[data-slot="catalog-card"]'],
  ] as const)("Should hold the %s layout in one named status region", (view, placeholder) => {
    render(<LoopCatalogSkeleton view={view} workspaceLabel="launch-hq" />);

    const region = screen.getByRole("status");
    expect(region).toHaveAttribute("aria-busy", "true");
    expect(within(region).getByText("Loading Loops")).toBeInTheDocument();
    expect(within(region).getByRole("heading", { name: "Loops" })).toBeInTheDocument();
    expect(
      within(region).getByText("Repeatable jobs that keep working on a goal until it's done.")
    ).toBeInTheDocument();
    expect(region.querySelectorAll(placeholder).length).toBeGreaterThan(1);
    expect(screen.queryByTestId("loop-catalog-empty")).not.toBeInTheDocument();
    expect(screen.queryByTestId("loop-catalog-row")).not.toBeInTheDocument();
    expect(within(region).queryByRole("link")).not.toBeInTheDocument();
    expect(within(region).queryByRole("button")).not.toBeInTheDocument();
  });
});
