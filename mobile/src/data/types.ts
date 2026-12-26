/**
 * Domain types the screens read. The fixture data source and the native data
 * source both produce these shapes, so a screen never knows which one runs. Field names follow the cloud DTOs in
 * `internal/remoteproto/account_computer.go`, in camelCase.
 */

export type AuthProvider = "apple" | "google" | "github";

export type PlanName = "free" | "pro";

/** The signed-in account as the app sees it after sign-in or restore. */
export interface AccountSession {
  accountId: string;
  email: string;
  /** Null only until the first cloud read, when the phone lost its stored copy. */
  provider: AuthProvider | null;
  plan: PlanName;
  /** This phone's device id. Sign-out revokes it with `DELETE /v1/devices/{deviceId}`. */
  deviceId: string;
}

/** Platform family of a computer. Producers map the wire value with `toComputerPlatform`. */
export type ComputerPlatform = "darwin" | "linux" | "windows" | "unknown";

/**
 * Maps the cloud `platform` value to its family. The cloud sends the Go build
 * target (`darwin_arm64`, `linux_amd64`), and new targets can appear at any time.
 */
export function toComputerPlatform(wire: string): ComputerPlatform {
  const family = wire.toLowerCase().split(/[_/-]/, 1)[0];
  if (family === "darwin" || family === "linux" || family === "windows") return family;
  return "unknown";
}

/** Hosted route state of a computer (the "Hosted route" switch on the desktop). */
export type HostedRouteState = "off" | "starting" | "ready" | "failed";

/** One linked computer, from `GET /v1/computers`. */
export interface AccountComputer {
  id: string;
  name: string;
  platform: ComputerPlatform;
  version: string;
  online: boolean;
  /** ISO time of the last control link activity. */
  lastSeenAt: string | null;
  /** "Hosted route" is on. */
  remoteEnabled: boolean;
  /** The computer is on a Free-limited plan state. */
  planLimited: boolean;
  /**
   * The computer's device rules admit this phone. False when the intersection of
   * `sessions:operate` and the per-computer rows is empty (Business Rule 3).
   */
  phoneAllowed: boolean;
  hostedRoute: HostedRouteState;
  /** Diagnosis text of a failed hosted route, from the computer. */
  hostedRouteError?: string;
}

/**
 * The phone's last connection attempt to one computer. The bridge reports it;
 * fixtures set it per scenario.
 */
export type ComputerConnection =
  /** The phone does not connect: the computer is offline or its record refuses this phone. */
  | { state: "idle" }
  /** The first attempt runs, or the next one is due. */
  | { state: "connecting" }
  | { state: "connected" }
  /** The cloud refused a grant. `code` is the cloud error code. */
  | { state: "grant_error"; code: string }
  /** The computer cannot confirm phone access (`access_unconfirmed`). */
  | { state: "access_unconfirmed" }
  /** The inner TLS tunnel failed certificate pinning. No data was sent. */
  | { state: "pin_failed" }
  /** The computer requires device approval (`remote.require_device_approval`). */
  | { state: "approval"; approval: "pending" | "denied" | "expired" };

/** The error code for a computer that did not report `mobile_gate.v1` (Business Rule 20). */
export const UPDATE_REQUIRED_CODE = "computer_update_required";

export interface ComputerSnapshot {
  computer: AccountComputer;
  connection: ComputerConnection;
}

/** Result of one provider sign-in attempt. */
export type SignInOutcome =
  | { kind: "signed_in"; session: AccountSession }
  /** The user closed the provider sheet. */
  | { kind: "cancelled" }
  | { kind: "error"; error: SignInErrorCode };

export type SignInErrorCode =
  | "app_update_required"
  | "offline"
  | "account_suspended"
  | "rate_limited"
  | "unknown";

/** How the user leaves the signed-in state. Drives the sign-in screen notice. */
export type SignedOutReason = "user" | "revoked" | "deleted";

export type BiometricCapability = "biometric" | "passcode" | "none";

export type BiometricResult =
  | "success"
  | "cancelled"
  | "failed"
  /** The phone cannot run the check (nothing enrolled). */
  | "unavailable"
  /** The system blocks biometrics or the user picked the passcode. Only the passcode works now. */
  | "passcode_required";
