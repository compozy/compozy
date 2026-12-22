import { expect, it, onTestFinished, vi } from "vitest";
import { acceptsDesktopInput, type BrowserDesktopBridge } from "../browser-desktop";
import { leaseDesktopGuest } from "../desktop-guest-layer";
import { browserTabFixture } from "../../mocks/browser-wire-fixtures";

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
  const on = vi.fn<BrowserDesktopBridge["on"]>().mockReturnValue(vi.fn());
  const element = document.createElement("div");
  Object.defineProperties(element, {
    clientWidth: { value: 800 },
    clientHeight: { value: 600 },
    checkVisibility: { value: () => true },
  });
  document.body.append(element);
  const bridge: BrowserDesktopBridge = {
    authorize: vi.fn().mockResolvedValue({ src: "about:blank", partition: "guest" }),
    pick: vi.fn(),
    releaseFocus: vi.fn().mockResolvedValue(undefined),
    setDisplay: vi.fn().mockResolvedValue(undefined),
    showDownload: vi.fn(),
    toggleDevTools: vi.fn(),
    on,
  };
  const release = leaseDesktopGuest(bridge, "checkout", {
    element,
    ready: true,
    preview: undefined,
    zoom: 1,
    failure: vi.fn(),
  });
  const notice = (name: string) => on.mock.calls.find(([event]) => event === name)![1];
  onTestFinished(() => {
    release();
    notice("release")({ tab_id: "checkout" });
    element.remove();
  });
  await Promise.resolve();
  const stage = document.querySelector<HTMLElement>('[data-browser-guest="checkout"]')!;
  const guest = stage.querySelector<HTMLElement>("webview")!;
  guest.dispatchEvent(new Event("dom-ready"));
  guest.tabIndex = 0;
  guest.focus();
  expect(guest).toHaveFocus();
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
