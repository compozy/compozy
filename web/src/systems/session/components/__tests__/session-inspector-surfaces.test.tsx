import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { clearSessionSurface, fetchSessionSurfaces } from "../../adapters/session-surface-api";
import { continuedSessionFixture } from "../../mocks/derive-fixtures";
import { SessionInspectorSurfaces } from "../session-inspector-surfaces";

vi.mock("../../adapters/session-surface-api", () => ({
  fetchSessionSurfaces: vi.fn(),
  clearSessionSurface: vi.fn(),
}));

describe("Session inspector surfaces", () => {
  it("shows authoritative surface metadata and clears the displayed revision", async () => {
    const session = continuedSessionFixture();
    vi.mocked(fetchSessionSurfaces).mockResolvedValue([
      {
        surface_id: "booking",
        catalog_id: "compozy/ui/v1",
        revision: 2,
        component_count: 3,
        origin: "child",
      },
    ]);
    vi.mocked(clearSessionSurface).mockResolvedValue(undefined);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <SessionInspectorSurfaces session={session} />
      </QueryClientProvider>
    );
    expect(await screen.findByText("booking")).toBeInTheDocument();
    expect(screen.getByText("compozy/ui/v1")).toBeInTheDocument();
    expect(screen.getByText("child")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Clear" }));
    await waitFor(() =>
      expect(clearSessionSurface).toHaveBeenCalledWith(
        session.workspace_id ?? "",
        session.id,
        "booking",
        2,
        expect.any(String)
      )
    );
    await waitFor(() => expect(fetchSessionSurfaces).toHaveBeenCalledTimes(2));
  });
});
