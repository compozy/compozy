import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { TokenFlow, type TokenFlowEntry, type TokenFlowNode } from "../token-flow";
import { buildTokenFlow, type FlowColumn } from "../token-flow-model";

const SOURCES: readonly TokenFlowNode[] = [
  { id: "build", label: "Build", color: "group-2" },
  { id: "review", label: "Review", color: "group-3" },
];
const MODELS: readonly TokenFlowNode[] = [
  { id: "opus", label: "Opus", color: "brand" },
  { id: "astra", label: "Astra", color: "group-8" },
];
const OUTCOMES: readonly TokenFlowNode[] = [
  { id: "finished", label: "Finished work", color: "success" },
  { id: "open", label: "In progress", color: "neutral" },
];
const ENTRIES: readonly TokenFlowEntry[] = [
  {
    id: "stream",
    label: "s1-stream",
    source: "build",
    outcome: "finished",
    uses: [
      { model: "opus", tokens: 600 },
      { model: "astra", tokens: 200 },
    ],
  },
  {
    id: "fable",
    label: "review-fable",
    source: "review",
    outcome: "open",
    uses: [{ model: null, tokens: 100 }],
  },
  { id: "idle", label: "s7-idle", source: "build", outcome: "open", uses: [] },
  { id: "silent", label: "s6-home", source: "build", outcome: "open", uses: null },
];

describe("TokenFlow", () => {
  it("Should keep the sums of the columns equal and give each model its own path (UT-047)", () => {
    const graph = buildTokenFlow({
      sources: SOURCES,
      models: MODELS,
      outcomes: OUTCOMES,
      entries: ENTRIES,
      unknownModel: "Unknown model",
    });
    const sum = (column: FlowColumn) =>
      graph.nodes.reduce((total, node) => total + (node.column === column ? node.tokens : 0), 0);
    const labelOf = (key: string) => graph.nodes.find(node => node.key === key)?.label;
    const paths = graph.links.map(link => [labelOf(link.from), labelOf(link.to), link.tokens]);

    expect([sum(0), sum(1), sum(2), graph.total]).toEqual([900, 900, 900, 900]);
    expect(paths).toContainEqual(["Build", "Opus", 600]);
    expect(paths).toContainEqual(["Build", "Astra", 200]);
    expect(paths).toContainEqual(["Review", "Unknown model", 100]);
    expect(graph.missing).toEqual(["s6-home"]);
  });

  it("Should name the member without a report and mark the total as not complete (UT-047)", () => {
    const chart = (entries: readonly TokenFlowEntry[], incomplete?: boolean) => (
      <TokenFlow
        entries={entries}
        incomplete={incomplete}
        models={MODELS}
        outcomes={OUTCOMES}
        sources={SOURCES}
        title="Where the tokens went"
      />
    );
    const { rerender } = render(chart(ENTRIES));

    expect(screen.getByText("Not complete")).toBeInTheDocument();
    expect(screen.getByText("No report from s6-home.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^Unknown model, 100 tokens/ })).toBeInTheDocument();

    const reported = ENTRIES.filter(entry => entry.uses !== null);
    rerender(chart(reported));
    expect(screen.queryByText("Not complete")).not.toBeInTheDocument();

    // A list without its last entries has no name to tell.
    rerender(chart(reported, true));
    expect(screen.getByText("Not complete")).toBeInTheDocument();
    expect(screen.queryByText(/^No report from/)).not.toBeInTheDocument();
  });
});
