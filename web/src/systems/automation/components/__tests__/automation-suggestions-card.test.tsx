// Suite: automation suggestion consent card
// Invariant: a proposal remains actionable until its server-backed action succeeds, and an
//   All projects proposal is accepted or dismissed in its own project.
// Boundary IN: suggestion card rendering and operator actions.
// Boundary OUT: TanStack mutations and HTTP adapters, covered by their canonical suites.
import type { ReactNode } from "react";
import { routineSuggestion, fullSuggestionList } from "../../mocks/routine-suggestion";
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { AutomationSuggestionsCard } from "../automation-suggestions-card";
import { AutomationSuggestionsPanel } from "../automation-suggestions-panel";
import type { AutomationSuggestion } from "../../types";

vi.mock("@tanstack/react-router", () => ({
  Link: ({ children, params }: { children: ReactNode; params: { id: string } }) => (
    <a href={"/session/" + params.id}>{children}</a>
  ),
}));
vi.mock("@/systems/agent", () => ({ useUnavailableEvidenceSessions: () => ["operations"] }));

const suggestionHooks = vi.hoisted(() => ({
  accept: { mutateAsync: vi.fn() },
  dismiss: { mutateAsync: vi.fn() },
  query: {
    current: {
      data: undefined as { suggestions: AutomationSuggestion[] } | undefined,
      isError: false,
      isPending: false,
      refetch: vi.fn(),
    },
  },
}));

vi.mock("../../hooks/use-automation-suggestion-actions", () => ({
  useAcceptAutomationSuggestion: () => suggestionHooks.accept,
  useDismissAutomationSuggestion: () => suggestionHooks.dismiss,
}));

vi.mock("../../hooks/use-automation-suggestions", () => ({
  useAutomationSuggestions: () => suggestionHooks.query.current,
}));

const suggestion: AutomationSuggestion = {
  profile_id: "00000000000000000000000000",
  created_at: "2026-07-18T12:00:00Z",
  dedup_key: "daily-review",
  id: "suggestion_daily_review",
  payload: {
    profile_id: "00000000000000000000000000",
    profile_name: "default",
    agent_name: "reviewer",
    created_at: "2026-07-18T12:00:00Z",
    enabled: true,
    fire_limit: { max: 12, window: "1h" },
    id: "job_daily_review",
    name: "Daily review",
    prompt: "Review changes merged since the previous run.",
    retry: { base_delay: "2s", max_retries: 3, strategy: "none" },
    schedule: { expr: "0 9 * * *", mode: "cron" },
    scope: "workspace",
    source: "dynamic",
    target_kind: "prompt",
    updated_at: "2026-07-18T12:00:00Z",
    workspace_id: "ws_alpha",
  },
  source: "catalog",
  status: "pending",
  workspace_id: "ws_alpha",
};

