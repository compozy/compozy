import { bytesToBase64Url } from "@/lib/base64url";

const bytes = (length: number) => new Uint8Array(length).fill(1).buffer;

/** What a device answers after it checked the person. The daemon would refuse this signature. */
export function assertionFixture(): PublicKeyCredential {
  return {
    rawId: bytes(16),
    response: {
      authenticatorData: bytes(37),
      clientDataJSON: bytes(8),
      signature: bytes(70),
    },
  } as unknown as PublicKeyCredential;
}

/** The key that a device creates for this page. */
export function attestationFixture(): PublicKeyCredential {
  return {
    rawId: bytes(16),
    response: {
      clientDataJSON: bytes(8),
      getPublicKey: () => bytes(91),
      getPublicKeyAlgorithm: () => -7,
      getAuthenticatorData: () => bytes(55),
    },
  } as unknown as PublicKeyCredential;
}

/** The bytes that a page asked the device to sign, as text. */
export function challengeOf(options: CredentialRequestOptions | undefined): string {
  const challenge = options?.publicKey?.challenge;
  return challenge instanceof Uint8Array ? bytesToBase64Url(challenge) : "";
}
