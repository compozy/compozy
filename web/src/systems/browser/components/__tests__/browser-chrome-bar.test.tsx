import { BrowserControlLayer } from "../browser-control-layer";
import { BrowserControlStrip } from "../browser-control-strip";
import { BrowserDownloads } from "../browser-downloads";
import { BrowserCloseNotice } from "../browser-infobar";
import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { describe, it, expect, vi } from "vitest";
import {
  addressFixtures,
  downloadFixtures,
  windowChrome,
} from "../../mocks/browser-window-fixtures";
import {
  allGroupActions,
  allTabActions,
  desktopPageActions,
  menuTargets,
  streamedPageActions,
} from "../../mocks/browser-menus";
import type { BrowserPageTarget } from "../../lib/browser-menus";
import { nextBrowserZoom } from "../../lib/browser-zoom";
import { BrowserChromeBar } from "../browser-chrome-bar";
import { BrowserPageMenuContent } from "../browser-page-menu";
import { BrowserGroupMenuContent, BrowserTabMenuContent } from "../browser-tab-menu";
import { ContextMenu, ContextMenuTrigger } from "@compozy/ui";

describe("Browser chrome", () => {
  it("preserves the address draft through redirects and restores the latest location on Escape", async () => {
    const user = userEvent.setup();
    const { rerender } = render(<BrowserChromeBar {...windowChrome} />);
    const input = screen.getByRole("combobox", { name: "Address" });
    await user.click(input);
    await user.clear(input);
    await user.type(input, "example.org");
    rerender(<BrowserChromeBar {...windowChrome} url="https://shop.example/pay" />);
    expect(input).toHaveFocus();
    expect(input).toHaveValue("example.org");
    await user.keyboard("{Escape}");
    expect(input).toHaveValue("https://shop.example/pay");
  });
  it("blocks mutation while locked and offers Stop during a load", async () => {
    const stop = vi.fn();
    const reload = vi.fn();
    const { rerender } = render(
      <BrowserChromeBar {...windowChrome} reload={reload} stop={stop} locked loading />
    );
    expect(screen.getByRole("button", { name: "Stop" })).toBeDisabled();
    expect(screen.getByRole("combobox", { name: "Address" })).toHaveAttribute("readonly");
    rerender(<BrowserChromeBar {...windowChrome} reload={reload} stop={stop} loading />);
    await userEvent.click(screen.getByRole("button", { name: "Stop" }));
    expect(stop).toHaveBeenCalledOnce();
    expect(reload).not.toHaveBeenCalled();
  });
  it("switches to an open tab from the address suggestions without a navigation", async () => {
    const navigate = vi.fn();
    const openTab = vi.fn();
    render(
      <BrowserChromeBar
        {...windowChrome}
        places={addressFixtures}
        navigate={navigate}
        onOpenTab={openTab}
      />
    );
    const input = screen.getByRole("combobox", { name: "Address" });
    await userEvent.click(input);
    await userEvent.clear(input);
    await userEvent.type(input, "contrast");
    const option = await screen.findByRole("option", { name: /Switch to tab/ });
    await userEvent.click(option);
    expect(openTab).toHaveBeenCalledExactlyOnceWith("brw_contrast");
    expect(navigate).not.toHaveBeenCalled();
    expect(input).toHaveValue(windowChrome.url);
  });
  it("keeps an address that cannot open in the field with its reason", async () => {
    const navigate = vi.fn();
    render(<BrowserChromeBar {...windowChrome} navigate={navigate} />);
    const input = screen.getByRole("combobox", { name: "Address" });
    await userEvent.click(input);
    await userEvent.clear(input);
    await userEvent.type(input, "ftp://files.example{Enter}");
    const message = await screen.findByRole("alert");
    expect(input).toHaveAccessibleDescription(message.textContent ?? "");
    expect(input).toHaveAttribute("aria-invalid", "true");
    await userEvent.click(screen.getByRole("button", { name: "Edit" }));
    expect(screen.queryByRole("alert")).toBeNull();
    expect(input).toHaveFocus();
    expect(input).toHaveValue("ftp://files.example");
    expect(navigate).not.toHaveBeenCalled();
  });
  it("opens each blocked pop-up from the mark in the address field", async () => {
    const open = vi.fn();
    const popups = [
      { id: "p1", url: "https://pay.example/start" },
      { id: "p2", url: "https://help.example/chat" },
    ];
    const { rerender } = render(
      <BrowserChromeBar {...windowChrome} popups={popups} onOpenPopup={open} />
    );
    await userEvent.click(screen.getByRole("button", { name: "2 pop-ups blocked" }));
    await userEvent.click(await screen.findByRole("menuitem", { name: /help\.example/ }));
    expect(open).toHaveBeenCalledExactlyOnceWith(popups[1]);
    rerender(<BrowserChromeBar {...windowChrome} popups={[]} onOpenPopup={open} />);
    expect(screen.queryByRole("button", { name: /blocked/ })).toBeNull();
  });
  it("uses adjacent zoom steps and stops at the limits", () => {
    expect(nextBrowserZoom(125, -1)).toBe(110);
    expect(nextBrowserZoom(125, 1)).toBe(150);
    expect(nextBrowserZoom(125, 0)).toBe(100);
    expect(nextBrowserZoom(25, -1)).toBeUndefined();
    expect(nextBrowserZoom(500, 1)).toBeUndefined();
  });
});

