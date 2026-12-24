// Suite: date and duration text of the case screens
// Invariant: a date of another year names the year, so it never reads as today. A short time is
// never rounded up to a minute, and two ticks of the Lanes axis never read the same.

import { describe, expect, it } from "vitest";

import { laneTick } from "../lib/case-lanes";
import { clock, day, duration, whenText } from "../lib/format";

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

describe("short times", () => {
  it.each([
    [400, "1s"],
    [12_000, "12s"],
    [59_600, "1m"],
    [90_000, "2m"],
    [4_800_000, "1h 20m"],
    [187_200_000, "2d 4h"],
  ])("Should read %i ms as %s", (ms, text) => {
    expect(duration(ms, "en")).toBe(text);
  });

  it("Should give each tick of a one minute axis its own text", () => {
    const from = new Date(2026, 0, 1, 9, 30).getTime();
    const range = {
      from: new Date(from).toISOString(),
      to: new Date(from + 60_000).toISOString(),
    };
    const tick = laneTick(range, "en");
    const labels = [0, 15_000, 30_000, 45_000, 60_000].map(offset => tick(from + offset));
    expect(new Set(labels).size).toBe(5);
  });
});
