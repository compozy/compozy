// Suite: Session worktree binding chip
// Invariant: the compact head chip shows only worktree warnings. A missing worktree opens the
// resolution, every other warning opens the worktree context, and a ready binding renders nothing.
// The full chip keeps the worktree name.
// Boundary IN: SessionWorktreeBindingChip public props and worktree fixtures.
// Boundary OUT: Topbar placement and worktree state derivation.
import { LocaleProvider } from "@compozy/i18n/react";
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import {
  worktreeFailedFixture,
  worktreeMissingFixture,
  worktreePendingFixture,
  worktreeReadyDirtyRunningFixture,
} from "@/systems/workspace/mocks";

import { SessionWorktreeBindingChip } from "../session-worktree-binding-chip";

describe("SessionWorktreeBindingChip", () => {
  it("Should keep the worktree name in the full chip", () => {
    const { container } = render(
      <SessionWorktreeBindingChip
        worktree={worktreeReadyDirtyRunningFixture}
        worktreeId={worktreeReadyDirtyRunningFixture.id}
      />
    );

    const chip = container.querySelector('[data-slot="session-worktree-binding-chip"]');
    expect(chip).toHaveAttribute("data-state", "bound");
    expect(chip).toHaveTextContent(worktreeReadyDirtyRunningFixture.name);
  });

  it("Should render nothing for a ready binding in the compact chip", () => {
    const { container } = render(
      <SessionWorktreeBindingChip
        compact
        worktree={worktreeReadyDirtyRunningFixture}
        worktreeId={worktreeReadyDirtyRunningFixture.id}
      />
    );

    expect(container).toBeEmptyDOMElement();
  });

  it("Should resolve a missing worktree from the compact chip", () => {
    const onResolve = vi.fn();
    const onOpenContext = vi.fn();
    render(
      <SessionWorktreeBindingChip
        compact
        onOpenContext={onOpenContext}
        onResolve={onResolve}
        worktree={undefined}
        worktreeId="wt-gone"
      />
    );

    const chip = screen.getByRole("button", { name: "Worktree wt-gone is missing — resolve" });
    expect(chip).toHaveAttribute("data-state", "missing");
    expect(chip).toHaveTextContent("Worktree missing");
    fireEvent.click(chip);
    expect(onResolve).toHaveBeenCalledOnce();
    expect(onOpenContext).not.toHaveBeenCalled();
  });

  it.each([
    ["missing", worktreeMissingFixture, "resolve", "Worktree missing", "Worktree ausente"],
    ["pending", worktreePendingFixture, "context", "Creating worktree", "Criando worktree"],
    [
      "failed",
      worktreeFailedFixture,
      "context",
      "Worktree creation failed",
      "Falha ao criar a worktree",
    ],
  ] as const)(
    "Should recover a %s worktree from the compact chip",
    (state, worktree, action, en, pt) => {
      const onResolve = vi.fn();
      const onOpenContext = vi.fn();
      const view = (locale: "en" | "pt-BR") => (
        <LocaleProvider locale={locale}>
          <SessionWorktreeBindingChip
            compact
            onOpenContext={onOpenContext}
            onResolve={onResolve}
            worktree={worktree}
            worktreeId={worktree.id}
          />
        </LocaleProvider>
      );
      const { rerender } = render(view("en"));

      const chip = screen.getByRole("button", { name: new RegExp(`^Worktree ${worktree.name} `) });
      expect(chip).toHaveAttribute("data-state", state);
      expect(chip).toHaveTextContent(en);
      rerender(view("pt-BR"));
      expect(chip).toHaveTextContent(pt);
      expect(chip).toHaveAttribute("data-state", state);
      fireEvent.click(chip);
      expect(action === "resolve" ? onResolve : onOpenContext).toHaveBeenCalledOnce();
      expect(action === "resolve" ? onOpenContext : onResolve).not.toHaveBeenCalled();
    }
  );
});
