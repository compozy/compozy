import { BrowserControlChip } from "../browser-control-chip";
import { BrowserControlLayer } from "../browser-control-layer";
import { BrowserControlStrip } from "../browser-control-strip";
import { BrowserDownloads } from "../browser-downloads";
import { BrowserCloseNotice } from "../browser-infobar";
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { describe, it, expect, onTestFinished, vi } from "vitest";
import {
  addressFixtures,
  chipFixtures,
  downloadFixtures,
  stripFixtures,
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
import { ContextMenu, ContextMenuTrigger, toast } from "@compozy/ui";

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
    rerender(<BrowserChromeBar {...windowChrome} reload={reload} stop={stop} />);
    expect(screen.getByRole("button", { name: "Reload" })).toHaveFocus();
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
  it("completes a visited host with selected text, until the operator deletes it (UT-028)", async () => {
    const user = userEvent.setup();
    const navigate = vi.fn();
    render(<BrowserChromeBar {...windowChrome} places={addressFixtures} navigate={navigate} />);
    const input = screen.getByRole<HTMLInputElement>("combobox", { name: "Address" });
    const first = () => screen.getAllByRole("option")[0];
    await user.click(input);
    await user.clear(input);
    await user.type(input, "web");
    expect(input).toHaveValue("webaim.org");
    expect([input.selectionStart, input.selectionEnd]).toEqual([3, 10]);
    expect(first()).toHaveAccessibleName("webaim.org Open");
    await user.keyboard("{Backspace}");
    expect(input).toHaveValue("web");
    expect(first()).toHaveAccessibleName("web Search DuckDuckGo");
    expect(first()).toHaveAttribute("aria-selected", "true");
    await user.keyboard("a{Enter}");
    expect(navigate).toHaveBeenCalledExactlyOnceWith("https://webaim.org/");
  });
  it.each([{ isComposing: true }, { keyCode: 229 }])(
    "ends an IME composition with Enter and does nothing more for %o (UT-028)",
    async composition => {
      const navigate = vi.fn();
      render(<BrowserChromeBar {...windowChrome} places={addressFixtures} navigate={navigate} />);
      const input = screen.getByRole("combobox", { name: "Address" });
      await userEvent.click(input);
      fireEvent.change(input, { target: { value: "かな" } });
      await screen.findByRole("option", { name: /^かな/ });
      fireEvent.keyDown(input, { key: "Enter", ...composition });
      expect(navigate).not.toHaveBeenCalled();
      expect(input).toHaveValue("かな");
      fireEvent.keyDown(input, { key: "Enter" });
      expect(navigate).toHaveBeenCalledOnce();
    }
  );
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

describe("Page control in the toolbar (UT-026)", () => {
  it.each([
    [
      "agent",
      "Checkout reviewer",
      "Checkout reviewer uses this page. You can scroll, find, zoom and copy.",
      "Take control",
    ],
    [
      "waiting",
      "You have control",
      "You have control. Checkout reviewer is waiting.",
      "Return to agent",
    ],
    ["you", "You have control", "You have control.", "Return to agent"],
    ["transfer", "Transferring control", "Transferring control…", undefined],
    ["viewer", "You can view this page only", "You can view this page only.", undefined],
    [
      "other-person",
      "Another person is driving",
      "You can view this page only. Another person is driving.",
      undefined,
    ],
  ] as const)(
    "shows %s with its text and its one action",
    async (name, label, sentence, action) => {
      const onAction = vi.fn();
      const chip = {
        ...chipFixtures[name === "agent" ? "passive" : name],
        ...(action && { onAction }),
      };
      render(<BrowserChromeBar {...windowChrome} control={chip} />);
      expect(screen.getByText(label)).toBeInTheDocument();
      const status = screen.getByRole("status");
      expect(status.textContent).toBe(sentence);
      expect(screen.getByRole("img", { name: sentence })).toHaveAttribute("tabindex", "0");
      const actions = screen.queryAllByRole("button", { name: /Take control|Return to agent/ });
      expect(actions.map(button => button.textContent)).toEqual(action ? [action] : []);
      if (!actions[0]) return;
      expect(status).not.toContainElement(actions[0]);
      await userEvent.click(actions[0]);
      expect(onAction).toHaveBeenCalledOnce();
    }
  );
  it("has no chip on a page that no agent used, and keeps one region for the next change", () => {
    const { rerender } = render(<BrowserControlChip />);
    const status = screen.getByRole("status");
    expect(status).toBeEmptyDOMElement();
    expect(screen.queryByRole("img")).toBeNull();
    rerender(<BrowserControlChip chip={chipFixtures.agent} />);
    expect(screen.getByRole("status")).toBe(status);
    expect(status).toHaveTextContent("Checkout reviewer uses this page.");
  });
  it("counts the agents that wait", () => {
    render(<BrowserControlChip chip={{ ...chipFixtures.you, waiting: ["Atlas", "Checkout"] }} />);
    expect(screen.getByText("2 waiting")).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent("2 agents are waiting.");
  });
  it("keeps the strip above the page for a sign-in and for DevTools", async () => {
    const actions = { onAction: vi.fn(), onCancel: vi.fn() };
    const { rerender } = render(
      <BrowserControlStrip {...stripFixtures.login} agent="Atlas" {...actions} />
    );
    expect(screen.getByRole("status")).toHaveTextContent(
      "Atlas needs you to sign in to shop.example"
    );
    await userEvent.click(screen.getByRole("button", { name: "Done signing in" }));
    await userEvent.click(screen.getByRole("button", { name: "Decline" }));
    expect(actions.onAction).toHaveBeenCalledOnce();
    expect(actions.onCancel).toHaveBeenCalledOnce();
    rerender(<BrowserControlStrip {...stripFixtures.devtools} agent="Atlas" {...actions} />);
    await userEvent.click(screen.getByRole("button", { name: "Close DevTools" }));
    expect(actions.onAction).toHaveBeenCalledTimes(2);
  });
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
it("translates an expired download when the operator changes the language", async () => {
  const previous = getLocalePreference();
  setLocalePreference("en");
  try {
    const files = [{ id: "a", name: "a.zip", status: "failed", reason: "expired" }] as const;
    render(<BrowserDownloads items={files} onSave={vi.fn()} defaultOpen />);
    const english = "The download reached the 30-minute limit. Start it again.";
    expect(await screen.findByText(english)).toBeInTheDocument();
    act(() => {
      setLocalePreference("pt-BR");
    });
    expect(
      await screen.findByText("O download atingiu o limite de 30 minutos. Inicie-o novamente.")
    ).toBeInTheDocument();
    expect(screen.queryByText(english)).not.toBeInTheDocument();
  } finally {
    act(() => {
      setLocalePreference(previous);
    });
  }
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
  // This client reads the file from the daemon, and the app cannot stop that.
  const read = { id: "e", name: "e.pdf", size: 1000, status: "progress" as const };
  rerender(<BrowserDownloads items={[read]} {...actions} onClear={clear} />);
  expect(screen.getByText("e.pdf")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Cancel the download of e.pdf" })).toBeNull();
});
it("offers no action for a file that only its page can start again", async () => {
  const actions = { onSave: vi.fn(), onRetry: vi.fn() };
  const items = [
    { id: "a", name: "a.csv", size: 2048, status: "progress", transfer: true },
    { id: "b", name: "b.csv", status: "failed", transfer: true },
  ] as const;
  render(<BrowserDownloads items={items} {...actions} defaultOpen />);
  expect(await screen.findByText("2 KB · Waiting to download")).toBeInTheDocument();
  expect(screen.getByText("Download failed.")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: /Retry|Save|Cancel/ })).toBeNull();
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

it.each([
  ["copied", undefined, "success", "Address copied"],
  ["refused", new Error("denied"), "error", "Could not copy the address"],
] as const)("says that the address of the More menu was %s", async (_case, refusal, kind, text) => {
  const user = userEvent.setup();
  const original = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  const notice = vi.spyOn(toast, kind);
  const writeText = refusal
    ? vi.fn().mockRejectedValue(refusal)
    : vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
  try {
    render(<BrowserChromeBar {...windowChrome} />);
    await user.click(screen.getByRole("button", { name: "More" }));
    await user.click(await screen.findByRole("menuitem", { name: "Copy address" }));
    expect(writeText).toHaveBeenCalledExactlyOnceWith(windowChrome.url);
    await waitFor(() => expect(notice).toHaveBeenCalledWith(expect.stringContaining(text)));
  } finally {
    if (original) Object.defineProperty(navigator, "clipboard", original);
    else Reflect.deleteProperty(navigator, "clipboard");
    notice.mockRestore();
  }
});

it("gives the space of history actions to the address in a tight bar", async () => {
  const width = vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(1040);
  onTestFinished(() => width.mockRestore());
  const history = () =>
    screen
      .queryAllByRole("button", { name: /^(Back|Forward|Reload)$/ })
      .map(button => button.getAttribute("aria-label"));
  const agent = { ...windowChrome, locked: true, control: chipFixtures.agent };
  const wide = render(<BrowserChromeBar {...agent} />);
  expect(history()).toEqual(["Back", "Forward", "Reload"]);
  wide.unmount();
  width.mockReturnValue(366);
  const { rerender } = render(<BrowserChromeBar {...agent} />);
  expect(history()).toEqual([]);
  expect(screen.getByRole("combobox", { name: "Address" })).toHaveValue(windowChrome.url);
  expect(screen.getByRole("button", { name: "Take control" })).toBeEnabled();
  // The operator took control, so the actions work again. Forward is in the menu.
  const forward = vi.fn();
  rerender(<BrowserChromeBar {...windowChrome} control={chipFixtures.you} forward={forward} />);
  expect(history()).toEqual(["Back", "Reload"]);
  await userEvent.click(screen.getByRole("button", { name: "More" }));
  await userEvent.click(await screen.findByRole("menuitem", { name: "Forward" }));
  expect(forward).toHaveBeenCalledOnce();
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
