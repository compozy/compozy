import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { FindingsPanel, type FindingRecord, type FindingsActor } from "../findings-panel";
import { filterFindings, summarizeFindings } from "../findings-panel-model";

const ACTORS: readonly FindingsActor[] = [
  { id: "sec", name: "Security review", done: 4, total: 6, status: "running" },
  { id: "api", name: "API review", done: 6, total: 6, status: "done" },
];

const FINDINGS: readonly FindingRecord[] = [
  {
    id: "f1",
    actorId: "sec",
    severity: "blocker",
    disposition: "open",
    title: "Download link never expires",
    summary: "Anyone with the link can download the file forever.",
    evidence: "GET /exports/42 -> 200 after 30 days",
    location: "routes.go:88",
    reference: "Requirement 4",
    repairStatus: "Being fixed in the endpoints part",
  },
  {
    id: "f2",
    actorId: "api",
    severity: "blocker",
    disposition: "open",
    title: "Signed link lives too long",
    location: "routes.go:88",
  },
  { id: "f3", actorId: "api", severity: "nit", disposition: "fixed", title: "Rename handler" },
  { id: "f4", actorId: "sec", severity: "deferred", disposition: "open", title: "Rate limit" },
];

const rowTitles = () =>
  within(screen.getByRole("list"))
    .getAllByRole("button")
    .map(button => button.textContent);

describe("findings panel model", () => {
  it("Should count agreement per spot and open blockers per actor in one summary", () => {
    const summary = summarizeFindings(FINDINGS);

    expect([...summary.sharedKeys]).toEqual(["routes.go:88"]);
    expect(summary.actorsByKey.get("routes.go:88")?.size).toBe(2);
    expect(summary.openBlockersByActor.get("sec")).toBe(1);
    expect(summary.openBlockersByActor.get("api")).toBe(1);
  });

  it("Should combine actor, severity and agreement filters", () => {
    const summary = summarizeFindings(FINDINGS);
    const ids = (filter: Parameters<typeof filterFindings>[1]) =>
      filterFindings(FINDINGS, filter, summary).map(f => f.id);

    expect(ids({ actorId: null, severity: "all", agreedOnly: false })).toEqual([
      "f1",
      "f2",
      "f3",
      "f4",
    ]);
    expect(ids({ actorId: "sec", severity: "all", agreedOnly: false })).toEqual(["f1", "f4"]);
    expect(ids({ actorId: null, severity: "blocker", agreedOnly: true })).toEqual(["f1", "f2"]);
    expect(ids({ actorId: "api", severity: "nit", agreedOnly: true })).toEqual([]);
  });
});

describe("FindingsPanel", () => {
  it("Should filter by severity through the pill group", async () => {
    const user = userEvent.setup();
    render(<FindingsPanel actors={ACTORS} findings={FINDINGS} />);

    await user.click(screen.getByRole("button", { name: "Later" }));

    expect(rowTitles()).toHaveLength(1);
    expect(rowTitles()[0]).toContain("Rate limit");
  });

  it("Should filter by actor and clear the filter on a second press", async () => {
    const user = userEvent.setup();
    render(<FindingsPanel actors={ACTORS} findings={FINDINGS} />);

    const actor = screen.getByRole("button", { name: /^API review/ });
    await user.click(actor);
    expect(actor).toHaveAttribute("aria-pressed", "true");
    expect(rowTitles()).toHaveLength(2);

    await user.click(actor);
    expect(actor).toHaveAttribute("aria-pressed", "false");
    expect(rowTitles()).toHaveLength(4);
  });

  it("Should show only shared spots when the agreement toggle is on", async () => {
    const user = userEvent.setup();
    render(<FindingsPanel actors={ACTORS} findings={FINDINGS} />);

    const toggle = screen.getByRole("button", { name: "Both agree (1)" });
    await user.click(toggle);

    expect(toggle).toHaveAttribute("aria-pressed", "true");
    expect(rowTitles()).toHaveLength(2);
    expect(screen.getAllByText("Both agree")).toHaveLength(2);
  });

  it("Should expand a finding to its explanation, repair line and technical details", async () => {
    const user = userEvent.setup();
    render(<FindingsPanel actors={ACTORS} findings={FINDINGS} />);

    const row = screen.getByRole("button", { name: /Download link never expires/ });
    await user.click(row);

    expect(row).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("Anyone with the link can download the file forever.")).toBeVisible();
    expect(screen.getByText("Being fixed in the endpoints part")).toBeVisible();
    expect(screen.queryByText("Requirement 4")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Technical details" }));
    expect(screen.getByText("Requirement 4")).toBeVisible();
    expect(screen.getByText("GET /exports/42 -> 200 after 30 days")).toBeVisible();

    row.focus();
    await user.keyboard("{Escape}");
    expect(row).toHaveAttribute("aria-expanded", "false");
  });

  it("Should fold findings beyond maxVisible behind a disclosure", async () => {
    const user = userEvent.setup();
    render(<FindingsPanel actors={ACTORS} findings={FINDINGS} maxVisible={2} />);

    expect(screen.queryByRole("button", { name: /Rate limit/ })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Show 2 more findings" }));
    expect(screen.getByRole("button", { name: /Rate limit/ })).toBeInTheDocument();
  });

  it("Should show the empty message and no agreement toggle without findings", () => {
    render(<FindingsPanel actors={ACTORS} emptyMessage="No findings yet." findings={[]} />);

    expect(screen.getByText("No findings yet.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Both agree/ })).not.toBeInTheDocument();
  });
});
