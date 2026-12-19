import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, it, expect, vi } from "vitest";
import { windowChrome } from "../../mocks/browser-window-fixtures";
import { BrowserChromeBar, nextBrowserZoom } from "../browser-chrome-bar";

describe("Browser chrome", () => {
  it("preserves the address draft through redirects and restores the latest location on Escape", async () => {
    const user = userEvent.setup();
    const { rerender } = render(<BrowserChromeBar {...windowChrome} />);
    const input = screen.getByRole("textbox", { name: "Address" });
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
    const reload = vi.fn();
    const { rerender } = render(
      <BrowserChromeBar {...windowChrome} reload={reload} locked loading />
    );
    expect(screen.getByRole("button", { name: "Stop" })).toBeDisabled();
    expect(screen.getByRole("textbox", { name: "Address" })).toHaveAttribute("readonly");
    rerender(<BrowserChromeBar {...windowChrome} reload={reload} loading />);
    await userEvent.click(screen.getByRole("button", { name: "Stop" }));
    expect(reload).toHaveBeenCalledOnce();
  });
  it("uses adjacent zoom steps and stops at the limits", () => {
    expect(nextBrowserZoom(125, -1)).toBe(110);
    expect(nextBrowserZoom(125, 1)).toBe(150);
    expect(nextBrowserZoom(125, 0)).toBe(100);
    expect(nextBrowserZoom(25, -1)).toBeUndefined();
    expect(nextBrowserZoom(500, 1)).toBeUndefined();
  });
});
