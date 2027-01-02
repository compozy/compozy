/** Credential requests of one conversation, shared by the stories and the tests of the dock. */
import { decodeRequestSubject, type CredentialRequest } from "@/systems/credentials";
import {
  closedCredentialRequest,
  credentialRequestFixture,
  databaseRequestFixture,
} from "@/systems/credentials/mocks/fixtures";

import type {
  SessionCredentialItem,
  SessionCredentialState,
} from "../lib/session-credential-requests";

export const CREDENTIAL_SESSION_ID = "sess-infra";

export function credentialItem(
  request: CredentialRequest = credentialRequestFixture(),
  state: SessionCredentialState = { kind: "ready", notice: null }
): SessionCredentialItem {
  return { request, subject: decodeRequestSubject(request.subject), state };
}

export function settledCredentialItem(
  overrides: Partial<CredentialRequest> = {}
): SessionCredentialItem {
  const open = credentialItem();
  return {
    ...open,
    request: closedCredentialRequest(open.request, overrides),
    state: { kind: "settled" },
  };
}

/** A hidden prompt of a program that runs in a terminal of the session. */
export function promptRequestFixture(): CredentialRequest {
  return credentialRequestFixture(
    { request_id: "crq_sudo" },
    {
      fields: [
        {
          vault_id: "vault-agents",
          item_id: "item-studio",
          section_id: "",
          field_id: "password",
          vault: "Agents",
          item: "Mac Studio login",
          label: "password",
          kind: "concealed",
          bind: { prompt: true },
        },
      ],
      use: {
        kind: "prompt",
        terminal_id: "term-9cd7e14b2a66",
        input_request_id: "req-3f8a",
        program: "sudo",
        excerpt: "[sudo] password for iris:",
      },
      purpose: "Install the build tools",
    }
  );
}

export const SESSION_CREDENTIAL_STATES = {
  one: () => [credentialItem()],
  two: () => [credentialItem(), credentialItem(databaseRequestFixture())],
  database: () => [credentialItem(databaseRequestFixture())],
  runAgain: () => [
    credentialItem(databaseRequestFixture({ requested_by: "operator", asked_seconds: 0 })),
  ],
  prompt: () => [credentialItem(promptRequestFixture())],
  checking: () => [credentialItem(undefined, { kind: "checking" })],
  sending: () => [credentialItem(undefined, { kind: "sending", decision: "approve" })],
  unknown: () => [credentialItem(undefined, { kind: "unknown" })],
  clock: () => [credentialItem(undefined, { kind: "ready", notice: { kind: "clock" } })],
  newerVersion: () => [credentialItem(credentialRequestFixture({ subject: "bm90IGpzb24" }))],
  approved: () => [settledCredentialItem()],
  denied: () => [settledCredentialItem({ status: "denied", grant: null })],
};
