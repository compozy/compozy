import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { UIProvider } from "@compozy/ui";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ModelCatalogApiError } from "@/systems/model-catalog";
import { ProviderModelCatalogStatus } from "../provider-model-catalog-status";

const { mockRefreshMutation, mockStatusQuery } = vi.hoisted(() => ({
  mockRefreshMutation: {
    error: null as Error | null,
    isPending: false,
    mutate: vi.fn(),
  },
  mockStatusQuery: {
    data: {
      sources: [
        {
          source_id: "models.dev",
          source_kind: "models_dev",
          failure_reason: "",
          refresh_state: "succeeded",
          row_count: 42,
          stale: true,
        },
      ],
    },
    error: null as Error | null,
    isFetching: false,
    isLoading: false,
  },
}));

vi.mock("@/systems/model-catalog/hooks/use-provider-models", () => ({
  useProviderModelStatus: () => mockStatusQuery,
}));

vi.mock("@/systems/model-catalog/hooks/use-refresh-provider-models", () => ({
  useRefreshProviderModels: () => mockRefreshMutation,
}));

function renderStatus() {
  return render(
    <UIProvider reducedMotion="never" skipAnimations>
      <ProviderModelCatalogStatus providerId="codex" testId="provider-catalog" />
    </UIProvider>
  );
}

describe("ProviderModelCatalogStatus", () => {
  beforeEach(() => {
    mockRefreshMutation.error = null;
    mockRefreshMutation.isPending = false;
    mockRefreshMutation.mutate.mockReset();
    mockStatusQuery.data = {
      sources: [
        {
          source_id: "models.dev",
          source_kind: "models_dev",
          failure_reason: "",
          refresh_state: "succeeded",
          row_count: 42,
          stale: true,
        },
      ],
    };
    mockStatusQuery.error = null;
    mockStatusQuery.isFetching = false;
    mockStatusQuery.isLoading = false;
  });

  it("Should translate the live refresh status without another provider request", () => {
    const previous = getLocalePreference();
    try {
      renderStatus();
      const row = screen.getByTestId("provider-catalog-source-models.dev");
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(row).toHaveTextContent("models.dev");
      expect(row).toHaveTextContent("42 linhas");
      expect(row).toHaveTextContent("concluído");
      expect(row).toHaveTextContent("desatualizado");
      expect(mockRefreshMutation.mutate).not.toHaveBeenCalled();
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should render catalog source rows through Item slots", () => {
    const { container } = renderStatus();

    const row = screen.getByTestId("provider-catalog-source-models.dev");
    expect(row).toHaveAttribute("data-slot", "item");
    expect(row).toHaveTextContent("models.dev");
    expect(row).toHaveTextContent("succeeded");
    expect(row).toHaveTextContent("stale");
    expect(screen.getByTestId("provider-catalog-source-models.dev-rows")).toHaveTextContent(
      "42 rows"
    );
    // SUT_IS_CORRECT_BECAUSE ItemGroup is the public list primitive, so its
    // catalog rows must expose native list semantics to assistive technology.
    const list = container.querySelector("ul");
    expect(list).toBeInTheDocument();
    expect(row.closest("li")?.parentElement).toBe(list);
  });

  it("Should show a single stale warning and a model count in the provider inspector", () => {
    mockStatusQuery.data.sources[0].row_count = 1;
    render(
      <UIProvider reducedMotion="always" skipAnimations>
        <ProviderModelCatalogStatus
          variant="inspector"
          providerId="codex"
          testId="inspect-catalog"
        />
      </UIProvider>
    );

    expect(screen.getByText("succeeded")).toBeVisible();
    expect(screen.getByText("Out of date")).toBeVisible();
    expect(screen.queryByText("stale")).not.toBeInTheDocument();
    expect(screen.getByText("1 model")).toBeVisible();
    expect(screen.getByRole("button", { name: "Refresh model list" })).toBeEnabled();
  });

  it("Should prevent duplicate refreshes and announce a pending request", () => {
    mockRefreshMutation.isPending = true;
    renderStatus();
    const refresh = screen.getByRole("button", { name: "Refreshing…" });
    expect(refresh).toHaveAttribute("aria-busy", "true");
    expect(refresh).toBeDisabled();
  });

  it("Should explain an authentication failure on its source", () => {
    mockStatusQuery.data.sources[0].refresh_state = "failed";
    mockStatusQuery.data.sources[0].failure_reason = "auth_required";
    renderStatus();
    expect(screen.getByTestId("provider-catalog-source-models.dev")).toHaveTextContent(
      "Sign in to update the model list."
    );
  });

  it("Should keep a new request error visible alongside an older source failure", () => {
    mockStatusQuery.data.sources[0].refresh_state = "failed";
    mockStatusQuery.data.sources[0].failure_reason = "auth_required";
    mockRefreshMutation.error = new ModelCatalogApiError("storage failure", 500);
    renderStatus();
    expect(screen.getByTestId("provider-catalog-refresh-error")).toHaveTextContent(
      "Could not refresh the model list. Try again."
    );
    expect(screen.getByText("Sign in to update the model list.")).toBeInTheDocument();
  });

  it("Should request a forced refresh for the current provider", async () => {
    const user = userEvent.setup();
    renderStatus();

    await user.click(screen.getByTestId("provider-catalog-refresh"));

    expect(mockRefreshMutation.mutate).toHaveBeenCalledWith({ providerId: "codex", force: true });
  });

  it("Should render loading and empty states", () => {
    mockStatusQuery.isLoading = true;
    const { rerender } = renderStatus();
    expect(screen.getByTestId("provider-catalog-loading")).toHaveTextContent(
      "Loading catalog status"
    );

    mockStatusQuery.isLoading = false;
    mockStatusQuery.data = { sources: [] };
    rerender(
      <UIProvider reducedMotion="never" skipAnimations>
        <ProviderModelCatalogStatus providerId="codex" testId="provider-catalog" />
      </UIProvider>
    );
    expect(screen.getByTestId("provider-catalog-empty")).toHaveTextContent(
      "No catalog sources reporting yet."
    );
  });
});
