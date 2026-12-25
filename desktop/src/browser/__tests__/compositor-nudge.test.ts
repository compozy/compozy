import { expect, it } from "vitest";

import { webviewCrashRecovery } from "../compositor-nudge";

it("limits automatic remounts to three per rolling 30 seconds", () => {
  const crash = webviewCrashRecovery();
  expect([crash(0).delay, crash(1).delay, crash(2).delay]).toEqual([250, 500, 1000]);
  expect(crash(29_999).exhausted).toBe(true);
  expect(crash(30_000).exhausted).toBe(false);
});
