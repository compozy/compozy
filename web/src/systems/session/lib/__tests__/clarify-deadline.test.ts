// Suite: clarify-deadline
// Invariant: an unbounded question shows no deadline hint.
// Owning layer: unit (systems/session/lib)
import { describe, expect, it } from "vitest";

import { formatClarifyDeadline } from "@/systems/session/lib/clarify-deadline";

import {
  formatMessageTimestamp,
  formatMessageTimestampFull,
} from "@/systems/session/lib/format-timestamp";

describe("formatClarifyDeadline", () => {
  it.each(["en", "pt-BR"] as const)(
    "Should use the same 24-hour clock as the timestamp in %s",
    locale => {
      const date = new Date(2026, 8, 17, 17, 5, 8);
      expect(formatClarifyDeadline(date.toISOString(), locale)).toBe("17:05");
      expect(formatMessageTimestamp(date.getTime(), locale)).toBe("17:05");
      expect(formatMessageTimestampFull(date.getTime(), locale)).toContain("17:05:08");
    }
  );
  it("returns no hint for a null or missing deadline", () => {
    expect(formatClarifyDeadline(null)).toBeNull();
    expect(formatClarifyDeadline(undefined)).toBeNull();
  });

  it("renders a finite deadline as a local time hint", () => {
    expect(formatClarifyDeadline("2026-09-17T10:05:00Z")).not.toBeNull();
  });
});
