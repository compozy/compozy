import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { SessionPanelsMenu } from "../components/session-panels-menu";
// Suite: panel block registry and panel list (US-029, US-032, UT-044), graph and media blocks
// (US-023, US-034, UT-049)
// Invariant: every block goes through the one registry; an unknown block draws its fallback or a
// quiet placeholder; a block that throws on bad data shows its own error state while its siblings
// still draw; a panel that leaves the list (extension disabled) loses its toggle and closes. The
// graph table lists the same edges and counts as the canvas; media load only from the asset route.
// The host picks the roster and the feed position rail from the block hints only, never from the
// extension name (ADR-001 decision 5, ADR-006).
// The team presentation (`_uiux.md` S1-S3) shows only facts that the program sent: an absent outcome,
// sentence, link or item leaves no invented text, and an item offers only what can work now.
// Boundary IN: registry, block view and boundary, useSessionPanelsHost and SessionPanelHost with
// the panel adapter mocked at its I/O boundary, the graph canvas library mocked at its render
// boundary.
// Boundary OUT: transport and frames (panel session suite), the right-region store (its suite).

import { createAtom } from "@xstate/store";
import { UIProvider } from "@compozy/ui";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  act,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import type { StreamEventSource } from "@/lib/ticketed-event-source";
import { useSessionWindowPanels } from "@/systems/os/apps/session/hooks/use-session-window-panels";
import { DeskProfileContext } from "@/systems/os/contexts/desk-profile-context";
import { OsShellContext, type OsShellHandle } from "@/systems/os/contexts/os-shell-context";
import type { OsDesktopRuntimeStore } from "@/systems/os/lib/os-types";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import { createDeferred } from "@/test/event-recorder";

import {
  closePanelViewSession,
  extensionAssetUrl,
  invokeSessionPanelAction,
  listSessionPanels,
  openSessionPanel,
  PANEL_FRAME_EVENT,
  sendPanelViewEvent,
} from "../adapters/session-panels-api";
import { PanelBlockHostContext, type PanelBlockHost } from "../contexts/panel-block-context";
import { PanelDraftsContext } from "../contexts/panel-drafts-context";
import { SUPPORTED_PANEL_BLOCKS } from "../components/blocks/panel-block-registry";
import { PanelBlockList } from "../components/blocks/panel-block-view";
import { SessionPanelLinksContext } from "../components/session-panel-links";
import { SessionPanelHost } from "../components/session-panel-host";
import { NeedContent } from "../components/team/overview/need-content";
import { NeedsYou } from "../components/team/overview/needs-you";
import { OverviewResult } from "../components/team/overview/overview-result";
import type { PanelAttachmentSource } from "../hooks/use-panel-connection";
import { usePanelHostView } from "../hooks/use-panel-host-view";
import { useTeamParts } from "../hooks/use-team-parts";
import { SessionPanelApiError } from "../lib/panel-api-error";
import { formatTeamClock } from "../lib/team-run/format";
import type { NeedEntry } from "../lib/team-run/needs";
import { partKey } from "../lib/team-run/parts";
import { toTeamRun } from "../lib/team-run/to-team-run";
import type { TeamResult, TeamRun, TeamTabId } from "../lib/team-run/types";
import { unhealthyPanelReason, useSessionPanelsHost } from "../hooks/use-session-panels-host";
import {
  feedItems,
  FIXTURE_PANEL,
  FIXTURE_VIEW_SESSION,
  fullFrame,
  messagesFeed,
} from "../mocks/panel-fixtures";
import { FIXTURE_NAV } from "../mocks/team-run/host";
import { DELIVERED_RUN, NO_REPORT_RUN, PARTLY_RUN } from "../mocks/team-run/results";
import {
  sentRun,
  teamGroupOf,
  teamList,
  teamNeeds,
  teamTasks,
  teamTree,
} from "../mocks/team-run/tree";
import { createPanelActionStore } from "../stores/panel-action-store";
import { panelDraftsLogic } from "../stores/panel-drafts-store";
import { sessionRightRegion, sessionRightRegionStore } from "../stores/right-region-store";
import type { PanelGraphEdgeData, PanelGraphNodeData } from "../lib/panel-graph-layout";
import type {
  PanelAction,
  PanelActionResponse,
  PanelBlock,
  PanelRow,
  PanelTree,
  PanelViewFrame,
} from "../types";

vi.mock("../adapters/session-panels-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../adapters/session-panels-api")>()),
  listSessionPanels: vi.fn(),
  openSessionPanel: vi.fn(),
  invokeSessionPanelAction: vi.fn(),
  sendPanelViewEvent: vi.fn(async () => undefined),
  closePanelViewSession: vi.fn(async () => undefined),
}));

interface CapturedCanvas {
  nodes?: { id: string; data: PanelGraphNodeData }[];
  edges?: { id: string; source: string; target: string; data: PanelGraphEdgeData }[];
}

let capturedCanvas: CapturedCanvas = {};

vi.mock("@xyflow/react", async importOriginal => ({
  ...(await importOriginal<typeof import("@xyflow/react")>()),
  Background: () => null,
  ReactFlow: (props: CapturedCanvas & { children?: ReactNode }) => {
    capturedCanvas = props;
    return <div data-testid="graph-canvas">{props.children}</div>;
  },
}));

function blockHost(overrides: Partial<PanelBlockHost> = {}): PanelBlockHost {
  return {
    extensionName: "release-checks",
    actions: createPanelActionStore(),
    runAction: vi.fn(async () => true),
    renderBlocks: blocks => <PanelBlockList blocks={blocks} />,
    headerCondensed: false,
    ...overrides,
  };
}

function renderBlocks(blocks: PanelBlock[], overrides: Partial<PanelBlockHost> = {}) {
  return render(
    <UIProvider>
      <PanelBlockHostContext value={blockHost(overrides)}>
        <PanelBlockList blocks={blocks} />
      </PanelBlockHostContext>
    </UIProvider>
  );
}

describe("panel block registry [UT-044]", () => {
  beforeEach(() => {
    vi.spyOn(console, "error").mockImplementation(() => undefined);
  });
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("Should request adjacent ranges for a windowed block from any extension", () => {
    const sendEvent = vi.fn();
    renderBlocks(
      [
        {
          id: "screens",
          type: "media_strip",
          window: { first: 6, last: 10, total: 13, has_earlier: true },
        },
      ],
      { sendEvent }
    );

    fireEvent.click(screen.getByRole("button", { name: "Earlier" }));
    fireEvent.click(screen.getByRole("button", { name: "Later" }));

    expect(sendEvent).toHaveBeenNthCalledWith(1, "range", [
      { block: "screens", first: 1, last: 5 },
    ]);
    expect(sendEvent).toHaveBeenNthCalledWith(2, "range", [
      { block: "screens", first: 11, last: 13 },
    ]);
  });

  it("Should advertise only the block types it draws", () => {
    // The whole v1 catalog (`_dx.md` "Block catalog (v1)") plus the rich visualization kinds
    // (`_uiux.md` S5): nothing more, nothing less.
    expect([...SUPPORTED_PANEL_BLOCKS].sort()).toEqual(
      [
        "header",
        "tabs",
        "section",
        "banner",
        "split",
        "metric_grid",
        "progress",
        "list",
        "feed",
        "timeline",
        "graph",
        "media_strip",
        "compare",
        "text",
        "form",
        "action",
        "menu",
        "composer",
        "attention",
        "empty",
        "stage_track",
        "critical_path",
        "budget_meter",
        "dag",
        "activity_log",
        "lanes",
        "branch_graph",
        "conflict_matrix",
        "findings",
        "checks",
        "run_transit",
      ].sort()
    );
  });

  it("Should draw the fallback of an unknown block", () => {
    renderBlocks([
      {
        type: "sparkline_v9",
        fallback: { type: "text", text: "Throughput rose 12% today" },
      },
    ]);

    expect(screen.getByText("Throughput rose 12% today")).toBeInTheDocument();
    expect(screen.queryByTestId("panel-unsupported-block")).toBeNull();
  });

  it("Should draw the placeholder for an unknown block with no fallback", () => {
    renderBlocks([{ type: "sparkline_v9" }, { type: "text", text: "Still here" }]);

    const placeholder = screen.getByTestId("panel-unsupported-block");
    expect(placeholder).toHaveAttribute("data-block-type", "sparkline_v9");
    expect(placeholder).toHaveTextContent("release-checks");
    expect(screen.getByText("Still here")).toBeInTheDocument();
  });

  it("Should isolate a block that throws on bad data and keep its siblings", () => {
    const bad = { bad: true } as unknown as string;
    renderBlocks([
      { type: "text", text: "Before" },
      { type: "text", spans: [{ type: "text", text: bad }] },
      { type: "banner", tone: "attention", text: "After" },
    ]);

    expect(screen.getByTestId("panel-invalid-block")).toHaveAttribute("data-block-type", "text");
    expect(screen.getByText("Before")).toBeInTheDocument();
    expect(screen.getByText("After")).toBeInTheDocument();
  });
});

function graphNodes(count: number) {
  return Array.from({ length: count }, (_, index) => ({
    id: `n${index}`,
    title: `member-${index}`,
  }));
}

