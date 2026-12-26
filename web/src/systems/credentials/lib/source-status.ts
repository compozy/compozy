import type { CredentialSourceState } from "../types";

export type SourceStatus =
  | "loading"
  | "unreadable"
  | "disconnected"
  | "connected"
  | "rejected"
  | "limited"
  | "offline"
  | "failing";

const BY_ERROR: Readonly<Record<string, SourceStatus>> = {
  "": "connected",
  credential_source_rejected: "rejected",
  credential_source_rate_limited: "limited",
  credential_source_unavailable: "offline",
};

export function sourceStatus(
  state: CredentialSourceState | undefined,
  failed: boolean
): SourceStatus {
  if (!state) return failed ? "unreadable" : "loading";
  if (!state.source) return "disconnected";
  return BY_ERROR[state.source.last_error_code] ?? "failing";
}
