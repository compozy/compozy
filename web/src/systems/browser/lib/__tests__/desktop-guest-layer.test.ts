import { act, render, screen } from "@testing-library/react";
import { createElement, useEffect, useLayoutEffect, useRef } from "react";
import { describe, expect, it, onTestFinished, vi } from "vitest";
import { acceptsDesktopInput, type BrowserDesktopBridge } from "../browser-desktop";
import { leaseDesktopGuest } from "../desktop-guest-layer";
import { browserTabFixture } from "../../mocks/browser-wire-fixtures";
import { promptFixtures } from "../../mocks/browser-window-fixtures";

function makeBridge() {
  const on = vi.fn<BrowserDesktopBridge["on"]>().mockReturnValue(vi.fn());
  const bridge: BrowserDesktopBridge = {
    authorize: vi.fn().mockResolvedValue({ src: "about:blank", partition: "guest" }),
    pick: vi.fn(),
    releaseFocus: vi.fn().mockResolvedValue(undefined),
    setDisplay: vi.fn().mockResolvedValue(undefined),
    showDownload: vi.fn(),
    toggleDevTools: vi.fn(),
    lendsKeyboard: true,
    on,
  };
  const notice = (name: string) => on.mock.calls.find(([event]) => event === name)![1];
  return { bridge, notice };
}

