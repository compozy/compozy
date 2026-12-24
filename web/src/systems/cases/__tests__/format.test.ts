// Suite: date text of the case screens
// Invariant: a date of another year names the year, so it never reads as today.

import { describe, expect, it } from "vitest";

import { clock, day, whenText } from "../lib/format";

const at = (year: number, month: number, date: number) =>
  new Date(year, month - 1, date, 9, 30).toISOString();

describe("dates across a year boundary", () => {
  const now = new Date(2027, 0, 1, 12, 0).getTime();

  it.each(["en", "pt-BR"] as const)("Should name the year of another year in %s", locale => {
    expect(whenText(at(2027, 1, 1), now, locale)).toBe(clock(at(2027, 1, 1), locale));
    expect(whenText(at(2026, 1, 1), now, locale)).toContain("2026");
    expect(whenText(at(2026, 12, 31), now, locale)).toContain("2026");
    expect(day(at(2027, 1, 1), locale, now)).not.toContain("2027");
    expect(day(at(2026, 1, 1), locale, now)).not.toBe(day(at(2027, 1, 1), locale, now));
  });
});
