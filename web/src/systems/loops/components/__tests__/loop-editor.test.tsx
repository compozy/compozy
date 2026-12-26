import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  createBrowserHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router";
import {
  act,
  cleanup,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { ReactFlowProvider, useReactFlow, useReactFlowStoreApi } from "@xyflow/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import type { TopbarSlotValue } from "@compozy/ui";

import { storyWorkspaceIds } from "@/storybook/fintech-scenario";
import { worktreeBehindFixture } from "@/systems/workspace/mocks";
import { worktreeHandlers } from "@/systems/workspace/mocks/worktree-handlers";
import { createMswFetch } from "@/test/msw-fetch";
import { resetProfileViews, setProfileView } from "@/systems/profiles";
import { renderWithTopbar } from "@/test/render-with-topbar";
import {
  LOOP_EDITOR_CHROME_STORAGE_KEY,
  loopEditorChromeStore,
} from "../../hooks/use-loop-editor-chrome-state";
import { LoopEditor } from "../editor/loop-editor";
import { LoopEditorCanvas } from "../editor/loop-editor-canvas";
import { LoopEditorToolbar } from "../editor/loop-editor-toolbar";
import { LoopEditorPublishRejectedStrip } from "../editor/loop-editor-publish-rejected-strip";
import { definitionToGraph } from "../../lib/codec";
import {
  EDITOR_NODE_WIDTH,
  editorNodeHeight,
  layoutEditorGraph,
} from "../../lib/loop-editor-layout";
import { releaseTrainDetail } from "../../mocks/fixture-release-train";
import type { LoopDetail } from "../../types";
import { handlers } from "../../mocks";
import {
  PUBLISH_REJECTED_ISSUES,
  fullLifecycleDetail,
  readOnlySourceDetail,
  waitWarningDetail,
} from "../../mocks/fixture-editor-lifecycle";
import {
  loopConfigFixture,
  loopDetailByName,
  loopEffectiveConfigFixture,
} from "../../mocks/fixtures";

const deliveryDetail = loopDetailByName.get("quality-gate-demo")!;

const WS = "ws_default";

function withExecuteTaskParams(params: Record<string, unknown>): LoopDetail {
  const graph = deliveryDetail.definition.graph as unknown as {
    nodes: Record<string, unknown>[];
    edges: unknown;
  };
  return {
    ...deliveryDetail,
    definition: {
      ...deliveryDetail.definition,
      graph: {
        ...graph,
        nodes: graph.nodes.map(node => (node.id === "execute_task" ? { ...node, params } : node)),
      } as LoopDetail["definition"]["graph"],
    },
  };
}

/** Serves one detail fixture while keeping the real linter/publish handlers behind it. */
function detailHandler(detail: LoopDetail) {
  return http.get("/api/workspaces/:workspaceId/loops/:name", () =>
    HttpResponse.json({ loop: detail })
  );
}

function configEnvironmentHandler(mode: "root" | "per_run") {
  return http.get("/api/workspaces/:workspaceId/loops/:name/config", () =>
    HttpResponse.json({
      config: { ...loopConfigFixture, environment: { mode } },
      effective_config: { ...loopEffectiveConfigFixture, environment: { mode } },
    })
  );
}

type PatchedDefinition = {
  graph: { nodes: Record<string, unknown>[] };
  contract: Record<string, unknown>;
};

/** Captures the published definition so a round-trip can be asserted on the real PATCH body. */
function capturePublish(response?: LoopDetail) {
  const captured: { definition: PatchedDefinition | null; expectedVersion?: number | null } = {
    definition: null,
  };
  const handler = http.patch("/api/workspaces/:workspaceId/loops/:name", async ({ request }) => {
    const body = (await request.json()) as {
      definition: PatchedDefinition;
      expected_version?: number | null;
    };
    captured.definition = body.definition;
    captured.expectedVersion = body.expected_version;
    return HttpResponse.json({ loop: response ?? deliveryDetail });
  });
  return { captured, handler };
}

function publishedNode(captured: { definition: PatchedDefinition | null }, id: string) {
  const node = captured.definition?.graph.nodes.find(entry => entry.id === id);
  if (!node) throw new Error(`published node ${id} not found`);
  return node;
}

function renderEditor(
  name = "quality-gate-demo",
  extraHandlers: HttpHandler[] = [],
  topbarIdentity?: Pick<TopbarSlotValue, "crumb" | "crumbs" | "onBack">,
  workspaceId = WS,
  liveDataEnabled = true
) {
  vi.stubGlobal(
    "fetch",
    createMswFetch(() => [...extraHandlers, ...worktreeHandlers, ...handlers])
  );
  const onPublished = vi.fn<(loop: LoopDetail) => void>();
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  renderWithTopbar(
    <QueryClientProvider client={queryClient}>
      <LoopEditor
        workspaceId={workspaceId}
        name={name}
        liveDataEnabled={liveDataEnabled}
        onPublished={onPublished}
        topbarIdentity={topbarIdentity}
      />
    </QueryClientProvider>
  );
  return { onPublished };
}

// Invariant: automatic validation preserves daemon diagnostics and publish gating.
// Owner: the editor component integration; canonical suite: this file.
async function editWithValidationClock(edit: () => void) {
  // The edit replaces the initial mount debounce, which may still use a native timer.
  vi.useFakeTimers({ shouldClearNativeTimers: true });
  try {
    edit();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(400);
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1);
    });
  } finally {
    // RTL's async queries drain a timer after settling, so keep those on real time.
    vi.useRealTimers();
  }
}

function nodeCard(id: string): HTMLElement {
  const cards = screen.getAllByTestId("loop-editor-node");
  const card = cards.find(el => el.getAttribute("data-node-id") === id);
  if (!card) throw new Error(`node card ${id} not found`);
  return card;
}

function expandLinterDock() {
  const toggle = screen.getByTestId("loop-linter-toggle");
  if (toggle.getAttribute("aria-expanded") === "false") {
    fireEvent.click(toggle);
  }
}

function openPaletteRail() {
  const toggle = screen.getByTestId("loop-editor-palette-toggle");
  if (toggle.getAttribute("aria-pressed") === "false") {
    fireEvent.click(toggle);
  }
}

function openInspectorRail() {
  const toggle = screen.getByTestId("loop-editor-inspector-toggle");
  if (toggle.getAttribute("aria-pressed") === "false") {
    fireEvent.click(toggle);
  }
}

