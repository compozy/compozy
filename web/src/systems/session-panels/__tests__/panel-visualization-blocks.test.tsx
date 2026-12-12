// Suite: rich visualization blocks (`_uiux.md` S5)
// Invariant: each of the 11 visualization kinds draws through the one registry with its
// production renderer, never its fallback, when the host supports it. Its pure adapter maps
// wire fields to component props and drops data the wire contract cannot place (unknown lanes,
// stages or unsafe links). A kind the host does not know walks its fallback chain. The DAG keeps
// a keyboard-reachable List view, pressed rows and an Open session action on the selected node,
// with the producer's technical detail folded under Technical details. Nodes and lanes show their
// `short_label` and keep the full name for the tooltip and detail; running lane work draws to the
// live edge. In a paired activity view, inspection is local. Seeking and directed link
// selection send precise program events scoped to the owning block.
// Boundary IN: registry, block view, renderers and adapters with the shared wire fixtures, the
// graph canvas library mocked at its render boundary.
// Boundary OUT: transport and frames (panel session suite), component internals (packages/ui).

import { UIProvider } from "@compozy/ui";
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { PanelBlockList } from "../components/blocks/panel-block-view";
import { PanelBlockHostContext, type PanelBlockHost } from "../contexts/panel-block-context";
import { panelDagModel, panelDagNodeWidth } from "../lib/panel-dag-layout";
import {
  branchGraphModel,
  budgetMeterModel,
  criticalPathModel,
  formatBudgetValue,
  panelVizLink,
  runTransitModel,
  stageTrackModel,
} from "../lib/panel-viz-adapters";
import { findingSeverity } from "../lib/panel-viz-status";
import {
  ACTIVITY_LOG_BLOCK,
  CRITICAL_PATH_BLOCK,
  DAG_BLOCK,
  DAG_SHORT_LABEL_BLOCK,
  LANES_BLOCK,
  RUN_TRANSIT_BLOCK,
  STAGE_TRACK_BLOCK,
  VISUALIZATION_FIXTURES,
  VIZ_FIXTURE_NOW,
} from "../mocks/panel-fixtures";
import { createPanelActionStore } from "../stores/panel-action-store";
import type { PanelBlock, PanelFileEdits } from "../types";

vi.mock("@xyflow/react", async importOriginal => ({
  ...(await importOriginal<typeof import("@xyflow/react")>()),
  Background: () => null,
  ReactFlow: (props: { children?: ReactNode }) => (
    <div data-testid="dag-canvas">{props.children}</div>
  ),
}));

function renderBlocks(blocks: PanelBlock[], overrides: Partial<PanelBlockHost> = {}) {
  const host: PanelBlockHost = {
    extensionName: "spec-cycle",
    actions: createPanelActionStore(),
    runAction: vi.fn(async () => true),
    renderBlocks: children => <PanelBlockList blocks={children} />,
    headerCondensed: false,
    ...overrides,
  };
  const view = (next: PanelBlock[]) => (
    <UIProvider>
      <PanelBlockHostContext value={host}>
        <PanelBlockList blocks={next} />
      </PanelBlockHostContext>
    </UIProvider>
  );
  const result = render(view(blocks));
  return { ...result, updateBlocks: (next: PanelBlock[]) => result.rerender(view(next)) };
}

const ACTIVITY_NODES = [
  { id: "api", title: "API", session_id: "session-api" },
  { id: "web", title: "Web" },
];

const ACTIVITY_TIMELINE: PanelBlock = {
  type: "timeline",
  id: "turns",
  replay: true,
  range: { from: 1000, to: 11000 },
  lanes: ACTIVITY_NODES,
  spans: [
    {
      id: "t1",
      lane: "api",
      from: 2000,
      to: 9000,
      label: "Build",
      tone: "failed",
      detail: "Compiler error",
    },
    { id: "t2", lane: "web", from: 7000, tone: "working", label: "Review" },
  ],
  marks: [
    { lane: "api", at: 3000, ref: "12" },
    { lane: "api", at: 3000, ref: "13" },
  ],
};

const ACTIVITY_VIEWS: PanelBlock = {
  type: "tabs",
  label: "Activity view",
  tabs: [
    { id: "lanes", title: "Lanes", blocks: [ACTIVITY_TIMELINE] },
    {
      id: "graph",
      title: "Graph",
      blocks: [
        {
          id: "links",
          type: "graph",
          table_label: "Mentions",
          nodes: ACTIVITY_NODES,
          edges: [
            { from: "api", to: "web", weight: 1 },
            { from: "web", to: "api", weight: 2 },
            { from: "web", to: "api", weight: 3 },
          ],
        },
      ],
    },
  ],
};

