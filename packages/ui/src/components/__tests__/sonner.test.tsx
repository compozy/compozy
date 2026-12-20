import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { Toaster } from "../sonner";
import { toast } from "../sonner-toast";

describe("Toaster", () => {
  it("Should mount the Sonner root region", () => {
    render(<Toaster position="top-right" />);
    const region = document.querySelector("section[aria-label^='Notifications']");
    expect(region).not.toBeNull();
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

  it("Should keep visible stacked toasts pointer-interactive while hidden overflow stays non-interactive", async () => {
    render(<Toaster position="top-right" visibleToasts={3} />);
    act(() => {
      toast.info("Stacked toast notice", { duration: Infinity });
    });
    const body = await screen.findByText("Stacked toast notice");
    const notice = body.closest<HTMLElement>("[data-sonner-toast]");
    expect(notice?.className).toContain("data-[visible=true]:pointer-events-auto");
    expect(notice?.className).toContain("data-[visible=false]:pointer-events-none");
  });
});
