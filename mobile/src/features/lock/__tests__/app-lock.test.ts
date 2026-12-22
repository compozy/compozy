import {
  applyUnlockResult,
  initialLockScreenState,
  needsApprovalRecheck,
  shouldLockAtLaunch,
  shouldLockOnResume,
} from "../app-lock";

const NOW = Date.parse("2026-12-21T15:00:00Z");
const SECOND = 1000;

describe("shouldLockOnResume (UT-046)", () => {
  const resume = (awaySeconds: number, enabled = true) =>
    shouldLockOnResume({ enabled, backgroundedAt: NOW - awaySeconds * SECOND, now: NOW });

  it("Should lock after 5 min 0 s in the background, and not after 4 min 59 s", () => {
    expect(resume(299)).toBe(false);
    expect(resume(300)).toBe(true);
  });

  it("Should lock when the clock moved back while the app was away", () => {
    expect(resume(-1)).toBe(true);
  });

  it("Should not lock when app lock is off or the app was never in the background", () => {
    expect(resume(3600, false)).toBe(false);
    expect(shouldLockOnResume({ enabled: true, backgroundedAt: null, now: NOW })).toBe(false);
  });
});

describe("needsApprovalRecheck (UT-047)", () => {
  const recheck = (ageSeconds: number | null, enabled = true) =>
    needsApprovalRecheck({
      enabled,
      lastCheckAt: ageSeconds === null ? null : NOW - ageSeconds * SECOND,
      now: NOW,
    });

  it("Should send without a prompt 59 s after the last check, and prompt after 61 s", () => {
    expect(recheck(59)).toBe(false);
    expect(recheck(61)).toBe(true);
  });

  it("Should prompt when no check ran yet or the clock moved back", () => {
    expect(recheck(null)).toBe(true);
    expect(recheck(-1)).toBe(true);
  });

  it("Should never prompt with app lock off", () => {
    expect(recheck(null, false)).toBe(false);
  });
});

describe("shouldLockAtLaunch", () => {
  const launch = (backgroundedAt: number | null, enabled = true) =>
    shouldLockAtLaunch({ enabled, backgroundedAt, now: NOW });

  it("Should lock a launch unless the app left less than 5 minutes ago", () => {
    expect(launch(NOW - 299 * SECOND)).toBe(false);
    expect(launch(NOW - 300 * SECOND)).toBe(true);
  });

  it("Should lock when the time of the last background is unknown or in the future", () => {
    expect(launch(null)).toBe(true);
    expect(launch(NOW + SECOND)).toBe(true);
    expect(launch(null, false)).toBe(false);
  });
});

describe("applyUnlockResult", () => {
  it("Should move to the passcode after 3 failed attempts, and not count a cancel", () => {
    let state = initialLockScreenState("biometric");
    for (const result of ["failed", "cancelled", "failed"] as const) {
      state = applyUnlockResult(state, result).state;
    }
    expect(state).toEqual({ kind: "prompt", failures: 2 });
    expect(applyUnlockResult(state, "failed")).toEqual({
      state: { kind: "passcode_fallback" },
      unlocked: false,
    });
  });
});