function withTimeline(changes: Partial<PanelBlock>): PanelBlock {
  return {
    ...ACTIVITY_VIEWS,
    tabs: ACTIVITY_VIEWS.tabs?.map(tab =>
      tab.id === "lanes" ? { ...tab, blocks: [{ ...ACTIVITY_TIMELINE, ...changes }] } : tab
    ),
  };
}

const SHORT_BUDGET_BLOCK: PanelBlock = {
  ...VISUALIZATION_FIXTURES.budget_meter,
  total: 80,
  limit: 100,
  segments: [{ id: "build", label: "Building", value: 20, tone: "strong" }],
};

const RECORDED_FILE: PanelFileEdits = {
  path: "internal/billing/export.go",
  edits: [{ column_id: "S5", lines: { from: 4, to: 8 } }],
  recorded: true,
};

function kindSlot(container: HTMLElement, kind: string): HTMLElement {
  const slot = container.querySelector<HTMLElement>(
    `[data-slot="panel-${kind.replaceAll("_", "-")}-block"]`
  );
  if (!slot) throw new Error(`the ${kind} renderer did not draw`);
  return slot;
}

describe("visualization block adapters", () => {
  it("Should keep same-origin paths and HTTPS links and drop every other target", () => {
    expect(panelVizLink({ label: "Open", url: "/agents/a/sessions/b" })).toEqual({
      label: "Open",
      href: "/agents/a/sessions/b",
    });
    expect(panelVizLink({ label: "PR", url: "https://github.com/o/r/pull/1" })).toEqual({
      label: "PR",
      href: "https://github.com/o/r/pull/1",
      external: true,
    });
    expect(panelVizLink({ label: "Bad", url: "javascript:alert(1)" })).toBeUndefined();
    expect(panelVizLink({ label: "Plain", url: "http://example.com" })).toBeUndefined();
    expect(panelVizLink({ label: "Proto", url: "//example.com" })).toBeUndefined();
  });

  it("Should parse each link and drop control characters, backslashes and credentials", () => {
    for (const url of [
      "/agents\n/a",
      "/\tagents/a",
      "\u0000/agents/a",
      "https://github.com/o/r\u0085",
      "/\\example.com/a",
      "/agents\\a",
      "//example.com/a",
      " javascript:alert(1)",
      "JAVASCRIPT:alert(1)",
      "https://user:secret@github.com/o/r",
      "https://user@github.com/o/r",
    ]) {
      expect(panelVizLink({ label: "Open", url }), url).toBeUndefined();
    }
    expect(panelVizLink({ label: "Open", url: "/@example.com" })).toEqual({
      label: "Open",
      href: "/@example.com",
    });
  });

  it("Should shorten full commit hashes and keep the overlap count of each commit", () => {
    const head = "f42a9109d2c4e8b1a7f3c6d5e4b3a2918f7e6d5c";
    const model = branchGraphModel({
      type: "branch_graph",
      branch: "feat/export",
      head,
      commits: [
        {
          id: "s4",
          title: "Add export endpoints",
          author: "Builder",
          status: "conflict",
          sha: head,
          source_sha: "a1b2c3d4e5f6a7b8c9d0a1b2c3d4e5f6a7b8c9d0",
          conflict_count: 2,
        },
      ],
      fallback: { type: "text", text: "Integration history" },
    });
    expect(model.headSha).toBe("f42a910");
    expect(model.commits[0]).toMatchObject({
      sha: "f42a910",
      sourceSha: "a1b2c3d",
      conflictCount: 2,
    });
  });

  it("Should format budget totals as money or compact counts", () => {
    expect(formatBudgetValue(13.8, "usd")).toBe("$13.80");
    expect(formatBudgetValue(1_140_000, "tokens")).toBe("1.14M");
    expect(formatBudgetValue(840_000, "tokens")).toBe("840k");
  });

  it("Should draw a budget remainder as Other only when complete parts fall short of the total", () => {
    expect(budgetMeterModel(SHORT_BUDGET_BLOCK).segments).toEqual([
      expect.objectContaining({ id: "build", value: 20 }),
      expect.objectContaining({ label: "Other", value: 60, formatted: "60", tone: "soft" }),
    ]);
    expect(
      budgetMeterModel(VISUALIZATION_FIXTURES.budget_meter).segments.map(part => part.label)
    ).toEqual(["Building", "Reviewing", "Coordinating"]);
    expect(budgetMeterModel({ ...SHORT_BUDGET_BLOCK, complete: false }).segments).toEqual([
      expect.objectContaining({ id: "build", value: 20 }),
    ]);
  });

  it("Should give the budget remainder an id no supplied part uses", () => {
    const ids = budgetMeterModel({
      ...SHORT_BUDGET_BLOCK,
      segments: [{ id: "budget-other", label: "Building", value: 20, tone: "strong" }],
    }).segments.map(part => part.id);
    expect(ids).toEqual(["budget-other", "budget-other-2"]);
  });

  it("Should drop stage loops to unknown stages or without a positive count", () => {
    const { loops } = stageTrackModel({
      ...STAGE_TRACK_BLOCK,
      loops: [
        { id: "ok", from: "combine", to: "build", count: 1 },
        { id: "gone", from: "combine", to: "nowhere", count: 2 },
        { id: "zero", from: "review", to: "build", count: 0 },
      ],
    });
    expect(loops.map(loop => loop.id)).toEqual(["ok"]);
  });

  it("Should map the span reference to its code and skip spans on unknown lanes", () => {
    const { spans } = criticalPathModel({
      ...CRITICAL_PATH_BLOCK,
      spans: [
        { id: "S1", ref: "S1", label: "Schema", lane: "backend", status: "done" },
        { id: "X", label: "Lost", lane: "missing", status: "queued" },
      ],
    });
    expect(spans).toEqual([
      expect.objectContaining({ id: "S1", code: "S1", label: "Schema", status: "done" }),
    ]);
  });

  it("Should clamp run progress to the unit range", () => {
    expect(runTransitModel({ ...RUN_TRANSIT_BLOCK, progress: 1.4 }).progress).toBe(1);
    expect(runTransitModel({ ...RUN_TRANSIT_BLOCK, progress: -0.2 }).progress).toBe(0);
  });

  it("Should read must-fix findings as blockers", () => {
    expect(findingSeverity("must_fix")).toBe("blocker");
    expect(findingSeverity("blocker")).toBe("blocker");
    expect(findingSeverity("later")).toBe("deferred");
    expect(findingSeverity("style")).toBe("nit");
  });

  it("Should size a node card from its shown name within a cap", () => {
    const queue = (DAG_SHORT_LABEL_BLOCK.nodes ?? []).find(node => node.id === "S5");
    if (!queue) throw new Error("the fixture lost S5");
    const fullName = { id: queue.id, title: queue.title, group: queue.group };

    expect(panelDagNodeWidth(queue)).toBeLessThan(panelDagNodeWidth(fullName));
    expect(panelDagNodeWidth({ id: "a", title: "a".repeat(200) })).toBe(
      panelDagNodeWidth({ id: "b", title: "b".repeat(400) })
    );
  });

  it("Should derive the key path as the longest dependency chain when the wire marks none", () => {
    expect([...panelDagModel(DAG_BLOCK).critical].sort()).toEqual(
      ["S1", "S2", "S4", "S6", "S7", "S9"].sort()
    );
  });
});

