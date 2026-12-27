import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import {
  CredentialsApiError,
  fetchCredentialApprovers,
  fetchCredentialGrants,
  fetchCredentialRequest,
  fetchCredentialSigningContext,
  fetchCredentialSource,
  fetchCredentialUses,
  fetchSessionCredentialRequests,
} from "../adapters/credentials-api";
import { isRefusedCaller } from "./credential-failure";
import { canKeepDeviceKey } from "./credential-webauthn";
import { credentialKeysFor } from "./query-keys";

/** The catalog stream wakes this read. The interval repairs a wake that was lost. */
const COVERED_REQUESTS_MS = 30_000;
/** No stream reports the session, as with a session of another computer. */
const UNCOVERED_REQUESTS_MS = 5_000;
/** A read by ID decides what the dock shows, so it repeats until the daemon answers. */
const RESULT_REREAD_MS = 3_000;
export const APPROVERS_REREAD_MS = 10_000;
/** No stream event reports the connection or a use, so Vault reads them again while it is visible. */
const VAULT_REREAD_MS = 10_000;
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
    // No stream event reports the confirmation on another device. This page can approve only after it.
    refetchInterval: query =>
      query.state.data?.this_device.some(key => key.state === "pending") ? SETUP_REREAD_MS : false,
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
    staleTime: 0,
    refetchOnWindowFocus: "always",
    // A page without the right to manage the connection gets the same answer each time.
    retry: (count, error) => !isRefusedCaller(error) && count < 1,
    refetchInterval: query => (isRefusedCaller(query.state.error) ? false : VAULT_REREAD_MS),
  });
}

/** All active access of a profile. */
export function credentialGrantsOptions(computerId: ComputerId, profile: string) {
  return queryOptions({
    queryKey: credentialKeysFor(computerId).grants(profile),
    queryFn: ({ signal }) => fetchCredentialGrants(computerId, profile, signal),
    staleTime: 0,
    refetchOnWindowFocus: "always",
    refetchInterval: VAULT_REREAD_MS,
  });
}

/** The history of a profile, newest use first. */
export function credentialUsesOptions(computerId: ComputerId, profile: string) {
  return infiniteQueryOptions({
    queryKey: credentialKeysFor(computerId).uses(profile),
    queryFn: ({ pageParam, signal }) => fetchCredentialUses(computerId, profile, pageParam, signal),
    initialPageParam: "",
    getNextPageParam: page => page.next_cursor || undefined,
    staleTime: 0,
    refetchOnWindowFocus: "always",
    // Each repeat reads every open page, so a person who reads older pages stops the interval.
    refetchInterval: query => ((query.state.data?.pages.length ?? 0) > 1 ? false : VAULT_REREAD_MS),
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
