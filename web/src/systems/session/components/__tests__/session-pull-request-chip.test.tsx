import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { TooltipProvider } from "@compozy/ui";

import type { SessionPullRequestFacts } from "../../lib/session-pull-request";
import { pullRequestFacts } from "../../mocks/session-pull-request-fixtures";
import { SessionPullRequestChip } from "../session-pull-request-chip";

/**
 * Invariant: the head's work chip shows the PR number with one status mark and keeps a failure
 * readable at rest; a branch without a PR shows its name shortened and the full name on focus;
 * the menu leads with the PR details and ends with Worktree details only when the host can open it;
 * the age beside Refresh advances while the menu is open.
 * Owning layer: this component. The head composition stays in `use-session-topbar-slot`.
 */
describe("SessionPullRequestChip", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  const renderChip = (ui: ReactNode) => render(<TooltipProvider delay={0}>{ui}</TooltipProvider>);
  const failing = pullRequestFacts({
    number: 932,
    checks: { state: "failing", passed: 12, failed: 2, pending: 0, failed_names: ["lint"] },
  });

  it("Should show the PR number and the failing checks as its one mark", () => {
    renderChip(<SessionPullRequestChip controllable={false} facts={failing} />);

    const chip = screen.getByTestId("session-pull-request-chip");
    expect(chip).toHaveAccessibleName("Pull request #932, Open");
    expect(chip).toHaveTextContent("#932");
    const marks = chip.querySelectorAll('[data-slot="chip-signal"]');
    expect(marks).toHaveLength(1);
    expect(marks[0]).toHaveAttribute("data-tone", "destructive");
    expect(marks[0]).toHaveTextContent("2 failing");
  });

  it("Should lead the menu with the PR details and open Worktree details last", async () => {
    const user = userEvent.setup();
    const onOpenWorktree = vi.fn();
    renderChip(
      <SessionPullRequestChip
        controllable={false}
        facts={failing}
        onOpenWorktree={onOpenWorktree}
      />
    );

    await user.click(screen.getByTestId("session-pull-request-chip"));
    const menu = await screen.findByTestId("session-pull-request-menu");
    expect(menu).toHaveAccessibleName("Pull request actions");
    expect(menu).toHaveTextContent("Pull request #932");
    expect(menu).toHaveTextContent("lint");
    const items = within(menu).getAllByRole("menuitem");
    expect(items.at(-1)).toHaveAttribute(
      "data-testid",
      "session-pull-request-action-worktree-details"
    );
    await user.click(items.at(-1)!);
    expect(onOpenWorktree).toHaveBeenCalledTimes(1);
  });

  it("Should leave Worktree details out when the host cannot open it", async () => {
    const user = userEvent.setup();
    renderChip(<SessionPullRequestChip controllable={false} facts={failing} />);

    await user.click(screen.getByTestId("session-pull-request-chip"));
    const menu = await screen.findByTestId("session-pull-request-menu");
    expect(within(menu).queryByText("Worktree details")).not.toBeInTheDocument();
  });

  it("Should advance the age beside Refresh while the menu is open", async () => {
    vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"] });
    // Five minutes after the observation of the fixture.
    vi.setSystemTime(Date.parse("2026-10-23T18:06:40Z"));
    renderChip(
      <SessionPullRequestChip
        controllable={false}
        defaultMenuOpen
        facts={failing}
        onRefresh={() => undefined}
      />
    );

    const refresh = await screen.findByTestId("session-pull-request-action-refresh");
    expect(refresh).toHaveTextContent("5m ago");
    act(() => {
      vi.advanceTimersByTime(2 * 60_000);
    });
    expect(refresh).toHaveTextContent("7m ago");
  });

  it("Should shorten a long branch and read the full name on focus", async () => {
    const user = userEvent.setup();
    const branch = "feat/session-header-linked-work-entry-with-a-long-tail";
    const facts: SessionPullRequestFacts = {
      branch,
      pull_request: null,
      pull_request_lookup: { state: "ok", cause: "", observed_at: null, stale: false },
    };
    renderChip(<SessionPullRequestChip controllable={false} facts={facts} />);

    const chip = screen.getByTestId("session-pull-request-chip");
    const label = chip.querySelector('[data-slot="chip-branch"]')!;
    expect(label.textContent).toContain("…");
    expect(label.textContent).not.toBe(branch);

    await user.tab();
    expect(chip).toHaveFocus();
    await waitFor(() =>
      expect(screen.getByTestId("session-pull-request-tooltip")).toHaveTextContent(branch)
    );
  });
});
