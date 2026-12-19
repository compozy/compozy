import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { BrowserLoginRequest } from "../../types";
import { BrowserNeedsYouCard } from "../browser-needs-you-card";
const request: BrowserLoginRequest = {
  deadline_at: "2026-12-19T02:00:00Z",
  delivery_mode: "session",
  delivery_state: "sent",
  expected_url_pattern: "",
  reason: "Complete the CAPTCHA",
  request_id: "login",
  session_id: "session",
  status: "pending",
  tab_id: "checkout",
  timeout_seconds: 900,
  title: "Store",
  url: "https://shop.example/login",
};
function card(status = "pending", readOnly = false) {
  const onOpenTab = vi.fn(),
    onResolve = vi.fn(),
    onAcknowledge = vi.fn();
  render(
    <BrowserNeedsYouCard
      request={{ ...request, status }}
      agentName="Atlas"
      onOpenTab={onOpenTab}
      onResolve={onResolve}
      onAcknowledge={onAcknowledge}
      readOnly={readOnly}
    />
  );
  return { onOpenTab, onResolve, onAcknowledge };
}
describe("BrowserNeedsYouCard", () => {
  it("keeps a human verification request open until explicitly resolved", async () => {
    const { onOpenTab, onResolve } = card();
    expect(screen.getByText("Atlas needs human verification")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Open tab" }));
    expect(onOpenTab).toHaveBeenCalledWith("checkout");
    expect(onResolve).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Done signing in" }));
    expect(onResolve).toHaveBeenCalledWith("completed");
  });
  it("reports cancel separately", async () => {
    const { onResolve } = card();
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onResolve).toHaveBeenCalledWith("canceled");
  });
  it("does not allow viewer mutations", () => {
    card("pending", true);
    expect(screen.getByRole("button", { name: "Done signing in" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
  });
  it.each([
    ["completed", "Sign-in resolved"],
    ["canceled", "Sign-in canceled"],
    ["timed_out", "Request expired"],
    ["interrupted", "Sign-in interrupted"],
    ["tab_closed", "Tab closed"],
  ])("acknowledges %s without resolving twice", async (status, label) => {
    const { onAcknowledge, onResolve } = card(status);
    expect(screen.getAllByText(label).length).toBeGreaterThan(0);
    expect(screen.queryByRole("button", { name: "Done signing in" })).toBeNull();
    if (status === "tab_closed")
      expect(screen.queryByRole("button", { name: "Open tab" })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(onAcknowledge).toHaveBeenCalledOnce();
    expect(onResolve).not.toHaveBeenCalled();
  });
});
