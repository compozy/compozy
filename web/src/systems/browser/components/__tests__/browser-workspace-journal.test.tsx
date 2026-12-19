import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TopbarSlotProvider, useTopbarSlotValue } from "@compozy/ui";
import { browserApi } from "../../adapters/browser-api";
import { saveBrowserFile } from "../../lib/browser-download";
import { journalFixture } from "../../mocks/browser-journal";
import { BrowserJournalPage } from "../browser-journal-page";
import { JournalCustomRange } from "../browser-journal-time";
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

function journalLayout() {
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockImplementation(function (
    this: HTMLElement
  ) {
    return this.dataset.slot === "virtual-list" ? 480 : this.hasAttribute("data-index") ? 56 : 0;
  });
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(820);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(480);
}

describe("Journal timeline", () => {
  it("renders one windowed rail for 1,000 entries and offers a jump for live arrivals", async () => {
    journalLayout();
    const props = journalFixture("scale");
    const { container, rerender } = render(<BrowserJournalPage {...props} />);
    await screen.findAllByText("Clicked the Pay button");
    expect(container.querySelectorAll('[data-slot="timeline"]')).toHaveLength(1);
    expect(container.querySelectorAll('[data-slot="timeline-event"]').length).toBeLessThan(40);
    const scroller = container.querySelector('[data-slot="virtual-list"]')!;
    fireEvent.scroll(scroller, { target: { scrollTop: 200 } });
    const item = props.items[0]!;
    rerender(
      <BrowserJournalPage
        {...props}
        items={[{ ...item, entry: { ...item.entry, id: "new" } }, ...props.items]}
      />
    );
    expect(await screen.findByRole("button", { name: "1 new entry" })).toBeVisible();
  });
  it("folds consecutive actions and opens the run in place", async () => {
    journalLayout();
    render(<BrowserJournalPage {...journalFixture("run")} />);
    const run = await screen.findByRole("button", { name: /12 actions on localhost/ });
    await userEvent.click(run);
    expect(run).toHaveAttribute("aria-expanded", "true");
    expect(screen.getAllByText("Clicked the Pay button").length).toBeGreaterThan(1);
  });
  it("keeps the timeline when a draft time range is invalid", async () => {
    journalLayout();
    render(
      <>
        <BrowserJournalPage {...journalFixture("idle")} />
        <JournalCustomRange
          range={{ since: "2026-12-19T14:00:00Z", until: "2026-12-18T15:00:00Z" }}
          onApply={vi.fn()}
        />
      </>
    );
    expect(screen.getByRole("alert")).toHaveTextContent("The end must follow the start.");
    expect(screen.getByRole("button", { name: "Apply range" })).toBeDisabled();
    expect((await screen.findAllByText("Visited checkout"))[0]).toBeVisible();
  });
});
