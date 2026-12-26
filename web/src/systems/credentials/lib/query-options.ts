import { queryOptions } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import {
  CredentialsApiError,
  fetchCredentialApprovers,
  fetchCredentialRequest,
  fetchCredentialSigningContext,
  fetchCredentialSource,
  fetchSessionCredentialRequests,
} from "../adapters/credentials-api";
import { canKeepDeviceKey } from "./credential-webauthn";
import { credentialKeysFor } from "./query-keys";

/** The catalog stream wakes this read. The interval repairs a wake that was lost. */
const COVERED_REQUESTS_MS = 30_000;
/** No stream reports the session, as with a session of another computer. */
const UNCOVERED_REQUESTS_MS = 5_000;
/** A read by ID decides what the dock shows, so it repeats until the daemon answers. */
const RESULT_REREAD_MS = 3_000;
export const APPROVERS_REREAD_MS = 10_000;
export const SETUP_REREAD_MS = 3_000;

export function sessionCredentialRequestsOptions(
  computerId: ComputerId,
  sessionId: string,
  { enabled, streamCovered }: { enabled: boolean; streamCovered: boolean }
) {
  return queryOptions({
    queryKey: credentialKeysFor(computerId).sessionRequests(sessionId),
    queryFn: ({ signal }) => fetchSessionCredentialRequests(computerId, sessionId, signal),
    enabled: enabled && sessionId !== "",
    staleTime: 0,
    refetchOnWindowFocus: "always",
    refetchInterval: streamCovered ? COVERED_REQUESTS_MS : UNCOVERED_REQUESTS_MS,
  });
}

/** One request by its ID, read again until it is closed. */
export function credentialRequestOptions(
  computerId: ComputerId,
  requestId: string,
  enabled: boolean
) {
  return queryOptions({
    queryKey: credentialKeysFor(computerId).request(requestId),
    queryFn: ({ signal }) => fetchCredentialRequest(computerId, requestId, signal),
    enabled,
    // An older read can still say that the request is open.
    staleTime: 0,
    retry: false,
    refetchInterval: query =>
      query.state.error instanceof CredentialsApiError && query.state.error.status === 404
        ? false
        : RESULT_REREAD_MS,
  });
}

export function credentialSigningContextOptions(computerId: ComputerId, enabled: boolean) {
  return queryOptions({
    queryKey: credentialKeysFor(computerId).signingContext(),
    queryFn: ({ signal }) => fetchCredentialSigningContext(computerId, signal),
    enabled,
    staleTime: 0,
    refetchOnWindowFocus: "always",
  });
}

/** No stream event reports a pending device, so each surface that shows one polls. */
export function credentialApproversOptions(
  computerId: ComputerId,
  { enabled, rereadMs }: { enabled: boolean; rereadMs: number }
) {
  return queryOptions({
    queryKey: credentialKeysFor(computerId).approvers(),
    queryFn: ({ signal }) => fetchCredentialApprovers(computerId, signal),
    enabled,
    staleTime: 0,
    refetchOnWindowFocus: "always",
    refetchInterval: rereadMs,
  });
}

export function credentialSourceOptions(
  computerId: ComputerId,
  profile: string | undefined,
  enabled: boolean
) {
  return queryOptions({
    queryKey: credentialKeysFor(computerId).source(profile),
    queryFn: ({ signal }) => fetchCredentialSource(computerId, profile, signal),
    enabled,
    refetchOnWindowFocus: "always",
  });
}

/** What this browser can do. It does not depend on a computer or on the daemon. */
export function deviceKeySupportOptions(computerId: ComputerId, enabled: boolean) {
  return queryOptions({
    queryKey: [...credentialKeysFor(computerId).all, "device-key-support"] as const,
    queryFn: canKeepDeviceKey,
    enabled,
    staleTime: Infinity,
  });
}
