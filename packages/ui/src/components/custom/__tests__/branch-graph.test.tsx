import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { BranchGraph, type BranchGraphCommit } from "../branch-graph";
import { layoutBranchCommits } from "../branch-graph-rail";

// Newest first. `web` and `api` fork from `base`; `api` is still combining.
const COMMITS: readonly BranchGraphCommit[] = [
  {
    id: "api",
    title: "Add export endpoints",
    status: "integrating",
    sourceBranch: "feat/api",
    baseCommitId: "base",
  },
  {
    id: "web",
    title: "Add export table",
    status: "landed",
    sha: "e12f94b",
    sourceSha: "77a4d2c",
    sourceBranch: "feat/web",
    baseCommitId: "base",
    author: "Web worker",
    files: 3,
    added: 40,
    removed: 2,
    conflictCount: 2,
    detail: "Adds the export table view.",
    trailer:
      "Co-authored-by: Export Reviewer <web-export-accessibility-reviewer@integration.example.com>\nChange-Id: I92591a1e9b36fdadfadb152a9895bbffbd826914",
  },
  { id: "base", title: "Initial schema", status: "landed", sha: "a1b2c3d" },
];

describe("layoutBranchCommits", () => {
  it("Should give each live side branch its own lane and fork it from its base row", () => {
    const { rows, maxLane } = layoutBranchCommits(COMMITS);

    expect(rows[0]!.sideLane).not.toBe(rows[1]!.sideLane);
    expect(rows[0]!.nodeLane).toBe(rows[0]!.sideLane);
    expect(rows[1]!.nodeLane).toBe(0);
    expect(rows[0]!.baseRow).toBe(2);
    expect(rows[2]!.forksOut.map(seg => seg.commitId)).toEqual(["api", "web"]);
    expect(maxLane).toBe(2);
  });

  it("Should mark the first landed commit as head when no head is given", () => {
    const { rows } = layoutBranchCommits(COMMITS);

    expect(rows.map(row => row.isHead)).toEqual([false, true, false]);
  });

  it("Should dash the main line above the first landed commit", () => {
    const { rows } = layoutBranchCommits(COMMITS);

    expect(rows[0]!.mainBelow).toBe("dashed");
    expect(rows[1]!.mainAbove).toBe("dashed");
    expect(rows[1]!.mainBelow).toBe("solid");
    expect(rows[2]!.mainBelow).toBe("none");
  });
});

describe("BranchGraph", () => {
  it("Should name the graph by title and branch and show plain row states", () => {
    render(<BranchGraph branch="main" commits={COMMITS} headSha="e12f94b" />);

    expect(screen.getByRole("region", { name: "Landed changes on main" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Add export endpoints\s*Combining now/ })).toBe(
      screen.getAllByRole("button")[0]
    );
    expect(screen.getByRole("button", { name: /Add export table\s*Latest/ })).toBeInTheDocument();
    expect(screen.getByText("2 landed")).toBeInTheDocument();
  });

  it("Should expand a commit to its technical facts and report the selection", async () => {
    const user = userEvent.setup();
    const onSelectCommit = vi.fn();
    render(<BranchGraph branch="main" commits={COMMITS} onSelectCommit={onSelectCommit} />);

    const row = screen.getByRole("button", { name: /Add export table/ });
    await user.click(row);

    expect(row).toHaveAttribute("aria-expanded", "true");
    expect(onSelectCommit).toHaveBeenLastCalledWith("web");
    expect(screen.getByText("Adds the export table view.")).toBeVisible();
    expect(screen.getByText("3 files (+40 -2)")).toBeInTheDocument();
    expect(screen.getByText("2 overlapping files")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Copy commit" })).toBeInTheDocument();
    expect(screen.getByText("Web worker")).toBeInTheDocument();
    const trailer = screen.getByText(/Co-authored-by: Export Reviewer/);
    expect(trailer).toBeVisible();
    expect(trailer.textContent).toBe(COMMITS[1]!.trailer);
  });

  it("Should collapse the expanded commit on Escape", async () => {
    const user = userEvent.setup();
    const onSelectCommit = vi.fn();
    render(
      <BranchGraph
        branch="main"
        commits={COMMITS}
        defaultExpandedId="web"
        onSelectCommit={onSelectCommit}
      />
    );

    const row = screen.getByRole("button", { name: /Add export table/ });
    row.focus();
    await user.keyboard("{Escape}");

    expect(row).toHaveAttribute("aria-expanded", "false");
    expect(onSelectCommit).toHaveBeenLastCalledWith(null);
  });

  it("Should move focus between rows with the arrow, Home and End keys", async () => {
    const user = userEvent.setup();
    render(<BranchGraph branch="main" commits={COMMITS} />);
    const rows = screen.getAllByRole("button");

    expect(rows.map(row => row.tabIndex)).toEqual([0, -1, -1]);
    rows[0]!.focus();
    await user.keyboard("{ArrowDown}");
    expect(rows[1]).toHaveFocus();
    await user.keyboard("{End}");
    expect(rows[2]).toHaveFocus();
    await user.keyboard("{ArrowDown}");
    expect(rows[2]).toHaveFocus();
    await user.keyboard("{Home}");
    expect(rows[0]).toHaveFocus();
    expect(rows[0]).toHaveAttribute("tabindex", "0");
  });

  it("Should read an overlap as handled work, never as a request for a choice", () => {
    render(
      <BranchGraph
        branch="main"
        commits={[
          { id: "x", title: "Merge exports", status: "conflict", conflictsWithId: "base" },
          COMMITS[2]!,
        ]}
      />
    );

    expect(screen.getByText("Resolving overlap")).toBeInTheDocument();
    expect(screen.queryByText(/choice/i)).not.toBeInTheDocument();
  });

  it("Should show the empty message when nothing has landed", () => {
    render(<BranchGraph branch="main" commits={[]} emptyMessage="No commits yet." />);

    expect(screen.getByText("No commits yet.")).toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});
