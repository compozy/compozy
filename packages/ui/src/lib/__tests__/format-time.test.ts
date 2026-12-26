import { describe, expect, it } from "vitest";

import {
  FORMAT_TIME_FALLBACK,
  formatAbsoluteTime,
  formatCompactRelativeTime,
  formatDuration,
  formatRelativeTime,
} from "../format-time";

const NOW = new Date("2026-05-11T12:00:00Z").getTime();

describe("formatCompactRelativeTime", () => {
  const ago = (ms: number) => formatCompactRelativeTime(new Date(NOW - ms).toISOString(), NOW);

  it("Should read 'now' under a minute and drop the 'ago' suffix after it", () => {
    expect(ago(59_000)).toBe("now");
    expect(ago(5 * 60_000)).toBe("5m");
    expect(ago(3 * 3_600_000)).toBe("3h");
    expect(ago(2 * 86_400_000)).toBe("2d");
  });

  it("Should keep counting in weeks, months, and years instead of an absolute date", () => {
    expect(ago(14 * 86_400_000)).toBe("2w");
    expect(ago(120 * 86_400_000)).toBe("4mo");
    expect(ago(400 * 86_400_000)).toBe("1y");
  });

  it("Should prefix future deltas and keep the sentinel for invalid input", () => {
    expect(formatCompactRelativeTime(new Date(NOW + 5 * 60_000).toISOString(), NOW)).toBe("in 5m");
    expect(formatCompactRelativeTime("not-iso", NOW)).toBe(FORMAT_TIME_FALLBACK);
  });
});

describe("formatRelativeTime", () => {
  it("Should return 'just now' for sub-30s deltas", () => {
    expect(formatRelativeTime(new Date(NOW - 1_000).toISOString(), NOW)).toBe("just now");
    expect(formatRelativeTime(new Date(NOW - 29_000).toISOString(), NOW)).toBe("just now");
  });

  it("Should render seconds, minutes, hours, and days in the past", () => {
    expect(formatRelativeTime(new Date(NOW - 45_000).toISOString(), NOW)).toBe("45s ago");
    expect(formatRelativeTime(new Date(NOW - 5 * 60_000).toISOString(), NOW)).toBe("5m ago");
    expect(formatRelativeTime(new Date(NOW - 3 * 3_600_000).toISOString(), NOW)).toBe("3h ago");
    expect(formatRelativeTime(new Date(NOW - 2 * 86_400_000).toISOString(), NOW)).toBe("2d ago");
  });

  it("Should render future deltas with the `in N` prefix", () => {
    expect(formatRelativeTime(new Date(NOW + 90_000).toISOString(), NOW)).toBe("in 1m");
  });

  it("Should fall back to absolute format past 5 weeks", () => {
    const past = new Date(NOW - 6 * 7 * 86_400_000).toISOString();
    const result = formatRelativeTime(past, NOW);
    expect(result).not.toMatch(/ago$/);
    expect(result).toMatch(/2026/);
  });

  it("Should return the sentinel for invalid ISO strings", () => {
    expect(formatRelativeTime("not-iso", NOW)).toBe(FORMAT_TIME_FALLBACK);
  });
});

describe("formatAbsoluteTime", () => {
  it.each(["en", "pt-BR"] as const)("Should start the day at 00:00 in %s", locale => {
    expect(formatAbsoluteTime(new Date(2026, 8, 17, 0, 0).toISOString(), locale)).toContain(
      "00:00"
    );
  });

  it("Should render a locale-aware absolute timestamp", () => {
    expect(formatAbsoluteTime(new Date(NOW).toISOString())).toMatch(/2026/);
  });

  it("Should return the sentinel for invalid ISO strings", () => {
    expect(formatAbsoluteTime("bad")).toBe(FORMAT_TIME_FALLBACK);
  });

  // A date formatter keeps the zone of its creation, and the desktop app stays open for days.
  it("Should use the new time zone after the computer changes it", () => {
    const zone = process.env.TZ;
    const noon = new Date(NOW).toISOString();
    try {
      process.env.TZ = "America/New_York";
      expect(formatAbsoluteTime(noon, "en")).toContain("08:00");
      process.env.TZ = "Asia/Tokyo";
      expect(formatAbsoluteTime(noon, "en")).toContain("21:00");
      expect(formatAbsoluteTime(noon, "pt-BR")).toContain("21:00");
    } finally {
      if (zone === undefined) delete process.env.TZ;
      else process.env.TZ = zone;
    }
  });
});

describe("formatDuration", () => {
  it("Should keep a zero-padded second unit when padded", () => {
    expect(formatDuration(45_000, { padded: true })).toBe("45s");
    expect(formatDuration(725_000, { padded: true })).toBe("12m 05s");
    expect(formatDuration(3_600_000, { padded: true })).toBe("1h 00m");
    expect(formatDuration(3_780_000, { padded: true })).toBe("1h 03m");
    expect(formatDuration(187_200_000, { padded: true })).toBe("2d 04h");
    expect(formatDuration(-5, { padded: true })).toBe("0s");
  });

  it("Should return 0s for non-positive durations", () => {
    expect(formatDuration(0)).toBe("0s");
    expect(formatDuration(-100)).toBe("0s");
    expect(formatDuration(Number.NaN)).toBe("0s");
  });

  it("Should compose the two largest duration units including days", () => {
    expect(formatDuration(125_000)).toBe("2m 5s");
    expect(formatDuration(120_000)).toBe("2m");
    expect(formatDuration(3_600_000)).toBe("1h");
    expect(formatDuration(3_725_000)).toBe("1h 2m");
    expect(formatDuration(86_400_000)).toBe("1d");
    expect(formatDuration(86_700_000)).toBe("1d 5m");
    expect(formatDuration(90_061_000)).toBe("1d 1h");
  });
});