describe("LoopEditor", () => {
  beforeEach(() => {
    resetProfileViews();
    window.localStorage.removeItem(LOOP_EDITOR_CHROME_STORAGE_KEY);
    loopEditorChromeStore.trigger.chromeVisibilityChanged({
      palette: false,
      inspector: false,
      dockCollapsed: true,
    });
  });
  afterEach(() => {
    cleanup();
    resetProfileViews();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("Should fit the full graph at 360px and let zoom controls return to the overview", async () => {
    const graph = definitionToGraph(releaseTrainDetail.definition);
    const nodes = layoutEditorGraph(graph.nodes, graph.edges, []).map(node => ({
      ...node,
      selected: node.id === "apply-migration",
      measured: { width: EDITOR_NODE_WIDTH, height: editorNodeHeight(node) },
    }));
    const noop = () => undefined;
    const { result } = renderHook(
      () => ({ flow: useReactFlow(), viewport: useReactFlowStoreApi().viewportStore }),
      {
        wrapper: ({ children }) => (
          <ReactFlowProvider>
            {children}
            <LoopEditorToolbar
              busy={false}
              inspectorOpen
              onAddNode={noop}
              onAutoLayout={noop}
              onSaveLayout={noop}
              onToggleInspector={noop}
              onTogglePalette={noop}
              onViewChange={noop}
              paletteMode="expanded"
              positionsDirty={false}
              view="graph"
            />
            <LoopEditorCanvas
              edges={[]}
              nodes={nodes}
              onConnect={noop}
              onEdgesChange={noop}
              onNodesChange={noop}
              onSelectNode={noop}
              readOnly={false}
              revealSeq={0}
              selectedNodeId="apply-migration"
            />
          </ReactFlowProvider>
        ),
      }
    );
    const { flow, viewport } = result.current;
    act(() => {
      viewport.setState({ width: 360, height: 315 });
      void flow.fitView();
    });
    await waitFor(() => expect(flow.getZoom()).toBeCloseTo(0.4));
    fireEvent.click(screen.getByRole("button", { name: "Fit view" }));
    await waitFor(() => expect(flow.getZoom()).toBeLessThan(0.4));
    const { x, y, zoom } = flow.getViewport();
    const bounds = flow.getNodesBounds(flow.getNodes());
    expect(x + bounds.x * zoom).toBeGreaterThan(0);
    expect(y + bounds.y * zoom).toBeGreaterThan(0);
    expect(x + (bounds.x + bounds.width) * zoom).toBeLessThan(360);
    expect(y + (bounds.y + bounds.height) * zoom).toBeLessThan(315);
    expect(nodeCard("apply-migration")).toHaveAttribute("data-node-selected", "true");
    expect(nodeCard("apply-migration")).toHaveAttribute("data-node-focused", "true");

    fireEvent.click(screen.getByRole("button", { name: "Zoom in" }));
    expect(flow.getZoom()).toBeGreaterThan(zoom);
    expect(flow.getZoom()).toBeLessThan(0.4);
    fireEvent.click(screen.getByRole("button", { name: "Zoom out" }));
    expect(flow.getZoom()).toBeCloseTo(zoom);
  });

  it("Should protect a changed Loop when the user goes back and discard only after confirmation", async () => {
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => [...worktreeHandlers, ...handlers])
    );
    // Browser history runs Back through popstate. Memory history only blocks Push and Replace.
    const originalUrl = window.location.href;
    const originalState = window.history.state;
    window.history.replaceState(null, "", "/");
    const history = createBrowserHistory();
    onTestFinished(() => {
      history.destroy();
      window.history.replaceState(originalState, "", originalUrl);
    });
    history.push("/editor");
    history.flush();
    const root = createRootRoute();
    const list = createRoute({
      getParentRoute: () => root,
      path: "/",
      component: () => <span>Loop list</span>,
    });
    const edit = createRoute({
      getParentRoute: () => root,
      path: "/editor",
      component: () => (
        <LoopEditor workspaceId={WS} name="quality-gate-demo" onPublished={() => history.back()} />
      ),
    });
    const router = createRouter({ routeTree: root.addChildren([list, edit]), history });
    renderWithTopbar(<RouterProvider router={router} />);
    await screen.findByTestId("loop-editor");
    openInspectorRail();
    fireEvent.change(screen.getByRole("textbox", { name: "Goal" }), {
      target: { value: "Unpublished goal" },
    });
    expect(screen.getByTestId("loop-editor-dirty-chip")).toBeInTheDocument();
    act(() => history.back());
    fireEvent.click(await screen.findByRole("button", { name: "Keep editing" }));
    await waitFor(() => expect(window.location.pathname).toBe("/editor"));
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "Keep editing" })).not.toBeInTheDocument()
    );
    expect(screen.getByRole("textbox", { name: "Goal" })).toHaveValue("Unpublished goal");
    act(() => history.back());
    fireEvent.click(await screen.findByRole("button", { name: "Discard changes" }));
    await screen.findByText("Loop list");
    act(() => history.forward());
    await screen.findByTestId("loop-editor");
    expect(screen.queryByTestId("loop-editor-dirty-chip")).not.toBeInTheDocument();
    openInspectorRail();
    fireEvent.change(screen.getByRole("textbox", { name: "Goal" }), {
      target: { value: "Published goal" },
    });
    fireEvent.click(screen.getByTestId("loop-editor-publish"));
    await screen.findByText("Loop list");
    expect(screen.queryByRole("button", { name: "Discard changes" })).not.toBeInTheDocument();
  });

  // Invariant: an editor draft and its publish request belong to one profile/workspace.
  // Owner: the mounted editor and its real query/mutation hooks; canonical suite: this file.
  it("Should replace a foreign profile draft before publishing in the newly selected profile", async () => {
    setProfileView({ kind: "profile", profile: "engineering" });
    const published: { profile: string | null; goal: string }[] = [];
    const detail = http.get("/api/workspaces/:workspaceId/loops/:name", ({ request }) => {
      const profile = new URL(request.url).searchParams.get("profile");
      return HttpResponse.json({
        loop: {
          ...deliveryDetail,
          definition: {
            ...deliveryDetail.definition,
            contract: { ...deliveryDetail.definition.contract, goal: `${profile} baseline` },
          },
        },
      });
    });
    const publish = http.patch("/api/workspaces/:workspaceId/loops/:name", async ({ request }) => {
      const body = (await request.json()) as { definition: { contract: { goal: string } } };
      published.push({
        profile: new URL(request.url).searchParams.get("profile"),
        goal: body.definition.contract.goal,
      });
      return HttpResponse.json({ loop: deliveryDetail });
    });
    renderEditor("quality-gate-demo", [detail, publish]);
    await screen.findByTestId("loop-editor");
    openInspectorRail();
    fireEvent.change(screen.getByRole("textbox", { name: "Goal" }), {
      target: { value: "Engineering draft" },
    });
    expect(screen.getByTestId("loop-editor-dirty-chip")).toBeInTheDocument();
    void act(() => setProfileView({ kind: "profile", profile: "studio" }));
    await waitFor(() =>
      expect(screen.getByRole("textbox", { name: "Goal" })).toHaveValue("studio baseline")
    );
    expect(screen.queryByTestId("loop-editor-dirty-chip")).not.toBeInTheDocument();
    fireEvent.change(screen.getByRole("textbox", { name: "Goal" }), {
      target: { value: "Studio draft" },
    });
    fireEvent.click(screen.getByTestId("loop-editor-publish"));
    await waitFor(() => expect(published).toEqual([{ profile: "studio", goal: "Studio draft" }]));
    void act(() => setProfileView({ kind: "profile", profile: "engineering" }));
    await waitFor(() =>
      expect(screen.getByRole("textbox", { name: "Goal" })).toHaveValue("Engineering draft")
    );
    expect(screen.getByTestId("loop-editor-dirty-chip")).toBeInTheDocument();
  });

  // Regression: a suspended window disables the Loop read; with no data yet the
  // editor used to fall through to "Loop <name> not found" for a Loop that exists.
  it("Should keep waiting, not report a missing Loop, while its window is suspended", async () => {
    renderEditor("quality-gate-demo", [], undefined, WS, false);

    expect(await screen.findByTestId("loop-editor-loading")).toBeInTheDocument();
    expect(screen.queryByTestId("loop-editor-not-found")).not.toBeInTheDocument();
  });

  // Invariant: while the Loop is read the editor shows its own chrome (toolbar, validation bar)
  // in one named status region, made inert: it holds the toolbar's place without offering a
  // control that has no Loop to act on.
  it("Should hold the editor's inert chrome in one named region while the Loop is read", async () => {
    renderEditor("quality-gate-demo", [], undefined, WS, false);

    const region = await screen.findByTestId("loop-editor-loading");
    expect(region).toHaveAttribute("role", "status");
    expect(within(region).getByText("Loading Loop editor")).toBeInTheDocument();
    const inert = region.querySelector("[inert]");
    expect(inert).not.toBeNull();
    expect(inert).toContainElement(within(region).getByTestId("loop-editor-view-graph"));
    expect(inert).toContainElement(within(region).getByText("Validation"));
  });

  it("Should preserve route identity and editor actions in one topbar publication", async () => {
    const onBack = vi.fn();
    const onOpenLoops = vi.fn();
    const onOpenLoop = vi.fn();
    renderEditor("quality-gate-demo", [], {
      onBack,
      crumbs: [
        { id: "loops", label: "Loops", onSelect: onOpenLoops },
        { id: "loop", label: "quality-gate-demo", onSelect: onOpenLoop },
      ],
      crumb: "Editor",
    });

    await screen.findByTestId("loop-editor");
    expect(screen.getByRole("button", { name: "Back one level" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Loops" })).toBeInTheDocument();
    expect(screen.getByText("Editor")).toBeInTheDocument();
    expect(screen.getByTestId("loop-editor-validate")).toBeInTheDocument();
    expect(screen.getByTestId("loop-editor-publish")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Back one level" }));
    expect(onBack).toHaveBeenCalledOnce();
  });

  it("Should open the Contract lane by default and switch to Node when a canvas node is selected", async () => {
    renderEditor();
    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getAllByTestId("loop-editor-node")).toHaveLength(8));
    openInspectorRail();

    expect(screen.getByTestId("loop-editor-tab-contract")).toHaveAttribute("aria-selected", "true");
    expect(screen.getByTestId("loop-editor-contract")).toBeInTheDocument();
    expect(screen.queryByTestId("loop-editor-inspector")).not.toBeInTheDocument();

    fireEvent.click(nodeCard("implement"));
    await waitFor(() =>
      expect(screen.getByTestId("loop-editor-tab-node")).toHaveAttribute("aria-selected", "true")
    );
    expect(
      within(screen.getByTestId("loop-editor-inspector")).getByTestId("loop-inspector-name")
    ).toHaveTextContent("implement");
  });

  it("Should translate the unknown node badge while preserving the draft and DSL overrides", async () => {
    const previous = getLocalePreference();
    const detail = structuredClone(deliveryDetail);
    const graph = detail.definition.graph as unknown as PatchedDefinition["graph"];
    const collect = graph.nodes.find(node => node.id === "collect")!;
    collect.class = "custom-class";
    const prompt = "Run git status --short in {{ .inputs.slug }}";
    try {
      renderEditor("quality-gate-demo", [detailHandler(detail)]);
      await waitFor(() => expect(screen.getAllByTestId("loop-editor-node")).toHaveLength(8));
      fireEvent.click(nodeCard("execute_task"));
      fireEvent.change(await screen.findByTestId("loop-field-prompt"), {
        target: { value: prompt },
      });
      fireEvent.click(screen.getByText("model · allowed_tools · max_turns"));
      fireEvent.change(await screen.findByTestId("loop-field-model"), {
        target: { value: "test-model" },
      });

      fireEvent.click(nodeCard("collect"));
      const inspector = within(screen.getByTestId("loop-editor-inspector"));
      expect(await inspector.findByText("node")).toBeInTheDocument();
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(inspector.getByText("nó")).toBeInTheDocument();
      expect(inspector.getByText("custom-class")).toBeInTheDocument();
      expect(inspector.getByTestId("loop-field-id")).toHaveValue("collect");

      fireEvent.click(nodeCard("execute_task"));
      expect(await screen.findByTestId("loop-field-prompt")).toHaveValue(prompt);
      fireEvent.click(screen.getByText("model · allowed_tools · max_turns"));
      const model = await screen.findByTestId("loop-field-model");
      expect(model).toHaveAccessibleName("model");
      expect(model).toHaveValue("test-model");
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should show the inherited loop environment only on agent-executing node cards", async () => {
    renderEditor("quality-gate-demo", [configEnvironmentHandler("per_run")]);
    await screen.findByTestId("loop-editor");

    await waitFor(() =>
      expect(within(nodeCard("execute_task")).getByText("Per-run · loop default")).toHaveAttribute(
        "data-source",
        "loop-default"
      )
    );
    expect(within(nodeCard("implement")).queryByText(/loop default/)).not.toBeInTheDocument();
  });

  it("E2E-web-12: edits a workspace Loop draft — palette add, inspector swap", async () => {
    renderEditor();
    await screen.findByTestId("loop-editor");
    // The canonical body renders on the canvas.
    await waitFor(() => expect(screen.getAllByTestId("loop-editor-node")).toHaveLength(8));
    expect(screen.queryByText(/Kinds are ToolIDs/)).not.toBeInTheDocument();
    expect(within(nodeCard("execute_task")).getByText("deadline")).toBeInTheDocument();
    expect(within(nodeCard("collect")).queryByText("joins")).not.toBeInTheDocument();
    expect(screen.getByTestId("loop-editor-save")).toBeInTheDocument();
    // No unsaved-changes chip until the definition is edited.
    expect(screen.queryByTestId("loop-editor-dirty-chip")).not.toBeInTheDocument();
    // Adding a node from the palette extends the body, selects it, opens Node lane, and marks dirty.
    openPaletteRail();
    fireEvent.click(screen.getByTestId("loop-palette-item-run-agent"));
    await waitFor(() => expect(screen.getAllByTestId("loop-editor-node")).toHaveLength(9));
    expect(screen.getByTestId("loop-editor-dirty-chip")).toBeInTheDocument();
    await waitFor(() =>
      expect(
        within(screen.getByTestId("loop-editor-inspector")).getByTestId("loop-inspector-name")
      ).toHaveTextContent("run_agent")
    );
  });

  it("Should preserve both nodes when palette additions are dispatched in one event turn", async () => {
    renderEditor();
    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getAllByTestId("loop-editor-node")).toHaveLength(8));

    openPaletteRail();
    fireEvent.click(screen.getByTestId("loop-palette-item-run-agent"));
    fireEvent.click(screen.getByTestId("loop-palette-item-run-agent"));

    await waitFor(() => expect(screen.getAllByTestId("loop-editor-node")).toHaveLength(10));
    expect(nodeCard("run_agent")).toBeInTheDocument();
    expect(nodeCard("run_agent_2")).toBeInTheDocument();
  });

  it("E2E-web-12: swaps the inspector field set when a different node is selected", async () => {
    renderEditor();
    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getAllByTestId("loop-editor-node")).toHaveLength(8));
    fireEvent.click(nodeCard("implement"));
    await waitFor(() =>
      expect(
        within(screen.getByTestId("loop-editor-inspector")).getByTestId("loop-inspector-name")
      ).toHaveTextContent("implement")
    );
    // The fan-out node exposes the max_fan_out knob; a gate node does not.
    expect(screen.getByTestId("loop-field-max_fan_out")).toBeInTheDocument();
    fireEvent.click(nodeCard("review"));
    await waitFor(() =>
      expect(screen.queryByTestId("loop-field-max_fan_out")).not.toBeInTheDocument()
    );
    expect(screen.getByTestId("loop-editor-criteria")).toBeInTheDocument();
  });

  it("E2E-web-13: clearing the positive fan-out bound surfaces a 422 per-node error and disables Publish", async () => {
    renderEditor();
    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getAllByTestId("loop-editor-node")).toHaveLength(8));
    // Publish is enabled on a clean workspace-sourced Loop.
    await waitFor(() => expect(screen.getByTestId("loop-editor-publish")).not.toBeDisabled());
    fireEvent.click(nodeCard("implement"));
    const fanOut = await screen.findByTestId("loop-field-max_fan_out");
    await editWithValidationClock(() => {
      fireEvent.change(fanOut, { target: { value: "0" } });
    });
    // The daemon linter (mock) returns fan_out_unbounded → issue + node badge + gate.
    await waitFor(() =>
      expect(screen.getByTestId("loop-linter-error-count")).toHaveTextContent("1 error")
    );
    expandLinterDock();
    expect(screen.getByTestId("loop-linter-issue")).toHaveTextContent(/positive max_fan_out/i);
    expect(nodeCard("implement")).toHaveAttribute("data-node-error", "true");
    expect(screen.getByTestId("loop-editor-publish")).toBeDisabled();
    // Restoring a positive author bound clears the issue and re-enables Publish. A clean
    // verdict renders NO counter at all (US-028 AC-4) — not "0 issues".
    await editWithValidationClock(() => {
      fireEvent.change(fanOut, { target: { value: "32" } });
    });
    await waitFor(() =>
      expect(screen.queryByTestId("loop-linter-error-count")).not.toBeInTheDocument()
    );
    expect(screen.queryByTestId("loop-linter-warning-count")).not.toBeInTheDocument();
    expect(screen.queryByTestId("loop-linter-issue")).not.toBeInTheDocument();
    expect(screen.getByTestId("loop-editor-publish")).not.toBeDisabled();
    expect(nodeCard("implement")).toHaveAttribute("data-node-error", "false");
  });

  it("E2E-web-13: maps a cycle 422 onto the offending node and reveals it from the dock", async () => {
    const cycleHandler = http.post("/api/workspaces/:workspaceId/loops/:name/validate", () =>
      HttpResponse.json(
        {
          valid: false,
          errors: [
            {
              node_id: "review",
              code: "cycle_detected",
              message: "review is part of a cycle.",
              severity: "error",
            },
          ],
        },
        { status: 422 }
      )
    );
    renderEditor("quality-gate-demo", [cycleHandler]);
    await screen.findByTestId("loop-editor");
    fireEvent.click(screen.getByTestId("loop-editor-validate"));
    await waitFor(() => expect(nodeCard("review")).toHaveAttribute("data-node-error", "true"));
    expect(screen.getByTestId("loop-editor-publish")).toBeDisabled();
    // Reveal node selects it in the inspector.
    expandLinterDock();
    fireEvent.click(screen.getByTestId("loop-linter-reveal"));
    await waitFor(() =>
      expect(
        within(screen.getByTestId("loop-editor-inspector")).getByTestId("loop-inspector-name")
      ).toHaveTextContent("review")
    );
  });

  it("E2E-web-13: maps a publish (PATCH) 422 per-node error back onto nodes, not just a banner", async () => {
    // A publish 422 must badge its own offending nodes (task-22 MUST), like validate does.
    const reject = http.patch("/api/workspaces/:workspaceId/loops/:name", () =>
      HttpResponse.json(
        {
          valid: false,
          errors: [
            {
              node_id: "verify",
              code: "verdict_policy_requires_judge",
              message: "verify: fixed_passes gate needs a judge or human criterion.",
              severity: "error",
            },
          ],
        },
        { status: 422 }
      )
    );
    renderEditor("quality-gate-demo", [reject]);
    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getByTestId("loop-editor-publish")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("loop-editor-publish"));
    // The rejected node is badged from the publish response itself.
    await waitFor(() => expect(nodeCard("verify")).toHaveAttribute("data-node-error", "true"));
    expect(screen.getByTestId("loop-editor-publish-error")).toHaveTextContent(
      /1 issue to resolve/i
    );
    expect(screen.getByTestId("loop-editor-publish-error")).toHaveAttribute("role", "alert");
    expandLinterDock();
    expect(screen.getByTestId("loop-linter-issue")).toHaveTextContent(/needs a judge/i);
    // The publish verdict now gates further publishes (an unattributed code fails safe).
    expect(screen.getByTestId("loop-editor-publish")).toBeDisabled();
  });

  it("Should keep the id input focused while renaming a node character-by-character", async () => {
    renderEditor();
    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getAllByTestId("loop-editor-node")).toHaveLength(8));
    fireEvent.click(nodeCard("collect"));
    const idInput = (await screen.findByTestId("loop-field-id")) as HTMLInputElement;
    idInput.focus();
    fireEvent.change(idInput, { target: { value: "collect2" } });
    // The node is renamed everywhere...
    await waitFor(() =>
      expect(
        screen
          .getAllByTestId("loop-editor-node")
          .some(el => el.getAttribute("data-node-id") === "collect2")
      ).toBe(true)
    );
    // ...and the id input did not remount (focus survives), so multi-char renames are usable.
    expect(screen.getByTestId("loop-field-id")).toHaveFocus();
  });

  it("Should show an 'unavailable' dock state (not a stale pass) when validate can't reach the daemon", async () => {
    const downValidate = http.post("/api/workspaces/:workspaceId/loops/:name/validate", () =>
      HttpResponse.json({ error: "linter offline" }, { status: 500 })
    );
    renderEditor("quality-gate-demo", [downValidate]);
    await screen.findByTestId("loop-editor");
    // The mount auto-validate fails → the dock reports unavailable instead of "all pass".
    await waitFor(() =>
      expect(screen.getByTestId("loop-linter-count")).toHaveTextContent("Unavailable")
    );
    expandLinterDock();
    expect(screen.getByTestId("loop-linter-unavailable")).toBeInTheDocument();
    // Header stays truthful — unavailable, never a claimed pass.
    expect(screen.getByTestId("loop-linter-count")).toHaveTextContent("Unavailable");
  });

  it("E2E-web-14: Graph/DSL toggle renders compozy.loop/v1 and highlights the offending field", async () => {
    renderEditor();
    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getAllByTestId("loop-editor-node")).toHaveLength(8));
    // Clear the positive author bound to produce an offending field, then flip to the DSL view.
    fireEvent.click(nodeCard("implement"));
    fireEvent.change(await screen.findByTestId("loop-field-max_fan_out"), {
      target: { value: "0" },
    });
    await waitFor(() =>
      expect(screen.getByTestId("loop-linter-error-count")).toHaveTextContent("1 error")
    );
    fireEvent.click(screen.getByTestId("loop-editor-view-dsl"));
    expect(screen.getByTestId("loop-editor-view-dsl")).toHaveAttribute("aria-pressed", "true");
    const dsl = await screen.findByTestId("loop-editor-dsl");
    expect(dsl).toHaveTextContent("compozy.loop/v1");
    const highlighted = [...dsl.querySelectorAll('[data-highlighted="true"]')];
    expect(highlighted.some(line => /max_fan_out/.test(line.textContent ?? ""))).toBe(true);
  });

  it("E2E-web-14: renders the read-only Start summary chips from the definition start[]", async () => {
    renderEditor();
    await screen.findByTestId("loop-editor");
    const summary = await screen.findByTestId("loop-editor-start-summary");
    expect(summary).toHaveTextContent("manual");
    expect(summary).toHaveTextContent("schedule");
  });

  it("E2E-web-15/16: publishes the fork (expected_version), bumps the version, and continues to run", async () => {
    let patchBody: { expected_version?: number | null } | null = null;
    const capture = http.patch("/api/workspaces/:workspaceId/loops/:name", async ({ request }) => {
      patchBody = (await request.json()) as { expected_version?: number | null };
      return HttpResponse.json({
        loop: {
          ...deliveryDetail,
          version: 5,
          definition: {
            ...deliveryDetail.definition,
            meta: { name: "quality-gate-demo", version: 5, catalog: {} },
          },
        },
      });
    });
    const { onPublished } = renderEditor("quality-gate-demo", [capture]);
    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getByTestId("loop-editor-version")).toHaveTextContent("v4"));
    openPaletteRail();
    fireEvent.click(screen.getByTestId("loop-palette-item-collect"));
    fireEvent.click(screen.getByTestId("loop-editor-publish"));
    await waitFor(() => expect(onPublished).toHaveBeenCalledTimes(1));
    expect(patchBody).toEqual(expect.objectContaining({ expected_version: 4 }));
    expect(onPublished.mock.calls[0][0].version).toBe(5);
    // The published version replaces the draft version and clears the dirty chip.
    await waitFor(() => expect(screen.getByTestId("loop-editor-version")).toHaveTextContent("v5"));
    expect(screen.queryByTestId("loop-editor-dirty-chip")).not.toBeInTheDocument();
  });

  it("Should publish contract edits including an intentionally cleared goal with CAS", async () => {
    let patchBody: {
      definition?: { contract?: { goal?: string; definition_of_done?: string } };
      expected_version?: number | null;
    } | null = null;
    const capture = http.patch("/api/workspaces/:workspaceId/loops/:name", async ({ request }) => {
      patchBody = (await request.json()) as typeof patchBody;
      return HttpResponse.json({ loop: deliveryDetail });
    });
    renderEditor("quality-gate-demo", [capture]);

    await screen.findByTestId("loop-editor");
    openInspectorRail();
    fireEvent.change(screen.getByRole("textbox", { name: "Goal" }), {
      target: { value: "" },
    });
    fireEvent.change(screen.getByRole("textbox", { name: "Definition of done" }), {
      target: { value: "The release evidence is recorded." },
    });
    expect(screen.getByTestId("loop-editor-dirty-chip")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("loop-editor-publish"));

    await waitFor(() => expect(patchBody).not.toBeNull());
    expect(patchBody).toEqual(
      expect.objectContaining({
        expected_version: 4,
        definition: expect.objectContaining({
          contract: expect.objectContaining({
            goal: "",
            definition_of_done: "The release evidence is recorded.",
          }),
        }),
      })
    );
  });

  it("Should author child config overrides and publish typed JSON unchanged", async () => {
    const { captured, handler } = capturePublish();
    renderEditor("quality-gate-demo", [handler, detailHandler(fullLifecycleDetail)]);

    await screen.findByTestId("loop-editor");
    fireEvent.click(nodeCard("release_notes"));
    fireEvent.change(await screen.findByTestId("loop-field-config_overrides"), {
      target: {
        value: JSON.stringify({
          iteration_cap: 4,
          budget_tokens: 250000,
          runtime_rules: [
            {
              match: { type: "frontend" },
              runtime: { provider: "cursor", model: "grok-4.6" },
            },
          ],
        }),
      },
    });

    expect(screen.getByTestId("loop-editor-dirty-chip")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("loop-editor-publish"));
    await waitFor(() => expect(captured.definition).not.toBeNull());

    expect(publishedNode(captured, "release_notes").params).toMatchObject({
      config_overrides: {
        iteration_cap: 4,
        budget_tokens: 250000,
        runtime_rules: [
          {
            match: { type: "frontend" },
            runtime: { provider: "cursor", model: "grok-4.6" },
          },
        ],
      },
    });
  });

  it("Should preserve field edits while automatic validation is pending", async () => {
    // Invariant: background validation never disables authoring or loses typed fields.
    // Owner: editor interaction. Canonical suite: this component suite.
    let releaseValidation!: () => void;
    const validationPending = new Promise<void>(resolve => {
      releaseValidation = resolve;
    });
    const validationStarted = vi.fn();
    const validateHandler = http.post(
      "/api/workspaces/:workspaceId/loops/:name/validate",
      async () => {
        validationStarted();
        await validationPending;
        return HttpResponse.json({ valid: true, errors: [] });
      }
    );
    const { captured, handler } = capturePublish();
    renderEditor("quality-gate-demo", [validateHandler, handler]);
    try {
      await screen.findByTestId("loop-editor");
      fireEvent.click(nodeCard("execute_task"));
      await waitFor(() => expect(validationStarted).toHaveBeenCalled());
      const attempts = screen.getByTestId("loop-field-max_attempts");
      expect(attempts).not.toBeDisabled();
      fireEvent.change(attempts, { target: { value: "3" } });
      fireEvent.change(screen.getByTestId("loop-field-backoff_base"), {
        target: { value: "20s" },
      });
      expect(attempts).toHaveValue(3);
    } finally {
      releaseValidation();
    }
    await waitFor(() => expect(screen.getByTestId("loop-editor-publish")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("loop-editor-publish"));
    await waitFor(() => expect(captured.definition).not.toBeNull());
    expect(publishedNode(captured, "execute_task")).toMatchObject({
      retry: { max_attempts: 3, backoff: { base: "20s" } },
    });
  });

  it("WT-005: carries the whole Spec 1 grammar through edit → PATCH → reopen unchanged", async () => {
    const { captured, handler } = capturePublish();
    renderEditor("quality-gate-demo", [handler, detailHandler(fullLifecycleDetail)]);
    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getAllByTestId("loop-editor-node")).toHaveLength(10));

    // Reopen fidelity: the persisted envelope is what the inspector shows.
    fireEvent.click(nodeCard("execute_task"));
    const deadline = (await screen.findByTestId("loop-field-deadline")) as HTMLInputElement;
    expect(deadline.value).toBe("2h");
    expect((screen.getByTestId("loop-field-max_attempts") as HTMLInputElement).value).toBe("3");
    expect((screen.getByTestId("loop-field-backoff_base") as HTMLInputElement).value).toBe("30s");
    expect((screen.getByTestId("loop-field-result_failure_field") as HTMLInputElement).value).toBe(
      "err"
    );
    expect(screen.getByTestId("loop-field-on_error_allow_fail")).toBeChecked();

    // One real edit through the UI, then publish.
    fireEvent.change(deadline, { target: { value: "4h" } });
    await waitFor(() => expect(screen.getByTestId("loop-editor-dirty-chip")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("loop-editor-publish")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("loop-editor-publish"));
    await waitFor(() => expect(captured.definition).not.toBeNull());

    const execute = publishedNode(captured, "execute_task");
    expect(execute).toMatchObject({
      deadline: "4h",
      retry: {
        max_attempts: 3,
        backoff: { base: "30s", max: "5m" },
        non_retryable: ["tool_invalid_input"],
      },
      result_contract: { failure_field: "err", message_field: "err.message" },
      on_error: {
        allow_fail: true,
        effects: [{ tool: "compozy__task_list", with: { scope: "workspace" } }],
      },
      on_retry: [{ emit: { kind: "task_retrying" } }],
      on_quarantine: [{ tool: "compozy__task_list", with: { scope: "workspace" } }],
    });
    // The retired `retry.max` key is never authored.
    expect(execute.retry).not.toHaveProperty("max");

    expect(publishedNode(captured, "await_deploy_ack").params).toMatchObject({
      event: { kind: "task_status_changed" },
      expect: { type: "object", required: ["deploy_id"] },
      ahead_arrival: "consume_on_entry",
      expires: { after: "24h", route: "release_notes" },
    });
    expect(publishedNode(captured, "release_notes")).toMatchObject({
      on_parent_close: "terminate",
    });
    expect(captured.definition?.contract).toMatchObject({
      on_failed: [{ tool: "compozy__task_list", with: { scope: "workspace" } }],
      on_canceled: [{ emit: { kind: "delivery_canceled" } }],
    });

    expect(execute).not.toHaveProperty("on_success");
    expect(execute).not.toHaveProperty("on_pause");
    expect(execute).not.toHaveProperty("on_timeout");
    expect(execute).not.toHaveProperty("on_cancel");
    expect(captured.definition?.contract).not.toHaveProperty("on_done");
    expect(captured.definition?.contract).not.toHaveProperty("on_noop");
  });

  it("WT-006: lets the daemon's named diagnostic gate Publish for on_error", async () => {
    renderEditor("quality-gate-demo", [detailHandler(fullLifecycleDetail)]);
    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getByTestId("loop-editor-publish")).not.toBeDisabled());

    // Declaring a route ALONGSIDE the already-authored allow_fail is the EC-1 contradiction.
    fireEvent.click(nodeCard("execute_task"));
    const route = await screen.findByTestId("loop-field-on_error_route");
    await editWithValidationClock(() => {
      fireEvent.change(route, { target: { value: "collect" } });
    });

    // The gate is the daemon's verdict, surfaced by its own code — not a client-side rule.
    await waitFor(() => expect(screen.getByTestId("loop-linter-error-count")).toBeInTheDocument());
    expandLinterDock();
    // The code stays reachable as the issue line's tooltip, not as on-screen copy.
    expect(
      within(screen.getByTestId("loop-linter-dock")).getByTitle("error_route_conflict")
    ).toBeInTheDocument();
    expect(screen.getByTestId("loop-editor-publish")).toBeDisabled();

    // Resolving it to a single absorption mode clears the gate.
    await editWithValidationClock(() => {
      fireEvent.click(screen.getByTestId("loop-field-on_error_allow_fail"));
    });
    await waitFor(() =>
      expect(screen.queryByTestId("loop-linter-error-count")).not.toBeInTheDocument()
    );
    expect(screen.getByTestId("loop-editor-publish")).not.toBeDisabled();
  });

  it("WT-006: builds each effect entry as emit XOR tool instead of validating it after the fact", async () => {
    const { captured, handler } = capturePublish();
    renderEditor("quality-gate-demo", [handler, detailHandler(fullLifecycleDetail)]);
    await screen.findByTestId("loop-editor");
    fireEvent.click(nodeCard("execute_task"));
    fireEvent.click(await screen.findByRole("button", { name: /^Reactions/ }));

    // The authored on_retry row is an emit; switching its shape must REPLACE the variant.
    const shape = await screen.findByTestId("loop-field-on_retry-shape-0");
    fireEvent.change(screen.getByTestId("loop-field-on_retry-payload-0"), {
      target: { value: '{"ticket":128}' },
    });
    fireEvent.change(shape, { target: { value: "tool" } });
    await waitFor(() =>
      expect(screen.getByTestId("loop-field-on_retry-row")).toHaveAttribute("data-shape", "tool")
    );
    expect(screen.getByTestId("loop-field-on_retry-with-0")).toHaveValue("");

    await waitFor(() => expect(screen.getByTestId("loop-editor-publish")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("loop-editor-publish"));
    await waitFor(() => expect(captured.definition).not.toBeNull());

    const onRetry = publishedNode(captured, "execute_task").on_retry as Record<string, unknown>[];
    // Exactly one variant survives — never `{emit, tool}`, which the linter rejects.
    expect(onRetry[0]).toHaveProperty("tool");
    expect(onRetry[0]).not.toHaveProperty("emit");
  });

  it("WT-007: keeps Publish enabled on a warning-only verdict and shows the warning", async () => {
    renderEditor("quality-gate-demo", [detailHandler(waitWarningDetail)]);
    await screen.findByTestId("loop-editor");

    // `wait_expiry_without_path` is a real daemon warning: visible, never a gate.
    await waitFor(() =>
      expect(screen.getByTestId("loop-linter-warning-count")).toHaveTextContent("1 warning")
    );
    expect(screen.queryByTestId("loop-linter-error-count")).not.toBeInTheDocument();
    expect(screen.getByTestId("loop-editor-publish")).not.toBeDisabled();
    expandLinterDock();
    const row = screen.getByTestId("loop-linter-issue");
    expect(row).toHaveAttribute("data-severity", "warning");
    expect(within(row).getByTitle("wait_expiry_without_path")).toBeInTheDocument();
  });

  it("WT-008: keeps a read-only definition immutable through every authoring path", async () => {
    let forkBody: { fork_from_name?: string } | null = null;
    let forked = false;
    const fork = http.post("/api/workspaces/:workspaceId/loops", async ({ request }) => {
      forkBody = (await request.json()) as typeof forkBody;
      forked = true;
      return HttpResponse.json({ loop: deliveryDetail }, { status: 201 });
    });
    const detail = http.get("/api/workspaces/:workspaceId/loops/:name", () =>
      HttpResponse.json({ loop: forked ? deliveryDetail : readOnlySourceDetail })
    );
    renderEditor("quality-gate-demo", [fork, detail]);
    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getAllByTestId("loop-editor-node")).toHaveLength(8));

    expect(screen.getByTestId("loop-editor-readonly-strip")).toHaveTextContent(
      /read-only marketplace source/i
    );
    expect(screen.getByTestId("loop-editor-version")).toHaveTextContent("v1 · Built-in");
    fireEvent.contextMenu(nodeCard("implement"));
    expect(await screen.findByText("Read-only definition")).toBeInTheDocument();
    for (const verb of ["duplicate", "copy", "paste", "rename", "delete"]) {
      expect(screen.queryByTestId(`loop-node-menu-${verb}`)).not.toBeInTheDocument();
    }
    fireEvent.keyDown(document, { key: "Escape" });

    // Every mutation path is CLOSED, not merely decorated with a notice.
    openPaletteRail();
    fireEvent.click(screen.getByTestId("loop-palette-item-run-agent"));
    openInspectorRail();
    const goal = screen.getByRole("textbox", { name: "Goal" }) as HTMLTextAreaElement;
    const goalBefore = goal.value;
    fireEvent.change(goal, { target: { value: "rewritten" } });
    fireEvent.click(nodeCard("implement"));
    const fanOut = (await screen.findByTestId("loop-field-max_fan_out")) as HTMLInputElement;
    fireEvent.change(fanOut, { target: { value: "80" } });

    expect(screen.getAllByTestId("loop-editor-node")).toHaveLength(8);
    expect(goal.value).toBe(goalBefore);
    expect(fanOut.value).toBe("64");
    expect(screen.queryByTestId("loop-editor-dirty-chip")).not.toBeInTheDocument();
    expect(screen.getByTestId("loop-editor-version")).toHaveTextContent("v1");

    // Publish is illegal; Validate never writes, so it stays available; Fork is the one verb.
    expect(screen.getByTestId("loop-editor-publish")).toBeDisabled();
    expect(screen.getByTestId("loop-editor-validate")).not.toBeDisabled();
    fireEvent.click(screen.getByTestId("loop-editor-fork"));
    await waitFor(() => expect(forkBody).not.toBeNull());
    expect(forkBody).toEqual({ fork_from_name: "quality-gate-demo" });
    await waitFor(() =>
      expect(screen.queryByTestId("loop-editor-readonly-strip")).not.toBeInTheDocument()
    );
    expect(screen.getByTestId("loop-editor-publish")).not.toBeDisabled();
  });

  it("WT-008: shows every returned issue on a publish 422 and never advances the version", async () => {
    const reject = http.patch("/api/workspaces/:workspaceId/loops/:name", () =>
      HttpResponse.json({ valid: false, errors: PUBLISH_REJECTED_ISSUES }, { status: 422 })
    );
    renderEditor("quality-gate-demo", [reject]);
    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getByTestId("loop-editor-version")).toHaveTextContent("v4"));
    await waitFor(() => expect(screen.getByTestId("loop-editor-publish")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("loop-editor-publish"));

    const strip = await screen.findByTestId("loop-editor-publish-error");
    expect(strip).toHaveAttribute("role", "alert");
    expect(strip).toHaveTextContent(/2 issues to resolve/i);
    expect(strip).toHaveTextContent(/422 · expected_version v4 kept/i);
    // Matching revision: the dock owns the issue list; the strip does not duplicate it.
    expect(within(strip).queryByTestId("loop-editor-publish-error-issue")).not.toBeInTheDocument();
    expandLinterDock();
    const dockIssues = screen.getAllByTestId("loop-linter-issue");
    expect(dockIssues).toHaveLength(2);
    expect(within(dockIssues[0]!).getByTitle("fan_out_unbounded")).toBeInTheDocument();
    expect(within(dockIssues[1]!).getByTitle("error_route_conflict")).toBeInTheDocument();
    // Nothing was saved: the compare-and-swap version pill is unchanged.
    expect(screen.getByTestId("loop-editor-version")).toHaveTextContent("v4");
  });

  it("Should show that the editor version was kept when a rejection has no issue list", () => {
    render(
      <LoopEditorPublishRejectedStrip
        failureKind="rejected"
        issues={[]}
        message="Publish rejected"
        version={4}
      />
    );
    const strip = screen.getByTestId("loop-editor-publish-error");
    expect(strip).toHaveTextContent("422 · expected_version v4 kept");
  });

  it("Should render a transport failure without a 422 status claim", () => {
    render(
      <LoopEditorPublishRejectedStrip
        failureKind="transport"
        issues={[]}
        message="publish unavailable"
        version={4}
      />
    );
    const strip = screen.getByTestId("loop-editor-publish-error");
    expect(strip).toHaveTextContent("publish unavailable");
    expect(strip).not.toHaveTextContent("422");
    expect(strip).not.toHaveTextContent("expected_version");
  });

  it("Should list publish issues on the strip only when the dock is stale", () => {
    render(
      <LoopEditorPublishRejectedStrip
        dockStale
        issues={PUBLISH_REJECTED_ISSUES}
        message="Publish rejected — 2 issues to resolve."
        version={4}
      />
    );
    expect(screen.getAllByTestId("loop-editor-publish-error-issue")).toHaveLength(2);
  });

  it("Should publish the first edit of a version-zero workspace Loop with explicit CAS", async () => {
    let patchBody: {
      definition?: { meta?: { version?: number } };
      expected_version?: number | null;
    } | null = null;
    const versionZeroDetail: LoopDetail = {
      ...deliveryDetail,
      version: 0,
      definition: {
        ...deliveryDetail.definition,
        meta: { ...deliveryDetail.definition.meta, version: undefined },
      },
    };
    const loadFork = http.get("/api/workspaces/:workspaceId/loops/:name", () =>
      HttpResponse.json({ loop: versionZeroDetail })
    );
    const publish = http.patch("/api/workspaces/:workspaceId/loops/:name", async ({ request }) => {
      patchBody = (await request.json()) as typeof patchBody;
      return HttpResponse.json({
        loop: {
          ...versionZeroDetail,
          version: 1,
          definition: {
            ...versionZeroDetail.definition,
            meta: { ...versionZeroDetail.definition.meta, version: 1 },
          },
        },
      });
    });
    const { onPublished } = renderEditor("quality-gate-demo", [loadFork, publish]);

    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getByTestId("loop-editor-version")).toHaveTextContent("v0"));
    openPaletteRail();
    fireEvent.click(screen.getByTestId("loop-palette-item-collect"));
    fireEvent.click(screen.getByTestId("loop-editor-publish"));

    await waitFor(() => expect(onPublished).toHaveBeenCalledTimes(1));
    expect(patchBody).toEqual(
      expect.objectContaining({
        expected_version: 0,
        definition: expect.objectContaining({
          meta: expect.objectContaining({ version: 0 }),
        }),
      })
    );
    expect(onPublished.mock.calls[0][0].version).toBe(1);
  });

  it("Should preserve an API-authored directory as read-only through an unrelated publish", async () => {
    const { captured, handler } = capturePublish();
    renderEditor("quality-gate-demo", [
      handler,
      detailHandler(
        withExecuteTaskParams({
          environment: { mode: "directory", directory: "packages/{{ .inputs.slug }}" },
        })
      ),
    ]);
    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getAllByTestId("loop-editor-node")).toHaveLength(8));
    fireEvent.click(nodeCard("execute_task"));
    await screen.findByTestId("loop-field-environment");
    expect(screen.getByRole("button", { name: "Directory (read-only)" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    expect(screen.queryByRole("button", { name: "Per-run" })).not.toBeInTheDocument();
    const directory = screen.getByTestId("loop-field-environment-directory");
    expect(directory).toHaveValue("packages/{{ .inputs.slug }}");
    expect(directory).toHaveAttribute("readonly");

    fireEvent.change(screen.getByTestId("loop-field-deadline"), {
      target: { value: "4h" },
    });
    await waitFor(() => expect(screen.getByTestId("loop-editor-publish")).not.toBeDisabled());
    fireEvent.click(screen.getByTestId("loop-editor-publish"));
    await waitFor(() => expect(captured.definition).not.toBeNull());
    expect(publishedNode(captured, "execute_task")).toMatchObject({
      deadline: "4h",
      params: {
        environment: { mode: "directory", directory: "packages/{{ .inputs.slug }}" },
      },
    });
  });

  it("Should pick a ready worktree for a node environment override", async () => {
    renderEditor(
      "quality-gate-demo",
      [
        configEnvironmentHandler("root"),
        detailHandler(
          withExecuteTaskParams({
            environment: { mode: "worktree", worktree_ref: worktreeBehindFixture.id },
          })
        ),
      ],
      undefined,
      storyWorkspaceIds.hq
    );
    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getAllByTestId("loop-editor-node")).toHaveLength(8));
    fireEvent.click(nodeCard("execute_task"));
    await screen.findByTestId("loop-field-environment-ref");
    expect(
      screen.getByText("Overrides the loop default (Workspace root) for this node.")
    ).toBeInTheDocument();
    expect(screen.getByText("auth-refresh")).toBeInTheDocument();

    fireEvent.click(screen.getByTestId("loop-field-environment-ref"));
    await waitFor(() => expect(screen.getAllByText("payments-retry").length).toBeGreaterThan(0));
    expect(screen.queryByText("hotfix-cors")).not.toBeInTheDocument();
    expect(screen.queryByText("docs-refresh")).not.toBeInTheDocument();
  });

  it("Should mark a retired cwd node invalid with the daemon's message", async () => {
    const cwdHandler = http.post("/api/workspaces/:workspaceId/loops/:name/validate", () =>
      HttpResponse.json(
        {
          valid: false,
          errors: [
            {
              node_id: "execute_task",
              code: "environment_cwd_removed",
              message: "params.cwd is retired; use params.environment.directory",
              severity: "error",
            },
          ],
        },
        { status: 422 }
      )
    );
    renderEditor("quality-gate-demo", [
      cwdHandler,
      detailHandler(withExecuteTaskParams({ cwd: "packages/api" })),
    ]);
    await screen.findByTestId("loop-editor");
    await waitFor(() => expect(screen.getByTestId("loop-linter-error-count")).toBeInTheDocument());
    fireEvent.click(nodeCard("execute_task"));
    const field = (await screen.findByTestId("loop-field-environment")).closest(
      '[data-slot="loop-node-environment-field"]'
    );
    expect(field).toHaveAttribute("data-invalid", "");
    expect(field).not.toHaveAttribute("data-mode");
    expect(field).toHaveTextContent("params.cwd is retired; use params.environment.directory");
  });
});

