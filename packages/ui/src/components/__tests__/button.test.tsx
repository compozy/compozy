import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { Alert, AlertActions } from "../alert";
import { Button } from "../button";

describe("Button", () => {
  it("Should mark itself as disabled when the disabled prop is set", () => {
    render(<Button disabled>D</Button>);
    expect(screen.getByRole("button", { name: /d/i })).toBeDisabled();
  });

  it("Should forward className alongside variant defaults", () => {
    render(<Button className="custom-tail">F</Button>);
    expect(screen.getByRole("button", { name: /f/i }).className).toContain("custom-tail");
  });

  it("Should render a trailing kbd hint that stays out of the accessible name", () => {
    render(
      <Button variant="primary" kbd="↵">
        Allow once
      </Button>
    );
    const button = screen.getByRole("button", { name: "Allow once" });
    const hint = button.querySelector('[data-slot="kbd"]');
    expect(hint).toHaveTextContent("↵");
    expect(hint).toHaveAttribute("aria-hidden", "true");
    expect(button.lastElementChild).toBe(hint);
  });

  it("Should render children untouched when no kbd hint is given", () => {
    render(<Button>Plain</Button>);
    expect(
      screen.getByRole("button", { name: "Plain" }).querySelector('[data-slot="kbd"]')
    ).toBeNull();
  });

  it("Should settle a disabled primary on the quiet plate instead of fading the pill", () => {
    render(
      <Button variant="primary" disabled>
        New session
      </Button>
    );
    const button = screen.getByRole("button", { name: "New session" });
    expect(button).toBeDisabled();
    expect(button).toHaveClass("disabled:bg-surface-2", "disabled:text-subtle");
    expect(button.className).not.toContain("disabled:opacity-50");
  });

  // Invariant: a pressed quiet toggle (the window and session head toggles) shows its glyph in
  // brand ink with no fill; other variants keep the held hover plate.
  it("Should press a quiet toggle into brand ink without a plate", () => {
    render(
      <>
        <Button variant="quiet" size="icon-sm" aria-label="Changes" aria-pressed />
        <Button variant="ghost" aria-pressed>
          Ghost
        </Button>
      </>
    );
    const quiet = screen.getByRole("button", { name: "Changes" });
    expect(quiet).toHaveAttribute("aria-pressed", "true");
    expect(quiet).toHaveClass("aria-pressed:text-brand-strong", "aria-pressed:bg-transparent");
    expect(quiet.className).not.toContain("aria-pressed:bg-surface-2");
    expect(screen.getByRole("button", { name: "Ghost" })).toHaveClass("aria-pressed:bg-surface-2");
  });

  // Invariant: an alert paints the same `surface-2` as a quiet button plate, so inside an alert
  // these buttons draw an edge. The edge depends on the alert group and its `data-variant`.
  it("Should keep an edge on quiet buttons inside an alert of any tone", () => {
    render(
      <Alert data-testid="alert">
        <AlertActions>
          <Button variant="secondary">Retry</Button>
          <Button variant="outline">Details</Button>
          <Button disabled>Save</Button>
        </AlertActions>
      </Alert>
    );
    const alert = screen.getByTestId("alert");
    expect(alert).toHaveClass("group/alert");
    expect(alert).toHaveAttribute("data-variant", "default");
    for (const name of ["Retry", "Details"]) {
      expect(screen.getByRole("button", { name })).toHaveClass(
        "group-data-variant/alert:border-line-strong"
      );
    }
    expect(screen.getByRole("button", { name: "Save" })).toHaveClass(
      "group-data-variant/alert:disabled:border-line-strong"
    );
  });
});
