import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { startFixture } from "../../mocks/browser-start";
import { BrowserStartPage } from "../browser-start-page";

describe("Browser start", () => {
  it("focuses the address, navigates suggestions and rejects an unsafe scheme inline", async () => {
    const user = userEvent.setup();
    const onOpen = vi.fn(),
      onOpenTab = vi.fn();
    render(<BrowserStartPage {...startFixture("idle")} onOpen={onOpen} onOpenTab={onOpenTab} />);
    const field = screen.getByRole("textbox", { name: "Address" });
    expect(field).toHaveFocus();
    await user.type(field, "checkout");
    await screen.findByRole("option", { name: "Checkout" });
    await user.keyboard("{ArrowDown}{ArrowUp}{Enter}");
    expect(onOpenTab).toHaveBeenCalledWith("tab-1");
    await user.clear(field);
    await user.type(field, "javascript:alert(1)");
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("listbox")).toBeNull();
    await user.keyboard("{Enter}");
    expect(field).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByRole("alert")).toHaveTextContent("Enter an HTTP or HTTPS address.");
    expect(onOpen).not.toHaveBeenCalled();
  });
  it("opens by pointer or keyboard and closes without opening", async () => {
    const user = userEvent.setup(),
      onOpenTab = vi.fn(),
      onClose = vi.fn();
    render(<BrowserStartPage {...startFixture("idle")} onOpenTab={onOpenTab} onClose={onClose} />);
    const button = screen.getByRole("button", { name: "Order history" });
    await user.click(button);
    await user.keyboard("{Enter}");
    expect(onOpenTab).toHaveBeenCalledTimes(2);
    const row = button.closest<HTMLElement>('[data-slot="listing-row"]')!;
    await user.click(within(row).getByRole("button", { name: "Close tab" }));
    expect(onClose).toHaveBeenCalledExactlyOnceWith(["tab-2"]);
    expect(onOpenTab).toHaveBeenCalledTimes(2);
  });
  it("groups 50 tabs, bounds the rendered rows and confirms agent interruption", async () => {
    const user = userEvent.setup();
    const { container } = render(<BrowserStartPage {...startFixture("scale")} />);
    expect(screen.getByRole("button", { name: "Idle" })).toHaveAttribute("aria-expanded", "false");
    expect(container.querySelectorAll('[data-slot="listing-row"]').length).toBeLessThan(30);
    await user.click(screen.getByRole("button", { name: "Close all…" }));
    expect(await screen.findByText("Close 50 tabs?")).toBeVisible();
    expect(screen.getByText(/interrupt an agent/)).toBeVisible();
  });
  it("keeps read-only rows available without close actions", () => {
    render(<BrowserStartPage {...startFixture("idle", true)} />);
    expect(screen.getByRole("textbox")).toBeDisabled();
    expect(screen.getByRole("button", { name: "Checkout" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Close tab" })).toBeNull();
  });
  it.each([
    ["empty", "Open a page"],
    ["installing", "Opens when"],
    ["error", "Tabs could not load"],
    ["failed", "Browser is unavailable"],
    ["project", "Choose a project"],
    ["setup", "Browser needs one setup step"],
    ["loading", "Open tabs"],
  ])("shows the %s state", (state, copy) => {
    render(<BrowserStartPage {...startFixture(state)} />);
    expect(screen.getByText(new RegExp(copy))).toBeVisible();
  });
});
