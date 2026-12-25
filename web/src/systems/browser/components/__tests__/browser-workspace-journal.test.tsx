import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TopbarSlotProvider, useTopbarSlotValue } from "@compozy/ui";
import { browserKeys } from "../../lib/query-keys";
import { browserApi } from "../../adapters/browser-api";
import { BrowserApiError } from "../../adapters/browser-http";
import type { BrowserJournalEntry } from "../../types";
import { journalTitle, tabLabel } from "../browser-journal-rows";
import { journalFixture } from "../../mocks/browser-journal";
import { browserTabPageFixture } from "../../mocks/browser-wire-fixtures";
import { BrowserJournalPage } from "../browser-journal-page";
import { JournalCustomRange } from "../browser-journal-time";
import { BrowserWorkspaceJournal } from "../browser-workspace-journal";

function Toolbar() {
  return <>{useTopbarSlotValue()?.toolbar}</>;
}
const row: BrowserJournalEntry = {
  id: "event",
  tab_id: "closed",
  kind: "navigate",
  url: "https://shop.example",
  summary: "Checkout opened",
  created_at: "2026-12-18T20:00:00Z",
  actor_kind: "agent",
  actor_label: "Atlas",
  session_id: "session",
  tab_title: "Checkout",
  duration_ms: 1350,
  outcome: "ok",
  artifact_id: "",
};
function journal(readOnly = false, artifactId = "", facetError?: Error) {
  journalLayout();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture());
  const counts = {
    tabs: [
      { value: "closed", label: "Checkout · shop.example", count: 47 },
      { value: "archived", label: "Archive · store.example", count: 6 },
    ],
    sessions: [{ value: "session", label: "Review checkout", count: 53 }],
    actors: [{ value: "agent", label: "Agents", count: 51 }],
    kinds: [{ value: "navigate", label: "Navigation", count: 53 }],
    outcomes: [{ value: "failed", label: "Errors", count: 2 }],
  };
  const facets = vi.spyOn(browserApi, "facets").mockResolvedValue(counts);
  if (facetError) facets.mockRejectedValue(facetError);
  const list = vi.spyOn(browserApi, "journal").mockImplementation(async (_, filters) => {
    if (filters?.q === "unrelated") return { entries: [], next_cursor: "" };
    if (filters?.q === "invoice")
      return { entries: [{ ...row, id: "invoice", summary: "Saved invoice" }], next_cursor: "" };
    return filters?.cursor
      ? {
          entries: [
            { ...row, id: "older", summary: "Previous page", created_at: "2026-12-17T20:00:00Z" },
          ],
          next_cursor: "",
        }
      : { entries: [{ ...row, artifact_id: artifactId }], next_cursor: "cursor" };
  });
  const archive = new Blob(["zip"]);
  const download = vi.spyOn(browserApi, "exportJournal").mockResolvedValue(archive);
  const { unmount } = render(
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
  return { list, download, archive, facets, client, unmount };
}
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.clearAllMocks();
});
describe("BrowserWorkspaceJournal", () => {
  it("uses cached 2x and 3x thumbnails until the detail drawer needs the original", async () => {
    class ImageURL extends URL {
      static createObjectURL = vi.fn((source: Blob | MediaSource) =>
        source instanceof Blob ? "blob:shot-" + source.size : ""
      );
      static revokeObjectURL = vi.fn();
    }
    vi.stubGlobal("URL", ImageURL);
    const thumbnail = vi
      .spyOn(browserApi, "thumbnail")
      .mockImplementation(
        async (_, __, width) => new Blob([new Uint8Array(width)], { type: "image/png" })
      );
    const original = vi
      .spyOn(browserApi, "artifact")
      .mockResolvedValue(new Blob(["original"], { type: "image/png" }));
    const { client, unmount } = journal(false, "shot");
    const image = await screen.findByRole("img", { name: "Screenshot preview" });
    expect(image).toHaveAttribute("sizes", "160px");
    expect(image).toHaveAttribute("srcset", "blob:shot-320 320w, blob:shot-480 480w");
    expect(thumbnail.mock.calls.map(call => call[2]).sort()).toEqual([320, 480]);
    expect(original).not.toHaveBeenCalled();
    expect(await screen.findByText("Checkout opened")).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: "Checkout opened" }));
    const drawer = await screen.findByRole("dialog", { name: "Entry details" });
    expect(await within(drawer).findByRole("button", { name: "Inspect screenshot" })).toBeVisible();
    expect(within(drawer).getByText("Atlas")).toBeVisible();
    expect(within(drawer).getByText("Completed")).toBeVisible();
    expect(within(drawer).getByText("1s")).toBeVisible();
    expect(original).toHaveBeenCalledOnce();
    expect(
      client.getQueryData(browserKeys.thumbnail({ workspaceId: "one" }, "shot", 320))
    ).toBeInstanceOf(Blob);
    expect(thumbnail).toHaveBeenCalledTimes(2);
    unmount();
    expect(ImageURL.revokeObjectURL).toHaveBeenCalledWith("blob:shot-320");
    expect(ImageURL.revokeObjectURL).toHaveBeenCalledWith("blob:shot-480");
    expect(ImageURL.revokeObjectURL).toHaveBeenCalledWith("blob:shot-8");
  });
  it("updates Journal and facets when the local stream changes a tab and preserves other workspaces", async () => {
    const { client, list, facets } = journal();
    await screen.findByText("Previous page");
    const other = browserKeys.journal({ workspaceId: "other" }, {});
    const image = browserKeys.thumbnail({ workspaceId: "one" }, "shot", 320);
    client.setQueryData(other, { pages: [] });
    client.setQueryData(image, new Blob(["preview"]));
    list.mockResolvedValue({
      entries: [{ ...row, id: "latest", summary: "Opened the billing page" }],
      next_cursor: "",
    });
    client.setQueryData(browserKeys.tab({ workspaceId: "one" }, "closed"), {
      control: { epoch: 2 },
    });
    expect(await screen.findByText("Opened the billing page")).toBeVisible();
    expect(facets).toHaveBeenCalledTimes(2);
    expect(client.getQueryState(other)?.isInvalidated).toBe(false);
    expect(client.getQueryState(image)?.isInvalidated).toBe(false);
  });
  it("shows a login import and its removal without a tab", async () => {
    const { client, list, facets } = journal();
    await screen.findByText("Previous page");
    const login: BrowserJournalEntry = {
      ...row,
      tab_id: "browser_logins",
      tab_title: "",
      url: "",
      summary: "",
      actor_kind: "human",
      session_id: "",
    };
    list.mockResolvedValue({
      entries: [
        { ...login, id: "removal", kind: "login-remove" },
        { ...login, id: "import", kind: "login-import" },
      ],
      next_cursor: "",
    });
    facets.mockResolvedValue({
      tabs: [
        { value: "closed", label: "Checkout · shop.example", count: 47 },
        { value: "browser_logins", label: "browser_logins", count: 2 },
      ],
      sessions: [],
      actors: [],
      kinds: [],
      outcomes: [],
    });
    client.setQueryData(browserKeys.tab({ workspaceId: "one" }, "closed"), {
      control: { epoch: 2 },
    });
    expect(
      await screen.findByRole("button", { name: "Removed the imported logins" })
    ).toBeVisible();
    expect(screen.queryByText(tabLabel(""))).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Tab" }));
    expect(await screen.findByRole("option", { name: /Checkout/ })).toBeVisible();
    await waitFor(() => expect(screen.getAllByRole("option")).toHaveLength(2));
    await userEvent.keyboard("{Escape}");
    await userEvent.click(screen.getByRole("button", { name: "Imported browser logins" }));
    const drawer = await screen.findByRole("dialog", { name: "Entry details" });
    expect(within(drawer).getByText("Completed")).toBeVisible();
    expect(within(drawer).queryByText("Tab")).not.toBeInTheDocument();
  });
  it("cancels a queued refresh and stops listening when the Journal closes", async () => {
    const { client, unmount } = journal();
    await screen.findByText("Previous page");
    const invalidate = vi.spyOn(client, "invalidateQueries");
    const key = browserKeys.tab({ workspaceId: "one" }, "closed");
    vi.useFakeTimers();
    try {
      client.setQueryData(key, { control: { epoch: 2 } });
      unmount();
      client.setQueryData(key, { control: { epoch: 3 } });
      await vi.advanceTimersByTimeAsync(500);
      expect(invalidate).not.toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
    }
  });
  it("keeps the Journal and date range usable when the computer cannot list filters", async () => {
    const { facets } = journal(
      false,
      "",
      new BrowserApiError("Unavailable", 501, "not_implemented")
    );
    expect(await screen.findByText("Previous page")).toBeVisible();
    expect(screen.getByRole("button", { name: "Time range" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Session" })).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(facets).toHaveBeenCalledOnce();
  });
  it("lets the user clear an unsupported filter without exporting unfiltered entries", async () => {
    const { list } = journal();
    await screen.findByText("Previous page");
    list.mockRejectedValueOnce(new BrowserApiError("Unavailable", 501, "not_implemented"));
    await userEvent.click(screen.getByRole("button", { name: /^Agents/ }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "does not support the selected filters"
    );
    expect(screen.queryByRole("button", { name: "Export" })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(await screen.findByText("Checkout opened")).toBeVisible();
  });
  it("keeps the actor and error filters independent for the list, counts and export", async () => {
    class ExportURL extends URL {
      static createObjectURL = vi.fn(() => "blob:journal");
      static revokeObjectURL = vi.fn();
    }
    vi.stubGlobal("URL", ExportURL);
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    const { list, facets, download, archive, client } = journal();
    await screen.findByText("Checkout opened");
    await userEvent.click(screen.getByRole("button", { name: "Tab" }));
    expect(await screen.findByRole("option", { name: /Archive.*Closed.*6/ })).toBeVisible();
    await userEvent.click(await screen.findByRole("option", { name: /shop.example.*Closed.*47/ }));
    await userEvent.click(screen.getByRole("button", { name: "Session" }));
    await userEvent.click(await screen.findByRole("option", { name: /Review checkout/ }));
    await userEvent.click(screen.getByRole("button", { name: "You" }));
    await waitFor(() =>
      expect(list).toHaveBeenCalledWith(
        expect.anything(),
        expect.objectContaining({ actor_kind: "human" }),
        expect.any(AbortSignal)
      )
    );
    const errors = await screen.findByRole("button", { name: /^Errors\s*2$/ });
    await userEvent.click(errors);
    await waitFor(() =>
      expect(list).toHaveBeenCalledWith(
        expect.anything(),
        expect.objectContaining({ actor_kind: "human", outcome: "failed" }),
        expect.any(AbortSignal)
      )
    );
    await userEvent.click(screen.getByRole("button", { name: /^Agents/ }));
    expect(errors).toHaveAttribute("aria-pressed", "true");
    const selected = expect.objectContaining({
      tab_id: "closed",
      actor_kind: "agent",
      outcome: "failed",
      session_id: "session",
    });
    await waitFor(() =>
      expect(facets).toHaveBeenCalledWith(expect.anything(), selected, expect.any(AbortSignal))
    );
    expect(list).toHaveBeenCalledWith(expect.anything(), selected, expect.any(AbortSignal));
    await userEvent.click(screen.getByRole("button", { name: "Export" }));
    await userEvent.click(await screen.findByRole("menuitem", { name: "JSON (.zip)" }));
    await waitFor(() =>
      expect(download).toHaveBeenCalledWith(
        expect.objectContaining({ workspaceId: "one" }),
        selected,
        "json-zip"
      )
    );
    expect(ExportURL.createObjectURL).toHaveBeenCalledWith(archive);
    expect(click.mock.contexts[0]).toMatchObject({
      download: "browser-journal.zip",
      href: "blob:journal",
    });
    await waitFor(() => expect(ExportURL.revokeObjectURL).toHaveBeenCalledWith("blob:journal"));
    await waitFor(() =>
      expect(
        client
          .getMutationCache()
          .getAll()
          .some(mutation => mutation.state.data === archive)
      ).toBe(false)
    );
    await userEvent.click(errors);
    await waitFor(() =>
      expect(list).toHaveBeenCalledWith(
        expect.anything(),
        expect.objectContaining({ actor_kind: "agent", outcome: undefined }),
        expect.any(AbortSignal)
      )
    );
  });
  it("loads by cursor, searches the server and exports the search", async () => {
    const { list, download, facets } = journal();
    await screen.findByText("Checkout opened");
    expect(screen.queryByRole("button", { name: "Clear filters" })).toBeNull();
    const timeline = document.querySelector('[data-slot="virtual-list"]')!;
    fireEvent.scroll(timeline, {
      target: { scrollTop: 200 },
    });
    await screen.findByText("Previous page");
    expect(list).toHaveBeenCalledWith(
      expect.anything(),
      expect.objectContaining({ cursor: "cursor" }),
      expect.any(AbortSignal)
    );
    const search = screen.getByLabelText("Search the journal");
    fireEvent.change(search, { target: { value: "inv" } });
    expect(timeline).toBeInTheDocument();
    expect(timeline.scrollTop).toBe(200);
    await userEvent.type(search, "oice");
    await screen.findByText("Saved invoice");
    expect(facets).toHaveBeenCalledWith(
      expect.anything(),
      expect.objectContaining({ q: "invoice" }),
      expect.any(AbortSignal)
    );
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
  it("keeps the selected time range when the language changes", async () => {
    const previous = getLocalePreference();
    try {
      journal();
      await screen.findByText("Checkout opened");
      await userEvent.click(screen.getByRole("button", { name: "Time range" }));
      await userEvent.click(await screen.findByRole("button", { name: "Yesterday" }));
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(await screen.findByRole("button", { name: "Intervalo de tempo" })).toHaveTextContent(
        "Ontem"
      );
      act(() => {
        setLocalePreference("en");
      });
      expect(await screen.findByRole("button", { name: "Time range" })).toHaveTextContent(
        "Yesterday"
      );
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });
  it("uses the preset and clears all active filters together", async () => {
    const { list } = journal();
    await screen.findByText("Checkout opened");
    await userEvent.click(screen.getByRole("button", { name: /^Agents/ }));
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
  it.each([
    ["act", "Used the page"],
    ["get", "Read the tab state"],
    ["snapshot", "Read the page"],
    ["logs", "Read the page logs"],
    ["wait", "Waited for the page"],
    ["unrecognized", "Other activity"],
  ])("gives legacy %s events a readable label", (kind, label) => {
    expect(journalTitle({ ...row, kind, summary: kind })).toBe(label);
  });

  it("moves between details with arrow keys", async () => {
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
    const timeline = screen.getByRole("list", { name: "Journal" });
    expect(container.querySelectorAll('[data-slot="timeline"]')).toHaveLength(1);
    const entries = within(timeline).getAllByRole("listitem");
    expect(entries.length).toBeLessThan(40);
    expect(entries.every(entry => entry.parentElement === timeline)).toBe(true);
    expect(
      within(timeline).getAllByText("Clicked the Pay button")[0]?.closest("li")?.parentElement
    ).toBe(timeline);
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
