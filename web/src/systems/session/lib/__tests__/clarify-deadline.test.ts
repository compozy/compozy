// Suite: clarify-deadline
// Invariant: an unbounded question shows no deadline hint.
// Owning layer: unit (systems/session/lib)
import { describe, expect, it } from "vitest";

import { formatClarifyDeadline } from "@/systems/session/lib/clarify-deadline";

describe("formatClarifyDeadline", () => {
  it("returns no hint for a null or missing deadline", () => {
    expect(formatClarifyDeadline(null)).toBeNull();
    expect(formatClarifyDeadline(undefined)).toBeNull();
  });

  it("renders a finite deadline as a local time hint", () => {
    expect(formatClarifyDeadline("2026-09-17T10:05:00Z")).not.toBeNull();
  });
});
