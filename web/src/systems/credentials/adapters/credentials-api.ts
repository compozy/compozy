import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/credentials";

import {
  apiClientFor,
  apiErrorCode,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";
import { base64UrlToBytes } from "@/lib/base64url";
import type { ComputerId } from "@/lib/computer-scope";

import { comparisonCode } from "../lib/credential-crypto";
import type {
  ApprovalDeviceKind,
  CredentialApprover,
  CredentialProof,
  CredentialRegistration,
  CredentialRequest,
  CredentialSigningContext,
  CredentialSourceState,
} from "../types";

const PAGE_LIMIT = 200;

export class CredentialsApiError extends Error {
  constructor(
    message: string,
    public readonly status: number,
    public readonly code?: string
  ) {
    super(message);
    this.name = "CredentialsApiError";
  }
}

type Fallback = (inputs: Record<string, never>, options: { locale: Locale }) => string;

function failed(fallback: Fallback, response: Response, error: unknown): CredentialsApiError {
  return new CredentialsApiError(
    defaultApiErrorMessage(fallback({}, { locale: getLocale() }), response, error),
    response.status,
    apiErrorCode(error)
  );
}

function unwrap<Data>(
  result: { data?: Data; error?: unknown; response: Response },
  fallback: Fallback
): Data {
  if (apiRequestFailed(result.response, result.error))
    throw failed(fallback, result.response, result.error);
  return requireResponseData(result.data, result.response, fallback({}, { locale: getLocale() }));
}

export interface SessionCredentialRequests {
  /** Every open request of the session and its subagents, oldest first. */
  requests: CredentialRequest[];
  /** The requests that closed in the last minute. */
  recent: CredentialRequest[];
}

/** Reads every page, so a request that is not in the result is no longer open. */
export async function fetchSessionCredentialRequests(
  computerId: ComputerId,
  sessionId: string,
  signal?: AbortSignal
): Promise<SessionCredentialRequests> {
  const requests: CredentialRequest[] = [];
  let recent: CredentialRequest[] = [];
  let cursor = "";
  do {
    const page = unwrap(
      await apiClientFor(computerId).GET("/api/credentials/requests", {
        params: {
          query: {
            all_profiles: true,
            session: sessionId,
            status: "pending",
            limit: PAGE_LIMIT,
            ...(cursor ? { cursor } : {}),
          },
        },
        signal,
      }),
      m.credentials_requests_read_failed
    );
    requests.push(...page.requests);
    if (!cursor) recent = page.recent;
    cursor = page.next_cursor;
  } while (cursor);
  return { requests, recent };
}

export async function fetchCredentialRequest(
  computerId: ComputerId,
  requestId: string,
  signal?: AbortSignal
): Promise<CredentialRequest> {
  return unwrap(
    await apiClientFor(computerId).GET("/api/credentials/requests/{id}", {
      params: { path: { id: requestId } },
      signal,
    }),
    m.credentials_requests_read_failed
  ).request;
}

export async function approveCredentialRequest(
  computerId: ComputerId,
  requestId: string,
  proof: CredentialProof
): Promise<CredentialRequest> {
  return unwrap(
    await apiClientFor(computerId).POST("/api/credentials/requests/{id}/approve", {
      params: { path: { id: requestId } },
      body: { proof },
    }),
    m.credentials_approve_failed
  ).request;
}

export async function denyCredentialRequest(
  computerId: ComputerId,
  requestId: string
): Promise<CredentialRequest> {
  return unwrap(
    await apiClientFor(computerId).POST("/api/credentials/requests/{id}/deny", {
      params: { path: { id: requestId } },
    }),
    m.credentials_deny_failed
  ).request;
}

export async function fetchCredentialSigningContext(
  computerId: ComputerId,
  signal?: AbortSignal
): Promise<CredentialSigningContext> {
  return unwrap(
    await apiClientFor(computerId).GET("/api/credentials/signing-context", { signal }),
    m.credentials_devices_read_failed
  );
}

async function withDerivedCode(approver: CredentialApprover): Promise<CredentialApprover> {
  if (approver.state !== "pending" || !approver.subject) return approver;
  return { ...approver, code: await comparisonCode(base64UrlToBytes(approver.subject)) };
}

/** The approval devices. This page derives each code from the subject and ignores the sent one. */
export async function fetchCredentialApprovers(
  computerId: ComputerId,
  signal?: AbortSignal
): Promise<CredentialApprover[]> {
  const { approvers } = unwrap(
    await apiClientFor(computerId).GET("/api/credentials/approvers", { signal }),
    m.credentials_devices_read_failed
  );
  return Promise.all(approvers.map(withDerivedCode));
}

export async function createCredentialChallenge(
  computerId: ComputerId,
  kind: ApprovalDeviceKind
): Promise<string> {
  return unwrap(
    await apiClientFor(computerId).POST("/api/credentials/approvers/challenges", {
      body: { kind },
    }),
    m.credentials_setup_failed
  ).registration;
}

export async function addCredentialApprover(
  computerId: ComputerId,
  registration: CredentialRegistration
): Promise<CredentialApprover> {
  return withDerivedCode(
    unwrap(
      await apiClientFor(computerId).POST("/api/credentials/approvers", { body: registration }),
      m.credentials_setup_failed
    ).approver
  );
}

export async function confirmCredentialApprover(
  computerId: ComputerId,
  keyId: string,
  code: string,
  proof?: CredentialProof
): Promise<CredentialApprover> {
  return unwrap(
    await apiClientFor(computerId).POST("/api/credentials/approvers/{id}/confirm", {
      params: { path: { id: keyId } },
      body: proof ? { code, proof } : { code },
    }),
    m.credentials_confirm_failed
  ).approver;
}

export async function removeCredentialApprover(
  computerId: ComputerId,
  keyId: string
): Promise<void> {
  const { error, response } = await apiClientFor(computerId).DELETE(
    "/api/credentials/approvers/{id}",
    { params: { path: { id: keyId } } }
  );
  if (apiRequestFailed(response, error)) throw failed(m.credentials_remove_failed, response, error);
}

export async function fetchCredentialSource(
  computerId: ComputerId,
  profile: string | undefined,
  signal?: AbortSignal
): Promise<CredentialSourceState> {
  return unwrap(
    await apiClientFor(computerId).GET("/api/credentials/source", {
      params: { query: profile ? { profile } : {} },
      signal,
    }),
    m.credentials_source_read_failed
  );
}
