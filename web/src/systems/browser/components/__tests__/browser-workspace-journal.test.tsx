import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TopbarSlotProvider, useTopbarSlotValue } from "@compozy/ui";
import { browserApi } from "../../adapters/browser-api";
import { saveBrowserFile } from "../../lib/browser-download";
import { journalTitle } from "../browser-journal-rows";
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
  journalLayout();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  vi.spyOn(browserApi, "list").mockResolvedValue({ tabs: [], next_cursor: "" });
  const list = vi.spyOn(browserApi, "journal").mockImplementation(async (_, filters) => {
    if (filters && "q" in filters && filters.q === "unrelated")
      return { entries: [], next_cursor: "" };
    if (filters && "q" in filters && filters.q === "invoice")
      return { entries: [{ ...row, id: "invoice", summary: "Saved invoice" }], next_cursor: "" };
    return filters?.cursor
      ? {
          entries: [
            { ...row, id: "older", summary: "Previous page", created_at: "2026-12-17T20:00:00Z" },
          ],
          next_cursor: "",
        }
      : { entries: [row], next_cursor: "cursor" };
  });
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
    await screen.findByText("Checkout opened");
    await userEvent.click(screen.getByLabelText("Tab"));
    await userEvent.click(await screen.findByRole("option", { name: /shop.example.*Closed/ }));
    await userEvent.click(screen.getByLabelText("Session"));
    await userEvent.click(await screen.findByRole("option", { name: /Review checkout/ }));
    await userEvent.click(screen.getByRole("button", { name: "Errors" }));
    await userEvent.click(screen.getByRole("button", { name: "Export" }));
    await userEvent.click(await screen.findByRole("menuitem", { name: "JSON (.zip)" }));
    await waitFor(() =>
      expect(download).toHaveBeenCalledWith(
        expect.objectContaining({ workspaceId: "one" }),
        expect.objectContaining({ tab_id: "closed", outcome: "failed", session_id: "session" }),
        "json-zip"
      )
    );
    expect(saveBrowserFile).toHaveBeenCalledWith(archive, "browser-journal.zip");
  });
  it("loads by cursor, searches the server and exports the search", async () => {
    const { list, download } = journal();
    await screen.findByText("Checkout opened");
    expect(screen.queryByRole("button", { name: "Clear filters" })).toBeNull();
    fireEvent.scroll(document.querySelector('[data-slot="virtual-list"]')!, {
      target: { scrollTop: 200 },
    });
    await screen.findByText("Previous page");
    expect(list).toHaveBeenCalledWith(
      expect.anything(),
      expect.objectContaining({ cursor: "cursor" }),
      expect.any(AbortSignal)
    );
    const search = screen.getByLabelText("Search the journal");
    await userEvent.type(search, "invoice");
    await screen.findByText("Saved invoice");
    expect(screen.queryByText("Checkout opened")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Export" }));
    await userEvent.click(await screen.findByRole("menuitem", { name: "Markdown (.zip)" }));
    await waitFor(() =>
      expect(download).toHaveBeenCalledWith(
        expect.anything(),
        expect.objectContaining({ q: "invoice" }),
        "markdown-zip"
      )
    );
    await userEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(search).toHaveValue("");
    expect(await screen.findByText("Checkout opened")).toBeVisible();
  });
  it("keeps the viewer export restriction and clears empty results", async () => {
    journal(true);
    await screen.findByText("Checkout opened");
    await userEvent.type(screen.getByLabelText("Search the journal"), "unrelated");
    expect(await screen.findByText("No matching entries")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Export" })).toBeNull();
    await userEvent.click(screen.getAllByRole("button", { name: "Clear filters" })[0]!);
    expect(await screen.findByText("Checkout opened")).toBeVisible();
  });
  it("uses the preset and clears all active filters together", async () => {
    const { list } = journal();
    await screen.findByText("Checkout opened");
    await userEvent.click(screen.getByRole("button", { name: "Agents" }));
    await userEvent.click(screen.getByRole("button", { name: "Time range" }));
    await userEvent.click(await screen.findByRole("button", { name: "Yesterday" }));
    expect(screen.getByRole("button", { name: "Time range" })).toHaveTextContent("Yesterday");
    await waitFor(() =>
      expect(list).toHaveBeenCalledWith(
        expect.anything(),
        expect.objectContaining({
          actor_kind: "agent",
          since: expect.any(String),
          until: expect.any(String),
        }),
        expect.anything()
      )
    );
    await userEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(screen.queryByRole("button", { name: "Clear filters" })).toBeNull();
    expect(screen.getByRole("button", { name: "All" })).toHaveAttribute("aria-pressed", "true");
  });
});

function journalLayout() {
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockImplementation(function (
    this: HTMLElement
  ) {
    return this.dataset.slot === "virtual-list" ? 480 : this.hasAttribute("data-index") ? 56 : 0;
  });
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(820);
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(1040);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(480);
}

describe("Journal timeline", () => {
  it("labels old events and moves between details with arrow keys", async () => {
    expect(journalTitle({ ...row, kind: "act", summary: "act" })).toBe("Used the page");
    journalLayout();
    const props = journalFixture("idle");
    render(<BrowserJournalPage {...props} />);
    const user = userEvent.setup();
    await user.click(
      (await screen.findAllByRole("button", { name: "Clicked the Pay button" }))[0]!
    );
    const details = await screen.findByRole("dialog", { name: "Entry details" });
    await waitFor(() => expect(details.contains(document.activeElement)).toBe(true));
    expect(within(details).getByText("Clicked the Pay button")).toBeVisible();
    fireEvent.keyDown(document.body, { key: "ArrowDown" });
    expect(within(details).getByText("Clicked the Pay button")).toBeVisible();
    await user.keyboard("{ArrowDown}");
    expect(await within(details).findByText("Visited checkout")).toBeVisible();
    expect(
      document.querySelector('[data-slot="timeline-event"][aria-current="true"]')
    ).toHaveTextContent("Visited checkout");
    await user.keyboard("{ArrowUp}");
    expect(await within(details).findByText("Clicked the Pay button")).toBeVisible();
  });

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
  it("keeps the last page visible and offers a retry when a refresh fails", async () => {
    journalLayout();
    const retry = vi.fn();
    render(<BrowserJournalPage {...journalFixture("stale")} more onRetry={retry} />);
    expect((await screen.findAllByText("Visited checkout"))[0]).toBeVisible();
    expect(screen.getByText(/5\+ entries/)).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(retry).toHaveBeenCalledOnce();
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
