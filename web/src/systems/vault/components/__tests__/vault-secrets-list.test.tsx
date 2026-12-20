import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router";
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { VaultSecret } from "../../types";
import { VaultSecretSheet } from "../vault-secret-sheet";
import { VaultSecretsList } from "../vault-secrets-list";
import { VaultSecurityNote } from "../vault-security-note";

const secrets: VaultSecret[] = [
  {
    ref: "vault:sessions/session_01/api_key",
    namespace: "sessions",
    kind: "api_key",
    present: true,
    created_at: "2026-04-17T18:00:00Z",
    updated_at: "2026-04-17T18:14:00Z",
  },
  {
    ref: "vault:providers/codex/api_key",
    namespace: "providers",
    kind: "",
    present: true,
    created_at: "2026-04-17T18:00:00Z",
    updated_at: "not-a-date",
  },
];

describe("VaultSecretsList", () => {
  it("Should switch languages without exposing a value or changing the selected reference", () => {
    const previous = getLocalePreference();
    const onSelect = vi.fn();
    try {
      render(<VaultSecretsList onSelect={onSelect} secrets={secrets} />);
      const row = screen.getByTestId("vault-secrets-select-" + secrets[0].ref);
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(row).toHaveAttribute("title", secrets[0].ref);
      expect(screen.getByTestId("vault-secrets-select-" + secrets[0].ref)).toBe(row);
      fireEvent.click(row);
      expect(onSelect).toHaveBeenCalledOnce();
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });
  it("Should link the browser filter to origin policy settings even without secrets", async () => {
    const router = createRouter({
      history: createMemoryHistory({ initialEntries: ["/"] }),
      routeTree: createRootRoute({
        component: () => (
          <>
            <VaultSecurityNote browser />
            <VaultSecretsList namespace="browser" secrets={[]} />
          </>
        ),
      }),
    });
    render(<RouterProvider router={router} />);
    expect(await screen.findByRole("link", { name: "Configure origin policy" })).toHaveAttribute(
      "href",
      "/settings/browser"
    );
    expect(screen.getByText("No browser secrets")).toBeInTheDocument();
  });

  it("Should title rows by the friendly name and keep the full ref reachable", () => {
    render(<VaultSecretsList onSelect={vi.fn()} secrets={secrets} />);

    expect(screen.getByTestId("vault-secrets-list")).toHaveAttribute(
      "data-slot",
      "data-surface-content"
    );
    const rows = screen.getAllByTestId("vault-secrets-row");
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent("api_key");
    expect(rows[0]).toHaveTextContent("sessions/session_01");
    expect(rows[0]).not.toHaveTextContent(secrets[0].ref);
    expect(screen.getByTestId(`vault-secrets-select-${secrets[0].ref}`)).toHaveAttribute(
      "title",
      secrets[0].ref
    );
  });

  it("Should render the secret kind as a neutral pill and nothing when it is empty", () => {
    render(<VaultSecretsList secrets={secrets} />);
    const kindPill = screen.getByTestId(`vault-secrets-kind-${secrets[0].ref}`);
    expect(kindPill).toHaveAttribute("data-tone", "neutral");
    expect(kindPill).toHaveTextContent("api_key");
    expect(screen.queryByTestId(`vault-secrets-kind-${secrets[1].ref}`)).toBeNull();
    expect(screen.getAllByTestId("vault-secrets-row")[1]).not.toHaveTextContent("--");
  });

  it("Should render updated timestamps via <Time>", () => {
    render(<VaultSecretsList secrets={secrets} />);
    const time = screen.getByTestId(`vault-secrets-updated-${secrets[0].ref}`);
    expect(time.tagName.toLowerCase()).toBe("time");
    expect(time.getAttribute("datetime")).toBe(secrets[0].updated_at);
  });

  it("Should route loading, error, and empty through DataSurface slots", () => {
    const { rerender } = render(<VaultSecretsList secrets={[]} isLoading />);
    // Loading is one busy region holding placeholder rows, not a centered spinner.
    const loading = screen.getByTestId("vault-secrets-list-loading");
    expect(loading).toHaveAttribute("role", "status");
    expect(loading).toHaveAttribute("aria-busy", "true");
    expect(loading).toHaveTextContent("Loading secrets");
    expect(loading.querySelectorAll('[data-slot="listing-row"]').length).toBeGreaterThan(0);

    rerender(<VaultSecretsList secrets={[]} isLoading view="cards" />);
    expect(
      screen
        .getByTestId("vault-secrets-list-loading")
        .querySelectorAll('[data-slot="catalog-card"]').length
    ).toBeGreaterThan(0);

    rerender(<VaultSecretsList secrets={[]} error={new Error("vault down")} />);
    expect(screen.getByTestId("vault-secrets-list-error")).toHaveTextContent("vault down");

    rerender(<VaultSecretsList secrets={[]} emptyTitle="No provider secrets" />);
    expect(screen.getByTestId("vault-secrets-list-empty")).toHaveTextContent("No provider secrets");
  });

  it("Should call onDelete for the selected secret", () => {
    const onDelete = vi.fn();
    render(<VaultSecretsList secrets={secrets} onDelete={onDelete} />);

    fireEvent.click(screen.getByTestId("vault-secrets-delete-vault:providers/codex/api_key"));
    expect(onDelete).toHaveBeenCalledWith(secrets[1]);
  });

  it("Should call onSelect when an interactive row is activated", () => {
    const onSelect = vi.fn();
    render(<VaultSecretsList onSelect={onSelect} secrets={secrets} />);

    fireEvent.click(screen.getByTestId(`vault-secrets-select-${secrets[0].ref}`));
    expect(onSelect).toHaveBeenCalledWith(secrets[0]);
  });

  it("Should render the cards grid when view is cards", () => {
    const onSelect = vi.fn();
    render(<VaultSecretsList onSelect={onSelect} secrets={secrets} view="cards" />);

    expect(screen.getByTestId("vault-secrets-list-card-grid")).toBeInTheDocument();
    expect(screen.getAllByTestId("vault-secrets-card")).toHaveLength(2);
    fireEvent.click(screen.getByTestId(`vault-secrets-select-${secrets[1].ref}`));
    expect(onSelect).toHaveBeenCalledWith(secrets[1]);
  });

  it("Should call onDelete from the cards grid", () => {
    const onDelete = vi.fn();
    render(<VaultSecretsList onDelete={onDelete} secrets={secrets} view="cards" />);

    fireEvent.click(screen.getByTestId(`vault-secrets-delete-${secrets[0].ref}`));

    expect(onDelete).toHaveBeenCalledWith(secrets[0]);
  });

  it("Should mark the selected row", () => {
    render(<VaultSecretsList onSelect={vi.fn()} secrets={secrets} selectedRef={secrets[0].ref} />);

    expect(screen.getAllByTestId("vault-secrets-row")[0]).toHaveAttribute("data-selected", "true");
  });
});

describe("VaultSecretSheet", () => {
  const secret = secrets[0];

  it("Should expose origin settings for a browser secret opened from all namespaces", async () => {
    const router = createRouter({
      history: createMemoryHistory({ initialEntries: ["/"] }),
      routeTree: createRootRoute({
        component: () => (
          <VaultSecretSheet
            deleteIsDisabled={false}
            onOpenChange={vi.fn()}
            onReplace={vi.fn()}
            onReplaceValueChange={vi.fn()}
            onRequestDelete={vi.fn()}
            open
            replaceError={null}
            replaceIsPending={false}
            replaceIsValid={false}
            replaceValue=""
            secret={{ ...secret, namespace: "browser", ref: "vault:browser/checkout" }}
          />
        ),
      }),
    });
    render(<RouterProvider router={router} />);
    expect(await screen.findByRole("link", { name: "Configure origin policy" })).toHaveAttribute(
      "href",
      "/settings/browser"
    );
  });

  it("Should render the saved state and facts without plaintext values", () => {
    const { container } = render(
      <VaultSecretSheet
        deleteIsDisabled={false}
        onOpenChange={vi.fn()}
        onReplace={vi.fn()}
        onReplaceValueChange={vi.fn()}
        onRequestDelete={vi.fn()}
        open
        replaceError={null}
        replaceIsPending={false}
        replaceIsValid={false}
        replaceValue=""
        secret={secret}
      />
    );

    expect(screen.getByTestId("vault-secret-sheet-title")).toHaveTextContent("api_key");
    expect(screen.getByTestId("vault-secret-sheet-ref")).toHaveTextContent(secret.ref);
    expect(screen.getByTestId("vault-secret-sheet-value")).toHaveTextContent("Saved");
    expect(screen.getByTestId("vault-secret-sheet-facts")).toHaveTextContent("Created");
    expect(container.textContent).not.toContain("compozy vault put");
    expect(container.textContent).not.toContain("plaintext-secret");
  });

  it("Should forward replace and delete actions", () => {
    const onReplace = vi.fn();
    const onReplaceValueChange = vi.fn();
    const onRequestDelete = vi.fn();

    render(
      <VaultSecretSheet
        deleteIsDisabled={false}
        onOpenChange={vi.fn()}
        onReplace={onReplace}
        onReplaceValueChange={onReplaceValueChange}
        onRequestDelete={onRequestDelete}
        open
        replaceError={null}
        replaceIsPending={false}
        replaceIsValid
        replaceValue="rotated"
        secret={secret}
      />
    );

    fireEvent.change(screen.getByTestId("vault-secret-sheet-replace-input"), {
      target: { value: "next-value" },
    });
    expect(onReplaceValueChange).toHaveBeenCalledWith("next-value");

    fireEvent.click(screen.getByTestId("vault-secret-sheet-replace-save"));
    expect(onReplace).toHaveBeenCalled();

    fireEvent.click(screen.getByTestId("vault-secret-sheet-delete"));
    expect(onRequestDelete).toHaveBeenCalledWith(secret);
  });

  it("Should handle clipboard rejection and report that the name was not copied", async () => {
    const writeText = vi.fn().mockRejectedValue(new Error("Clipboard blocked"));
    vi.stubGlobal("navigator", { clipboard: { writeText } });

    render(
      <VaultSecretSheet
        deleteIsDisabled={false}
        onOpenChange={vi.fn()}
        onReplace={vi.fn()}
        onReplaceValueChange={vi.fn()}
        onRequestDelete={vi.fn()}
        open
        replaceError={null}
        replaceIsPending={false}
        replaceIsValid={false}
        replaceValue=""
        secret={secret}
      />
    );

    fireEvent.click(screen.getByTestId("vault-secret-sheet-copy"));

    await waitFor(() =>
      expect(screen.getByTestId("vault-secret-sheet-copy")).toHaveAttribute(
        "aria-label",
        "Couldn't copy name"
      )
    );
    expect(writeText).toHaveBeenCalledWith(secret.ref);

    vi.unstubAllGlobals();
  });
});
