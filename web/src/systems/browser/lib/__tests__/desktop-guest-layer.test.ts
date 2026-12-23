import { act, render, screen } from "@testing-library/react";
import { createElement, useEffect, useLayoutEffect, useRef } from "react";
import { expect, it, onTestFinished, vi } from "vitest";
import { acceptsDesktopInput, type BrowserDesktopBridge } from "../browser-desktop";
import { leaseDesktopGuest } from "../desktop-guest-layer";
import { browserTabFixture } from "../../mocks/browser-wire-fixtures";

function makeBridge() {
  const on = vi.fn<BrowserDesktopBridge["on"]>().mockReturnValue(vi.fn());
  const bridge: BrowserDesktopBridge = {
    authorize: vi.fn().mockResolvedValue({ src: "about:blank", partition: "guest" }),
    pick: vi.fn(),
    releaseFocus: vi.fn().mockResolvedValue(undefined),
    setDisplay: vi.fn().mockResolvedValue(undefined),
    showDownload: vi.fn(),
    toggleDevTools: vi.fn(),
    on,
  };
  const notice = (name: string) => on.mock.calls.find(([event]) => event === name)![1];
  return { bridge, notice };
}

function leaseVisible(bridge: BrowserDesktopBridge, id: string, element: HTMLElement) {
  Object.defineProperties(element, {
    clientWidth: { value: 800 },
    clientHeight: { value: 600 },
    checkVisibility: { value: () => true },
  });
  return leaseDesktopGuest(bridge, id, {
    element,
    ready: true,
    preview: undefined,
    zoom: 1,
    failure: vi.fn(),
  });
}

function focusGuest(id: string) {
  const stage = document.querySelector<HTMLElement>(`[data-browser-guest="${id}"]`)!;
  const guest = stage.querySelector<HTMLElement>("webview")!;
  guest.dispatchEvent(new Event("dom-ready"));
  guest.tabIndex = 0;
  guest.focus();
  expect(guest).toHaveFocus();
  return { stage, guest };
}

it("rejects a stale driving flag while an agent controls the native page", () => {
  const tab = browserTabFixture({
    tab_id: "checkout",
    title: "Shop",
    url: "https://shop.example",
    runtime: "desktop",
    browser_profile: "default",
    control: {
      owner: "agent:session",
      epoch: 2,
      devtools: false,
      annotating: false,
      draining: false,
    },
    viewer: { can_close: true, can_drive: true, driving: true },
    viewport: { mode: "fill", width: 800, height: 600 },
    vault_tainted: false,
    pending_dialog: null,
    pending_file_choosers: [],
  });
  expect(acceptsDesktopInput(tab, true)).toBe(false);
  const free = { ...tab, control: { ...tab.control, owner: "unclaimed" } };
  expect(acceptsDesktopInput(free, false)).toBe(false);
  expect(acceptsDesktopInput(free, true)).toBe(true);
});

it("removes focus and blocks native input during the agent turn without replacing the guest", async () => {
  const { bridge, notice } = makeBridge();
  const element = document.createElement("div");
  document.body.append(element);
  const release = leaseVisible(bridge, "checkout", element);
  onTestFinished(() => {
    release();
    notice("release")({ tab_id: "checkout" });
    element.remove();
  });
  await Promise.resolve();
  const { stage, guest } = focusGuest("checkout");
  const turn = notice("turn");
  turn({ tab_id: "other", active: true });
  expect(guest).toHaveFocus();
  turn({ tab_id: "checkout", active: true });
  expect(guest).not.toHaveFocus();
  expect(bridge.releaseFocus).toHaveBeenCalledExactlyOnceWith("checkout");
  expect(stage.inert).toBe(true);
  expect(stage.style.pointerEvents).toBe("none");
  turn({ tab_id: "checkout", active: false });
  expect(stage.inert).toBe(false);
  expect(stage.style.pointerEvents).toBe("auto");
  expect(stage.firstElementChild).toBe(guest);
});

it("does not focus the page again when its window shows a field instead", async () => {
  const { bridge, notice } = makeBridge();
  function BrowserPane({ page }: { page: boolean }) {
    const slot = useRef<HTMLDivElement>(null);
    const address = useRef<HTMLInputElement>(null);
    useLayoutEffect(() => {
      if (page && slot.current) return leaseVisible(bridge, "orders", slot.current);
    }, [page]);
    useEffect(() => {
      if (!page) address.current?.focus();
    }, [page]);
    return page
      ? createElement("div", { ref: slot })
      : createElement("input", { ref: address, "aria-label": "Address" });
  }
  const { rerender } = render(createElement(BrowserPane, { page: true }));
  onTestFinished(() => notice("release")({ tab_id: "orders" }));
  await act(async () => {});
  const { stage, guest } = focusGuest("orders");
  // Electron confirms this focus later, and then takes the keyboard from the field.
  const focusPage = vi.spyOn(guest, "focus");

  rerender(createElement(BrowserPane, { page: false }));
  await act(async () => {});

  expect(focusPage).not.toHaveBeenCalled();
  expect(stage.inert).toBe(true);
  expect(bridge.releaseFocus).toHaveBeenCalledWith("orders");
  expect(screen.getByRole("textbox", { name: "Address" })).toHaveFocus();
});
