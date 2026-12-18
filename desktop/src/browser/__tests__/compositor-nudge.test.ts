import { expect, it } from "vitest";

import { resolveHostedWebviewStyle, webviewCrashRecovery } from "../compositor-nudge";

it("limits automatic remounts to three per rolling 30 seconds", () => {
  const crash = webviewCrashRecovery();
  expect([crash(0).delay, crash(1).delay, crash(2).delay]).toEqual([250, 500, 1000]);
  expect(crash(29_999).exhausted).toBe(true);
  expect(crash(30_000).exhausted).toBe(false);
});

it("retains compositor participation only for a hidden recording guest", () => {
  const bounds = { x: 21, y: 35, width: 640, height: 480 };
  expect(resolveHostedWebviewStyle(bounds, true, false)).toMatchObject({
    left: 21,
    top: 35,
    width: 640,
    height: 480,
    opacity: 1,
    pointerEvents: "auto",
  });
  expect(resolveHostedWebviewStyle(bounds, false, true)).toMatchObject({
    left: 0,
    top: 0,
    zIndex: -1,
    opacity: 0.01,
    pointerEvents: "none",
  });
  expect(resolveHostedWebviewStyle(bounds, false, false)).toMatchObject({
    left: -100000,
    top: -100000,
    pointerEvents: "none",
  });
});