describe("panel section looks [UT-044]", () => {
  const noticeCard: PanelBlock = {
    type: "section",
    title: "Handled by conductor",
    hint: "The conductor resolves file overlaps on its own.",
    tone: "neutral",
    status: "running",
    label: "File overlap",
    subtitle: "Overlapping edits in export_routes.go",
    blocks: [
      { type: "text", text: "Two parts changed the same routes." },
      { type: "banner", status: "running", text: "Conductor combining Async export queue" },
      {
        type: "section",
        title: "Technical details",
        collapsed: true,
        blocks: [{ type: "text", text: "internal/billing/export_routes.go" }],
      },
      { type: "text", spans: [{ type: "tab", id: "integration", text: "View overlaps" }] },
    ],
  };

  it("Should draw a toned section as a notice card with its kind, title, body and navigation", () => {
    const open = vi.fn();
    const onTabLink = vi.fn(() => open);
    renderBlocks([noticeCard], { onTabLink });

    const card = screen.getByRole("region", { name: "Handled by conductor" });
    expect(card).toHaveAttribute("data-variant", "notice");
    expect(within(card).getByText("File overlap")).toBeVisible();
    expect(
      within(card).getByRole("heading", { name: "Overlapping edits in export_routes.go" })
    ).toBeVisible();
    expect(within(card).getByText("Two parts changed the same routes.")).toBeVisible();
    expect(within(card).getByText("Conductor combining Async export queue")).toBeVisible();
    expect(within(card).getByRole("button", { name: "About handled by conductor" })).toBeVisible();

    // Technical values stay folded inside the card until the reader asks for them.
    expect(within(card).queryByText("internal/billing/export_routes.go")).not.toBeInTheDocument();
    fireEvent.click(within(card).getByRole("button", { name: "Technical details" }));
    expect(within(card).getByText("internal/billing/export_routes.go")).toBeVisible();

    fireEvent.click(within(card).getByRole("button", { name: "View overlaps" }));
    expect(onTabLink).toHaveBeenCalledWith("integration", undefined);
    expect(open).toHaveBeenCalledTimes(1);
  });

  it("Should frame a collapsed root section with its hint and keep other sections flat", () => {
    renderBlocks([
      {
        type: "section",
        title: "Technical details",
        subtitle: "Branch · commit · plan folder",
        collapsed: true,
        blocks: [{ type: "text", text: "feat/billing-export" }],
      },
      {
        type: "section",
        title: "Members",
        blocks: [{ type: "text", text: "Reviewer" }],
      },
    ]);

    const toggle = screen.getByRole("button", { name: /Technical details/ });
    expect(toggle).toHaveTextContent("Branch · commit · plan folder");
    expect(toggle.closest("[data-slot='panel-section-block']")).toHaveAttribute(
      "data-variant",
      "framed"
    );
    expect(screen.queryByText("feat/billing-export")).not.toBeInTheDocument();
    fireEvent.click(toggle);
    expect(screen.getByText("feat/billing-export")).toBeVisible();

    const members = screen.getByRole("button", { name: "Members" });
    expect(members.closest("[data-slot='panel-section-block']")).not.toHaveAttribute(
      "data-variant"
    );
    expect(screen.getByText("Reviewer")).toBeVisible();
  });

  it("Should put the state word and the progress fact on one meta row under the title", () => {
    renderBlocks([
      {
        type: "header",
        title: "Billing export",
        subtitle: "4 of 9 parts done · 1 needs you",
        state: { word: "Waiting on you", tone: "attention" },
      },
    ]);

    const word = screen.getByText("Waiting on you", { exact: true });
    const fact = screen.getByText("4 of 9 parts done · 1 needs you");
    expect(screen.getByText("Billing export")).toBeVisible();
    expect(word.parentElement).toBe(fact.parentElement);
  });

  it("Should keep a short finished fact inline and move a long summary below the meta row", () => {
    const summary =
      "All 4 members finished. The release notes, the migration guide and the changelog are ready.";
    renderBlocks([
      {
        type: "header",
        title: "Billing export",
        subtitle: "All 9 parts shipped",
        state: { word: "Shipped", tone: "success" },
      },
      {
        type: "header",
        title: "Release prep",
        subtitle: summary,
        state: { word: "Done", tone: "success" },
      },
    ]);

    const shipped = screen.getByText("Shipped", { exact: true });
    expect(shipped.parentElement).toBe(screen.getByText("All 9 parts shipped").parentElement);
    const done = screen.getByText("Done", { exact: true });
    expect(screen.getByText(summary).tagName).toBe("P");
    expect(screen.getByText(summary)).not.toHaveAttribute("tabindex");
    expect(done.parentElement).not.toContainElement(screen.getByText(summary));
  });
});

