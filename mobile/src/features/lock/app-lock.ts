import type { BiometricCapability, BiometricResult } from "@/data/types";

/** US-008.AC-1: the app locks after 5 minutes in the background. */
export const LOCK_AFTER_MS = 5 * 60_000;
/** US-008.AC-2: a decision needs a new check when the last one is older than 1 minute. */
export const APPROVAL_RECHECK_MS = 60_000;
/** US-008.EC-2: after 3 failed biometric attempts the device passcode shows. */
export const MAX_BIOMETRIC_FAILURES = 3;

/** True when the app must lock as it returns to the foreground (UT-046). */
export function shouldLockOnResume(input: {
  enabled: boolean;
  backgroundedAt: number | null;
  now: number;
}): boolean {
  if (!input.enabled || input.backgroundedAt === null) return false;
  const away = input.now - input.backgroundedAt;
  // A clock that moved back cannot prove a short absence, so the app locks.
  return away < 0 || away >= LOCK_AFTER_MS;
}

/**
 * True when a launch must lock the restored session. The previous process stored `backgroundedAt`.
 * Without that time nothing proves a short absence, so the app locks.
 */
export function shouldLockAtLaunch(input: {
  enabled: boolean;
  backgroundedAt: number | null;
  now: number;
}): boolean {
  return input.enabled && (input.backgroundedAt === null || shouldLockOnResume(input));
}

/**
 * True when answering a permission request needs a biometric check first (UT-047).
 * With app lock off, decisions need no check.
 */
export function needsApprovalRecheck(input: {
  enabled: boolean;
  lastCheckAt: number | null;
  now: number;
}): boolean {
  if (!input.enabled) return false;
  if (input.lastCheckAt === null) return true;
  const age = input.now - input.lastCheckAt;
  return age < 0 || age > APPROVAL_RECHECK_MS;
}

/** M13 lock screen states. */
export type LockScreenState =
  | { kind: "prompt"; failures: number }
  /** Biometrics failed 3 times, or the system blocked them. The device passcode is the way in (US-008.EC-2). */
  | { kind: "passcode_fallback" }
  /** No biometrics enrolled. The device passcode is used (US-008.EC-1). */
  | { kind: "no_biometrics" };

export function initialLockScreenState(capability: BiometricCapability): LockScreenState {
  return capability === "biometric" ? { kind: "prompt", failures: 0 } : { kind: "no_biometrics" };
}

/**
 * Adjusts the lock screen after the phone's security settings change. Failed attempts
 * stay counted while biometrics stay available.
 */
export function syncLockScreenState(
  state: LockScreenState,
  capability: BiometricCapability
): LockScreenState {
  if (capability !== "biometric") return { kind: "no_biometrics" };
  return state.kind === "no_biometrics" ? initialLockScreenState(capability) : state;
}

/** Whether the next system check may offer the device passcode. */
export function allowsPasscode(state: LockScreenState): boolean {
  return state.kind !== "prompt";
}

/** Applies one system check result. Returns the next state and whether the app unlocks. */
export function applyUnlockResult(
  state: LockScreenState,
  result: BiometricResult
): { state: LockScreenState; unlocked: boolean } {
  if (result === "success") return { state, unlocked: true };
  if (state.kind !== "prompt") return { state, unlocked: false };
  if (result === "unavailable") return { state: { kind: "no_biometrics" }, unlocked: false };
  if (result === "passcode_required")
    return { state: { kind: "passcode_fallback" }, unlocked: false };
  if (result === "cancelled") return { state, unlocked: false };
  const failures = state.failures + 1;
  return {
    state:
      failures >= MAX_BIOMETRIC_FAILURES
        ? { kind: "passcode_fallback" }
        : { kind: "prompt", failures },
    unlocked: false,
  };
}
