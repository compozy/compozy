import { base64UrlToBytes, bytesToBase64Url } from "@/lib/base64url";

import type { CredentialProof, CredentialRegistration, CredentialSigningKey } from "../types";
import { sha256 } from "./credential-crypto";
import { credentialStatementBytes, type StatementInput } from "./credential-statement";

/** The person closed the system check, or it ended without an answer. Nothing was signed. */
export class SystemCheckCanceledError extends Error {
  constructor() {
    super("The system check ended without a confirmation");
    this.name = "SystemCheckCanceledError";
  }
}

const CANCELED = new Set(["NotAllowedError", "AbortError"]);

async function systemCheck(run: () => Promise<Credential | null>): Promise<PublicKeyCredential> {
  let credential: Credential | null;
  try {
    credential = await run();
  } catch (error) {
    if (error instanceof Error && CANCELED.has(error.name)) throw new SystemCheckCanceledError();
    throw error;
  }
  if (!credential) throw new SystemCheckCanceledError();
  return credential as PublicKeyCredential;
}

const encode = (buffer: ArrayBuffer) => bytesToBase64Url(new Uint8Array(buffer));

/** True when this page can keep a key on the device and the system can check the person. */
export async function canKeepDeviceKey(): Promise<boolean> {
  const api = globalThis.PublicKeyCredential as typeof PublicKeyCredential | undefined;
  if (!api?.isUserVerifyingPlatformAuthenticatorAvailable) return false;
  return api.isUserVerifyingPlatformAuthenticatorAvailable().catch(() => false);
}

/** Creates the key of this page. The challenge binds it to the registration that the daemon gave. */
export async function createDeviceKey({
  registration,
  rpId,
  deviceName,
  existing,
}: {
  registration: string;
  rpId: string;
  deviceName: string;
  existing: readonly CredentialSigningKey[];
}): Promise<NonNullable<CredentialRegistration["webauthn"]>> {
  const challenge = await sha256(base64UrlToBytes(registration));
  const credential = await systemCheck(() =>
    navigator.credentials.create({
      publicKey: {
        challenge,
        rp: { id: rpId, name: "CompozyOS" },
        user: {
          id: globalThis.crypto.getRandomValues(new Uint8Array(16)),
          name: deviceName,
          displayName: deviceName,
        },
        pubKeyCredParams: [
          { type: "public-key", alg: -7 },
          { type: "public-key", alg: -257 },
        ],
        authenticatorSelection: { residentKey: "discouraged", userVerification: "required" },
        attestation: "none",
        excludeCredentials: existing.map(key => ({
          type: "public-key",
          id: base64UrlToBytes(key.credential_id),
        })),
      },
    })
  );
  const response = credential.response as AuthenticatorAttestationResponse;
  const publicKey = response.getPublicKey();
  if (!publicKey) throw new Error("The system gave a key without a readable public key");
  return {
    credential_id: encode(credential.rawId),
    public_key: encode(publicKey),
    algorithm: response.getPublicKeyAlgorithm(),
    authenticator_data: encode(response.getAuthenticatorData()),
    client_data_json: encode(response.clientDataJSON),
  };
}

/** Asks the system to check the person, then signs the statement about the rendered bytes. */
export async function signStatement({
  key,
  ...input
}: Omit<StatementInput, "keyId" | "issuedAt"> & {
  key: CredentialSigningKey;
}): Promise<CredentialProof> {
  const statement = await credentialStatementBytes({
    ...input,
    keyId: key.key_id,
    issuedAt: Math.floor(Date.now() / 1000),
  });
  const challenge = await sha256(statement);
  const credential = await systemCheck(() =>
    navigator.credentials.get({
      publicKey: {
        challenge,
        rpId: key.rp_id,
        allowCredentials: [{ type: "public-key", id: base64UrlToBytes(key.credential_id) }],
        userVerification: "required",
      },
    })
  );
  const response = credential.response as AuthenticatorAssertionResponse;
  return {
    webauthn: {
      statement: bytesToBase64Url(statement),
      credential_id: encode(credential.rawId),
      authenticator_data: encode(response.authenticatorData),
      client_data_json: encode(response.clientDataJSON),
      signature: encode(response.signature),
    },
  };
}