describe("visualization block renderers", () => {
  beforeEach(() => {
    vi.spyOn(console, "error").mockImplementation(() => undefined);
  });
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("Should draw the stage track with each stage and its state", () => {
    const { container } = renderBlocks([STAGE_TRACK_BLOCK]);
    const slot = kindSlot(container, "stage_track");
    expect(within(slot).getByRole("button", { name: "Combine: In progress" })).toBeVisible();
    expect(within(slot).getByRole("button", { name: "About progress" })).toBeInTheDocument();
  });

  it("Should draw the critical path with coded spans", () => {
    const { container } = renderBlocks([CRITICAL_PATH_BLOCK]);
    const slot = kindSlot(container, "critical_path");
    expect(
      within(slot).getByRole("button", { name: /^S5 Async export queue runner/ })
    ).toBeInTheDocument();
  });

  it("Should draw the budget meter parts", () => {
    const { container } = renderBlocks([VISUALIZATION_FIXTURES.budget_meter]);
    const slot = kindSlot(container, "budget_meter");
    expect(within(slot).getByRole("list", { name: "Usage parts" })).toHaveTextContent("Building");
  });

  it("Should fill the budget meter to the reported total when the parts fall short", () => {
    const { container } = renderBlocks([SHORT_BUDGET_BLOCK]);
    const slot = kindSlot(container, "budget_meter");
    expect(within(slot).getByRole("list", { name: "Usage parts" })).toHaveTextContent("Other");
    expect(slot.querySelector("meter")).toHaveProperty("value", 80);
  });

  it("Should draw the dependency map", async () => {
    const { container } = renderBlocks([DAG_BLOCK]);
    expect(await screen.findByTestId("dag-canvas")).toBeInTheDocument();
    expect(kindSlot(container, "dag")).toHaveAccessibleName("Parts");
  });

  it("Should draw the lanes with their titles", () => {
    const { container } = renderBlocks([VISUALIZATION_FIXTURES.lanes]);
    expect(kindSlot(container, "lanes")).toHaveTextContent("Conductor");
  });

  it("Should count overlapping work through the replay cursor and report only explicit moves", () => {
    const sendEvent = vi.fn();
    renderBlocks(
      [
        {
          type: "timeline",
          id: "trace",
          replay: true,
          range: { from: 1000, to: 11000 },
          lanes: [
            { id: "a", title: "API" },
            { id: "b", title: "Web" },
          ],
          spans: [
            { lane: "a", from: 2000, to: 7000, tone: "done" },
            { lane: "b", from: 4000, to: 8000, tone: "done" },
            { lane: "a", from: 7000, tone: "working" },
          ],
        },
      ],
      { sendEvent }
    );
    const replay = within(screen.getByRole("region", { name: "Activity replay" }));
    expect(replay.getByRole("img", { name: /1 active, peak 2/ })).toBeVisible();
    expect(sendEvent).not.toHaveBeenCalled();
    fireEvent.click(replay.getByRole("button", { name: "Mid" }));
    expect(replay.getByRole("img", { name: /2 active, peak 2/ })).toBeVisible();
    expect(sendEvent).toHaveBeenLastCalledWith("replay", [
      { block: "trace", at: 6000, live: false },
    ]);
    fireEvent.click(replay.getByRole("button", { name: "Live" }));
    expect(sendEvent).toHaveBeenLastCalledWith("replay", [
      { block: "trace", at: 11000, live: true },
    ]);
  });

  it("Should preview, pin and step between coincident events without moving replay", () => {
    const sendEvent = vi.fn();
    const onOpenSession = vi.fn();
    renderBlocks([ACTIVITY_VIEWS], { sendEvent, onOpenSession });
    const build = screen.getByRole("button", { name: /^API: Build, Failed/ });
    const details = screen.getByRole("region", { name: "Event details" });
    fireEvent.focus(build);
    expect(details).toHaveTextContent("Compiler error");
    expect(details).toHaveTextContent("7s");
    fireEvent.keyDown(build, { key: "ArrowRight" });
    const mark = screen.getByRole("button", { name: /^API: #12/ });
    expect(mark).toHaveFocus();
    fireEvent.keyDown(mark, { key: "Home" });
    expect(build).toHaveFocus();
    fireEvent.click(build);
    fireEvent.blur(build);
    fireEvent.mouseEnter(screen.getByRole("button", { name: /^Web: Review/ }));
    expect(build).toHaveAttribute("aria-pressed", "true");
    expect(details).toHaveTextContent("Build");
    fireEvent.click(within(details).getByRole("button", { name: "Open session" }));
    expect(onOpenSession).toHaveBeenCalledWith("session-api");
    const next = within(details).getByRole("button", { name: "Next event" });
    fireEvent.click(next);
    expect(details).toHaveTextContent("#12");
    fireEvent.click(next);
    expect(details).toHaveTextContent("#13");
    expect(sendEvent).not.toHaveBeenCalled();
    fireEvent.click(within(details).getByRole("button", { name: "Jump here" }));
    expect(sendEvent).toHaveBeenCalledWith("replay", [{ block: "turns", at: 3000, live: false }]);
    expect(screen.queryByRole("button", { name: /^Web: Review/ })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^API: Build, Active/ })).toBeVisible();
    fireEvent.keyDown(within(details).getByRole("button", { name: "Unpin event" }), {
      key: "Escape",
    });
    expect(within(details).getByRole("button", { name: "Pin event" })).toBeVisible();
  });

  it("Should tab through the event set once and move a pin across lanes in time order", async () => {
    const user = userEvent.setup();
    const sendEvent = vi.fn();
    renderBlocks([ACTIVITY_VIEWS], { sendEvent });
    const build = screen.getByRole("button", { name: /^API: Build,/ });
    const review = screen.getByRole("button", { name: /^Web: Review,/ });
    const mark = screen.getByRole("button", { name: /^API: #13,/ });
    const details = within(screen.getByRole("region", { name: "Event details" }));
    const pin = details.getByRole("button", { name: "Pin event" });
    pin.focus();
    await user.tab({ shift: true });
    expect(build).toHaveFocus();
    await user.keyboard("{End}");
    expect(review).toHaveFocus();
    await user.keyboard("{Enter}{ArrowLeft}");
    expect(mark).toHaveFocus();
    expect(mark).toHaveAttribute("aria-pressed", "true");
    await user.tab();
    expect(details.getByRole("button", { name: "Unpin event" })).toHaveFocus();
    await user.tab({ shift: true });
    expect(mark).toHaveFocus();
    await user.keyboard("{Escape}{Home}");
    expect(build).toHaveFocus();
    expect(mark).toHaveAttribute("aria-pressed", "false");
    await user.tab();
    expect(details.getByRole("button", { name: "Pin event" })).toHaveFocus();
    expect(sendEvent).not.toHaveBeenCalled();
  });

  it("Should keep the focused event across refreshes and recover only while the chart owns focus", async () => {
    const user = userEvent.setup();
    const { updateBlocks } = renderBlocks([ACTIVITY_VIEWS]);
    await user.click(screen.getByRole("button", { name: /^API: #13,/ }));
    const earlier = { lane: "web", at: 1500, ref: "11" };
    updateBlocks([withTimeline({ marks: [earlier, ...(ACTIVITY_TIMELINE.marks ?? [])] })]);
    const pinned = screen.getByRole("button", { name: /^API: #13,/ });
    expect(pinned).toHaveFocus();
    expect(pinned).toHaveAttribute("aria-pressed", "true");
    updateBlocks([withTimeline({ marks: [earlier] })]);
    const first = screen.getByRole("button", { name: /^Web: #11,/ });
    expect(first).toHaveFocus();
    expect(first).toHaveAttribute("aria-pressed", "false");
    await user.tab();
    const pin = screen.getByRole("button", { name: "Pin event" });
    expect(pin).toHaveFocus();
    updateBlocks([withTimeline({ marks: [] })]);
    expect(pin).toHaveFocus();
    await user.tab({ shift: true });
    expect(screen.getByRole("button", { name: /^API: Build,/ })).toHaveFocus();
  });

  it("Should inspect roster members from lanes and a selected link without opening a session", async () => {
    const inspectMember = vi.fn();
    const onOpenSession = vi.fn();
    renderBlocks([ACTIVITY_VIEWS], {
      inspectMember,
      memberSessionId: name => (name === "api" ? "session-api" : undefined),
      onOpenSession,
    });
    const lane = screen.getByRole("button", { name: "Inspect API" });
    fireEvent.click(lane);
    expect(inspectMember).toHaveBeenCalledWith("session-api", lane);
    fireEvent.click(screen.getByRole("button", { name: "Graph" }));
    fireEvent.click(await screen.findByRole("button", { name: "Web to API, 5 mentions" }));
    const member = screen.getByRole("button", { name: "Inspect API" });
    fireEvent.click(member);
    expect(inspectMember).toHaveBeenLastCalledWith("session-api", member);
    expect(screen.queryByRole("button", { name: "Inspect Web" })).not.toBeInTheDocument();
    expect(onOpenSession).not.toHaveBeenCalled();
  });

  it("Should open only the pinned turn's own marks and move focus without a replay request", () => {
    const sendEvent = vi.fn();
    renderBlocks([ACTIVITY_VIEWS], { sendEvent });
    fireEvent.click(screen.getByRole("button", { name: /^Web: Review/ }));
    const detail = within(screen.getByRole("region", { name: "Event details" }));
    expect(detail.queryByRole("button", { name: /^Inspect #/ })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /^API: Build/ }));
    fireEvent.click(detail.getByRole("button", { name: /^Inspect #13 at/ }));
    const mark = screen.getByRole("button", { name: /^API: #13/ });
    expect(mark).toHaveFocus();
    expect(mark).toHaveAttribute("aria-pressed", "true");
    expect(sendEvent).not.toHaveBeenCalled();
  });

  it("Should pin each coincident mark even when an explicit ID resembles a duplicate suffix", () => {
    const sendEvent = vi.fn();
    const marks = ["x", "x", "x#1"].map((id, index) => ({
      id,
      ref: String(31 + index),
      lane: "api",
      at: 3000,
    }));
    renderBlocks([withTimeline({ marks })], { sendEvent });
    const buttons = screen.getAllByRole("button", { name: /^API: #3[123],/ });
    expect(buttons).toHaveLength(3);
    const details = screen.getByRole("region", { name: "Event details" });
    for (const [index, button] of buttons.entries()) {
      fireEvent.click(button);
      expect(button).toHaveAttribute("aria-pressed", "true");
      expect(details).toHaveTextContent(`#${index + 31}`);
    }
    expect(sendEvent).not.toHaveBeenCalled();
  });

  it("Should retain a pinned legacy turn across prepends and display its new outcome", () => {
    const turn = { lane: "api", from: 4000, label: "Compile", tone: "working" };
    const { updateBlocks } = renderBlocks([withTimeline({ spans: [turn] })]);
    fireEvent.click(screen.getByRole("button", { name: /^API: Compile,/ }));
    updateBlocks([
      withTimeline({
        spans: [
          { lane: "api", from: 1000, to: 2000, label: "Setup", tone: "done" },
          { ...turn, to: 6500, tone: "failed", detail: "Compiler stopped" },
          { lane: "web", from: 7000, label: "Review", tone: "working" },
        ],
      }),
    ]);
    expect(screen.getByRole("button", { name: /^API: Compile, Failed/ })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    expect(screen.getByRole("region", { name: "Event details" })).toHaveTextContent(
      "Compiler stopped"
    );
  });

  it("Should establish a historical cutoff when jumping to the last mark at the initial cursor", () => {
    const sendEvent = vi.fn();
    renderBlocks(
      [
        withTimeline({
          window: { first: 41, last: 80, total: 125, has_earlier: true },
          marks: [{ ref: "42", lane: "api", at: 11000 }],
        }),
      ],
      { sendEvent }
    );
    const last = screen.getByRole("button", { name: /^API: #42,/ });
    fireEvent.mouseEnter(last);
    fireEvent.click(last);
    fireEvent.click(screen.getByRole("button", { name: "End" }));
    expect(sendEvent).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Jump here" }));
    expect(sendEvent).toHaveBeenCalledExactlyOnceWith("replay", [
      { block: "turns", at: 11000, live: false },
    ]);
  });

  it("Should distinguish a paused replay and the separate event and link windows", async () => {
    const history = { first: 41, last: 80, total: 125, has_earlier: true };
    const graph = {
      type: "graph",
      table_label: "Mentions",
      nodes: ACTIVITY_NODES,
      edges: [{ from: "api", to: "web", weight: 3 }],
      window: { first: 2, last: 2, total: 2, has_earlier: true },
    };
    renderBlocks([
      {
        ...ACTIVITY_VIEWS,
        tabs: [
          {
            id: "lanes",
            title: "Lanes",
            blocks: [{ ...ACTIVITY_TIMELINE, playhead: 5000, window: history }],
          },
          { id: "graph", title: "Graph", blocks: [graph] },
        ],
      },
    ]);
    expect(screen.getByText(/History · Replay .* · 2 lanes · Events 41–80 of 125/)).toBeVisible();
    const views = within(screen.getByRole("group", { name: "Activity view" }));
    fireEvent.click(views.getByRole("button", { name: "Graph" }));
    expect(await screen.findByText("Top links in this window")).toBeVisible();
    expect(screen.getByText(/^Replay .* · Links 2–2 of 2$/)).toBeVisible();
    fireEvent.click(views.getByRole("button", { name: "Table" }));
    expect(screen.getByText(/^Replay .* · Links 2–2 of 2 · 3 mentions$/)).toBeVisible();
  });

  it("Should keep window navigation separate from replay, including at an empty playhead", () => {
    const sendEvent = vi.fn();
    renderBlocks(
      [
        {
          ...ACTIVITY_TIMELINE,
          lanes: [],
          playhead: 1000,
          window: { first: 41, last: 80, total: 125, has_earlier: true },
        },
      ],
      { sendEvent }
    );
    fireEvent.click(screen.getByRole("button", { name: "Earlier" }));
    expect(sendEvent).toHaveBeenLastCalledWith("range", [{ block: "turns", first: 1, last: 40 }]);
    fireEvent.click(screen.getByRole("button", { name: "Later" }));
    expect(sendEvent).toHaveBeenLastCalledWith("range", [{ block: "turns", first: 81, last: 120 }]);
    fireEvent.click(screen.getByRole("button", { name: "End" }));
    expect(sendEvent).toHaveBeenLastCalledWith("replay", [
      { block: "turns", at: 11000, live: true },
    ]);
  });

  it("Should keep the busiest direction distinct from its reply across graph and table", async () => {
    const sendEvent = vi.fn();
    renderBlocks([ACTIVITY_VIEWS], { sendEvent });
    const views = within(screen.getByRole("group", { name: "Activity view" }));
    fireEvent.click(views.getByRole("button", { name: "Graph" }));
    const links = within(await screen.findByRole("region", { name: "Top links" }));
    const busiest = links.getByRole("button", { name: "Web to API, 5 mentions" });
    expect(links.getAllByRole("button")[0]).toBe(busiest);
    fireEvent.click(busiest);
    expect(sendEvent).toHaveBeenLastCalledWith("focus", [
      { block: "links", edge: { from: "web", to: "api" } },
    ]);
    fireEvent.click(views.getByRole("button", { name: "Table" }));
    const table = within(screen.getByRole("table", { name: "Mentions" }));
    expect(table.getByRole("button", { name: "Web" })).toHaveAttribute("aria-pressed", "true");
    const reply = table.getByRole("button", { name: "API" });
    fireEvent.click(reply);
    expect(sendEvent).toHaveBeenLastCalledWith("focus", [
      { block: "links", edge: { from: "api", to: "web" } },
    ]);
    fireEvent.keyDown(reply, { key: "Escape" });
    expect(sendEvent).toHaveBeenLastCalledWith("focus", [{ block: "links" }]);
  });

  it("Should draw the activity log", () => {
    const { container } = renderBlocks([ACTIVITY_LOG_BLOCK]);
    expect(kindSlot(container, "activity_log")).toHaveTextContent("Sent back for a fix");
  });

  it("Should draw the branch graph on its branch", () => {
    const { container } = renderBlocks([VISUALIZATION_FIXTURES.branch_graph]);
    const slot = kindSlot(container, "branch_graph");
    expect(
      within(slot).getByRole("region", { name: /on feat\/billing-export$/ })
    ).toBeInTheDocument();
  });

  it("Should draw the conflict matrix with the open overlap", () => {
    const { container } = renderBlocks([VISUALIZATION_FIXTURES.conflict_matrix]);
    expect(kindSlot(container, "conflict_matrix")).toHaveTextContent("1 conflict open");
  });

  it("Should keep a recorded conflict open when only one of its edits is known", () => {
    const { container } = renderBlocks([
      { ...VISUALIZATION_FIXTURES.conflict_matrix, files: [RECORDED_FILE] },
    ]);
    const slot = kindSlot(container, "conflict_matrix");
    expect(slot).toHaveTextContent("1 conflict open");
    expect(slot).toHaveTextContent("Recorded conflict · other edit unknown");
  });

  it("Should draw the findings", () => {
    const { container } = renderBlocks([VISUALIZATION_FIXTURES.findings]);
    const slot = kindSlot(container, "findings");
    expect(
      within(slot).getByRole("button", { name: /Expired download links return an empty file/ })
    ).toBeInTheDocument();
  });

  it("Should draw the checks with the failed one", () => {
    const { container } = renderBlocks([VISUALIZATION_FIXTURES.checks]);
    const slot = kindSlot(container, "checks");
    expect(within(slot).getByRole("button", { name: /Web type check, Failed/ })).toBeVisible();
  });

  it("Should draw the run transit with an external link in a new tab", () => {
    const { container } = renderBlocks([RUN_TRANSIT_BLOCK]);
    const slot = kindSlot(container, "run_transit");
    expect(
      within(slot).getByRole("progressbar", { name: /^Combined work to Pull request #418/ })
    ).toBeInTheDocument();
    const link = within(slot).getByRole("link", { name: /Open #418/ });
    expect(link).toHaveAttribute("href", "https://github.com/compozy/compozy/pull/418");
    expect(link).toHaveAttribute("target", "_blank");
  });

  it("Should walk the fallback chain of a kind the host does not know", () => {
    renderBlocks([
      {
        type: "future_kind",
        fallback: { ...STAGE_TRACK_BLOCK, title: "Stages from the chain" },
      },
    ]);
    expect(screen.getByRole("region", { name: "Stages from the chain" })).toBeInTheDocument();
  });

  it("Should switch the dependency map to a List with pressed rows and open the node's session", async () => {
    const onOpenSession = vi.fn();
    renderBlocks([DAG_BLOCK], { onOpenSession });
    await screen.findByTestId("dag-canvas");

    const view = screen.getByRole("group", { name: "Parts view" });
    fireEvent.click(within(view).getByRole("button", { name: "List" }));
    expect(within(view).getByRole("button", { name: "List" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );

    const list = screen.getByRole("list", { name: "Parts" });
    const queue = within(list).getByRole("button", { name: /^Queue/ });
    expect(queue).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(queue);
    expect(queue).toHaveAttribute("aria-pressed", "true");

    const detail = screen.getByRole("region", { name: "Queue details" });
    expect(within(detail).getByRole("button", { name: /^Writer/ })).toBeInTheDocument();
    // The plain summary sits on the surface; the producer's detail folds under Technical details.
    expect(within(detail).getByText("Async export queue runner and retry policy")).toBeVisible();
    expect(
      within(detail).queryByText("Async export queue runner and retry policy.")
    ).not.toBeInTheDocument();
    fireEvent.click(within(detail).getByRole("button", { name: "Technical details" }));
    expect(within(detail).getByText("Async export queue runner and retry policy.")).toBeVisible();
    fireEvent.click(within(detail).getByRole("button", { name: "Open session" }));
    expect(onOpenSession).toHaveBeenCalledWith("sess-s5");

    fireEvent.click(within(detail).getByRole("button", { name: "Close Queue details" }));
    expect(screen.queryByRole("region", { name: "Queue details" })).not.toBeInTheDocument();
  });

  it("Should narrow the dependency map to the key path", async () => {
    renderBlocks([{ ...DAG_BLOCK, table_fallback: true }]);
    const keyPath = await screen.findByRole("button", { name: "Key path (6)" });
    expect(keyPath).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(keyPath);
    expect(keyPath).toHaveAttribute("aria-pressed", "true");
    const rows = within(screen.getByRole("list", { name: "Parts" })).getAllByRole("button");
    expect(rows).toHaveLength(6);
  });

  it("Should show each part's short name and keep its full name for the tooltip and detail", async () => {
    renderBlocks([{ ...DAG_SHORT_LABEL_BLOCK, table_fallback: true }]);
    const list = await screen.findByRole("list", { name: "Parts" });
    const queue = within(list).getByRole("button", { name: /^Queue/ });
    expect(within(queue).getByText("Queue")).toHaveAttribute(
      "title",
      "Async export queue runner and retry policy"
    );

    fireEvent.click(queue);
    const detail = screen.getByRole("region", { name: "Queue details" });
    expect(
      within(detail).getByRole("heading", { name: "Async export queue runner and retry policy" })
    ).toBeVisible();
    expect(within(detail).getByRole("button", { name: "Writer" })).toHaveAttribute(
      "title",
      "Streaming CSV and Parquet writer"
    );
  });

  it("Should show short lane names and draw running work to the live edge", () => {
    const lane = {
      id: "s5",
      title: "Async export queue runner and retry policy",
      short_label: "Queue",
    };
    const startedAt = VIZ_FIXTURE_NOW - 60_000;
    const { container } = renderBlocks([
      {
        ...LANES_BLOCK,
        lanes: [lane],
        // An open span: the producer sends no end yet, so `to` equals `from`.
        spans: [{ id: "s5-live", lane: "s5", from: startedAt, to: startedAt, tone: "running" }],
        marks: [],
        arcs: [],
        milestones: [],
      },
    ]);
    const slot = kindSlot(container, "lanes");

    expect(
      within(slot).getByRole("button", {
        name: "Queue, Async export queue runner and retry policy",
      })
    ).toBeInTheDocument();
    expect(
      within(slot).getByRole("button", {
        name: "Async export queue runner and retry policy: running",
      })
    ).toHaveAttribute("data-open", "true");
    for (const label of ["Active", "Done", "Needs you"]) {
      expect(within(slot).getByText(label)).toBeInTheDocument();
    }
  });

  it("Should fold earlier activity behind a disclosure", async () => {
    renderBlocks([ACTIVITY_LOG_BLOCK]);
    const earlier = screen.getByRole("button", { name: "Show earlier activity (3)" });
    expect(screen.queryByText("Approved the build plan and started work")).not.toBeInTheDocument();
    fireEvent.click(earlier);
    expect(await screen.findByText("Approved the build plan and started work")).toBeVisible();
  });
});
