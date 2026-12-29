import type { CredentialSourceState } from "../types";
import { isRefusedCaller } from "./credential-failure";

export type SourceStatus =
  | "loading"
  | "unreadable"
  /** This page can't manage the connection of the computer. */
  | "refused"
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
  error: Error | null
): SourceStatus {
  if (isRefusedCaller(error)) return "refused";
  if (!state) return error ? "unreadable" : "loading";
  if (!state.source) return "disconnected";
  return BY_ERROR[state.source.last_error_code] ?? "failing";
}
