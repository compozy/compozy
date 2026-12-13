import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { RunTransit } from "../run-transit";

const FROM = { code: "Combined work", label: "feat/export" };
const TO = { code: "Pull request #418", label: "main" };

describe("RunTransit", () => {
  it("Should expose progress as a named progressbar clamped to 0..100", () => {
    const { rerender } = render(
      <RunTransit badge="Checks running" from={FROM} progress={0.42} status="running" to={TO} />
    );

    const bar = screen.getByRole("progressbar", {
      name: "Combined work to Pull request #418: Checks running (42%)",
    });
    expect(bar).toHaveAttribute("aria-valuenow", "42");

    rerender(<RunTransit from={FROM} progress={7} status="running" to={TO} />);
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "100");

    rerender(<RunTransit from={FROM} progress={Number.NaN} status="failed" to={TO} />);
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "0");
  });

  it("Should read as complete when done and fall back to a plain status word", () => {
    render(<RunTransit from={FROM} progress={0.2} status="done" to={TO} />);

    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "100");
    expect(screen.getByText("Done")).toBeInTheDocument();
  });

  it("Should render the optional link as navigation and no other control", () => {
    render(
      <RunTransit
        from={FROM}
        link={{ label: "Open #418", href: "https://example.com/pull/418", external: true }}
        meta="Updated 2m ago"
        progress={0.6}
        status="waiting"
        to={TO}
      />
    );

    const link = screen.getByRole("link", { name: "Open #418" });
    expect(link).toHaveAttribute("href", "https://example.com/pull/418");
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", "noreferrer");
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    expect(screen.getByText("Updated 2m ago")).toBeInTheDocument();
  });

  it("Should draw the link through the host's link slot with the same label and href", () => {
    render(
      <RunTransit
        from={FROM}
        link={{ label: "View delivery", href: "/sessions/s1" }}
        progress={0.6}
        renderLink={({ link, className, children }) => (
          <a className={className} data-router="host" href={link.href}>
            {children}
          </a>
        )}
        status="waiting"
        to={TO}
      />
    );

    const link = screen.getByRole("link", { name: "View delivery" });
    expect(link).toHaveAttribute("href", "/sessions/s1");
    expect(link).toHaveAttribute("data-router", "host");
    expect(link).not.toHaveAttribute("target");
  });

  it("Should render no control without a link", () => {
    render(<RunTransit from={FROM} progress={0.6} status="waiting" to={TO} />);

    expect(screen.queryByRole("link")).not.toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});
