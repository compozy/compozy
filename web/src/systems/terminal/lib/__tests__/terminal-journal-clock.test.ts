import { describe, expect, it } from "vitest";

import { formatTerminalJournalClock } from "../terminal-journal-clock";

/**
 * Canonical suite for the journal clock (lib).
 *
 * Invariant: the formatter is a zero-padded 24h clock in the zone of the
 * reader, never a locale time string.
 */
describe("formatTerminalJournalClock", () => {
  it("Should format the hour and minute of the zone of the reader", () => {
    const started = "2026-08-25T12:44:00Z";
    expect(formatTerminalJournalClock(started, { timeZone: "UTC" })).toBe("12:44");
    expect(formatTerminalJournalClock(started, { timeZone: "America/Sao_Paulo" })).toBe("09:44");
    expect(formatTerminalJournalClock(started, { timeZone: "Asia/Kolkata" })).toBe("18:14");
  });

  it("Should format midnight as 00:00", () => {
    expect(
      formatTerminalJournalClock("2026-08-25T03:00:00Z", { timeZone: "America/Sao_Paulo" })
    ).toBe("00:00");
  });

  it("Should format seconds when they are requested", () => {
    expect(
      formatTerminalJournalClock("2026-08-25T12:44:09Z", { seconds: true, timeZone: "UTC" })
    ).toBe("12:44:09");
  });
});
