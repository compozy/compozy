import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TopbarSlotProvider, useTopbarSlotValue } from "@compozy/ui";
import { browserApi } from "../../adapters/browser-api";
import { saveBrowserFile } from "../../lib/browser-download";
import { BrowserWorkspaceJournal } from "../browser-workspace-journal";

vi.mock("../../lib/browser-download", () => ({ saveBrowserFile: vi.fn() }));
function Toolbar() {
  return <>{useTopbarSlotValue()?.toolbar}</>;
}
const row = {
  id: "event",
  tab_id: "closed",
  kind: "navigate",
  url: "https://shop.example",
  summary: "Checkout opened",
  created_at: "2026-12-18T20:00:00Z",
  artifact_id: "",
};
function journal(readOnly = false) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  vi.spyOn(browserApi, "list").mockResolvedValue({ tabs: [], next_cursor: "" });
  const list = vi
    .spyOn(browserApi, "journal")
    .mockImplementation(async (_, filters) =>
      filters?.cursor
        ? { entries: [{ ...row, id: "older", summary: "Previous page" }], next_cursor: "" }
        : { entries: [row], next_cursor: "cursor" }
    );
  const archive = new Blob(["zip"]);
  const download = vi.spyOn(browserApi, "exportJournal").mockResolvedValue(archive);
  render(
    <QueryClientProvider client={client}>
      <TopbarSlotProvider>
        <Toolbar />
        <BrowserWorkspaceJournal
          workspaceId="one"
          readOnly={readOnly}
          sessions={[{ id: "session", title: "Review checkout" }]}
        />
      </TopbarSlotProvider>
    </QueryClientProvider>
  );
  return { list, download, archive };
}
afterEach(() => {
  vi.restoreAllMocks();
  vi.clearAllMocks();
});
describe("BrowserWorkspaceJournal", () => {
  it("exports the selected closed tab and session with the selected format", async () => {
    const { download, archive } = journal();
    const closed = await screen.findByRole("option", { name: /shop.example · Closed/ });
    await userEvent.selectOptions(screen.getByLabelText("Tab"), closed);
    await userEvent.selectOptions(screen.getByLabelText("Session"), "session");
    await userEvent.selectOptions(screen.getByLabelText("Event kind"), "error");
    await userEvent.selectOptions(screen.getByLabelText("Export format"), "json-zip");
    await screen.findByText("Checkout opened");
    await userEvent.click(screen.getByRole("button", { name: "Export ZIP" }));
    await waitFor(() =>
      expect(download).toHaveBeenCalledWith(
        expect.objectContaining({ workspaceId: "one" }),
        expect.objectContaining({ tab_id: "closed", kind: "error", session_id: "session" }),
        "json-zip"
      )
    );
    expect(saveBrowserFile).toHaveBeenCalledWith(archive, "browser-journal.zip");
  });
  it("loads another cursor before searching all loaded entries", async () => {
    const { list } = journal();
    await userEvent.click(await screen.findByRole("button", { name: "Load older entries" }));
    await screen.findByText("Previous page");
    expect(list).toHaveBeenCalledWith(
      expect.anything(),
      expect.objectContaining({ cursor: "cursor" }),
      expect.any(AbortSignal)
    );
    await userEvent.type(screen.getByLabelText("Search loaded entries"), "previous");
    expect(screen.queryByText("Checkout opened")).toBeNull();
    expect(screen.getByText("Previous page")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Export ZIP" })).toBeDisabled();
  });
  it("blocks an inverted date range and recovers on reset", async () => {
    journal();
    fireEvent.change(screen.getByLabelText("Since"), { target: { value: "2026-12-19T15:00" } });
    fireEvent.change(screen.getByLabelText("Until"), { target: { value: "2026-12-18T12:00" } });
    expect(screen.getByRole("alert")).toHaveTextContent("The end must follow the start.");
    await userEvent.click(screen.getByRole("button", { name: "Reset" }));
    expect(await screen.findByText("Checkout opened")).toBeInTheDocument();
  });
  it("shows empty search results and hides export in viewer mode", async () => {
    journal(true);
    await screen.findByText("Checkout opened");
    await userEvent.type(screen.getByLabelText("Search loaded entries"), "unrelated");
    expect(await screen.findByText("No matching entries")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Export ZIP" })).toBeNull();
  });
});
