import { render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { browserDesktopBridge } from "../../lib/browser-desktop";
import { BrowserWindowSkeleton } from "../browser-window-skeleton";

afterEach(() => {
  vi.unstubAllGlobals();
});
describe("Browser window integration", () => {
  it("announces a busy status until the OS window loads", () => {
    render(<BrowserWindowSkeleton />);
    const status = screen.getByRole("status", { name: "Loading Browser" });
    expect(status).toHaveAttribute("aria-busy", "true");
    expect(status).toHaveTextContent("Loading Browser");
  });
  it("prefers the product preload and falls back to the desktop bridge", () => {
    const primary = { authorize: vi.fn() };
    const fallback = { authorize: vi.fn() };
    vi.stubGlobal("compozyDesktop", { browser: fallback });
    vi.stubGlobal("compozyShell", { browser: primary });
    expect(browserDesktopBridge()).toBe(primary);
    vi.stubGlobal("compozyShell", undefined);
    expect(browserDesktopBridge()).toBe(fallback);
    vi.stubGlobal("compozyDesktop", undefined);
    expect(browserDesktopBridge()).toBeUndefined();
  });
});