function leaseVisible(
  bridge: BrowserDesktopBridge,
  id: string,
  element: HTMLElement,
  covered = false
) {
  Object.defineProperties(element, {
    clientWidth: { value: 800, configurable: true },
    clientHeight: { value: 600, configurable: true },
    checkVisibility: { value: () => true, configurable: true },
  });
  return leaseDesktopGuest(bridge, id, {
    element,
    ready: true,
    preview: undefined,
    zoom: 1,
    covered,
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

it("blocks native input while a prompt of the page covers it", () => {
  const tab = browserTabFixture({
    tab_id: "orders",
    runtime: "desktop",
    control: {
      owner: "human:operator",
      epoch: 3,
      devtools: false,
      annotating: false,
      draining: false,
    },
    viewer: { can_close: true, can_drive: true, driving: true },
    pending_dialog: null,
    pending_file_choosers: [],
  });
  expect(acceptsDesktopInput(tab, true)).toBe(true);
  // A click on the sign-in form must not reach the webview below it.
  expect(acceptsDesktopInput({ ...tab, pending_dialog: promptFixtures.auth }, true)).toBe(false);
  const choosing = { ...tab, pending_file_choosers: [promptFixtures.chooser] };
  expect(acceptsDesktopInput(choosing, true)).toBe(false);
  // The window shows no prompt on a vault page or during a pick, so the page keeps its input.
  expect(acceptsDesktopInput({ ...choosing, vault_tainted: true }, true)).toBe(true);
  const picking = { ...choosing, control: { ...choosing.control, annotating: true } };
  expect(acceptsDesktopInput(picking, true, "annotation-1")).toBe(true);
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

it("hides the page below an opaque card and shows the same guest again", async () => {
  const { bridge, notice } = makeBridge();
  const element = document.createElement("div");
  document.body.append(element);
  let release = leaseVisible(bridge, "expired", element);
  onTestFinished(() => {
    release();
    notice("release")({ tab_id: "expired" });
    element.remove();
  });
  await Promise.resolve();
  const { stage, guest } = focusGuest("expired");
  const visibleClip = stage.style.clipPath;
  expect(stage.style.visibility).toBe("visible");
  release();
  release = leaseVisible(bridge, "expired", element, true);
  expect(stage.style.visibility).toBe("hidden");
  const place = stage.getBoundingClientRect();
  notice("turn")({ tab_id: "expired", active: true });
  expect(stage.style.clipPath).not.toBe(visibleClip);
  expect(stage.style.visibility).toBe("visible");
  expect(stage.getBoundingClientRect()).toEqual(place);
  expect(stage.inert).toBe(true);
  expect(stage.style.pointerEvents).toBe("none");
  notice("turn")({ tab_id: "expired", active: false });
  expect(stage.style.visibility).toBe("hidden");
  expect(stage.style.opacity).toBe("");
  release();
  release = leaseVisible(bridge, "expired", element);
  expect(stage.style.clipPath).toBe(visibleClip);
  expect(stage.style.visibility).toBe("visible");
  expect(stage.firstElementChild).toBe(guest);
});

it("tells the app the size of the page once for each new size", async () => {
  const { bridge, notice } = makeBridge();
  const setPlace = vi.fn().mockResolvedValue(undefined);
  bridge.setPlace = setPlace;
  const element = document.createElement("div");
  document.body.append(element);
  let release = leaseVisible(bridge, "placed", element);
  onTestFinished(() => {
    release();
    notice("release")({ tab_id: "placed" });
    element.remove();
  });
  await Promise.resolve();
  expect(setPlace).not.toHaveBeenCalled();
  focusGuest("placed");
  expect(setPlace).toHaveBeenCalledExactlyOnceWith("placed", 800, 600);
  release();
  release = leaseVisible(bridge, "placed", element);
  expect(setPlace).toHaveBeenCalledOnce();
  Object.defineProperty(element, "clientWidth", { value: 500, configurable: true });
  notice("turn")({ tab_id: "placed", active: false });
  expect(setPlace).toHaveBeenLastCalledWith("placed", 500, 600);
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

describe("the keyboard during an agent action", () => {
  async function lentPage() {
    const { bridge, notice } = makeBridge();
    const place = document.createElement("div");
    const composer = document.createElement("textarea");
    const address = document.createElement("input");
    document.body.append(place, composer, address);
    const release = leaseVisible(bridge, "invoice", place);
    onTestFinished(() => {
      release();
      notice("release")({ tab_id: "invoice" });
      for (const element of [place, composer, address]) element.remove();
    });
    await Promise.resolve();
    const { stage, guest } = focusGuest("invoice");
    notice("turn")({ tab_id: "invoice", active: true });
    vi.mocked(bridge.releaseFocus!).mockClear();
    const keyboard = (page: boolean) => notice("keyboard")({ tab_id: "invoice", page });
    return { address, bridge, composer, guest, keyboard, stage };
  }

  it("goes to the page and back to the field with its selection", async () => {
    const { bridge, composer, guest, keyboard, stage } = await lentPage();
    composer.value = "Check the total";
    composer.focus();
    composer.setSelectionRange(6, 9);
    keyboard(true);
    expect(guest).toHaveFocus();
    // A change of the layout does not take the keyboard from the action.
    window.dispatchEvent(new Event("resize"));
    await new Promise(resolve => requestAnimationFrame(resolve));
    expect(guest).toHaveFocus();
    expect(bridge.releaseFocus).not.toHaveBeenCalled();
    expect(stage.inert).toBe(true);

    keyboard(false);
    expect(composer).toHaveFocus();
    expect([composer.selectionStart, composer.selectionEnd]).toEqual([6, 9]);
  });

  it("leaves the keyboard in a field that the operator selected later", async () => {
    const { address, composer, keyboard } = await lentPage();
    composer.focus();
    keyboard(true);
    address.focus();
    keyboard(false);
    expect(address).toHaveFocus();
  });

  it("goes to a prompt that opened during the action, also after a late focus of the page", async () => {
    const { address: prompt, composer, guest, keyboard } = await lentPage();
    composer.focus();
    keyboard(true);
    prompt.focus();
    // Electron confirms the focus of the page after the prompt got the keyboard.
    guest.focus();
    keyboard(false);
    expect(prompt).toHaveFocus();
  });

  it("leaves the page when no field had the keyboard or the field is gone", async () => {
    const { composer, guest, keyboard } = await lentPage();
    keyboard(true);
    expect(guest).toHaveFocus();
    keyboard(false);
    expect(guest).not.toHaveFocus();
    expect(document.body).not.toHaveAttribute("tabindex");
    composer.focus();
    keyboard(true);
    composer.remove();
    keyboard(false);
    expect(guest).not.toHaveFocus();
  });

  it("goes back to the field after the page is gone", async () => {
    const { composer, guest, keyboard } = await lentPage();
    composer.focus();
    keyboard(true);
    guest.remove();
    keyboard(false);
    expect(composer).toHaveFocus();
  });
});