// Invariant: route/ask/strategy edits survive the Graph/DSL round-trip, and clearing
// the route default reports the owning linter error. Component owner: LoopEditor.
describe("LoopEditor graph grammar", () => {
  beforeEach(() => {
    // jsdom supplies no layout and the global ResizeObserver is inert. React Flow
    // intentionally hides nodes until measurement; provide only that browser I/O.
    vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(190);
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(100);
    vi.stubGlobal(
      "DOMMatrixReadOnly",
      class {
        m22 = 1;
      }
    );
    vi.stubGlobal(
      "ResizeObserver",
      class implements ResizeObserver {
        constructor(private readonly callback: ResizeObserverCallback) {}
        observe(target: Element) {
          queueMicrotask(() =>
            this.callback(
              [
                {
                  target,
                  contentRect: new DOMRectReadOnly(0, 0, 190, 100),
                  borderBoxSize: [],
                  contentBoxSize: [],
                  devicePixelContentBoxSize: [],
                },
              ],
              this
            )
          );
        }
        unobserve() {}
        disconnect() {}
      }
    );
    window.localStorage.removeItem(LOOP_EDITOR_CHROME_STORAGE_KEY);
    loopEditorChromeStore.trigger.chromeVisibilityChanged({
      palette: false,
      inspector: false,
      dockCollapsed: true,
    });
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("E2E-029: editor grammar round-trips and reports a missing route default", async () => {
    // ChromeCalmDefault uses these exact args and detail/loop handlers.
    const { RELEASE_TRAIN_LOOP_NAME, releaseTrainDetail } = await import("../../mocks");
    renderEditor(RELEASE_TRAIN_LOOP_NAME, [detailHandler(releaseTrainDetail)]);
    expect(await screen.findByTestId("loop-editor")).toBeVisible();
    openPaletteRail();

    fireEvent.click(screen.getByTestId("loop-palette-item-route"));
    fireEvent.change(screen.getByTestId("loop-field-id"), { target: { value: "decision_route" } });
    fireEvent.click(screen.getByTestId("loop-palette-item-ask"));
    fireEvent.change(screen.getByTestId("loop-field-id"), {
      target: { value: "release_approval" },
    });
    fireEvent.change(screen.getByTestId("loop-field-ask_prompt"), {
      target: { value: "Approve the release regions?" },
    });
    fireEvent.change(screen.getByTestId("loop-field-ask_expect"), {
      target: {
        value:
          '{"type":"object","required":["approved"],"properties":{"approved":{"type":"boolean"}}}',
      },
    });

    fireEvent.click(nodeCard("decision_route"));
    fireEvent.change(await screen.findByTestId("loop-route-default"), {
      target: { value: "release_approval" },
    });
    fireEvent.click(nodeCard("rollout"));
    fireEvent.change(await screen.findByTestId("loop-field-bind_as"), {
      target: { value: "artifact" },
    });
    fireEvent.click(screen.getByTestId("loop-strategy-kind-race"));
    fireEvent.click(screen.getByTestId("loop-strategy-kind-best_effort"));
    fireEvent.change(screen.getByTestId("loop-strategy-threshold"), { target: { value: "75%" } });

    fireEvent.click(screen.getByTestId("loop-editor-view-dsl"));
    const dsl = await screen.findByTestId("loop-editor-dsl");
    expect(dsl).toBeVisible();
    for (const fragment of [
      "decision_route",
      "release_approval",
      "Approve the release regions?",
      "best_effort",
      "75%",
      "bind_as: artifact",
    ]) {
      expect(dsl).toHaveTextContent(fragment);
    }

    fireEvent.click(screen.getByTestId("loop-editor-view-graph"));
    const graph = await screen.findByTestId("loop-editor-canvas");
    expect(graph).toBeVisible();
    const route = nodeCard("decision_route");
    expect(graph).toContainElement(route);
    await waitFor(() => expect(route).toBeVisible());
    fireEvent.click(route);
    expect(route).toHaveAttribute("data-node-selected", "true");
    expect(screen.getByTestId("loop-inspector-name")).toHaveTextContent("decision_route");
    const routeDefault = await screen.findByTestId("loop-route-default");
    expect(routeDefault).toBeVisible();
    expect(routeDefault).toHaveValue("release_approval");
    await waitFor(() =>
      expect(screen.queryByTestId("loop-linter-error-count")).not.toBeInTheDocument()
    );
    fireEvent.change(routeDefault, { target: { value: "" } });
    expect(await screen.findByTestId("loop-linter-error-count")).toBeVisible();
    expandLinterDock();
    expect(screen.getByTitle("route_default_missing")).toBeVisible();
    expect(
      screen
        .getAllByTestId("loop-linter-issue")
        .some(issue => issue.contains(screen.getByTitle("route_default_missing")))
    ).toBe(true);
  });
});
