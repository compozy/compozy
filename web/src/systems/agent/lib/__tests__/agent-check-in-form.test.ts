import { describe, expect, it } from "vitest";

import { CHECK_IN_WEEKDAYS, composeCheckInsFile, parseCheckInsFile } from "../agent-check-in-form";

const defaults = { defaultStop: 2, timezone: "UTC" };

describe("Heartbeat weekdays", () => {
  it("preserves weekday and overnight window scopes through a save", () => {
    const file = `---
preferences:
  active_days: [wed, Tue, wed]
  timezone: America/New_York
  active_hours:
    - timezone: America/New_York
      days: [wed, tue]
      start: "22:00"
      end: "02:00"
  quiet_windows:
    - timezone: America/New_York
      days: [wed]
      start: "12:00"
      end: "13:00"
---
Review pending work.
`;
    const parsed = parseCheckInsFile(file, defaults);
    expect(parsed.block).toBeNull();
    const saved = parseCheckInsFile(composeCheckInsFile(parsed.settings), defaults);
    expect(saved.block).toBeNull();
    expect(saved.settings).toMatchObject({
      activeDays: ["tue", "wed"],
      hours: [22, 2],
      kept: {
        dayTimezone: "America/New_York",
        activeWindowDays: ["tue", "wed"],
        quietWindowDays: ["wed"],
      },
    });
  });
  it("keeps every day implicit and refuses invalid selections", () => {
    const all = parseCheckInsFile("Review pending work.", defaults);
    expect(all.settings.activeDays).toEqual(CHECK_IN_WEEKDAYS);
    expect(composeCheckInsFile(all.settings)).not.toContain("active_days");
    for (const days of ["[]", "[sat, someday]"]) {
      expect(
        parseCheckInsFile("---\npreferences:\n  active_days: " + days + "\n---\nReview.", defaults)
          .block
      ).toBe("settings");
    }
  });
});