it("keeps the idle strip silent and separates status from actions", async () => {
  const take = vi.fn();
  const { rerender } = render(<BrowserControlStrip state="idle" agent="Atlas" />);
  expect(screen.queryByRole("status")).toBeNull();
  rerender(<BrowserControlStrip state="agent" agent="Atlas" onAction={take} />);
  const button = screen.getByRole("button", { name: "Take control" });
  expect(screen.getByRole("status")).not.toContainElement(button);
  await userEvent.click(button);
  expect(take).toHaveBeenCalledOnce();
});
it("names waiting agents only while the operator has control", () => {
  const { rerender } = render(<BrowserControlStrip state="you" agent="Atlas" />);
  expect(screen.getByRole("status")).toHaveTextContent(/^You have control\.$/);
  rerender(<BrowserControlStrip state="you" agent="Atlas" waiting={["Atlas"]} />);
  expect(screen.getByRole("status")).toHaveTextContent("Atlas is waiting.");
  rerender(<BrowserControlStrip state="you" agent="Atlas" waiting={["Atlas", "Checkout"]} />);
  expect(screen.getByRole("status")).toHaveTextContent("2 agents are waiting.");
});
it("stops page input under an agent and offers control at the pointer", async () => {
  const take = vi.fn();
  render(<BrowserControlLayer agent="Atlas" onTake={take} />);
  expect(screen.queryByRole("button", { name: "Take control" })).toBeNull();
  const layer = screen.getByRole("button", { name: /Atlas uses this page/ });
  await userEvent.click(layer);
  expect(take).not.toHaveBeenCalled();
  await userEvent.keyboard("{Escape}");
  expect(screen.queryByRole("button", { name: "Take control" })).toBeNull();
  await userEvent.click(layer);
  await userEvent.click(screen.getByRole("button", { name: "Take control" }));
  expect(take).toHaveBeenCalledOnce();
});
it("offers a single list of downloads and saves the selected file", async () => {
  const save = vi.fn();
  render(<BrowserDownloads items={downloadFixtures} onSave={save} />);
  await userEvent.click(screen.getByRole("button", { name: "Downloads (2)" }));
  await userEvent.click(await screen.findByRole("button", { name: "Save Items.csv" }));
  expect(save).toHaveBeenCalledExactlyOnceWith(downloadFixtures[1]);
});
it("shows one action for each download and keeps files in progress when it clears", async () => {
  const actions = { onSave: vi.fn(), onCancel: vi.fn(), onRetry: vi.fn(), onShow: vi.fn() };
  const items = [
    { id: "a", name: "a.zip", size: 1000, received: 620, status: "progress" as const },
    { id: "b", name: "b.pdf", size: 2048, status: "done" as const },
    { id: "c", name: "c.zip", status: "failed" as const, error: "The disk is full." },
    { id: "d", name: "d.json", size: 2048, agent: "Atlas" },
  ];
  const clear = vi.fn();
  const { rerender } = render(<BrowserDownloads items={items} {...actions} onClear={clear} />);
  await userEvent.click(screen.getByRole("button", { name: "Downloads, in progress" }));
  expect(await screen.findByText("62% of 1000 B")).toBeInTheDocument();
  expect(screen.getByText("The disk is full.")).toBeInTheDocument();
  expect(screen.getByText("2 KB · From Atlas")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Cancel the download of a.zip" }));
  await userEvent.click(screen.getByRole("button", { name: "Show b.pdf in its folder" }));
  await userEvent.click(screen.getByRole("button", { name: "Retry the download of c.zip" }));
  await userEvent.click(screen.getByRole("button", { name: "Save d.json" }));
  expect(actions.onCancel).toHaveBeenCalledExactlyOnceWith(items[0]);
  expect(actions.onShow).toHaveBeenCalledExactlyOnceWith(items[1]);
  expect(actions.onRetry).toHaveBeenCalledExactlyOnceWith(items[2]);
  expect(actions.onSave).toHaveBeenCalledExactlyOnceWith(items[3]);
  await userEvent.click(screen.getByRole("button", { name: "Clear list" }));
  expect(clear).toHaveBeenCalledOnce();
  rerender(<BrowserDownloads items={items.slice(0, 1)} {...actions} onClear={clear} />);
  expect(screen.queryByRole("button", { name: "Clear list" })).toBeNull();
});
it("names the tab that could not close, or counts them, and tries again", async () => {
  const actions = { onRetry: vi.fn(), onDismiss: vi.fn() };
  const { rerender } = render(<BrowserCloseNotice titles={["Cart"]} {...actions} />);
  expect(screen.getByRole("status")).toHaveTextContent("Cart could not close.");
  await userEvent.click(screen.getByRole("button", { name: "Try again" }));
  expect(actions.onRetry).toHaveBeenCalledOnce();
  rerender(<BrowserCloseNotice titles={[""]} {...actions} />);
  expect(screen.getByRole("status")).toHaveTextContent("Untitled page could not close.");
  rerender(<BrowserCloseNotice titles={["Cart", "Checkout"]} {...actions} />);
  expect(screen.getByRole("status")).toHaveTextContent("2 tabs could not close.");
  await userEvent.click(screen.getByRole("button", { name: "Dismiss notice" }));
  expect(actions.onDismiss).toHaveBeenCalledOnce();
});
it("keeps private profile actions out of the menu while preserving narrow toolbar actions", async () => {
  const user = userEvent.setup();
  const more = vi.fn();
  render(<BrowserChromeBar {...windowChrome} incognito profile="Incognito" more={more} />);
  await user.click(screen.getByRole("button", { name: "More" }));
  const menu = await screen.findByRole("menu");
  expect(menu).not.toHaveTextContent("Clear cookies and cache");
  expect(menu).not.toHaveTextContent("Use this computer");
  expect(screen.getByRole("menuitem", { name: "Screenshot" })).toHaveAttribute(
    "aria-disabled",
    "true"
  );
  await user.click(screen.getByRole("menuitem", { name: "Device toolbar" }));
  expect(more).toHaveBeenCalledExactlyOnceWith("device");
});

it("adds a screenshot to the conversation while an agent has control, and only with a composer", async () => {
  const user = userEvent.setup();
  const add = vi.fn();
  const { rerender } = render(<BrowserChromeBar {...windowChrome} locked onAddScreenshot={add} />);
  await user.click(screen.getByRole("button", { name: "More" }));
  const names = (await screen.findAllByRole("menuitem")).map(item => item.textContent);
  expect(names.indexOf("Add screenshot to conversation")).toBe(names.indexOf("Screenshot") + 1);
  await user.click(screen.getByRole("menuitem", { name: "Add screenshot to conversation" }));
  expect(add).toHaveBeenCalledOnce();
  rerender(<BrowserChromeBar {...windowChrome} />);
  await user.click(screen.getByRole("button", { name: "More" }));
  await screen.findByRole("menuitem", { name: "Screenshot" });
  expect(screen.queryByRole("menuitem", { name: "Add screenshot to conversation" })).toBeNull();
});

it("keeps find, zoom and the screenshot while an agent has control", async () => {
  const user = userEvent.setup();
  const setZoom = vi.fn();
  const disabled = (name: RegExp) =>
    screen.getByRole("menuitem", { name }).getAttribute("aria-disabled") === "true";
  const { rerender } = render(<BrowserChromeBar {...windowChrome} locked setZoom={setZoom} />);
  await user.click(screen.getByRole("button", { name: "More" }));
  await screen.findByRole("menu");
  // An older daemon changes the page only for the owner of its control.
  expect(disabled(/^Find on page/)).toBe(true);
  expect(screen.getByRole("button", { name: "Zoom in" })).toBeDisabled();
  rerender(<BrowserChromeBar {...windowChrome} locked passive setZoom={setZoom} />);
  expect(disabled(/^Find on page/)).toBe(false);
  expect(disabled(/^Screenshot/)).toBe(false);
  expect(disabled(/^Device toolbar/)).toBe(true);
  await user.click(screen.getByRole("button", { name: "Zoom in" }));
  expect(setZoom).toHaveBeenCalledOnce();
});

async function openMenu(content: ReactNode) {
  const { unmount } = render(
    <ContextMenu>
      <ContextMenuTrigger>Page area</ContextMenuTrigger>
      {content}
    </ContextMenu>
  );
  fireEvent.contextMenu(screen.getByText("Page area"));
  await screen.findByRole("menu");
  return { names: screen.getAllByRole("menuitem").map(item => item.textContent), unmount };
}
describe("Browser menus", () => {
  it.each<[BrowserPageTarget["kind"], string[], string[]]>([
    [
      "page",
      ["Back", "Forward", "Reload", "Copy", "Paste", "Select all", "Inspect"],
      ["Back", "Forward", "Reload", "Copy", "Paste", "Select all"],
    ],
    [
      "link",
      ["Open in new tab", "Copy link address", "Inspect"],
      ["Open in new tab", "Copy link address"],
    ],
    ["image", ["Copy image", "Save image", "Inspect"], []],
    [
      "selection",
      ["Copy", "Search DuckDuckGo", "Add to conversation", "Inspect"],
      ["Copy", "Search DuckDuckGo", "Add to conversation"],
    ],
    ["field", ["Copy", "Paste", "Select all", "Inspect"], ["Copy", "Paste", "Select all"]],
  ])(
    "offers only the actions that the runtime supports on a %s",
    async (kind, desktop, streamed) => {
      const options = { target: menuTargets[kind], onAction: vi.fn() };
      const { names, unmount } = await openMenu(
        <BrowserPageMenuContent {...options} can={desktopPageActions} />
      );
      expect(names).toEqual(desktop);
      unmount();
      if (!streamed.length) {
        const { container } = render(
          <BrowserPageMenuContent {...options} can={streamedPageActions} />
        );
        expect(container).toBeEmptyDOMElement();
        return;
      }
      const stream = await openMenu(
        <BrowserPageMenuContent {...options} can={streamedPageActions} />
      );
      expect(stream.names).toEqual(streamed);
    }
  );
  it("offers the link around an image or selected text", async () => {
    const link = "https://shop.example/cart";
    const action = vi.fn();
    const { names } = await openMenu(
      <BrowserPageMenuContent
        target={{ kind: "selection", text: "Cart", link }}
        can={streamedPageActions}
        onAction={action}
      />
    );
    expect(names).toEqual([
      "Open in new tab",
      "Copy link address",
      "Copy",
      "Search DuckDuckGo",
      "Add to conversation",
    ]);
    await userEvent.click(screen.getByRole("menuitem", { name: "Open in new tab" }));
    expect(action).toHaveBeenCalledExactlyOnceWith("openLink", {
      kind: "selection",
      text: "Cart",
      link,
    });
  });
  it("offers only Copy for a selection whose text is not reported", async () => {
    const { names } = await openMenu(
      <BrowserPageMenuContent
        target={{ kind: "selection", text: "" }}
        can={streamedPageActions}
        onAction={vi.fn()}
      />
    );
    expect(names).toEqual(["Copy"]);
    expect(screen.getByRole("menuitem", { name: "Copy" })).not.toHaveAttribute(
      "aria-disabled",
      "true"
    );
  });
  it("shows the keys of the keymap, and disables what an agent's control prevents", async () => {
    const action = vi.fn();
    await openMenu(
      <BrowserPageMenuContent
        target={{ kind: "field", selected: true }}
        can={desktopPageActions}
        locked
        shortcuts={{ copy: "Ctrl+Shift+C" }}
        onAction={action}
      />
    );
    expect(screen.getByRole("menuitem", { name: /^Paste/ })).toHaveAttribute(
      "aria-disabled",
      "true"
    );
    const copy = screen.getByRole("menuitem", { name: /^Copy/ });
    expect(copy).toHaveTextContent("Ctrl+Shift+C");
    await userEvent.click(copy);
    expect(action).toHaveBeenCalledExactlyOnceWith("copy", { kind: "field", selected: true });
  });
  it("disables Copy and Paste on a page that has no selection and no field", async () => {
    await openMenu(
      <BrowserPageMenuContent
        target={{ kind: "page" }}
        can={desktopPageActions}
        onAction={vi.fn()}
      />
    );
    for (const name of [/^Copy/, /^Paste/])
      expect(screen.getByRole("menuitem", { name })).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByRole("menuitem", { name: /^Select all/ })).not.toHaveAttribute(
      "aria-disabled",
      "true"
    );
  });
  it("does not offer to open a link that has no page", async () => {
    const { names } = await openMenu(
      <BrowserPageMenuContent
        target={{ kind: "link", url: "mailto:orders@shop.example" }}
        can={streamedPageActions}
        onAction={vi.fn()}
      />
    );
    expect(names).toEqual(["Copy link address"]);
  });
  it("offers Pin on the operator's tab and Close group on an agent's tab", async () => {
    const action = vi.fn();
    const own = await openMenu(
      <BrowserTabMenuContent
        tab={{ pinned: true, sound: "muted", group: { key: "operator" } }}
        can={allTabActions}
        onAction={action}
      />
    );
    expect(own.names).toEqual([
      "Reload",
      "Duplicate",
      "Copy address",
      "Open in split",
      "Unpin",
      "Unmute",
      "Close",
      "Close others",
      "Reopen closed tab",
    ]);
    expect(screen.getByRole("menuitem", { name: "Close others" })).toHaveAttribute(
      "aria-disabled",
      "true"
    );
    await userEvent.click(screen.getByRole("menuitem", { name: "Unpin" }));
    expect(action).toHaveBeenCalledExactlyOnceWith("unpin");
    own.unmount();
    const agent = await openMenu(
      <BrowserTabMenuContent
        tab={{ pinned: false, group: { key: "session:checkout" } }}
        can={allTabActions}
        hasOthers
        hasClosed
        onAction={action}
      />
    );
    expect(agent.names).toEqual([
      "Reload",
      "Duplicate",
      "Copy address",
      "Open in split",
      "Close",
      "Close others",
      "Close group",
      "Reopen closed tab",
    ]);
  });
  it("leaves the session out of the menu of a group that has none", async () => {
    const { names } = await openMenu(
      <BrowserGroupMenuContent
        collapsed
        can={new Set([...allGroupActions].filter(action => action !== "openSession"))}
        onAction={vi.fn()}
      />
    );
    expect(names).toEqual(["Expand group", "Close group"]);
  });
});
