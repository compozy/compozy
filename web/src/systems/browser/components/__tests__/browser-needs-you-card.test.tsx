import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { browserSignInOutcome, type BrowserSignInRequest } from "../../lib/browser-sign-in";
import { BrowserNeedsYouCard } from "../browser-needs-you-card";

const request: BrowserSignInRequest = {
  id: "login",
  sessionId: "sess-reviewer",
  agentName: "Checkout reviewer",
  url: "https://staging.shop.example/login",
  reason: "It compares the staging checkout with your branch",
  expiresAt: "2099-12-19T02:00:00Z",
  outcome: "pending",
};

function card(overrides: Partial<BrowserSignInRequest> = {}, readOnly = false) {
  const onOpenTab = vi.fn(),
    onDecline = vi.fn(),
    onDismiss = vi.fn();
  render(
    <BrowserNeedsYouCard
      request={{ ...request, ...overrides }}
      onOpenTab={onOpenTab}
      onDecline={onDecline}
      onDismiss={onDismiss}
      readOnly={readOnly}
    />
  );
  return { onOpenTab, onDecline, onDismiss };
}

describe("BrowserNeedsYouCard", () => {
  it("names the agent, the site and the reason, and opens the page without an answer", async () => {
    const { onOpenTab, onDecline } = card();
    expect(
      screen.getByText("Checkout reviewer needs you to sign in to staging.shop.example")
    ).toBeInTheDocument();
    expect(screen.getByRole("region")).toHaveTextContent(
      /It compares the staging checkout with your branch\. Expires in \d+ min\./
    );
    await userEvent.click(screen.getByRole("button", { name: "Open tab" }));
    expect(onOpenTab).toHaveBeenCalledOnce();
    expect(onDecline).not.toHaveBeenCalled();
  });

  it("asks for human verification when the reason is a captcha", () => {
    card({ reason: "Complete the CAPTCHA" });
    expect(screen.getByText("Checkout reviewer needs human verification")).toBeInTheDocument();
  });

  it("reports decline separately", async () => {
    const { onOpenTab, onDecline } = card();
    await userEvent.click(screen.getByRole("button", { name: "Decline" }));
    expect(onDecline).toHaveBeenCalledOnce();
    expect(onOpenTab).not.toHaveBeenCalled();
  });

  it("does not allow viewer mutations", () => {
    card({}, true);
    expect(screen.getByRole("button", { name: "Open tab" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Decline" })).toBeDisabled();
  });

  it.each([
    ["completed", "You signed in from another window. Checkout reviewer continues."],
    [
      "canceled",
      "You declined the request from another window. Checkout reviewer continued without this page.",
    ],
    ["timed_out", "The request expired. Checkout reviewer continued without this page."],
    ["interrupted", "The request stopped before you signed in."],
    ["tab_closed", "The tab closed. Checkout reviewer continued without this page."],
  ])("shows %s as a notice that only dismisses", async (status, text) => {
    const { onOpenTab, onDecline, onDismiss } = card({ outcome: browserSignInOutcome(status) });
    expect(screen.getByText(text)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Open tab" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Decline" })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(onDismiss).toHaveBeenCalledOnce();
    expect(onOpenTab).not.toHaveBeenCalled();
    expect(onDecline).not.toHaveBeenCalled();
  });
});
