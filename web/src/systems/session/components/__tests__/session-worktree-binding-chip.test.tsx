// Suite: Session worktree binding chip
// Invariant: the compact head chip shows only worktree warnings. A missing worktree opens the
// resolution, every other warning opens the worktree context, and a ready binding renders nothing.
// The full chip keeps the worktree name.
// Boundary IN: SessionWorktreeBindingChip public props and worktree fixtures.
// Boundary OUT: Topbar placement and worktree state derivation.
import { LocaleProvider } from "@compozy/i18n/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  worktreeFailedFixture,
  worktreeMissingFixture,
  worktreePendingFixture,
  worktreeReadyDirtyRunningFixture,
} from "@/systems/workspace/mocks";

import { SessionWorktreeBindingChip } from "../session-worktree-binding-chip";

describe("SessionWorktreeBindingChip", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("Should unbind only the confirmed worktree on the session computer", async () => {
    const requests: Array<{ method: string; url: string }> = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        requests.push({
          url: input instanceof Request ? input.url : String(input),
          method: init?.method ?? (input instanceof Request ? input.method : "GET"),
        });
        return Response.json({ session: { id: "ses_one" } });
      })
    );
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SessionWorktreeBindingChip
          compact
          worktree={undefined}
          worktreeId="wt_old"
          recovery={{
            computerId: "cmp_remote_1",
            workspaceId: "ws_one",
            sessionId: "ses_one",
            name: "topic",
          }}
        />
      </QueryClientProvider>
    );
    fireEvent.click(screen.getByRole("button", { name: /Worktree topic/ }));
    const confirm = await screen.findByRole("button", { name: "Use project root" });
    expect(requests).toHaveLength(0);
    fireEvent.click(confirm);
    await waitFor(() =>
      expect(requests).toEqual([
        {
          method: "DELETE",
          url: expect.stringContaining(
            "/c/cmp_remote_1/api/workspaces/ws_one/sessions/ses_one/worktree?expected_worktree_id=wt_old"
          ),
        },
      ])
    );
  });

  it("Should omit an unavailable worktree name from recovery", async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SessionWorktreeBindingChip
          compact
          worktree={undefined}
          worktreeId="wt_old"
          recovery={{ computerId: "local", workspaceId: "ws_one", sessionId: "ses_one" }}
        />
      </QueryClientProvider>
    );
    fireEvent.click(screen.getByRole("button", { name: "Worktree missing" }));
    const confirm = await screen.findByRole("button", { name: "Use project root" });
    expect(confirm).toBeEnabled();
    expect(screen.getByText(/The worktree folder no longer exists/)).not.toHaveTextContent(
      "wt_old"
    );
  });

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
