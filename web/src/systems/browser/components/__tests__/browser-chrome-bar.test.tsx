import { BrowserControlStrip } from "../browser-control-strip";
import { BrowserDownloads } from "../browser-downloads";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, it, expect, vi } from "vitest";
import { downloadFixtures, windowChrome } from "../../mocks/browser-window-fixtures";
import { nextBrowserZoom } from "../../hooks/use-browser-window";
import { BrowserChromeBar } from "../browser-chrome-bar";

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
    const stop = vi.fn();
    const reload = vi.fn();
    const { rerender } = render(
      <BrowserChromeBar {...windowChrome} reload={reload} stop={stop} locked loading />
    );
    expect(screen.getByRole("button", { name: "Stop" })).toBeDisabled();
    expect(screen.getByRole("textbox", { name: "Address" })).toHaveAttribute("readonly");
    rerender(<BrowserChromeBar {...windowChrome} reload={reload} stop={stop} loading />);
    await userEvent.click(screen.getByRole("button", { name: "Stop" }));
    expect(stop).toHaveBeenCalledOnce();
    expect(reload).not.toHaveBeenCalled();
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
it("offers a single list of downloads and saves the selected file", async () => {
  const save = vi.fn();
  render(<BrowserDownloads items={downloadFixtures} onSave={save} />);
  await userEvent.click(screen.getByRole("button", { name: "Downloads (2)" }));
  await userEvent.click(await screen.findByRole("button", { name: "Save Items.csv" }));
  expect(save).toHaveBeenCalledExactlyOnceWith(downloadFixtures[1]);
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