describe("graph block [UT-049]", () => {
  beforeEach(() => {
    capturedCanvas = {};
  });

  it("Should share the activity view switch and keep the focused sheet across Graph and Table", async () => {
    const sendEvent = vi.fn();
    const openMessages = vi.fn();
    renderBlocks(
      [
        {
          type: "tabs",
          label: "Activity view",
          tabs: [
            { id: "lanes", title: "Lanes", blocks: [{ type: "timeline", replay: true }] },
            {
              id: "graph",
              title: "Graph",
              blocks: [
                {
                  type: "graph",
                  id: "activity-graph",
                  table_label: "Who mentioned whom",
                  nodes: [
                    { id: "lead", title: "lead" },
                    { id: "api", title: "api" },
                  ],
                  edges: [{ from: "api", to: "lead", weight: 1 }],
                  blocks: [
                    {
                      type: "feed",
                      id: "activity-messages",
                      title: "Messages where api mentioned lead",
                      window: { first: 1, last: 1, total: 1, has_earlier: false },
                      spans: [
                        { type: "mention", name: "api" },
                        { type: "mention", name: "lead" },
                        { type: "tab", id: "messages", text: "Messages" },
                      ],
                      items: [{ number: 1, author: "api", text: "Ready for review." }],
                    },
                  ],
                },
              ],
            },
          ],
        },
      ],
      { sendEvent, onTabLink: id => (id === "messages" ? openMessages : undefined) }
    );

    const views = within(screen.getByRole("group", { name: "Activity view" }));
    expect(views.getAllByRole("button").map(button => button.textContent)).toEqual([
      "Lanes",
      "Graph",
      "Table",
    ]);
    fireEvent.click(views.getByRole("button", { name: "Graph" }));
    const sheet = await screen.findByRole("region", { name: "Messages where api mentioned lead" });
    expect(within(sheet).getByText("Ready for review.")).toBeInTheDocument();
    fireEvent.click(views.getByRole("button", { name: "Table" }));
    expect(screen.getByRole("table", { name: "Who mentioned whom" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Messages where api mentioned lead" })).toBe(sheet);
    fireEvent.click(within(sheet).getByRole("button", { name: "Messages" }));
    expect(openMessages).toHaveBeenCalledOnce();
    fireEvent.click(within(sheet).getByRole("button", { name: "Close message list" }));
    expect(sendEvent).toHaveBeenLastCalledWith("focus", [{ block: "activity-graph" }]);
  });

  it("Should list every canvas edge in the table with the same counts", async () => {
    const sendEvent = vi.fn();
    renderBlocks(
      [
        {
          type: "graph",
          id: "mentions",
          table_label: "Who mentioned whom",
          nodes: [
            { id: "lead", title: "lead" },
            { id: "api", title: "api" },
            { id: "ui", title: "ui" },
          ],
          edges: [
            { from: "lead", to: "api", weight: 3 },
            { from: "api", to: "ui", weight: 1 },
            { from: "lead", to: "api", weight: 2 },
            { from: "ui", to: "ghost", weight: 9 },
          ],
        },
      ],
      { sendEvent }
    );

    await screen.findByTestId("graph-canvas");
    const canvasCounts = (capturedCanvas.edges ?? []).map(edge => [
      edge.source,
      edge.target,
      edge.data.link.weight,
    ]);
    expect(canvasCounts).toEqual([
      ["api", "ui", 1],
      ["lead", "api", 5],
    ]);

    fireEvent.click(screen.getByRole("button", { name: "Table" }));
    const table = screen.getByRole("table", { name: "Who mentioned whom" });
    const rows = Array.from(table.querySelectorAll("tbody tr")).map(row =>
      Array.from(row.querySelectorAll("td")).map(cell => cell.textContent)
    );
    expect(rows).toEqual([
      ["api", "ui", "1"],
      ["lead", "api", "5"],
    ]);

    fireEvent.click(screen.getByRole("button", { name: "lead" }));
    expect(sendEvent).toHaveBeenLastCalledWith("focus", [
      { block: "mentions", edge: { from: "lead", to: "api" } },
    ]);
  });

  it("Should use the compact layout over 16 nodes", async () => {
    const nodes = graphNodes(17);
    const edges = nodes.slice(1).map(node => ({ from: "n0", to: node.id, weight: 1 }));
    renderBlocks([{ type: "graph", nodes, edges }]);

    await screen.findByTestId("graph-canvas");
    expect(document.querySelector("[data-slot=panel-graph-block]")).toHaveAttribute(
      "data-density",
      "compact"
    );
    expect(capturedCanvas.nodes?.every(node => node.data.density === "compact")).toBe(true);
  });

  it("Should keep the regular layout at 16 nodes", async () => {
    const nodes = graphNodes(16);
    const edges = nodes.slice(1).map(node => ({ from: "n0", to: node.id, weight: 1 }));
    renderBlocks([{ type: "graph", nodes, edges }]);

    await screen.findByTestId("graph-canvas");
    expect(capturedCanvas.nodes?.every(node => node.data.density === "regular")).toBe(true);
  });
});

describe("media blocks (US-034)", () => {
  it("Should compare only a multi-image series and use originals in the viewer [UT-055]", () => {
    const sendEvent = vi.fn();
    renderBlocks(
      [
        {
          type: "media_strip",
          id: "captures",
          series: [
            {
              id: "billing",
              title: "Billing",
              items: [
                { asset: "before-thumb.png", caption: "Before", ref: "1" },
                { asset: "after-thumb.png", caption: "After", ref: "2" },
              ],
              originals: ["before.png", "after.png"],
            },
            {
              id: "receipts",
              title: "Receipts",
              items: [{ asset: "receipts-thumb.png", caption: "Receipts" }],
              originals: ["receipts.png"],
            },
          ],
        },
      ],
      { assetUrl: asset => (asset ? `/assets/${asset}` : null), sendEvent }
    );

    const billing = screen.getByRole("region", { name: "Billing, 2 images" });
    expect(screen.getAllByRole("button", { name: /^Compare$/ })).toHaveLength(1);
    expect(within(billing).getByRole("img", { name: "After" })).toHaveAttribute(
      "src",
      "/assets/after-thumb.png"
    );
    fireEvent.click(within(billing).getByRole("button", { name: /^Compare$/ }));
    // An edge-aligned Base UI thumb stays `visibility: hidden` until it measures its control, and
    // jsdom has no layout, so the query includes hidden elements. Testing Library gives a hidden
    // element an empty accessible name, so the label is read from its attribute.
    expect(within(billing).getByRole("slider", { hidden: true })).toHaveAttribute(
      "aria-label",
      "Compare Billing"
    );
    expect(
      within(billing)
        .getAllByRole("img", { name: "Before" })
        .some(image => image.getAttribute("src") === "/assets/before.png")
    ).toBe(true);
    fireEvent.click(
      within(billing).getByRole("button", { name: "Swap before and after captures" })
    );
    expect(within(billing).getByRole("button", { name: "Before capture" })).toHaveTextContent(
      "After"
    );
    fireEvent.click(within(billing).getByRole("button", { name: "Full size" }));
    const viewer = screen.getByRole("dialog");
    expect(within(viewer).getByRole("img", { name: "After" })).toHaveAttribute(
      "src",
      "/assets/after.png"
    );
    fireEvent.click(within(viewer).getByRole("button", { name: "Previous" }));
    expect(within(viewer).getByRole("img", { name: "Before" })).toHaveAttribute(
      "src",
      "/assets/before.png"
    );
    fireEvent.click(within(viewer).getByRole("button", { name: "Go to #1" }));
    expect(sendEvent).toHaveBeenLastCalledWith("focus", [{ block: "captures", ref: "1" }]);
  });

  it("Should load images only through the asset route of the panel's extension", () => {
    const scope = { workspaceId: "ws-alpha", sessionId: "sess-media" };
    renderBlocks(
      [
        {
          type: "media_strip",
          series: [
            {
              id: "billing",
              title: "Billing page",
              items: [
                { asset: "https://cdn.example.com/shot.png", caption: "Remote shot" },
                { asset: "cap-2.png", caption: "Local shot" },
              ],
            },
          ],
        },
      ],
      { assetUrl: (asset, attempt) => extensionAssetUrl(scope, "release-checks", asset, attempt) }
    );

    const sources = Array.from(document.querySelectorAll("img")).map(img =>
      img.getAttribute("src")
    );
    expect(sources).toContain(
      "/api/workspaces/ws-alpha/extensions/release-checks/assets/cap-2.png"
    );
    expect(sources.some(src => src?.includes("cdn.example.com"))).toBe(false);
  });
});

function HostProbe({ sessionId = "sess-disable" }: { sessionId?: string }) {
  const host = useSessionPanelsHost({
    workspaceId: "ws-alpha",
    sessionId,
    enabled: true,
    attachment: { current: { token: "token", workspace: "ws-alpha" } },
  });
  return (
    <div>
      {host.panelsControl}
      <span data-testid="open-panel">{host.extensionPanel?.title ?? "none"}</span>
    </div>
  );
}

function WindowPanelsProbe({
  showPanel = false,
  computerId = LOCAL_COMPUTER_ID,
}: {
  showPanel?: boolean;
  computerId?: string;
}) {
  const host = useSessionWindowPanels({
    session: {
      ...primarySessionFixture,
      id: "sess-work",
      profile_id: "work-profile",
      profile_name: "work",
    },
    workspaceId: "ws-alpha",
    computerId,
  });
  return (
    <>
      <span data-testid="panel-count">{host.panels.length}</span>
      {showPanel ? host.extensionPanel?.content : null}
    </>
  );
}

describe("panel list [UT-044]", () => {
  it("Should scope a session window's panels and assets to the session's profile", async () => {
    const list = vi.mocked(listSessionPanels);
    list.mockResolvedValueOnce({ panels: [FIXTURE_PANEL] });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <UIProvider>
        <QueryClientProvider client={client}>
          <WindowPanelsProbe />
        </QueryClientProvider>
      </UIProvider>
    );

    // The probe draws "0" before the panel list query resolves; wait for the listed panel.
    await waitFor(() => expect(screen.getByTestId("panel-count")).toHaveTextContent("1"));
    const scope = list.mock.calls.at(-1)?.[0];
    expect(scope).toEqual({ workspaceId: "ws-alpha", sessionId: "sess-work", profile: "work" });
    expect(extensionAssetUrl(scope!, "release-checks", "cap-2.png")).toBe(
      "/api/workspaces/ws-alpha/extensions/release-checks/assets/cap-2.png?profile=work"
    );
  });

  it("Should list a remote computer's panels and assets through its bridge", async () => {
    const list = vi.mocked(listSessionPanels);
    const open = vi.mocked(openSessionPanel);
    list.mockResolvedValueOnce({ panels: [FIXTURE_PANEL] });
    open.mockClear();
    open.mockImplementationOnce(() => new Promise(() => undefined));
    sessionRightRegionStore.trigger.opened({
      sessionId: "sess-work",
      kind: "extension",
      panel: FIXTURE_PANEL.id,
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    // No desktop shell: the remote daemon binds the panel to this device, not a client attachment.
    render(
      <UIProvider>
        <QueryClientProvider client={client}>
          <DeskProfileContext.Provider value="destination-profile">
            <WindowPanelsProbe computerId="mac-studio" showPanel />
          </DeskProfileContext.Provider>
        </QueryClientProvider>
      </UIProvider>
    );

    await waitFor(() => expect(screen.getByTestId("panel-count")).toHaveTextContent("1"));
    const scope = list.mock.calls.at(-1)?.[0];
    expect(scope).toEqual({
      workspaceId: "ws-alpha",
      sessionId: "sess-work",
      profile: "work",
      computerId: "mac-studio",
    });
    expect(extensionAssetUrl(scope!, "release-checks", "cap-2.png")).toBe(
      "/c/mac-studio/api/workspaces/ws-alpha/extensions/release-checks/assets/cap-2.png?profile=work"
    );
    await waitFor(() =>
      expect(open).toHaveBeenCalledWith(
        expect.objectContaining({ computerId: "mac-studio", sessionId: "sess-work" }),
        FIXTURE_PANEL.id,
        // Pages of one controller share its device, so the host ID also names this page.
        expect.objectContaining({
          attachment_token: "",
          host_id: expect.stringMatching(/^web-.+:/),
        }),
        "",
        expect.any(AbortSignal)
      )
    );
    expect(screen.queryByText("Switch to the work profile to open this panel.")).toBeNull();
  });

  it("Should send a remote panel's events and close through the computer bridge", async () => {
    const send = vi.mocked(sendPanelViewEvent);
    const close = vi.mocked(closePanelViewSession);
    send.mockClear();
    close.mockClear();
    mockPanelOpen(blockEventFrame("r1"));
    const { result, unmount } = renderHook(() =>
      usePanelHostView({
        scope: { workspaceId: "ws-1", sessionId: "sess-1", computerId: "mac-studio" },
        descriptor: { ...FIXTURE_PANEL, extension: "swarm" },
        attachment: { current: null },
        eventSourceFactory: quietEventSource,
        blocks: SUPPORTED_PANEL_BLOCKS,
        renderBlocks: () => null,
        onSelectTab: vi.fn(),
      })
    );
    await waitFor(() => expect(result.current.connection.viewSession).toBe(FIXTURE_VIEW_SESSION));
    act(() => result.current.connection.sendEvent("search", [{ block: "log", query: "api" }]));
    await waitFor(() =>
      expect(send).toHaveBeenCalledWith(
        FIXTURE_VIEW_SESSION,
        "",
        expect.objectContaining({ handler: "search" }),
        undefined,
        "mac-studio"
      )
    );
    unmount();
    await waitFor(() =>
      expect(close).toHaveBeenCalledWith(
        FIXTURE_VIEW_SESSION,
        "",
        expect.any(AbortSignal),
        "mac-studio"
      )
    );
  });

  it("Should ask for the owner profile and recover only with its desktop attachment", async () => {
    const list = vi.mocked(listSessionPanels);
    const open = vi.mocked(openSessionPanel);
    list.mockResolvedValueOnce({ panels: [FIXTURE_PANEL] });
    open.mockClear();
    const recover = vi.fn();
    const projection = createAtom({
      client: { workspaceId: "global" },
      clientAttachmentToken: "foreign-proof",
    } as OsDesktopRuntimeStore);
    const shell = { projection, recoverClient: recover } as unknown as OsShellHandle;
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const frame = (profile: string) => (
      <UIProvider>
        <QueryClientProvider client={client}>
          <DeskProfileContext.Provider value={profile}>
            <OsShellContext.Provider value={shell}>
              <WindowPanelsProbe showPanel />
            </OsShellContext.Provider>
          </DeskProfileContext.Provider>
        </QueryClientProvider>
      </UIProvider>
    );
    sessionRightRegionStore.trigger.opened({
      sessionId: "sess-work",
      kind: "extension",
      panel: FIXTURE_PANEL.id,
    });
    const host = render(frame("destination-profile"));
    expect(await screen.findByText("Switch to the work profile to open this panel.")).toBeVisible();
    expect(open).not.toHaveBeenCalled();
    expect(recover).not.toHaveBeenCalled();

    open.mockRejectedValueOnce(
      new SessionPanelApiError("Expired", 401, "attachment_token_invalid")
    );
    projection.set(value => ({ ...value, clientAttachmentToken: "owner-proof" }));
    host.rerender(frame("work"));
    await waitFor(() => expect(recover).toHaveBeenCalledExactlyOnceWith("owner-proof"));
    expect(open).toHaveBeenCalledWith(
      { workspaceId: "ws-alpha", sessionId: "sess-work", profile: "work" },
      FIXTURE_PANEL.id,
      expect.objectContaining({ attachment_token: "owner-proof" }),
      "global",
      expect.any(AbortSignal)
    );
  });

  it("Should translate the open menu and keep the extension title and panel ID", async () => {
    const user = userEvent.setup();
    const onToggle = vi.fn();
    const previous = getLocalePreference();
    try {
      act(() => {
        setLocalePreference("en");
      });
      render(
        <UIProvider>
          <SessionPanelsMenu
            items={[
              { id: "ext.team", title: "Team tools", icon: "check", count: 0, attention: true },
            ]}
            openId="ext.team"
            onToggle={onToggle}
          />
        </UIProvider>
      );
      await user.click(screen.getByRole("button", { name: "Extension panels" }));
      const item = await screen.findByRole("menuitemcheckbox", { name: /Team tools, needs you/ });
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(
        await screen.findByRole("menuitemcheckbox", { name: /Team tools, precisa de você/ })
      ).toBe(item);
      expect(item).toHaveAttribute("aria-checked", "true");
      await user.click(item);
      expect(onToggle).toHaveBeenCalledWith("ext.team");
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should still close a selected panel after its extension goes offline", async () => {
    const user = userEvent.setup();
    const onToggle = vi.fn();
    render(
      <UIProvider>
        <SessionPanelsMenu
          items={[
            {
              id: "checks",
              title: "Checks",
              icon: "check",
              unhealthyReason: unhealthyPanelReason(),
              count: 0,
              attention: false,
            },
          ]}
          openId="checks"
          onToggle={onToggle}
        />
      </UIProvider>
    );
    await user.click(screen.getByRole("button", { name: "Extension panels" }));
    const checks = await screen.findByRole("menuitemcheckbox", { name: /Checks, unavailable/ });
    expect(checks).toHaveAttribute("aria-checked", "true");
    await user.click(checks);
    expect(onToggle).toHaveBeenCalledWith("checks");
  });

  it("Should open, switch and close panels from one Extension panels menu", async () => {
    const user = userEvent.setup();
    const swarm = {
      ...FIXTURE_PANEL,
      id: "ext.swarm.board",
      title: "Swarm",
      extension: "swarm",
      icon: "users",
      badge: { count: 2, tone: "attention" },
    };
    const offline = { ...FIXTURE_PANEL, id: "ext.spec.board", title: "Spec", healthy: false };
    vi.mocked(listSessionPanels).mockResolvedValueOnce({ panels: [FIXTURE_PANEL, swarm, offline] });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <UIProvider>
        <QueryClientProvider client={client}>
          <HostProbe sessionId="sess-menu" />
        </QueryClientProvider>
      </UIProvider>
    );

    const trigger = await screen.findByRole("button", { name: "Extension panels" });
    expect(screen.queryByTestId(`session-panel-toggle-${FIXTURE_PANEL.id}`)).toBeNull();
    expect(trigger).toHaveAttribute("data-attention", "true");
    expect(trigger).toHaveAttribute("aria-pressed", "false");

    await user.click(trigger);
    const unavailable = await screen.findByRole("menuitemcheckbox", {
      name: `Spec, unavailable: ${unhealthyPanelReason()}`,
    });
    expect(unavailable).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByRole("menuitemcheckbox", { name: "Swarm, 2, needs you" })).toHaveAttribute(
      "aria-checked",
      "false"
    );
    await user.click(screen.getByRole("menuitemcheckbox", { name: "Release checks" }));
    expect(screen.getByTestId("open-panel")).toHaveTextContent("Release checks");
    expect(trigger).toHaveAttribute("aria-pressed", "true");

    await user.click(trigger);
    expect(await screen.findByRole("menuitemcheckbox", { name: "Release checks" })).toHaveAttribute(
      "aria-checked",
      "true"
    );
    await user.click(screen.getByRole("menuitemcheckbox", { name: "Swarm, 2, needs you" }));
    expect(screen.getByTestId("open-panel")).toHaveTextContent("Swarm");

    await user.click(trigger);
    await user.click(await screen.findByRole("menuitemcheckbox", { name: "Swarm, 2, needs you" }));
    expect(screen.getByTestId("open-panel")).toHaveTextContent("none");
    expect(trigger).toHaveAttribute("aria-pressed", "false");
  });

  it("Should close a saved Spec Cycle panel when the upgraded catalog no longer lists it", async () => {
    vi.mocked(listSessionPanels).mockResolvedValueOnce({ panels: [] });
    sessionRightRegionStore.trigger.opened({
      sessionId: "sess-disable",
      kind: "extension",
      panel: "ext.spec-cycle.spec-cycle",
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <UIProvider>
        <QueryClientProvider client={client}>
          <HostProbe />
        </QueryClientProvider>
      </UIProvider>
    );
    await waitFor(() => expect(sessionRightRegion("sess-disable")).toMatchObject({ kind: "none" }));
    expect(screen.getByTestId("open-panel")).toHaveTextContent("none");
  });

  it("Should remove the menu and close the panel when its extension is disabled", async () => {
    const list = vi.mocked(listSessionPanels);
    list.mockResolvedValueOnce({ panels: [FIXTURE_PANEL] });
    sessionRightRegionStore.trigger.opened({
      sessionId: "sess-disable",
      kind: "extension",
      panel: FIXTURE_PANEL.id,
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <UIProvider>
        <QueryClientProvider client={client}>
          <HostProbe />
        </QueryClientProvider>
      </UIProvider>
    );

    expect(await screen.findByTestId("session-panels-menu")).toBeInTheDocument();
    expect(screen.getByTestId("open-panel")).toHaveTextContent("Release checks");

    list.mockResolvedValueOnce({ panels: [] });
    await act(() => client.refetchQueries());

    await waitFor(() => expect(screen.queryByTestId("session-panels-menu")).toBeNull());
    expect(screen.getByTestId("open-panel")).toHaveTextContent("none");
    expect(sessionRightRegion("sess-disable")).toMatchObject({ kind: "none" });
  });
});

/** A program tree with a list tab and a feed tab; `hinted` sets the roster and rail hints. */
function hintedTree(hinted: boolean): PanelTree {
  const roster: PanelBlock = {
    type: "list",
    id: "crew",
    ...(hinted ? { roster: true } : {}),
    groups: [
      {
        title: "Working",
        count: 2,
        rows: [
          { id: "alpha", title: "alpha" },
          { id: "beta", title: "beta" },
        ],
      },
    ],
  };
  return {
    protocol_version: 1,
    tabs: [
      { id: "people", title: "People", blocks: [roster] },
      {
        id: "log",
        title: "Log",
        blocks: [messagesFeed(feedItems(1, 6), { id: "log", ...(hinted ? { rail: true } : {}) })],
      },
    ],
  };
}

function quietEventSource(): StreamEventSource {
  return {
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    close: () => undefined,
    onmessage: null,
    onerror: null,
    onopen: null,
  };
}

/** A stream that gives the frames of the test to the host. */
function frameSource() {
  let deliver: EventListenerOrEventListenerObject | undefined;
  const source: StreamEventSource = {
    ...quietEventSource(),
    addEventListener: (type, listener) => {
      if (type === PANEL_FRAME_EVENT) deliver = listener;
    },
  };
  return {
    open: () => source,
    send: (frame: PanelViewFrame) =>
      act(() => {
        if (typeof deliver !== "function") throw new Error("the host does not read the stream");
        deliver(new MessageEvent(PANEL_FRAME_EVENT, { data: JSON.stringify(frame) }));
      }),
  };
}

function mockPanelOpen(frame: PanelViewFrame, lastEventSeq = 0) {
  vi.mocked(openSessionPanel).mockResolvedValue({
    view_session: FIXTURE_VIEW_SESSION,
    stream_token: "stream",
    last_event_seq: lastEventSeq,
    revision: frame.revision,
    capabilities: { protocol_version: 1, blocks: [], capabilities: [] },
    first_frame: frame,
  });
}

function renderHost(
  tree: PanelTree,
  activeTab: string,
  attachment: PanelAttachmentSource = { current: { token: "attach", workspace: "global" } },
  lastEventSeq = 0,
  descriptor = FIXTURE_PANEL,
  handlers = ["tab.select"],
  eventSourceFactory: () => StreamEventSource = quietEventSource
) {
  mockPanelOpen({ ...fullFrame("r1", tree), handlers }, lastEventSeq);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const links = { onOpenSession: vi.fn() };
  const element = (proof: PanelAttachmentSource, tab = activeTab) => (
    <UIProvider>
      <QueryClientProvider client={client}>
        <SessionPanelLinksContext value={links}>
          <SessionPanelHost
            activeTab={tab}
            attachment={proof}
            descriptor={descriptor}
            eventSourceFactory={eventSourceFactory}
            onClose={() => undefined}
            onSelectTab={() => undefined}
            scope={{ workspaceId: "ws-1", sessionId: "sess-1" }}
          />
        </SessionPanelLinksContext>
      </QueryClientProvider>
    </UIProvider>
  );
  const host = render(element(attachment));
  return {
    ...host,
    links,
    replaceAttachment: (proof: PanelAttachmentSource) => host.rerender(element(proof)),
    showTab: (tab: string) => host.rerender(element(attachment, tab)),
  };
}

function blockEventFrame(revision: string, id?: string) {
  return {
    ...fullFrame(revision, {
      ...hintedTree(false),
      header: { type: "header", title: "Release", id },
    }),
    handlers: ["tab.select", "search", "filter", "range", "focus", "replay"],
  };
}

async function openEventHost(
  panelId: string,
  headerId?: string,
  frame: PanelViewFrame = blockEventFrame("r1", headerId),
  onSelectTab: (tab: string) => void = vi.fn()
) {
  vi.mocked(sendPanelViewEvent).mockClear();
  mockPanelOpen(frame);
  const { result } = renderHook(() =>
    usePanelHostView({
      scope: { workspaceId: "ws-1", sessionId: "sess-1" },
      descriptor: { ...FIXTURE_PANEL, id: panelId, extension: "swarm" },
      attachment: { current: { token: "attach", workspace: "global" } },
      eventSourceFactory: quietEventSource,
      blocks: SUPPORTED_PANEL_BLOCKS,
      renderBlocks: () => null,
      onSelectTab,
    })
  );
  await waitFor(() => expect(result.current.connection.viewSession).toBe(FIXTURE_VIEW_SESSION));
  return result;
}

/** The daemon refuses the next events before the program gets them. */
function refuseEvents(count: number) {
  for (let refused = 0; refused < count; refused += 1) {
    vi.mocked(sendPanelViewEvent).mockRejectedValueOnce(
      new SessionPanelApiError("The revision is old.", 409, "invalid_request")
    );
  }
}

describe("panel block event ownership", () => {
  it("Should keep delayed events and retries bound to their original Swarm across a same-view switch", async () => {
    const view = await openEventHost("ext.swarm.swarm", "sw-a");
    const original = view.current.host;
    act(() => original.onTabLink?.("log", "4")?.());
    expect(view.current.host.feedCitation).toEqual({ block: "log", number: 4 });
    act(() => {
      view.current.connection.store.trigger.frameReceived({ frame: blockEventFrame("r2", "sw-b") });
    });
    expect(view.current.host.feedCitation).toBeUndefined();

    const search = { block: "log", query: "release" };
    original.sendEvent?.("search", [search]);
    original.sendEvent?.("filter", [{ block: "log", filters: ["api"] }]);
    original.sendEvent?.("focus", [{ block: "log", read_through: 6, newest: true }]);
    original.sendEvent?.("focus", [{ block: "graph", node: "api" }]);
    original.sendEvent?.("focus", [{ block: "captures", ref: "asset" }]);
    original.sendEvent?.("replay", [{ block: "activity", at: 42, live: false }]);
    const current = view.current.host;
    await current.trySendEvent?.("focus", [{ block: "members", member: "", swarm_id: "sw-a" }]);
    await current.trySendEvent?.("search", [search]);
    current.sendEvent?.("filter", ["history", "sw-a"]);

    const events = vi.mocked(sendPanelViewEvent).mock.calls.map(([, , event]) => event);
    expect(events[1]?.revision).toBe("r2");
    expect(events.map(event => [event.handler, ...(event.args ?? [])])).toEqual([
      ["range", { block: "log", first: 4, last: 53, citation: true, swarm_id: "sw-a" }],
      ["search", { block: "log", query: "release", swarm_id: "sw-a" }],
      ["filter", { block: "log", filters: ["api"], swarm_id: "sw-a" }],
      ["focus", { block: "log", read_through: 6, newest: true, swarm_id: "sw-a" }],
      ["focus", { block: "graph", node: "api", swarm_id: "sw-a" }],
      ["focus", { block: "captures", ref: "asset", swarm_id: "sw-a" }],
      ["replay", { block: "activity", at: 42, live: false, swarm_id: "sw-a" }],
      ["focus", { block: "members", member: "", swarm_id: "sw-a" }],
      ["search", { block: "log", query: "release", swarm_id: "sw-b" }],
      ["filter", "history", "sw-a"],
    ]);
  });

  it.each([
    { panelId: "ext.swarm.other", headerId: "sw-a" },
    { panelId: "ext.swarm.swarm", headerId: undefined },
  ])(
    "Should preserve unscoped events for $panelId with header ID $headerId",
    async ({ panelId, headerId }) => {
      const view = await openEventHost(panelId, headerId);
      view.current.host.sendEvent?.("focus", [{ block: "graph", node: "api" }]);
      act(() => view.current.host.onTabLink?.("log", "4")?.());
      expect(vi.mocked(sendPanelViewEvent).mock.calls.map(([, , event]) => event.args)).toEqual([
        [{ block: "graph", node: "api" }],
        [{ block: "log", first: 4, last: 53, citation: true }],
      ]);
    }
  );
});

describe("panel tab selection", () => {
  const ATTACHMENT = { current: { token: "attach", workspace: "global" } };

  afterEach(() => {
    vi.useRealTimers();
  });

  it("Should open a message of a deferred tab with one event", async () => {
    const tree = teamTree({ deferred: ["activity", "messages", "members"] });
    const view = await openEventHost("ext.swarm.swarm", "sw_1", fullFrame("r1", tree));

    act(() => view.current.host.onTabLink?.("messages", "12")?.());

    expect(
      vi.mocked(sendPanelViewEvent).mock.calls.map(([, , { handler, args }]) => [handler, args])
    ).toEqual([["tab.select", ["messages", { ref: "12", swarm_id: "sw_1" }]]]);
  });

  it("Should send a selection again when a new frame came first, and only the last one", async () => {
    const view = await openEventHost("ext.swarm.swarm", "sw-a");
    const send = vi.mocked(sendPanelViewEvent);
    const refusal = new SessionPanelApiError("The revision is old.", 400, "invalid_request");
    const selections = () =>
      send.mock.calls.map(([, , { args, revision }]) => [args?.[0], revision]);
    vi.useFakeTimers();

    send.mockRejectedValueOnce(refusal);
    act(() => view.current.selectTab("log"));
    act(() => {
      view.current.connection.store.trigger.frameReceived({ frame: blockEventFrame("r2", "sw-a") });
    });
    await act(() => vi.advanceTimersByTimeAsync(2_000));
    expect(selections()).toEqual([
      ["log", "r1"],
      ["log", "r2"],
    ]);

    send.mockRejectedValueOnce(refusal);
    act(() => view.current.selectTab("log"));
    act(() => view.current.selectTab("people"));
    await act(() => vi.advanceTimersByTimeAsync(2_000));
    expect(selections().slice(2)).toEqual([
      ["log", "r2"],
      ["people", "r2"],
    ]);
  });

  it("Should ask again for the selected tab after each attempt is refused, until another selection", async () => {
    const view = await openEventHost("ext.swarm.swarm", "sw-a");
    const send = vi.mocked(sendPanelViewEvent);
    const selections = () => send.mock.calls.map(([, , { args }]) => args?.[0]);
    vi.useFakeTimers();

    refuseEvents(3);
    act(() => view.current.selectTab("log"));
    await act(() => vi.advanceTimersByTimeAsync(2_000));
    expect(selections()).toEqual(["log", "log", "log", "log"]);

    refuseEvents(3);
    act(() => view.current.selectTab("log"));
    await act(() => vi.advanceTimersByTimeAsync(460));
    act(() => view.current.selectTab("people"));
    await act(() => vi.advanceTimersByTimeAsync(5_000));
    expect(selections().slice(4)).toEqual(["log", "log", "log", "people"]);
  });

  it("Should not go back to a message when the operator selected another tab before its answer", async () => {
    const onSelectTab = vi.fn();
    const tree = teamTree({ deferred: ["activity", "messages", "members"] });
    const view = await openEventHost("ext.swarm.swarm", "sw_1", fullFrame("r1", tree), onSelectTab);
    const focused = (revision: string, ref: number) =>
      act(() => {
        view.current.connection.store.trigger.frameReceived({
          frame: fullFrame(revision, { ...tree, focus: { tab: "messages", ref } }),
        });
      });

    act(() => view.current.selectTab("messages", 41));
    act(() => view.current.selectTab("members"));
    focused("r2", 41);
    expect(onSelectTab.mock.calls).toEqual([["messages"], ["members"]]);

    // No selection asked for this item, so the program moves the operator.
    focused("r3", 50);
    expect(onSelectTab).toHaveBeenLastCalledWith("messages");
  });

  it("Should follow the program to a message after the daemon refused the selection of it", async () => {
    const onSelectTab = vi.fn();
    const tree = teamTree({ deferred: ["activity", "messages", "members"] });
    const view = await openEventHost("ext.swarm.swarm", "sw_1", fullFrame("r1", tree), onSelectTab);
    vi.useFakeTimers();

    refuseEvents(3);
    act(() => view.current.selectTab("messages", 41));
    // The third refusal comes after 450 ms, and the next try after 500 ms more.
    await act(() => vi.advanceTimersByTimeAsync(460));
    act(() => view.current.selectTab("members"));
    await act(() => vi.advanceTimersByTimeAsync(2_000));
    act(() => {
      view.current.connection.store.trigger.frameReceived({
        frame: fullFrame("r2", { ...tree, focus: { tab: "messages", ref: 41 } }),
      });
    });

    expect(onSelectTab.mock.calls).toEqual([["messages"], ["members"], ["messages"]]);
  });

  it.each([
    {
      name: "send the message again with its tab in the same swarm",
      swarmId: "sw_1",
      sent: ["messages", { ref: "7", swarm_id: "sw_1" }],
    },
    {
      name: "send only the tab after the program showed the message",
      answered: true,
      swarmId: "sw_1",
      sent: ["messages"],
    },
    {
      name: "send only the later tab",
      later: "members",
      swarmId: "sw_1",
      sent: ["members"],
    },
    { name: "send only the tab in another swarm", swarmId: "sw_2", sent: ["messages"] },
  ])("Should $name when a new view opens", async ({ answered, later, swarmId, sent }) => {
    const deferred: TeamTabId[] = ["activity", "messages", "members"];
    const tree = teamTree({ header: { id: "sw_1" }, deferred });
    const send = vi.mocked(sendPanelViewEvent);
    send.mockClear();
    mockPanelOpen(fullFrame("r1", tree));
    const { result } = renderHook(() => {
      const [activeTab, onSelectTab] = useState<string>();
      return usePanelHostView({
        scope: { workspaceId: "ws-1", sessionId: "sess-1" },
        descriptor: { ...FIXTURE_PANEL, id: "ext.swarm.swarm", extension: "swarm" },
        attachment: ATTACHMENT,
        eventSourceFactory: quietEventSource,
        blocks: SUPPORTED_PANEL_BLOCKS,
        renderBlocks: () => null,
        activeTab,
        onSelectTab,
      });
    });
    await waitFor(() => expect(result.current.connection.viewSession).toBe(FIXTURE_VIEW_SESSION));
    const { trigger } = result.current.connection.store;

    await act(async () => result.current.selectTab("messages", 7));
    if (answered) {
      act(() => {
        trigger.frameReceived({
          frame: fullFrame("r2", { ...tree, focus: { tab: "messages", ref: 7 } }),
        });
      });
    }
    if (later) await act(async () => result.current.selectTab(later));
    send.mockClear();

    const next = teamTree({ header: { id: swarmId }, deferred });
    vi.mocked(openSessionPanel).mockResolvedValue({
      view_session: "vs-next",
      stream_token: "stream",
      last_event_seq: 0,
      revision: "n1",
      capabilities: { protocol_version: 1, blocks: [], capabilities: [] },
      first_frame: { ...fullFrame("n1", next), view_session: "vs-next" },
    });
    act(() => trigger.streamLost());
    act(() => trigger.reopenRequested());
    await waitFor(() => expect(result.current.connection.viewSession).toBe("vs-next"));

    await waitFor(() =>
      expect(send.mock.calls.map(([view, , { handler, args }]) => [view, handler, args])).toEqual([
        ["vs-next", "tab.select", sent],
      ])
    );
  });
});

describe("standard panel", () => {
  it("Should keep the text of each composer in its own tab when they share an action ID", async () => {
    const thread = (id: string): PanelBlock => ({
      type: "composer",
      id: `composer-${id}`,
      submit: {
        field: "text",
        action: {
          id: "reply",
          label: "Reply",
          tool: "ext__release_checks__reply",
          input: { thread: id },
          fields: ["text"],
        },
      },
    });
    const host = renderHost(
      {
        protocol_version: 1,
        tabs: [
          { id: "a", title: "Thread A", blocks: [thread("a")] },
          { id: "b", title: "Thread B", blocks: [thread("b")] },
        ],
      },
      "a"
    );
    fireEvent.change(await screen.findByRole("textbox"), { target: { value: "Only for A" } });

    host.showTab("b");
    expect(screen.getByRole("textbox")).toHaveValue("");

    host.showTab("a");
    expect(screen.getByRole("textbox")).toHaveValue("Only for A");
  });

  it.each([
    FIXTURE_PANEL,
    { ...FIXTURE_PANEL, id: "ext.swarm.swarm", extension: "swarm", title: "Swarm" },
  ])("Should draw the sections, the progress and the session links of $id", async descriptor => {
    const tree: PanelTree = {
      protocol_version: 1,
      header: { type: "header", id: "release-1", title: "Release" },
      tabs: [
        {
          id: "overview",
          title: "Overview",
          blocks: [
            {
              type: "section",
              id: "assignments",
              title: "Assignments",
              blocks: [
                {
                  type: "progress",
                  label: "Group progress",
                  total: 3,
                  segments: [
                    { label: "Errors", value: 1, tone: "destructive" },
                    { label: "Delivered", value: 1, tone: "neutral" },
                  ],
                },
              ],
            },
          ],
        },
      ],
      blocks: [
        { type: "text", spans: [{ type: "session", id: "sess-api", text: "Open release" }] },
      ],
    };
    const { links } = renderHost(tree, "overview", undefined, 0, descriptor);

    expect(await screen.findByText("Delivered")).toBeVisible();
    expect(screen.getByText("Errors")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Open release" }));
    expect(links.onOpenSession).toHaveBeenCalledExactlyOnceWith("sess-api");
  });
});

describe("panel presentation hints [UT-044]", () => {
  it("Should advertise the locale on open and retain a mounted view across language changes", async () => {
    const previous = getLocalePreference();
    const open = vi.mocked(openSessionPanel);
    const close = vi.mocked(closePanelViewSession);
    open.mockClear();
    close.mockClear();
    try {
      act(() => {
        setLocalePreference("pt-BR");
      });
      const host = renderHost(hintedTree(false), "people");
      const row = await screen.findByTestId("panel-list-row-alpha");
      expect(open.mock.calls[0]?.[2].capabilities).toContain("locale:pt-BR");

      act(() => {
        setLocalePreference("en");
      });
      expect(screen.getByTestId("panel-list-row-alpha")).toBe(row);
      expect(open).toHaveBeenCalledTimes(1);
      expect(close).not.toHaveBeenCalled();

      host.replaceAttachment({ current: { token: "new-proof", workspace: "global" } });
      await waitFor(() => expect(open).toHaveBeenCalledTimes(2));
      expect(open.mock.calls[1]?.[2].capabilities).not.toContain("locale:pt-BR");
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should name the tabs of Swarm in the active language and keep the name of another program", async () => {
    const previous = getLocalePreference();
    const tree = teamTree();
    tree.tabs?.push({ id: "checks", title: "Release checks", blocks: [] });
    const names = () => screen.getAllByRole("tab").map(tab => tab.textContent);
    try {
      act(() => {
        setLocalePreference("en");
      });
      const host = renderHost(tree, "overview");
      await screen.findByTestId("team-overview");
      expect(names()).toEqual(["Overview", "Activity", "Conversation", "Team", "Release checks"]);

      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(names()).toEqual(["Visão geral", "Atividade", "Conversa", "Equipe", "Release checks"]);
      host.unmount();

      const members = tree.tabs?.find(tab => tab.id === "members");
      if (members) members.title = "Release crew";
      renderHost(tree, "overview");
      expect(await screen.findByRole("tab", { name: "Release crew" })).toBeVisible();
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should close with a rotated proof before reopening under the same desktop partition", async () => {
    const close = vi.mocked(closePanelViewSession);
    close.mockClear();
    const open = vi.mocked(openSessionPanel);
    open.mockClear();
    let current = { token: "old-proof", workspace: "global" };
    const readCurrent = () => current;
    const host = renderHost(hintedTree(false), "people", { current, readCurrent });
    expect(await screen.findByTestId("panel-list-row-alpha")).toBeInTheDocument();

    current = { token: "new-proof", workspace: "global" };
    host.replaceAttachment({ current, readCurrent });
    await waitFor(() => expect(open).toHaveBeenCalledTimes(2));
    expect(close).toHaveBeenCalledWith(
      FIXTURE_VIEW_SESSION,
      "new-proof",
      expect.any(AbortSignal),
      undefined
    );
    expect(close.mock.invocationCallOrder[0]).toBeLessThan(open.mock.invocationCallOrder[1]!);
    expect(open).toHaveBeenLastCalledWith(
      expect.objectContaining({ workspaceId: "ws-1" }),
      FIXTURE_PANEL.id,
      expect.objectContaining({ attachment_token: "new-proof" }),
      "global",
      expect.any(AbortSignal)
    );
  });

  it("Should retire a refused view after registration restores its desktop attachment", async () => {
    const close = vi.mocked(closePanelViewSession);
    const open = vi.mocked(openSessionPanel);
    close.mockClear();
    open.mockClear();
    const recover = vi.fn();
    let current: PanelAttachmentSource["current"] = { token: "old-proof", workspace: "global" };
    const readCurrent = () => current;
    const host = renderHost(hintedTree(false), "people", { current, readCurrent, recover });
    await screen.findByTestId("panel-list-row-alpha");
    vi.mocked(sendPanelViewEvent).mockRejectedValueOnce(
      new SessionPanelApiError("Expired", 403, "session_forbidden")
    );
    act(() => {
      document.dispatchEvent(new Event("visibilitychange"));
    });
    await waitFor(() => expect(recover).toHaveBeenCalledExactlyOnceWith("old-proof"));

    current = null;
    host.replaceAttachment({ current, readCurrent, recover });
    expect(close).not.toHaveBeenCalled();
    current = { token: "renewed-proof", workspace: "global" };
    host.replaceAttachment({ current, readCurrent, recover });
    await waitFor(() => expect(open).toHaveBeenCalledTimes(2));
    expect(close).toHaveBeenCalledExactlyOnceWith(
      FIXTURE_VIEW_SESSION,
      "renewed-proof",
      expect.any(AbortSignal),
      undefined
    );
    expect(close.mock.invocationCallOrder[0]).toBeLessThan(open.mock.invocationCallOrder[1]!);
    expect(await screen.findByTestId("panel-list-row-alpha")).toBeVisible();
  });

  it("Should wait for the unmounted view to close before mounting another", async () => {
    const close = vi.mocked(closePanelViewSession);
    const open = vi.mocked(openSessionPanel);
    open.mockClear();
    let finishClose = () => {};
    close.mockImplementationOnce(
      () =>
        new Promise<void>(resolve => {
          finishClose = resolve;
        })
    );
    const first = renderHost(hintedTree(false), "people");
    try {
      await screen.findByTestId("panel-list-row-alpha");
      first.unmount();
      renderHost(hintedTree(false), "people");
      await act(async () => {});
      expect(open).toHaveBeenCalledTimes(1);
    } finally {
      finishClose();
    }
    await waitFor(() => expect(open).toHaveBeenCalledTimes(2));
  });

  it("Should synchronize the restored tab above the last acknowledged event sequence", async () => {
    const send = vi.mocked(sendPanelViewEvent);
    send.mockClear();
    renderHost(hintedTree(false), "log", undefined, 12);
    await waitFor(() =>
      expect(send).toHaveBeenCalledWith(
        FIXTURE_VIEW_SESSION,
        "attach",
        expect.objectContaining({ handler: "tab.select", args: ["log"], seq: 13 }),
        undefined,
        undefined
      )
    );
  });

  it("Should retry a restored tab when its first event is refused by the transport", async () => {
    const send = vi.mocked(sendPanelViewEvent);
    send.mockClear();
    send.mockRejectedValueOnce(new Error("connection reset"));
    renderHost(hintedTree(false), "log");
    await waitFor(() => {
      expect(send.mock.calls.filter(([, , event]) => event.handler === "tab.select")).toHaveLength(
        2
      );
    });
  });

  it("Should send one event when a user selects another tab", async () => {
    const send = vi.mocked(sendPanelViewEvent);
    send.mockClear();
    const host = renderHost(hintedTree(false), "people");
    const messages = await screen.findByRole("tab", { name: "Log" });
    await act(async () => {});
    fireEvent.click(messages);
    host.showTab("log");
    await act(async () => {});
    expect(send.mock.calls.filter(([, , event]) => event.handler === "tab.select")).toHaveLength(1);
  });

  it("Should apply a persisted tab change back to the first tab while another is pending", async () => {
    const send = vi.mocked(sendPanelViewEvent);
    send.mockClear();
    const host = renderHost(hintedTree(false), "people");
    await screen.findByRole("tab", { name: "Log" });
    await act(async () => {});
    let acknowledgeLog = () => {};
    send.mockImplementationOnce(() => new Promise<void>(resolve => (acknowledgeLog = resolve)));
    host.showTab("log");
    await waitFor(() =>
      expect(send).toHaveBeenCalledWith(
        FIXTURE_VIEW_SESSION,
        "attach",
        expect.objectContaining({ handler: "tab.select", args: ["log"] }),
        undefined,
        undefined
      )
    );
    try {
      host.showTab("people");
      await waitFor(() => {
        const selections = send.mock.calls
          .map(([, , event]) => event)
          .filter(event => event.handler === "tab.select");
        expect(selections.map(event => event.args)).toEqual([["log"], ["people"]]);
        expect(selections[1]?.seq).toBeGreaterThan(selections[0]?.seq ?? 0);
      });
    } finally {
      await act(async () => acknowledgeLog());
    }
  });

  it("Should draw the roster and the position rail for another extension from the hints", async () => {
    const roster = renderHost(hintedTree(true), "people");
    expect(await screen.findByLabelText("Member view")).toBeInTheDocument();
    expect(openSessionPanel).toHaveBeenLastCalledWith(
      { workspaceId: "ws-1", sessionId: "sess-1", profile: undefined },
      FIXTURE_PANEL.id,
      expect.objectContaining({ attachment_token: "attach" }),
      "global",
      expect.any(AbortSignal)
    );
    expect(screen.getByLabelText("Grid view")).toBeInTheDocument();
    roster.unmount();

    renderHost(hintedTree(true), "log");
    expect(
      await screen.findByRole("navigation", { name: "Message position rail" })
    ).toBeInTheDocument();
  });

  it("Should draw a plain list and feed when the blocks carry no hint", async () => {
    const list = renderHost(hintedTree(false), "people");
    expect(await screen.findByTestId("panel-list-row-alpha")).toBeInTheDocument();
    expect(screen.queryByLabelText("Member view")).toBeNull();
    list.unmount();

    renderHost(hintedTree(false), "log");
    expect(await screen.findByTestId("panel-feed-viewport")).toBeInTheDocument();
    expect(screen.queryByRole("navigation", { name: "Message position rail" })).toBeNull();
  });
});

function resultOf(run: TeamRun): TeamResult {
  if (!run.result) throw new Error("the run has no result");
  return run.result;
}

function renderResult(
  run: TeamRun,
  result: TeamResult = resultOf(run),
  host: Partial<PanelBlockHost> = {}
) {
  return render(
    <UIProvider>
      <PanelBlockHostContext value={blockHost(host)}>
        <OverviewResult nav={FIXTURE_NAV} result={result} run={run} />
      </PanelBlockHostContext>
    </UIProvider>
  );
}

describe("team result", () => {
  it("Should show the outcome, the proof, the left items and the images of a full result [UT-020]", () => {
    renderResult(DELIVERED_RUN);

    const card = screen.getByTestId("team-outcome");
    expect(card).toHaveAttribute("data-outcome", "delivered");
    expect(within(card).getByRole("heading", { name: "Delivered" })).toBeVisible();
    expect(card).toHaveTextContent("The built-in browser now shows sharp pages, opens fast");
    expect(within(card).getByRole("link", { name: "Open pull request #2366" })).toHaveAttribute(
      "href",
      "https://example.com/pull/2366"
    );
    expect(card).toHaveTextContent("59 checks passed");
    expect(
      within(screen.getByRole("region", { name: "Left for you" })).getAllByRole("checkbox")
    ).toHaveLength(2);
    expect(screen.getByRole("region", { name: "What changed" })).toBeVisible();
  });

  it("Should load the complete detail of a left item when the reader asks for it", () => {
    renderResult(DELIVERED_RUN, {
      ...resultOf(DELIVERED_RUN),
      left: [
        {
          id: "left-1",
          title: "Approve the invoice",
          detail: "The start",
          part: "p1",
          handled: false,
        },
        { id: "left-2", title: "Send the invoice", detail: "Complete", handled: false },
      ],
    });

    const row = within(screen.getByTestId("team-left-left-1"));
    expect(row.getByText("The start")).toBeVisible();
    expect(
      within(screen.getByTestId("team-left-left-2")).queryByRole("button", { name: "Show all" })
    ).toBeNull();

    fireEvent.click(row.getByRole("button", { name: "Show all" }));

    expect(row.getByRole("status")).toHaveTextContent("Loading the complete text");
    expect(row.queryByRole("button", { name: "Show all" })).toBeNull();
  });

  it.each([
    { outcome: "partly", sentence: "The start page is not ready.", word: "Partly delivered" },
    { outcome: "partly", sentence: undefined, word: "Partly delivered" },
    { outcome: undefined, sentence: "The start page is not ready.", word: "Finished" },
    { outcome: undefined, sentence: undefined, word: "Finished" },
  ] as const)(
    "Should use a fallback only for the absent field of outcome $outcome and sentence $sentence [UT-021]",
    ({ outcome, sentence, word }) => {
      renderResult(NO_REPORT_RUN, { ...resultOf(NO_REPORT_RUN), outcome, sentence });

      const card = screen.getByTestId("team-outcome");
      expect(within(card).getByRole("heading", { name: word })).toBeVisible();
      expect(within(card).getByTestId("team-sentence")).toHaveTextContent(
        sentence ?? "The lead closed the swarm without a short result."
      );
      expect(screen.queryByTestId("team-result-proof")).toBeNull();
      expect(screen.queryByTestId("team-left")).toBeNull();
      // Without an outcome, the text of the lead is the result, so it is open.
      expect(screen.queryAllByTestId("team-summary")).toHaveLength(outcome ? 0 : 1);
    }
  );

  it("Should show the member, the path and the reason of each kept folder [UT-022]", () => {
    renderResult(PARTLY_RUN);

    fireEvent.click(screen.getByRole("button", { name: /Unmerged work/ }));

    const folders = within(screen.getByTestId("team-kept")).getAllByRole("listitem");
    expect(folders).toHaveLength(2);
    expect(folders[0]).toHaveTextContent("s6-home");
    expect(folders[0]).toHaveTextContent("~/.compozy/worktrees/browser-start-page");
    expect(folders[0]).toHaveTextContent("Holds work that is not merged");
  });

  it("Should send one action for a handled item and go back when it fails [UT-023]", async () => {
    const answer = createDeferred<boolean>();
    const runAction = vi.fn(() => answer.promise);
    renderResult(DELIVERED_RUN, undefined, { runAction });
    const [item] = resultOf(DELIVERED_RUN).left;
    const box = screen.getByRole("checkbox", { name: `Mark as handled: ${item?.title}` });

    fireEvent.click(box);
    expect(box).toBeChecked();
    fireEvent.click(box);
    expect(box).toBeChecked();
    expect(runAction).toHaveBeenCalledTimes(1);
    expect(runAction).toHaveBeenCalledWith(item?.action);

    await act(async () => answer.resolve(false));
    expect(box).not.toBeChecked();
  });
});

const CLOSE_SWARM: PanelAction = {
  id: "sw_1-finish-close",
  label: "Close the swarm",
  tool: "ext__swarm__finish",
  input: { swarm_id: "sw_1", derive_outcome: true },
};

const LIMITS_FORM: PanelBlock = {
  type: "form",
  id: "sw_1-limits",
  role: "limits",
  title: "Limits",
  fields: [{ id: "spend_tokens", label: "Token limit", type: "number", default: 1000 }],
  submit: {
    action: {
      id: "sw_1-limits",
      label: "Save limits",
      tool: "ext__swarm__limits",
      input: { swarm_id: "sw_1" },
      fields: ["spend_tokens"],
    },
  },
};

/** One item of the program, with the mapper that the panel uses. */
function needOf(row: PanelRow) {
  const run = toTeamRun(teamTree({ blocks: { overview: [teamTasks(1), teamNeeds(row)] } }));
  const item = run?.attention[0];
  if (!item) throw new Error("the tree has no item");
  return item;
}

const ANSWER: PanelAction = {
  id: "sw_1-post_answer-7",
  label: "Send",
  tool: "ext__swarm__post",
  input: { swarm_id: "sw_1", via: "panel", reply_to: 7 },
  fields: ["text"],
};

const QUESTION_ROW: PanelRow = {
  id: "7",
  code: "question",
  title: "Which schema?",
  subtitle: "api",
  detail: [
    {
      type: "composer",
      id: ANSWER.id,
      text: "@api ",
      submit: { action: ANSWER, field: "text" },
    },
  ],
};

function renderNeed(row: PanelRow, host: Partial<PanelBlockHost> = {}) {
  const item = needOf(row);
  return render(
    <UIProvider>
      <PanelBlockHostContext value={blockHost(host)}>
        <NeedContent item={item} nav={FIXTURE_NAV} />
      </PanelBlockHostContext>
    </UIProvider>
  );
}

describe("team items that need the operator [UT-026]", () => {
  it("Should raise the limit from the item and not offer Resume", async () => {
    const tree = teamTree({
      header: { state: { code: "limit", word: "Limit reached", tone: "idle" } },
      blocks: {
        overview: [
          teamTasks(2, 1),
          teamNeeds({
            id: "pause-limit",
            code: "limit",
            title: "The swarm used its token limit.",
            actions: [CLOSE_SWARM],
          }),
          LIMITS_FORM,
        ],
      },
    });
    renderHost(tree, "overview");

    const needs = await screen.findByRole("region", { name: "Needs you" });
    expect(within(needs).getByRole("button", { name: "Close the swarm" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: /Resume/ })).toBeNull();
    fireEvent.click(within(needs).getByRole("button", { name: "Raise the limit" }));

    expect(await screen.findByRole("dialog")).toHaveTextContent("Token limit");
  });

  it("Should show when a limited provider can work again", () => {
    const until = "2026-12-09T17:00:00Z";
    renderNeed({
      id: "stopped-api",
      code: "member_stopped",
      title: "api stopped",
      session_id: "sess-api",
      cause: { code: "rate_limited", until, detail: "429: hourly request limit reached" },
    });

    const time = formatTeamClock(Date.parse(until), "en");
    expect(
      screen.getByText(`The provider limited this account. It can work again at ${time}.`)
    ).toBeVisible();
    // The text of the provider is a detail, not the cause.
    expect(screen.queryByText("429: hourly request limit reached")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Details" }));
    expect(screen.getByText("429: hourly request limit reached")).toBeVisible();
  });

  it("Should send the retry of a stopped member beside its session", async () => {
    const retry: PanelAction = {
      id: "sw_1-post_retry-api",
      label: "Try again",
      tool: "ext__swarm__post",
      input: { swarm_id: "sw_1", text: "@api Your last turn stopped.", via: "panel" },
      tone: "primary",
    };
    const runAction = vi.fn(async () => true);
    renderNeed(
      {
        id: "stopped-api",
        code: "member_stopped",
        title: "api stopped",
        session_id: "sess-api",
        cause: { code: "crashed" },
        actions: [retry],
      },
      { runAction }
    );

    expect(screen.getByRole("button", { name: "Open session" })).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));

    await waitFor(() => expect(runAction).toHaveBeenCalledTimes(1));
    expect(runAction).toHaveBeenCalledWith(retry, { fields: undefined });
  });

  it("Should send the answer to the author of a question", async () => {
    const runAction = vi.fn(async () => true);
    renderNeed(QUESTION_ROW, { runAction });

    const field = screen.getByRole("textbox", { name: "Answer to: Which schema?" });
    fireEvent.change(field, { target: { value: "Use the first one" } });
    fireEvent.click(screen.getByRole("button", { name: "Send the answer" }));

    await waitFor(() => expect(field).toHaveValue(""));
    expect(runAction).toHaveBeenCalledTimes(1);
    expect(runAction).toHaveBeenCalledWith(ANSWER, {
      fields: { text: "@api Use the first one" },
    });
  });

  it("Should take no edit of an answer while it goes, and take it again after a failure", async () => {
    const sent = createDeferred<PanelActionResponse>();
    vi.mocked(invokeSessionPanelAction).mockReset().mockReturnValueOnce(sent.promise);
    const user = userEvent.setup();
    const needs = teamNeeds(QUESTION_ROW);
    renderHost(teamTree({ blocks: { overview: [teamTasks(1), needs] } }), "overview");

    const field = await screen.findByRole("textbox", { name: "Answer to: Which schema?" });
    await user.type(field, "Use the first one{Enter}");
    await waitFor(() => expect(invokeSessionPanelAction).toHaveBeenCalledTimes(1));
    await user.keyboard(" or the second one");
    expect(field).toHaveValue("Use the first one");
    expect(field).toHaveFocus();

    await act(async () =>
      sent.reject(new SessionPanelApiError("The answer did not arrive.", 409, "invalid_request"))
    );
    expect(await screen.findByText("The answer did not arrive.")).toBeVisible();
    await user.keyboard(" or the second one");
    expect(field).toHaveValue("Use the first one or the second one");
  });

  it("Should keep the open answer when an approval comes before it, and after a fold", () => {
    const drafts = panelDraftsLogic.createStore();
    const question: NeedEntry = {
      id: "7",
      kind: "question",
      title: "Which schema?",
      content: <NeedContent item={needOf(QUESTION_ROW)} nav={FIXTURE_NAV} />,
    };
    const approval: NeedEntry = {
      id: "ask-1",
      kind: "approval",
      title: "Run the migration?",
      content: "The command",
    };
    const element = (entries: readonly NeedEntry[]) => (
      <UIProvider>
        <PanelDraftsContext value={drafts}>
          <PanelBlockHostContext value={blockHost()}>
            <NeedsYou entries={entries} />
          </PanelBlockHostContext>
        </PanelDraftsContext>
      </UIProvider>
    );
    const view = render(element([question]));
    const field = () => screen.getByRole("textbox", { name: "Answer to: Which schema?" });
    act(() => field().focus());
    fireEvent.change(field(), { target: { value: "Use the" } });

    view.rerender(element([approval, question]));
    expect(field()).toHaveValue("Use the");
    expect(field()).toHaveFocus();

    fireEvent.click(screen.getByRole("button", { name: /Run the migration/ }));
    expect(screen.queryByRole("textbox")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /Which schema/ }));
    expect(field()).toHaveValue("Use the");
  });
});

const ACCEPTED: PanelActionResponse = {
  result: { bytes: 2, duration_ms: 5, truncated: false, structured: {} },
};

/** Four tabs, with a conversation that has no message and the field that writes to it. */
function messagesTree(swarmId: string, deferred: TeamTabId[] = []): PanelTree {
  const tree = teamTree({ header: { id: swarmId }, deferred });
  const composer: PanelBlock = {
    type: "composer",
    id: `${swarmId}-composer`,
    role: "composer",
    submit: {
      field: "text",
      action: {
        id: `${swarmId}-post`,
        label: "Send",
        tool: "ext__swarm__post",
        input: { swarm_id: swarmId },
        fields: ["text"],
      },
    },
  };
  return {
    ...tree,
    tabs: tree.tabs?.map(tab =>
      tab.id === "messages" && !tab.deferred ? { ...tab, blocks: [...tab.blocks, composer] } : tab
    ),
  };
}

function messageField() {
  return screen.findByRole("textbox", { name: /^Message the swarm/ });
}

describe("team presentation in the host", () => {
  it("Should show a limit without a use, a partial use and the lost notifications", async () => {
    renderHost(sentRun(), "overview");

    expect(await screen.findByTestId("team-tile-tokens")).toHaveAccessibleName(
      "Tokens: 0 of 2K · Partial. 0% of the limit"
    );
    expect(screen.getByTestId("team-tile-waiting")).toBeVisible();
    expect(screen.getByTestId("team-tile-work-time")).toBeVisible();
    expect(
      within(screen.getByTestId("team-delivery")).getByRole("button", {
        name: "1 notification had a problem",
      })
    ).toBeVisible();
    expect(screen.getByTestId("team-delivery")).toHaveTextContent("1 not confirmed");
  });

  it("Should keep the partial use and the lost notifications after the end", async () => {
    renderHost(sentRun({ finished: true }), "overview");

    expect(await screen.findByTestId("team-delivery")).toHaveTextContent(
      "1 notification had a problem"
    );
    expect(screen.getByRole("button", { name: /Details/ })).toHaveTextContent(
      "120 of 2K tokens · Partial"
    );
  });

  it("Should name one task in the singular while the swarm runs and after the end", async () => {
    const live = renderHost(sentRun(), "overview");
    expect(await screen.findByTestId("team-progress")).toHaveTextContent("0 of 1 task finished");
    live.unmount();

    renderHost(sentRun({ finished: true }), "overview");
    expect(await screen.findByTestId("team-result")).toHaveTextContent("0 of 1 task finished");
  });

  it("Should count all the images of the run, not only the ones that it has", async () => {
    const items = ["one", "two"].map(name => ({ asset: `captures/${name}.png`, caption: name }));
    renderHost(
      teamTree({
        blocks: {
          overview: [
            teamTasks(1),
            teamList(teamGroupOf("build", [{ id: "api", title: "api", status: "working" }])),
            {
              type: "metric_grid",
              id: "overview-tiles",
              role: "tiles",
              metrics: [{ id: "images", label: "Images", value: 40 }],
            },
            {
              type: "media_strip",
              id: "progress-captures",
              role: "images",
              series: [{ id: "home", title: "Home", items }],
            },
          ],
        },
      }),
      "overview"
    );

    expect(await screen.findByTestId("team-tile-images")).toHaveAccessibleName("Images: 40");
  });

  it("Should keep the block renderer for the tab IDs of a Swarm without the hint [UT-028]", async () => {
    const { presentation: _hint, ...tree } = teamTree({
      blocks: { overview: [{ type: "text", text: "Two tasks are open" }] },
    });
    renderHost(tree, "overview");

    expect(await screen.findByText("Two tasks are open")).toBeVisible();
    expect(screen.queryByTestId("team-header")).toBeNull();
  });

  it("Should use the block renderer only in the tab without its block [UT-028]", async () => {
    const tree = teamTree({ blocks: { members: [{ type: "text", text: "Two people work" }] } });
    const host = renderHost(tree, "members");

    expect(await screen.findByText("Two people work")).toBeVisible();
    expect(screen.getByTestId("team-header")).toBeVisible();
    expect(screen.queryByTestId("team-overview")).toBeNull();
    host.showTab("overview");
    expect(await screen.findByTestId("team-overview")).toBeVisible();
  });

  it("Should keep a tab without a team view and draw it with the block renderer", async () => {
    const send = vi.mocked(sendPanelViewEvent);
    send.mockClear();
    const tree = teamTree();
    tree.tabs?.push({
      id: "checks",
      title: "Checks",
      badge: 2,
      blocks: [{ type: "text", text: "Two checks failed" }],
    });
    const host = renderHost(tree, "overview");

    fireEvent.click(await screen.findByRole("tab", { name: /^Checks/ }));
    host.showTab("checks");
    expect(await screen.findByText("Two checks failed")).toBeVisible();
    expect(screen.getByTestId("team-header")).toBeVisible();
    expect(send.mock.calls.map(([, , { handler, args }]) => [handler, args])).toEqual([
      ["tab.select", ["checks"]],
    ]);

    host.showTab("overview");
    expect(await screen.findByTestId("team-overview")).toBeVisible();
  });

  it("Should show a cached tab without its actions until a frame has it again [UT-057]", async () => {
    const frame = (revision: string, deferred: TeamTabId[]) => {
      const need: PanelRow = {
        id: "pause-limit",
        code: "limit",
        title: "The swarm used its token limit.",
        actions: [CLOSE_SWARM],
      };
      return fullFrame(
        revision,
        teamTree({
          header: { state: { code: "limit", word: "Limit reached", tone: "idle" } },
          blocks: { overview: [teamTasks(2, 1), teamNeeds(need)] },
          deferred,
        })
      );
    };
    const stream = frameSource();
    const first = frame("r1", ["activity", "messages", "members"]).payload?.panel;
    if (!first) throw new Error("the frame has no tree");
    const host = renderHost(
      first,
      "overview",
      undefined,
      0,
      FIXTURE_PANEL,
      ["tab.select"],
      stream.open
    );
    const close = () => screen.getByRole("button", { name: "Close the swarm" });
    await screen.findByTestId("team-overview");
    expect(close()).toBeEnabled();

    // A tab without content shows its load state, and not an empty view.
    host.showTab("members");
    expect(screen.getByTestId("team-tab-loading")).toBeVisible();
    stream.send(frame("r2", ["overview", "activity", "messages"]));
    expect(screen.queryByTestId("team-tab-loading")).toBeNull();

    host.showTab("overview");
    expect(close()).toBeDisabled();
    stream.send(frame("r3", ["activity", "messages", "members"]));
    expect(close()).toBeEnabled();
  });

  it("Should keep an unsent message after a change of the tab and of the swarm", async () => {
    const stream = frameSource();
    const host = renderHost(
      messagesTree("sw_1"),
      "messages",
      undefined,
      0,
      FIXTURE_PANEL,
      ["tab.select"],
      stream.open
    );
    expect(await messageField()).toHaveValue("");
    fireEvent.change(await messageField(), { target: { value: "Stop the migration" } });

    host.showTab("members");
    expect(screen.queryByTestId("team-composer")).toBeNull();
    host.showTab("messages");
    expect(await messageField()).toHaveValue("Stop the migration");

    stream.send(fullFrame("r2", messagesTree("sw_2")));
    expect(await messageField()).toHaveValue("");
    stream.send(fullFrame("r3", messagesTree("sw_1")));
    expect(await messageField()).toHaveValue("Stop the migration");
  });

  it("Should clear only the message that the program accepted", async () => {
    const sent = createDeferred<PanelActionResponse>();
    vi.mocked(invokeSessionPanelAction).mockReset().mockReturnValueOnce(sent.promise);
    renderHost(messagesTree("sw_1"), "messages");
    fireEvent.change(await messageField(), { target: { value: "First" } });
    fireEvent.keyDown(await messageField(), { key: "Enter" });
    await waitFor(() => expect(invokeSessionPanelAction).toHaveBeenCalledTimes(1));

    fireEvent.change(await messageField(), { target: { value: "Second" } });
    await act(async () => sent.resolve(ACCEPTED));
    expect(await messageField()).toHaveValue("Second");

    vi.mocked(invokeSessionPanelAction).mockResolvedValueOnce(ACCEPTED);
    fireEvent.keyDown(await messageField(), { key: "Enter" });
    await waitFor(() => expect(screen.getByRole("textbox")).toHaveValue(""));
    expect(
      vi.mocked(invokeSessionPanelAction).mock.calls.map(([, , { fields }]) => fields)
    ).toEqual([{ text: "First" }, { text: "Second" }]);
  });

  it("Should keep a message in a cached tab until its actions are current [UT-057]", async () => {
    vi.mocked(invokeSessionPanelAction).mockReset().mockResolvedValue(ACCEPTED);
    const stream = frameSource();
    const host = renderHost(
      messagesTree("sw_1"),
      "messages",
      undefined,
      0,
      FIXTURE_PANEL,
      ["tab.select"],
      stream.open
    );
    await messageField();
    host.showTab("members");
    stream.send(fullFrame("r2", messagesTree("sw_1", ["messages"])));
    host.showTab("messages");

    fireEvent.change(await messageField(), { target: { value: "Continue" } });
    fireEvent.keyDown(await messageField(), { key: "Enter" });
    expect(screen.getByRole("button", { name: "Send message" })).toBeDisabled();
    expect(invokeSessionPanelAction).not.toHaveBeenCalled();
    expect(await messageField()).toHaveValue("Continue");

    stream.send(fullFrame("r3", messagesTree("sw_1")));
    fireEvent.keyDown(await messageField(), { key: "Enter" });
    await waitFor(() => expect(invokeSessionPanelAction).toHaveBeenCalledTimes(1));
  });

  it("Should announce a new item for the operator and the end of the run one time each", async () => {
    const treeOf = (badge: number | undefined, finished = false) => {
      const tree = teamTree({
        header: finished
          ? {
              state: { code: "finished", word: "Delivered", tone: "success" },
              outcome: "delivered",
            }
          : undefined,
      });
      return {
        ...tree,
        tabs: tree.tabs?.map(tab => (tab.id === "overview" ? { ...tab, badge } : tab)),
      };
    };
    const stream = frameSource();
    renderHost(treeOf(1), "members", undefined, 0, FIXTURE_PANEL, ["tab.select"], stream.open);

    // The state at the start is not news.
    const news = await screen.findByTestId("team-news");
    expect(news).toHaveRole("status");
    expect(news).toBeEmptyDOMElement();

    stream.send(fullFrame("r2", treeOf(2)));
    expect(news).toHaveTextContent("2 items need you.");
    const said = news.firstChild;
    stream.send(fullFrame("r3", treeOf(2)));
    expect(news.firstChild).toBe(said);

    stream.send(fullFrame("r4", treeOf(undefined)));
    expect(news).toBeEmptyDOMElement();
    stream.send(fullFrame("r5", treeOf(1)));
    expect(news).toHaveTextContent("1 item needs you.");
    stream.send(fullFrame("r6", treeOf(undefined, true)));
    expect(news).toHaveTextContent("Nightly build: Delivered");
  });

  it("Should show only the text of the diagnostic tree of a damaged store [UT-024]", async () => {
    renderHost(
      {
        protocol_version: 1,
        header: {
          type: "header",
          id: "sw_1",
          title: "Nightly build",
          subtitle: "Swarm is read-only.",
          state: { code: "read_only", word: "Read only", tone: "attention" },
        },
        blocks: [{ type: "text", text: "The history is not complete. Repair the store." }],
      },
      "overview"
    );

    expect(await screen.findByText("The history is not complete. Repair the store.")).toBeVisible();
    expect(screen.queryByTestId("team-outcome")).toBeNull();
    expect(screen.queryByTestId("team-left")).toBeNull();
    expect(screen.queryByText(/Left for you|Delivered|Finished|Nothing needs/)).toBeNull();
  });
});

const SUMMARY_PART = "text:sw_1:summary";

/** The parts client of a live view, without the views that open the parts. */
async function openPartsHost() {
  const send = vi.mocked(sendPanelViewEvent);
  send.mockClear();
  const tree = teamTree();
  mockPanelOpen({ ...fullFrame("r1", tree), handlers: ["tab.select", "part"] });
  const { result } = renderHook(() => {
    const { connection } = usePanelHostView({
      scope: { workspaceId: "ws-1", sessionId: "sess-1" },
      descriptor: FIXTURE_PANEL,
      attachment: { current: { token: "attach", workspace: "global" } },
      eventSourceFactory: quietEventSource,
      blocks: SUPPORTED_PANEL_BLOCKS,
      renderBlocks: () => null,
      onSelectTab: vi.fn(),
    });
    const { viewSession, trySendEvent } = connection;
    return { viewSession, parts: useTeamParts({ view: viewSession, tree, send: trySendEvent }) };
  });
  await waitFor(() => expect(result.current.viewSession).toBe(FIXTURE_VIEW_SESSION));
  const { trigger } = result.current.parts;
  return {
    open: (name: string) =>
      act(async () => trigger.opened({ kind: "member", ref: `member:sw_1:${name}`, first: "" })),
    close: (name: string) =>
      act(async () => trigger.closed({ key: partKey(`member:sw_1:${name}`, "") })),
    events: () => send.mock.calls.map(([, , { args }]) => args?.[0]),
  };
}

/** A finished Swarm without an outcome opens its summary, and the tree has only the first part. */
function renderLongSummary(handlers: string[]) {
  const send = vi.mocked(sendPanelViewEvent);
  send.mockClear();
  const tree = teamTree({
    header: { state: { code: "finished", word: "Finished", tone: "success" } },
    blocks: {
      overview: [
        teamTasks(1, 1),
        {
          type: "text",
          id: "result-summary",
          role: "summary",
          text: "The first part of the report",
          truncated: true,
          part: SUMMARY_PART,
        },
      ],
    },
  });
  renderHost(tree, "overview", undefined, 0, FIXTURE_PANEL, handlers);
  return () =>
    send.mock.calls.filter(([, , event]) => event.handler === "part").map(([, , { args }]) => args);
}

describe("team parts in the host [UT-063]", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it("Should offer another try when no answer comes in 10 seconds", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const requests = renderLongSummary(["tab.select", "part"]);

    expect(await screen.findByText("The first part of the report")).toBeVisible();
    await waitFor(() => expect(requests()).toEqual([[{ ref: SUMMARY_PART }]]));
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
    await act(() => vi.advanceTimersByTimeAsync(10_000));

    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(requests()).toHaveLength(2));
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
    expect(screen.getByText("The first part of the report")).toBeVisible();
  });

  it("Should show no control when the program has no parts", async () => {
    const requests = renderLongSummary(["tab.select"]);

    expect(await screen.findByText("The first part of the report")).toBeVisible();
    await act(async () => {});
    expect(requests()).toEqual([]);
    expect(within(screen.getByTestId("team-summary")).queryByRole("button")).toBeNull();
    expect(screen.queryByText("Loading the complete text")).toBeNull();
  });

  const OPEN_API = { ref: "member:sw_1:api" };
  const CLOSE_API = { ref: "member:sw_1:api", close: true };
  const OPEN_WEB = { ref: "member:sw_1:web" };

  it("Should send the close of a member again until the program has it", async () => {
    const host = await openPartsHost();
    vi.useFakeTimers();
    await host.open("api");

    refuseEvents(3);
    await host.close("api");
    await act(() => vi.advanceTimersByTimeAsync(20_000));

    expect(host.events()).toEqual([OPEN_API, CLOSE_API, CLOSE_API, CLOSE_API, CLOSE_API]);
  });

  it("Should not send the refused close of a member again after another member opens", async () => {
    const host = await openPartsHost();
    vi.useFakeTimers();
    await host.open("api");

    refuseEvents(1);
    await host.close("api");
    await host.open("web");
    await act(() => vi.advanceTimersByTimeAsync(5_000));

    expect(host.events()).toEqual([OPEN_API, CLOSE_API, OPEN_WEB]);
  });
});
