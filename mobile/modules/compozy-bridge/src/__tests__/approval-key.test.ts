import { createHash } from "node:crypto";

// The vectors that the computer checks in `internal/remoteproto`.
import vectors from "../../../../../internal/remoteproto/testdata/credential_approval.json";
import {
  approvalKeySpki,
  approvalKeyStatus,
  approvalSigningInput,
  comparisonCode,
  decodeBase64Url,
  encodeBase64Url,
  registrationSigningInput,
  type ApprovalStatement,
} from "../approval-key";
import { decodeUtf8 } from "../wire";

const { phone, statement } = vectors;

function sha256(bytes: Uint8Array): Uint8Array {
  return new Uint8Array(createHash("sha256").update(bytes).digest());
}

/** The two parts that the key signs. */
function signedPart(jws: string): string {
  return jws.slice(0, jws.lastIndexOf("."));
}

function payloadOf(jws: string): Record<string, unknown> {
  return JSON.parse(decodeUtf8(decodeBase64Url(jws.split(".")[1] ?? "")));
}

// The point follows a prefix of 27 bytes in the SPKI form.
const point = decodeBase64Url(phone.public_key).subarray(27);
const key = {
  x: encodeBase64Url(point.subarray(0, 32)),
  y: encodeBase64Url(point.subarray(32)),
};

function approval(patch: Partial<ApprovalStatement> = {}): string {
  return approvalSigningInput({
    purpose: "request",
    subjectId: statement.subject_id,
    subjectDigest: sha256(decodeBase64Url(vectors.subject)),
    authorityId: statement.authority_id,
    deviceId: statement.device_id,
    keyId: statement.key_id,
    scope: "once",
    seconds: 0,
    issuedAt: vectors.now,
    nonce: decodeBase64Url(statement.jti),
    ...patch,
  });
}

describe("UT-009: approval key", () => {
  test("the registration signs the bytes that the computer checks", () => {
    const input = registrationSigningInput({
      key,
      digest: sha256(decodeBase64Url(phone.registration)),
      issuedAt: vectors.now,
      nonce: decodeBase64Url(statement.jti),
    });
    expect(input).toBe(signedPart(phone.registration_jws));
  });

  test("an approval signs the bytes that the computer checks", () => {
    expect(approval()).toBe(signedPart(phone.proof.jws));
  });

  test("the confirmation of another device signs the bytes that the computer checks", () => {
    const { confirm } = phone;
    const input = approval({
      purpose: "device",
      subjectId: String(payloadOf(confirm.jws).subject_id),
      subjectDigest: sha256(decodeBase64Url(phone.device_subject)),
      scope: "",
    });
    expect(input).toBe(signedPart(confirm.jws));
  });

  test("the phone computes the comparison code and the key thumbprint itself", () => {
    const subject = decodeBase64Url(phone.device_subject);
    expect(comparisonCode(sha256(subject))).toBe(phone.code);
    expect(encodeBase64Url(approvalKeySpki(key))).toBe(phone.public_key);
    expect(JSON.parse(decodeUtf8(subject)).key_thumbprint).toBe(
      encodeBase64Url(sha256(approvalKeySpki(key)))
    );
  });

  test.each([
    ["missing", "missing", null],
    ["missing", "missing", "active"],
    ["missing", "ready", null],
    ["waiting", "ready", "pending"],
    ["active", "ready", "active"],
    ["invalid", "invalid", "active"],
    ["invalid", "invalid", "pending"],
  ] as const)("is %s with a %s key and the registration %s", (status, native, registered) => {
    expect(approvalKeyStatus(native, registered)).toBe(status);
  });
});
