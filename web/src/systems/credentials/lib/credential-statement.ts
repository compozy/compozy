import { bytesToBase64Url, randomBase64Url } from "@/lib/base64url";

import type { CredentialSigningContext } from "../types";
import { sha256 } from "./credential-crypto";

/** How long an approval lasts. Zero seconds is one use. */
export interface ApprovalScope {
  scope: "once" | "session";
  seconds: number;
}

/** What a person approves: a request with its scope, or another device. */
export type StatementTarget =
  | ({ purpose: "request"; subjectId: string } & ApprovalScope)
  | { purpose: "device"; subjectId: string };

export interface StatementInput {
  context: Pick<CredentialSigningContext, "authority_id" | "device_id">;
  /** The key that signs. */
  keyId: string;
  target: StatementTarget;
  /** The decoded bytes that the page rendered. */
  subject: Uint8Array<ArrayBuffer>;
  /** Unix seconds of this device. */
  issuedAt: number;
}

/** The exact bytes that a key signs. The daemon refuses an unknown or a missing member. */
export async function credentialStatementBytes({
  context,
  keyId,
  target,
  subject,
  issuedAt,
}: StatementInput): Promise<Uint8Array<ArrayBuffer>> {
  const statement = {
    v: 1,
    purpose: target.purpose,
    subject_id: target.subjectId,
    subject_digest: bytesToBase64Url(await sha256(subject)),
    authority_id: context.authority_id,
    device_id: context.device_id,
    key_id: keyId,
    scope: target.purpose === "request" ? target.scope : "",
    seconds: target.purpose === "request" ? target.seconds : 0,
    iat: issuedAt,
    jti: randomBase64Url(16),
  };
  return new TextEncoder().encode(JSON.stringify(statement));
}