describe("AutomationSuggestionsCard", () => {
  it("UT-026 counts every request but links each surviving conversation once and opens review without accepting", async () => {
    const user = userEvent.setup();
    const review = vi.fn();
    suggestionHooks.query.current = {
      data: { suggestions: fullSuggestionList },
      isError: false,
      isPending: false,
      refetch: vi.fn(),
    };
    suggestionHooks.accept.mutateAsync.mockClear();
    render(
      <AutomationSuggestionsPanel onReview={review} source={{ kind: "all", workspaceIDs: [] }} />
    );
    expect(screen.getAllByRole("listitem")).toHaveLength(5);
    expect(screen.getByText("You asked for this 4 times, most Mondays")).toBeVisible();
    await user.click(screen.getByRole("button", { name: /Weekly launch digest/ }));
    expect(screen.getAllByRole("link")).toHaveLength(2);
    expect(screen.getByRole("link", { name: "Conversation 1" })).toHaveAttribute(
      "href",
      "/session/launch-status"
    );
    expect(screen.getByRole("link", { name: "Conversation 2" })).toHaveAttribute(
      "href",
      "/session/product"
    );
    expect(screen.getByText("Conversation 3 deleted")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Review and create" }));
    expect(review).toHaveBeenCalledWith(routineSuggestion);
    expect(suggestionHooks.accept.mutateAsync).not.toHaveBeenCalled();
  });
  it("translates the weekly evidence and the review action when the locale changes", () => {
    const prior = getLocalePreference();
    try {
      render(
        <AutomationSuggestionsCard
          onAccept={vi.fn()}
          onDismiss={vi.fn()}
          suggestions={[routineSuggestion]}
        />
      );
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(
        screen.getByText("Você pediu isso 4 vezes, principalmente às segundas-feiras")
      ).toBeVisible();
      expect(screen.getByRole("button", { name: "Revisar e criar" })).toBeEnabled();
    } finally {
      act(() => {
        setLocalePreference(prior);
      });
    }
  });

  it("uses the actual local dates instead of the proposed weekday and hides starters outside first run", async () => {
    const evidence = routineSuggestion.evidence?.slice(1, 3);
    suggestionHooks.query.current = {
      data: { suggestions: [suggestion, { ...routineSuggestion, evidence }] },
      isError: false,
      isPending: false,
      refetch: vi.fn(),
    };
    suggestionHooks.dismiss.mutateAsync.mockResolvedValueOnce({});
    render(
      <AutomationSuggestionsPanel
        routinesOnly
        onReview={vi.fn()}
        source={{ kind: "workspace", workspaceID: routineSuggestion.workspace_id }}
      />
    );
    expect(screen.getByText("You asked for this 2 times")).toBeVisible();
    expect(screen.queryByText("Daily review")).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(suggestionHooks.dismiss.mutateAsync).toHaveBeenCalledWith({
      workspaceID: routineSuggestion.workspace_id,
      suggestionID: routineSuggestion.id,
    });
  });

  it("explains the proposed consequence and exposes explicit consent actions", async () => {
    const user = userEvent.setup();
    const onAccept = vi.fn();
    const onDismiss = vi.fn();
    render(
      <AutomationSuggestionsCard
        onAccept={onAccept}
        onDismiss={onDismiss}
        suggestions={[suggestion]}
      />
    );

    expect(screen.getByText("Daily review")).toBeInTheDocument();
    expect(screen.getByText("Every day at 09:00 UTC")).toBeInTheDocument();
    expect(screen.getByText(/Review changes merged since the previous run/)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /Daily review/ }));
    expect(screen.getByText(/agent Reviewer/)).toBeVisible();
    expect(screen.getByText(/starts enabled/)).toBeVisible();

    await user.click(screen.getByRole("button", { name: "Create automation" }));
    await user.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(onAccept).toHaveBeenCalledWith(suggestion.id);
    expect(onDismiss).toHaveBeenCalledWith(suggestion.id);
  });

  it("keeps a failed proposal visible and lets the operator retry the same action", () => {
    const onAccept = vi.fn();
    render(
      <AutomationSuggestionsCard
        actionErrors={{
          [suggestion.id]: "Couldn't create this job. Review the proposal and try again.",
        }}
        onAccept={onAccept}
        onDismiss={vi.fn()}
        suggestions={[suggestion]}
      />
    );

    expect(screen.getByTestId(`automation-suggestion-${suggestion.id}`)).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("Couldn't create this job");
    fireEvent.click(screen.getByRole("button", { name: "Create automation" }));
    expect(onAccept).toHaveBeenCalledWith(suggestion.id);
  });

  it("shows the known server reason when creating a suggested job fails", async () => {
    suggestionHooks.query.current = {
      data: { suggestions: [suggestion] },
      isError: false,
      isPending: false,
      refetch: vi.fn(),
    };
    suggestionHooks.accept.mutateAsync.mockRejectedValueOnce(
      new Error("An automation lifecycle command is already running.")
    );

    render(
      <AutomationSuggestionsPanel
        onReview={vi.fn()}
        source={{ kind: "workspace", workspaceID: "ws_alpha" }}
      />
    );
    fireEvent.click(screen.getByRole("button", { name: "Create automation" }));

    expect(
      await screen.findByText("An automation lifecycle command is already running.")
    ).toHaveAttribute("role", "alert");
    expect(screen.getByTestId(`automation-suggestion-${suggestion.id}`)).toBeInTheDocument();
  });

  it("acts on each All projects suggestion in its own project and names that project", async () => {
    const other = { ...suggestion, id: "suggestion_other", workspace_id: "ws_beta" };
    suggestionHooks.query.current = {
      data: { suggestions: [other] },
      isError: false,
      isPending: false,
      refetch: vi.fn(),
    };
    suggestionHooks.accept.mutateAsync.mockResolvedValueOnce({});

    render(
      <AutomationSuggestionsPanel
        onReview={vi.fn()}
        projectBadge={item => <span data-testid="suggestion-project">{item.workspace_id}</span>}
        source={{ kind: "all", workspaceIDs: [] }}
      />
    );
    expect(screen.getByTestId("suggestion-project")).toHaveTextContent("ws_beta");
    fireEvent.click(screen.getByRole("button", { name: "Create automation" }));

    expect(suggestionHooks.accept.mutateAsync).toHaveBeenCalledWith({
      workspaceID: "ws_beta",
      suggestionID: "suggestion_other",
    });
  });

  it("disables both row actions while one server action is pending", () => {
    render(
      <AutomationSuggestionsCard
        onAccept={vi.fn()}
        onDismiss={vi.fn()}
        pendingActions={{ [suggestion.id]: "accept" }}
        suggestions={[suggestion]}
      />
    );

    expect(screen.getByRole("button", { name: "Create automation" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Dismiss" })).toBeDisabled();
    expect(screen.getByTestId(`automation-suggestion-${suggestion.id}`)).toHaveAttribute(
      "aria-busy",
      "true"
    );
  });

  it("keeps loading and error states inside the panel shell and hides empty results", () => {
    const onRetry = vi.fn();
    const { rerender } = render(
      <AutomationSuggestionsCard
        isLoading
        onAccept={vi.fn()}
        onDismiss={vi.fn()}
        suggestions={[]}
      />
    );
    expect(screen.getByTestId("automation-suggestions-loading")).toHaveAttribute(
      "aria-busy",
      "true"
    );
    expect(screen.getByTestId("automation-suggestions-card")).toBeInTheDocument();

    rerender(
      <AutomationSuggestionsCard
        errorMessage="Couldn't load automation suggestions. Retry the request."
        onAccept={vi.fn()}
        onDismiss={vi.fn()}
        onRetry={onRetry}
        suggestions={[]}
      />
    );
    expect(screen.getByTestId("automation-suggestions-card")).toBeInTheDocument();
    expect(screen.getByTestId("automation-suggestions-error")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(onRetry).toHaveBeenCalledOnce();

    rerender(<AutomationSuggestionsCard onAccept={vi.fn()} onDismiss={vi.fn()} suggestions={[]} />);
    expect(screen.queryByTestId("automation-suggestions-card")).not.toBeInTheDocument();
  });
});
