// Suite: feed block (US-021, US-029 AC-3, UT-046)
// Invariant: the feed draws the program's window oldest to newest; the unread divider sits before
// the first item at or after `unread_from`; a `prepend` keeps the rows in view where they were; a
// citation scrolls to its item, flashes it once and marks it, or asks the program for the range
// that holds it; new items never move a reader who scrolled up, and "Go to newest" appears; filter
// and search are program events, and the item bodies mark the search query.
// Boundary IN: FeedBlock through the registry, its view hook, the collection apply of the tree.
// Boundary OUT: transport (panel session suite), VirtualList internals (its own suite).

import { UIProvider } from "@compozy/ui";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { PanelBlockHostContext, type PanelBlockHost } from "../contexts/panel-block-context";
import { PanelBlockList } from "../components/blocks/panel-block-view";
import { FEED_SEARCH_DEBOUNCE_MS, feedEstimateSize, feedRows } from "../lib/panel-feed";
import { applyPanelCollection } from "../lib/panel-tree";
import { feedItems, messagesFeed } from "../mocks/panel-fixtures";
import { createPanelActionStore } from "../stores/panel-action-store";
import type { PanelBlock, PanelTree } from "../types";

// Rows measure at their estimate, so measuring moves nothing and only the code under test scrolls.
const ROW_PX = 72;
const VIEWPORT_PX = 300;
const scrollTops = new WeakMap<Element, number>();
const restorers: Array<() => void> = [];

function patch(target: object, key: string, descriptor: PropertyDescriptor) {
  const original = Object.getOwnPropertyDescriptor(target, key);
  Object.defineProperty(target, key, { configurable: true, ...descriptor });
  restorers.push(() => {
    if (original) Object.defineProperty(target, key, original);
    else delete (target as Record<string, unknown>)[key];
  });
}

const isViewport = (element: Element) => element.getAttribute("data-slot") === "virtual-list";

/** jsdom has no layout: the viewport gets a height and a writable scroll position. */
function installLayout() {
  const size = function (this: HTMLElement) {
    if (isViewport(this)) return VIEWPORT_PX;
    return this.hasAttribute("data-index") ? ROW_PX : 0;
  };
  patch(HTMLElement.prototype, "offsetHeight", { get: size });
  patch(HTMLElement.prototype, "offsetWidth", { get: size });
  patch(Element.prototype, "clientHeight", {
    get(this: Element) {
      return isViewport(this) ? VIEWPORT_PX : 0;
    },
  });
  patch(Element.prototype, "scrollHeight", {
    get(this: Element) {
      if (!isViewport(this)) return 0;
      const content = this.querySelector<HTMLElement>(":scope > div[style]");
      return Number.parseFloat(content?.style.height ?? "0") || 0;
    },
  });
  patch(Element.prototype, "scrollTop", {
    get(this: Element) {
      return scrollTops.get(this) ?? 0;
    },
    set(this: Element, value: number) {
      scrollTops.set(this, value);
    },
  });
  patch(Element.prototype, "scrollTo", {
    value(this: Element, options?: ScrollToOptions) {
      if (typeof options?.top === "number") scrollTops.set(this, options.top);
    },
  });
}

function blockHost(sendEvent: PanelBlockHost["sendEvent"]): PanelBlockHost {
  return {
    extensionName: "swarm",
    actions: createPanelActionStore(),
    runAction: vi.fn(async () => true),
    renderBlocks: blocks => <PanelBlockList blocks={blocks} />,
    headerCondensed: false,
    sendEvent,
  };
}

function renderFeed(block: PanelBlock) {
  const sendEvent = vi.fn();
  const host = blockHost(sendEvent);
  const view = (next: PanelBlock) => (
    <UIProvider>
      <PanelBlockHostContext value={host}>
        <PanelBlockList blocks={[next]} />
      </PanelBlockHostContext>
    </UIProvider>
  );
  const result = render(view(block));
  return {
    sendEvent,
    rerender: (next: PanelBlock) => act(() => result.rerender(view(next))),
    viewport: () => screen.getByTestId("panel-feed-viewport"),
  };
}

function prepended(block: PanelBlock, from: number, to: number): PanelBlock {
  const tree: PanelTree = { protocol_version: 1, blocks: [block] };
  const next = applyPanelCollection(tree, {
    block: block.id ?? "",
    from: "r1",
    op: "prepend",
    first_seq: from,
    items: feedItems(from, to),
  });
  const feed = next.blocks?.[0];
  if (!feed) throw new Error("no feed");
  return feed;
}

