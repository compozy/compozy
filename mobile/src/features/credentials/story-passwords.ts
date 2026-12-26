import { decodeBase64Url } from "compozy-bridge/src/approval-key";

import { parseRequestSubject } from "@/data/credential-subject";
import type { CredentialRequest } from "@/data/credentials";
import {
  credentialGrant,
  credentialRequest,
  fixtureCredentialComputer,
  promptRequest,
} from "@/data/fixture-credentials";
import { FIXTURE_NOW } from "@/data/fixtures";

import { requestKey, type PasswordRequest } from "./credential-store";

const at = FIXTURE_NOW.getTime();
const { id: computerId, name: computerName } = fixtureCredentialComputer;

export const awsRequest = credentialRequest("aws", {}, { at });
export const sudoRequest = promptRequest(at);

/** A request as the store holds it. */
export function storyPassword(
  request: CredentialRequest = awsRequest,
  phase: PasswordRequest["phase"] = { kind: "ready", problem: null }
): PasswordRequest {
  const bytes = decodeBase64Url(request.subject ?? "");
  return {
    key: requestKey(computerId, request.request_id),
    computerId,
    computerName,
    online: true,
    request,
    bytes,
    subject: parseRequestSubject(bytes),
    phase,
  };
}

/** An approved request. Its access is open until `seconds` pass, or for one use. */
export function approvedPassword(seconds = 0, here = true): PasswordRequest {
  const scope = seconds > 0 ? "session" : "once";
  return storyPassword(
    {
      ...awsRequest,
      status: "approved",
      decided_by: {
        kind: "approver",
        key_id: "cak_ipad",
        device_id: "dev_ipad",
        name: "Maya's iPad",
      },
      grant: credentialGrant(awsRequest, scope, { at, seconds }),
    },
    { kind: "settled", here }
  );
}
