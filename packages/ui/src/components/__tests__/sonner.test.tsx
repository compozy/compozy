import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Toaster } from "../sonner";
import { toast } from "../sonner-toast";

afterEach(() => {
  act(() => {
    toast.dismiss();
  });
});

describe("Toaster", () => {
  it("Should mount the Sonner root region", () => {
    render(<Toaster position="top-right" />);
    const region = document.querySelector("section[aria-label^='Notifications']");
    expect(region).not.toBeNull();
  });

  it("Should leave Alt+T and keyboard focus with the app", async () => {
    render(
      <>
        <button type="button">New tab</button>
        <Toaster />
      </>
    );
    const control = screen.getByRole("button", { name: "New tab" });
    control.focus();
    act(() => {
      toast.success("Saved", { duration: Infinity });
    });
    await screen.findByText("Saved");
    fireEvent.keyDown(control, { altKey: true, code: "KeyT", key: "t" });
    expect(control).toHaveFocus();
    expect(document.querySelector("[data-sonner-toast]")).toHaveAttribute("data-expanded", "false");
  });

  it("Should display a success toast body when toast.success is invoked", async () => {
    render(<Toaster position="top-right" duration={500} />);
    act(() => {
      toast.success("All good.");
    });
    await waitFor(() => {
      expect(document.body.textContent).toContain("All good.");
    });
  });

  it("Should display an error toast body when toast.error is invoked", async () => {
    render(<Toaster position="top-right" duration={500} />);
    act(() => {
      toast.error("Something broke.");
    });
    await waitFor(() => {
      expect(document.body.textContent).toContain("Something broke.");
    });
  });

  it("Should expose a dismiss affordance on error toasts by default", async () => {
    render(<Toaster position="top-right" duration={500} />);
    act(() => {
      toast.error("Something needs attention.");
    });
    await waitFor(() => {
      const toastNode = document.querySelector("[data-sonner-toast]");
      expect(toastNode?.querySelector("button")).not.toBeNull();
    });
  });

  it("Should report explicit dismissal through the shared toast options", async () => {
    const onDismiss = vi.fn();
    render(<Toaster position="top-right" />);
    act(() => {
      toast.error("Draft recovery available", { duration: Infinity, onDismiss });
    });
    const body = await screen.findByText("Draft recovery available");
    const notice = body.closest<HTMLElement>("[data-sonner-toast]");
    if (!notice) throw new Error("Expected a toast containing the recovery message");
    expect(onDismiss).not.toHaveBeenCalled();
    fireEvent.click(within(notice).getByRole("button", { name: "Close toast" }));
    expect(onDismiss).toHaveBeenCalledOnce();
  });

  it("Should stack custom toasts to visibleToasts, hide overflow from interaction, and expand on hover or keyboard focus", async () => {
    render(<Toaster position="top-right" expand={false} visibleToasts={3} />);
    act(() => {
      for (const label of ["First", "Second", "Third", "Fourth"]) {
        toast.custom(
          () => (
            <div data-testid={`card-${label}`}>
              <button type="button">{label}</button>
            </div>
          ),
          { id: `custom-${label}`, duration: Infinity }
        );
      }
    });

    await screen.findByText("Fourth");
    const items = Array.from(document.querySelectorAll<HTMLElement>("[data-sonner-toast]"));
    expect(items).toHaveLength(4);

    const visibleItems = items.filter(item => item.getAttribute("data-visible") === "true");
    const hiddenItems = items.filter(item => item.getAttribute("data-visible") === "false");
    expect(visibleItems).toHaveLength(3);
    expect(hiddenItems).toHaveLength(1);

    const front = items[0];
    const hidden = hiddenItems[0];
    expect(front?.getAttribute("data-front")).toBe("true");
    expect(front?.getAttribute("data-styled")).toBe("false");
    expect(front?.getAttribute("data-expanded")).toBe("false");
    expect(front?.className).toContain("data-[visible=true]:pointer-events-auto");
    expect(front?.className).toContain(
      "data-[expanded=false]:data-[front=false]:data-[styled=false]:[&_[data-title]>*>*]:opacity-0"
    );
    expect(front?.className).not.toContain("[&>*>*]:opacity-0");
    expect(hidden?.className).toContain("data-[visible=false]:invisible");
    expect(hidden?.className).toContain("data-[visible=false]:pointer-events-none");
    expect(hidden?.className).toContain("data-[visible=false]:[&_*]:pointer-events-none");

    const list = document.querySelector<HTMLElement>("[data-sonner-toaster]");
    if (!list) throw new Error("Expected Sonner toaster list");
    fireEvent.mouseEnter(list);
    await waitFor(() => {
      expect(front?.getAttribute("data-expanded")).toBe("true");
    });
    fireEvent.mouseLeave(list);
    await waitFor(() => {
      expect(front?.getAttribute("data-expanded")).toBe("false");
    });

    const behindButton = screen.getByRole("button", { name: "Third" });
    fireEvent.focus(behindButton);
    await waitFor(() => {
      expect(front?.getAttribute("data-expanded")).toBe("true");
    });
    fireEvent.blur(behindButton, { relatedTarget: document.body });
    await waitFor(() => {
      expect(front?.getAttribute("data-expanded")).toBe("false");
    });

    // Re-focusing and dismissing the focused toast without firing blur must still collapse the stack.
    behindButton.focus();
    fireEvent.focus(behindButton);
    await waitFor(() => {
      expect(front?.getAttribute("data-expanded")).toBe("true");
    });
    act(() => {
      toast.dismiss("custom-Third");
    });
    await waitFor(() => {
      expect(front?.getAttribute("data-expanded")).toBe("false");
    });
  });
});
