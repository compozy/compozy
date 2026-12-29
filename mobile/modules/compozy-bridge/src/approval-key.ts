// The bytes that the approval key signs. The computer checks the same bytes in
// `internal/remoteproto/credential_approval.go`. Native code holds the key and adds only the
// signature, so each part here is a pure function of values that the caller gives.

import type { ApprovalKeyJwk, ApprovalKeyState } from "./CompozyBridge.types";
import { decodeBase64, encodeBase64, encodeUtf8 } from "./wire";

/** The decision that the key signs. The computer refuses an unknown member. */
export interface ApprovalStatement {
  purpose: "request" | "device";
  subjectId: string;
  /** SHA-256 of the exact bytes that the screen shows. */
  subjectDigest: Uint8Array;
  authorityId: string;
  deviceId: string;
  keyId: string;
  scope: "once" | "session" | "";
  seconds: number;
  issuedAt: number;
  nonce: Uint8Array;
}

export interface ApprovalRegistration {
  key: Pick<ApprovalKeyJwk, "x" | "y">;
  /** SHA-256 of the decoded registration bytes of the computer. */
  digest: Uint8Array;
  issuedAt: number;
  nonce: Uint8Array;
}

export function encodeBase64Url(bytes: Uint8Array): string {
  return encodeBase64(bytes).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export function decodeBase64Url(text: string): Uint8Array<ArrayBuffer> {
  return decodeBase64(text.replace(/-/g, "+").replace(/_/g, "/"));
}

function signingInput(header: object, payload: object): string {
  return [header, payload].map(part => encodeBase64Url(encodeUtf8(JSON.stringify(part)))).join(".");
}

/** The signing input of the proof that this phone holds the new key. */
export function registrationSigningInput({
  key,
  digest,
  issuedAt,
  nonce,
}: ApprovalRegistration): string {
  return signingInput(
    {
      alg: "ES256",
      typ: "compozy-approval-key+jwt",
      jwk: { kty: "EC", x: key.x, y: key.y, crv: "P-256" },
    },
    {
      v: 1,
      registration_digest: encodeBase64Url(digest),
      iat: issuedAt,
      jti: encodeBase64Url(nonce),
    }
  );
}

/** The signing input of one approval. */
export function approvalSigningInput(statement: ApprovalStatement): string {
  return signingInput(
    { alg: "ES256", typ: "compozy-credential-approval+jwt", kid: statement.keyId },
    {
      v: 1,
      purpose: statement.purpose,
      subject_id: statement.subjectId,
      subject_digest: encodeBase64Url(statement.subjectDigest),
      authority_id: statement.authorityId,
      device_id: statement.deviceId,
      key_id: statement.keyId,
      scope: statement.scope,
      seconds: statement.seconds,
      iat: statement.issuedAt,
      jti: encodeBase64Url(statement.nonce),
    }
  );
}

/** The DER bytes before the two coordinates of a P-256 public key (RFC 5480). */
const SPKI_PREFIX = decodeBase64("MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAE");

/** The public key as SPKI DER. Its SHA-256 is the key thumbprint in a device subject. */
export function approvalKeySpki({
  x,
  y,
}: Pick<ApprovalKeyJwk, "x" | "y">): Uint8Array<ArrayBuffer> {
  const parts = [SPKI_PREFIX, decodeBase64Url(x), decodeBase64Url(y)];
  const spki = new Uint8Array(SPKI_PREFIX.length + 64);
  let offset = 0;
  for (const part of parts) {
    spki.set(part, offset);
    offset += part.length;
  }
  return spki;
}

const CROCKFORD = "0123456789ABCDEFGHJKMNPQRSTVWXYZ";
const CODE_LENGTH = 12;

/**
 * The code that the user compares on two devices: the first 60 bits of the SHA-256 of the device
 * subject. Each side computes it from the bytes that it has, and never shows a received code.
 */
export function comparisonCode(subjectDigest: Uint8Array): string {
  let code = "";
  let buffer = 0;
  let bits = 0;
  for (const byte of subjectDigest) {
    buffer = (buffer << 8) | byte;
    bits += 8;
    while (bits >= 5 && code.length < CODE_LENGTH) {
      bits -= 5;
      code += CROCKFORD[(buffer >> bits) & 31];
    }
    if (code.length === CODE_LENGTH) break;
    buffer &= (1 << bits) - 1;
  }
  return code;
}

/** Can this phone approve for one computer? */
export type ApprovalKeyStatus = "missing" | "waiting" | "active" | "invalid";

/**
 * Joins the key on this phone with its registration on the computer. A key without a registration,
 * and a registration without its key, both need a new setup.
 */
export function approvalKeyStatus(
  key: ApprovalKeyState,
  registered: "pending" | "active" | null
): ApprovalKeyStatus {
  if (key === "missing" || registered === null) return "missing";
  if (key === "invalid") return "invalid";
  return registered === "pending" ? "waiting" : "active";
}