describe("feed block [UT-046]", () => {
  beforeEach(installLayout);
  afterEach(() => {
    for (const restore of restorers.splice(0).reverse()) restore();
    vi.useRealTimers();
  });

  it("Should open a long read feed at the newest entry and keep earlier rows windowed", () => {
    const { viewport } = renderFeed(messagesFeed(feedItems(1, 81)));
    const list = viewport();
    // Report the opening scroll to the virtualizer, as a browser would.
    fireEvent.scroll(list);
    expect(list.querySelector('[data-feed-number="80"]')).toBeInTheDocument();
    expect(list.querySelector('[data-feed-number="1"]')).toBeNull();
    expect(screen.queryByTestId("panel-feed-go-newest")).toBeNull();
  });

  it("Should place the unread divider before the first item at or after unread_from", () => {
    renderFeed(messagesFeed(feedItems(1, 9), { unread_from: 6 }));

    const divider = screen.getByTestId("panel-feed-unread-divider");
    expect(divider).toHaveTextContent("3 unread");
    const row = divider.closest('[data-slot="virtual-list-row"]');
    expect(row?.querySelector('[data-slot="panel-feed-item"]')).toHaveAttribute(
      "data-feed-number",
      "6"
    );
  });

  it("Should keep the rows in view in place when the program prepends a range", () => {
    const block = messagesFeed(feedItems(10, 30));
    const feed = renderFeed(block);
    const viewport = feed.viewport();
    viewport.scrollTop = 120;
    // A user gesture ends the opening phase, after which prepends are anchored.
    fireEvent.wheel(viewport);

    const next = prepended(block, 7, 10);
    feed.rerender(next);

    const added = feedRows(next.items ?? [], null, Date.now())
      .slice(0, 3)
      .reduce((total, row) => total + feedEstimateSize(row), 0);
    expect(viewport.scrollTop).toBe(120 + added);
    expect(next.window).toMatchObject({ first: 7 });
  });

  it("Should scroll to a cited item in the window, flash it once and keep its mark", () => {
    const feed = renderFeed(messagesFeed(feedItems(1, 41)));
    const viewport = feed.viewport();
    const before = viewport.scrollTop;
    expect(before).toBeGreaterThan(0);
    // A browser reports the opening scroll with a scroll event; the layout stub only moves
    // scrollTop, and the virtualizer reads its offset from scroll events alone.
    fireEvent.scroll(viewport);

    fireEvent.click(screen.getByRole("button", { name: "Go to #28" }));
    fireEvent.scroll(viewport);

    expect(viewport.scrollTop).toBeLessThan(before);
    expect(screen.getByTestId("panel-feed-marked")).toHaveTextContent("#28");
    const cited = viewport.querySelector('[data-feed-number="28"]');
    expect(cited).toHaveAttribute("data-marked", "true");
    expect(cited).toHaveAttribute("data-flashing", "true");

    const flash = cited?.querySelector(".panel-feed-cite-flash");
    if (!flash) throw new Error("no cite flash");
    fireEvent.animationEnd(flash);

    expect(cited).not.toHaveAttribute("data-flashing");
    expect(cited).toHaveAttribute("data-marked", "true");
    expect(feed.sendEvent).not.toHaveBeenCalledWith("range", expect.anything());
  });

  it("Should trace only typed citations in either direction and return to the same unread feed", () => {
    const block = messagesFeed(
      [
        { number: 12, author: "qa", spans: [{ type: "text", text: "See #77" }] },
        {
          number: 13,
          author: "api",
          spans: [
            { type: "cite", ref: "12" },
            { type: "cite", ref: "12" },
          ],
        },
        { number: 14, author: "docs", spans: [{ type: "cite", ref: "13" }] },
        {
          number: 15,
          author: "ops",
          spans: [
            { type: "text", text: "#13" },
            { type: "mention", name: "api" },
          ],
        },
      ],
      { id: "swarm-messages", rail: true, unread_from: 14 }
    );
    const feed = renderFeed(block);
    const viewport = feed.viewport();
    const offset = viewport.scrollTop;
    const trigger = within(viewport).getByRole("button", { name: "Trace citations for #13" });
    expect(within(viewport).queryByRole("button", { name: "Trace citations for #15" })).toBeNull();
    fireEvent.click(trigger);
    const trace = screen.getByRole("region", { name: "Citation trace" });
    expect(trace).toHaveFocus();
    expect(trace).toHaveTextContent("4 loaded");
    const outgoing = within(trace).getByRole("region", { name: "Cites" });
    fireEvent.click(within(outgoing).getByRole("button", { name: "Trace #12 from qa" }));
    expect(within(trace).getByRole("article")).toHaveTextContent("See #77");
    expect(within(trace).queryByRole("button", { name: "Jump to #77" })).toBeNull();
    fireEvent.keyDown(trace, { key: "Escape" });
    const incoming = within(trace).getByRole("region", { name: "Cited by" });
    fireEvent.click(within(incoming).getByRole("button", { name: "Trace #14 from docs" }));
    fireEvent.click(within(trace).getByRole("button", { name: "Back" }));
    expect(within(trace).getByRole("article")).toHaveTextContent("#13");
    fireEvent.click(within(trace).getByRole("button", { name: "Close citation trace" }));
    expect(trigger).toHaveFocus();
    expect(feed.viewport()).toBe(viewport);
    expect(viewport.scrollTop).toBe(offset);
    expect(screen.getByTestId("panel-feed-unread-divider")).toHaveTextContent("2 unread");
    expect(screen.queryByTestId("panel-feed-marked")).toBeNull();
    expect(feed.sendEvent).not.toHaveBeenCalled();
  });

  it("Should request a missing reference only on explicit jump and ignore unrelated feeds", () => {
    const block = messagesFeed(feedItems(10, 13), { rail: true });
    const feed = renderFeed(block);
    expect(screen.queryByRole("button", { name: "Trace citations for #10" })).toBeNull();
    feed.rerender({ ...block, id: "swarm-messages" });
    fireEvent.click(screen.getByRole("button", { name: "Trace citations for #10" }));
    const trace = screen.getByRole("region", { name: "Citation trace" });
    expect(trace).toHaveTextContent("#8 outside loaded messages");
    expect(feed.sendEvent).not.toHaveBeenCalled();
    fireEvent.click(within(trace).getByRole("button", { name: "Jump to #8" }));
    expect(screen.queryByRole("region", { name: "Citation trace" })).toBeNull();
    expect(feed.sendEvent).toHaveBeenCalledWith("range", [
      { block: "swarm-messages", first: 1, last: 9 },
    ]);
    expect(screen.getByTestId("panel-feed-marked")).toHaveTextContent("#8");
  });

  it("Should focus the feed without scrolling when the mounted trace button becomes disabled", () => {
    const feed = renderFeed(messagesFeed(feedItems(1, 41), { id: "swarm-messages", rail: true }));
    const viewport = feed.viewport();
    fireEvent.scroll(viewport);
    const offset = viewport.scrollTop;
    expect(offset).toBeGreaterThan(0);
    const trigger = within(viewport).getByRole("button", { name: "Trace citations for #30" });
    fireEvent.click(trigger);
    // Use native disabled-button focus behavior even if the primitive set a tab index.
    trigger.removeAttribute("tabindex");
    trigger.setAttribute("disabled", "");

    fireEvent.keyDown(screen.getByRole("region", { name: "Citation trace" }), { key: "Escape" });

    expect(trigger).toBeInTheDocument();
    expect(trigger).toBeDisabled();
    expect(screen.getByRole("region", { name: "Swarm messages" })).toHaveFocus();
    expect(feed.viewport().scrollTop).toBe(offset);
    expect(feed.sendEvent).not.toHaveBeenCalled();
  });

  it("Should drop stale trace content and return focus to the feed when the page changes", () => {
    const block = messagesFeed(feedItems(10, 13), { id: "swarm-messages", rail: true });
    const feed = renderFeed(block);
    fireEvent.click(screen.getByRole("button", { name: "Trace citations for #12" }));
    const trace = screen.getByRole("region", { name: "Citation trace" });
    expect(trace).toHaveTextContent("Entry 12");
    feed.rerender(messagesFeed(feedItems(30, 33), { id: "swarm-messages", rail: true }));
    expect(trace).toHaveTextContent("Message #12 is no longer loaded.");
    expect(trace).not.toHaveTextContent("Entry 12");
    fireEvent.keyDown(trace, { key: "Escape" });
    expect(trace).not.toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Swarm messages" })).toHaveFocus();
    expect(feed.sendEvent).not.toHaveBeenCalled();
  });

  it("Should ask the program for the range that holds a cited item outside the window", () => {
    const feed = renderFeed(messagesFeed(feedItems(10, 20)));

    fireEvent.click(within(feed.viewport()).getByRole("button", { name: "Go to #8" }));

    expect(feed.sendEvent).toHaveBeenCalledWith("range", [
      { block: "messages", first: 1, last: 9 },
    ]);
    expect(screen.getByTestId("panel-feed-loading-earlier")).toBeInTheDocument();
  });

  it("Should keep a scrolled-up reader in place and offer Go to newest when items arrive", () => {
    const feed = renderFeed(messagesFeed(feedItems(1, 21)));
    const viewport = feed.viewport();
    expect(screen.queryByTestId("panel-feed-go-newest")).toBeNull();

    fireEvent.wheel(viewport);
    viewport.scrollTop = 0;
    fireEvent.scroll(viewport);
    feed.rerender(messagesFeed(feedItems(1, 24)));

    expect(viewport.scrollTop).toBe(0);
    expect(screen.getByTestId("panel-feed-go-newest")).toHaveAccessibleName("Go to newest, 3 new");

    fireEvent.click(screen.getByTestId("panel-feed-go-newest"));

    expect(viewport.scrollTop).toBeGreaterThan(0);
    expect(screen.queryByTestId("panel-feed-go-newest")).toBeNull();
    expect(feed.sendEvent).toHaveBeenCalledWith("focus", [{ block: "messages", read_through: 23 }]);
  });

  it("Should combine a member and a matching kind independently, even during search", () => {
    const feed = renderFeed(
      messagesFeed([{ number: 1, author: "done", kind: "done", text: "Ready to review" }], {
        filters: [
          { id: "kind:done", label: "Done" },
          { id: "member:done", label: "done" },
        ],
      })
    );

    fireEvent.click(within(feed.viewport()).getByRole("button", { name: "done" }));
    expect(feed.sendEvent).toHaveBeenLastCalledWith("filter", [
      { block: "messages", filters: ["member:done"] },
    ]);
    fireEvent.click(screen.getByTestId("panel-feed-search-open"));
    const kind = screen.getByRole("button", { name: "Done" });
    fireEvent.click(kind);
    expect(kind).toHaveAttribute("aria-pressed", "true");
    expect(feed.sendEvent).toHaveBeenLastCalledWith("filter", [
      { block: "messages", filters: ["member:done", "kind:done"] },
    ]);
    expect(screen.getByTestId("panel-feed-filter-bar")).toHaveTextContent("@done · Done");
    fireEvent.click(kind);
    expect(feed.sendEvent).toHaveBeenLastCalledWith("filter", [
      { block: "messages", filters: ["member:done"] },
    ]);
    fireEvent.click(screen.getByRole("button", { name: "Everyone" }));
    expect(feed.sendEvent).toHaveBeenLastCalledWith("filter", [{ block: "messages", filters: [] }]);
  });

  it("Should clear a previous search even when Escape follows the clear button immediately", () => {
    vi.useFakeTimers();
    const feed = renderFeed(messagesFeed(feedItems(1, 4)));
    const trigger = screen.getByTestId("panel-feed-search-open");
    fireEvent.click(trigger);
    const box = screen.getByRole("searchbox", { name: "Search" });
    fireEvent.change(box, { target: { value: "Entry" } });
    void act(() => vi.advanceTimersByTime(FEED_SEARCH_DEBOUNCE_MS));
    expect(feed.sendEvent).toHaveBeenLastCalledWith("search", [
      { block: "messages", query: "Entry" },
    ]);

    fireEvent.click(screen.getByRole("button", { name: "Clear search field" }));
    fireEvent.keyDown(box, { key: "Escape" });
    void act(() => vi.advanceTimersByTime(FEED_SEARCH_DEBOUNCE_MS));
    expect(feed.sendEvent).toHaveBeenLastCalledWith("search", [{ block: "messages", query: "" }]);
    expect(screen.queryByRole("searchbox")).toBeNull();
    expect(trigger).toHaveFocus();
  });

  it("Should send filter and search as program events, mark matches and show the program's count", () => {
    vi.useFakeTimers();
    const feed = renderFeed(messagesFeed(feedItems(1, 6)));

    fireEvent.click(screen.getByTestId("panel-feed-filter-api"));
    expect(feed.sendEvent).toHaveBeenCalledWith("filter", [
      { block: "messages", filters: ["api"] },
    ]);

    fireEvent.click(screen.getByTestId("panel-feed-search-open"));
    fireEvent.change(screen.getByRole("searchbox", { name: "Search" }), {
      target: { value: "entry 3" },
    });
    expect(feed.sendEvent).not.toHaveBeenCalledWith("search", expect.anything());
    expect(
      within(feed.viewport()).getAllByText("Entry 3", { selector: "mark" })[0]
    ).toHaveAttribute("data-slot", "search-highlight");
    void act(() => vi.advanceTimersByTime(FEED_SEARCH_DEBOUNCE_MS));
    expect(feed.sendEvent).toHaveBeenCalledWith("search", [
      { block: "messages", query: "entry 3" },
    ]);

    feed.rerender(
      messagesFeed([], { window: { first: 0, last: 0, total: 0, has_earlier: false } })
    );
    expect(screen.getByTestId("panel-feed-match-count")).toHaveTextContent("0 matches");
    expect(screen.getByTestId("panel-feed-no-match")).toHaveTextContent("Nothing matches");
  });
});
