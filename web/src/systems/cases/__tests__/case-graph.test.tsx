// Suite: graph view of a case (WT-017, WT-018, `_uiux.md` S11)
// Invariant: the screen shows the nodes and edges of the read, with evidence in words, a list that
// has every edge of the canvas, and no canvas below the narrow width.
// Boundary IN: the case route and its real components. The canvas library and the width measure are
// mocked at their boundary.

import { setLocalePreference } from "@compozy/i18n";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import type { ReactNode } from "react";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { handlers as profileHandlers } from "@/systems/profiles/mocks";

import { caseFixture } from "../mocks/case-fixtures";
import type { Case, GraphEdge, GraphNode } from "../types";
import { renderCases } from "./render-cases";

vi.mock("@/systems/status/hooks/use-daemon-connection-status", () => ({
  useDaemonConnectionStatus: () => "connected",
}));

vi.mock("../adapters/case-stream", () => ({ openCaseStream: () => () => undefined }));

const view = vi.hoisted(() => ({ width: 900 }));

vi.mock("../hooks/use-graph-width", () => ({
  useGraphWidth: () => [() => undefined, view.width],
}));

vi.mock("@xyflow/react", async importOriginal => ({
  ...(await importOriginal<typeof import("@xyflow/react")>()),
  Background: () => null,
  ReactFlow: (props: { children?: ReactNode }) => (
    <div data-testid="graph-canvas">{props.children}</div>
  ),
}));

function node(overrides: Partial<GraphNode> & Pick<GraphNode, "id" | "kind">): GraphNode {
  return {
    attempts_total: 0,
    operator_requests: 0,
    path_positions: [],
    self_requests: 0,
    status_totals: {},
    step_ids: [],
    unknown_callers: 0,
    waiting_operator: 0,
    ...overrides,
  };
}

function edge(overrides: Partial<GraphEdge> & Pick<GraphEdge, "id" | "from" | "to">): GraphEdge {
  return {
    count: 1,
    evidence: "recorded",
    evidence_counts: { recorded: 1 },
    kind: "requests",
    on_main_path: false,
    step_ids: [],
    ...overrides,
  };
}

const AGENT = node({
  id: "node-triage",
  kind: "agent",
  label: "triage",
  agent_name: "triage",
  attempts_total: 1,
  path_positions: [2],
  status_totals: { completed: 1 },
  step_ids: ["step-agent"],
});

function graphCase(signals: Partial<GraphEdge> = {}): Case {
  const others = ["review", "research", "design", "test"].map(name =>
    node({
      id: `node-${name}`,
      kind: "agent",
      label: name,
      attempts_total: 3,
      status_totals: { failed: 1, completed: 2 },
    })
  );
  return caseFixture({
    graph: {
      nodes: [
        node({ id: "node-origin", kind: "origin", label: "Build monitor" }),
        AGENT,
        ...others,
      ],
      edges: [
        edge({
          id: "edge-signals",
          from: "node-origin",
          to: AGENT.id,
          kind: "signals",
          on_main_path: true,
          step_ids: ["step-agent"],
          ...signals,
        }),
        ...others.map((item, index) =>
          edge({
            id: `edge-${item.id}`,
            from: AGENT.id,
            to: item.id,
            count: index + 2,
            evidence: "derived",
            evidence_counts: { recorded: 1, derived: index + 1 },
          })
        ),
      ],
    },
  });
}

const server = setupServer(...profileHandlers);
beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
// The screen loads the graph on demand. Loaded here, a busy machine cannot outlast the wait of a test.
beforeAll(() => import("../components/case-graph"), 60_000);
afterAll(() => server.close());
afterEach(() => {
  server.resetHandlers();
  view.width = 900;
  act(() => setLocalePreference("en"));
});

async function renderGraph() {
  server.use(http.get("*/api/cases/:id", () => HttpResponse.json(graphCase())));
  return renderCases("/cases/case-1?view=graph");
}

describe("graph view (WT-017, WT-018)", () => {
  it("Should list the main connections with evidence in words and show all of them", async () => {
    const user = userEvent.setup();
    await renderGraph();

    const links = await screen.findByRole("region", { name: "Top links" });
    expect(await screen.findByTestId("graph-canvas")).toBeInTheDocument();
    expect(within(links).getByRole("button", { name: /asked test/ })).toHaveTextContent(
      "4 of 5 derived"
    );
    await user.click(within(links).getByRole("button", { name: "Show all 5" }));

    const all = screen.getByRole("region", { name: "Connections" });
    expect(within(all).getAllByRole("button", { pressed: false })).toHaveLength(5);
    expect(within(all).getByRole("button", { name: /Build monitor/ })).toHaveTextContent(
      "On the main path"
    );
  });

  it("Should give no number to a signals connection when the number is not known", async () => {
    view.width = 400;
    server.use(
      http.get("*/api/cases/:id", () =>
        HttpResponse.json(graphCase({ count: 0, evidence_counts: {} }))
      )
    );
    await renderCases("/cases/case-1?view=graph");

    const link = await screen.findByRole("button", { name: /Build monitor led to triage/ });
    expect(link).not.toHaveAccessibleName(/signal/i);
    expect(link).not.toHaveTextContent(/signal/i);
  });

  it("Should select the steps of a connection and keep them marked in the path", async () => {
    const user = userEvent.setup();
    await renderGraph();

    await user.click(await screen.findByRole("button", { name: "Show all 5" }));
    await user.click(screen.getByRole("button", { name: /Build monitor led to triage/ }));
    const selection = screen.getByRole("region", { name: /Attempts of/ });
    expect(within(selection).getByText("Look at the failing job")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Path" }));
    expect(document.querySelector('[data-chapter="step-agent"]')).toHaveAttribute(
      "aria-current",
      "true"
    );
  });

  it("Should leave the picked agent for the attempt that has the missing record", async () => {
    view.width = 400;
    const gaps = [{ id: "gap-1", kind: "creator_missing", between: ["", "attempt-1"] }];
    server.use(
      http.get("*/api/cases/:id", () =>
        HttpResponse.json({ ...graphCase(), state: "unknown", gaps })
      )
    );
    const user = userEvent.setup();
    await renderCases("/cases/case-1?view=graph");
    const agents = await screen.findByRole("region", { name: "Agents" });
    const review = within(agents).getByRole("button", { name: /review/ });
    await user.click(review);
    expect(review).toHaveAttribute("aria-pressed", "true");

    await user.click(screen.getByRole("button", { name: "Show what is missing" }));

    await waitFor(() =>
      expect(within(agents).getByRole("button", { name: /triage/ })).toHaveAttribute(
        "aria-pressed",
        "true"
      )
    );
  });

  it("Should give the same agents and connections as text below the narrow width", async () => {
    view.width = 400;
    await renderGraph();

    const agents = await screen.findByRole("region", { name: "Agents" });
    expect(within(agents).getAllByRole("button")).toHaveLength(6);
    expect(within(agents).getByRole("button", { name: /review/ })).toHaveTextContent("1 failed");
    const links = screen.getByRole("region", { name: "Connections" });
    expect(within(links).getAllByRole("button")).toHaveLength(5);
    expect(screen.queryByTestId("graph-canvas")).not.toBeInTheDocument();
  });

  it("Should read in pt-BR", async () => {
    view.width = 400;
    act(() => setLocalePreference("pt-BR"));
    await renderGraph();

    expect(await screen.findByRole("region", { name: "Agentes" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Conexões" })).toHaveTextContent(
      "No caminho principal"
    );
  });
});
