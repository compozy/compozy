// SPDX-License-Identifier: FSL-1.1-MIT

import { createHash, createPublicKey, generateKeyPairSync, verify } from "node:crypto";
import { describe, expect, it } from "vitest";
import { handleFixtureOidc, type FixtureOidcEnv } from "../src/fixture-oidc";

// The consumer is internal/cloud/auth (google_oidc.go, jwks.go): RS256 with a published key, the
// Google issuer, the nonce of the attempt, and an auth_time that is not after iat.
const ORIGIN = "https://fixture-oidc.example";
const REDIRECT = "https://staging.example/v1/auth/callback/google";
const NOW = 1_800_000_000;
const VERIFIER = "v".repeat(64);
const SECRET = "client-secret-with-32-characters";
const ACCESS_CODE = "access-code-with-32-characters!!";

const { privateKey } = generateKeyPairSync("rsa", { modulusLength: 2048 });

const env: FixtureOidcEnv = {
  FIXTURE_OIDC_CLIENT_ID: "fixture-client",
  FIXTURE_OIDC_CLIENT_SECRET: SECRET,
  FIXTURE_OIDC_REDIRECT_URI: REDIRECT,
  FIXTURE_OIDC_EMAIL_DOMAIN: "e2e.example",
  FIXTURE_OIDC_ACCESS_CODE: ACCESS_CODE,
  FIXTURE_OIDC_SIGNING_JWK: JSON.stringify({ ...privateKey.export({ format: "jwk" }), kid: "k1" }),
};

const authorizeParams = {
  client_id: "fixture-client",
  redirect_uri: REDIRECT,
  response_type: "code",
  scope: "openid email profile",
  state: "state-1",
  nonce: "nonce-1",
  code_challenge: createHash("sha256").update(VERIFIER).digest("base64url"),
  code_challenge_method: "S256",
};

function post(path: string, fields: Record<string, string>, now = NOW) {
  const request = new Request(`${ORIGIN}${path}`, {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams(fields).toString(),
  });
  return handleFixtureOidc(request, env, now);
}

const signIn = (fields: Record<string, string> = {}) =>
  post("/authorize", {
    ...authorizeParams,
    email: "phone@e2e.example",
    access_code: ACCESS_CODE,
    ...fields,
  });

function codeOf(response: Response): string {
  const location = new URL(response.headers.get("Location") ?? "");
  return location.searchParams.get("code") ?? "";
}

const exchange = (code: string, fields: Record<string, string> = {}, now = NOW + 5) =>
  post(
    "/token",
    {
      client_id: "fixture-client",
      client_secret: SECRET,
      redirect_uri: REDIRECT,
      grant_type: "authorization_code",
      code,
      code_verifier: VERIFIER,
      ...fields,
    },
    now
  );

async function idTokenClaims(response: Response): Promise<Record<string, unknown>> {
  const { id_token: token } = (await response.json()) as { id_token: string };
  const [header = "", payload = "", signature = ""] = token.split(".");
  const jwks = await handleFixtureOidc(new Request(`${ORIGIN}/jwks`), env, NOW);
  const { keys } = (await jwks.json()) as { keys: (JsonWebKey & { kid: string })[] };
  const { kid } = JSON.parse(Buffer.from(header, "base64url").toString()) as { kid: string };
  const jwk = keys.find(key => key.kid === kid);
  if (!jwk) throw new Error("The token key is not published");
  const key = createPublicKey({ key: { ...jwk }, format: "jwk" });
  const input = Buffer.from(`${header}.${payload}`);
  expect(verify("sha256", input, key, Buffer.from(signature, "base64url"))).toBe(true);
  return JSON.parse(Buffer.from(payload, "base64url").toString()) as Record<string, unknown>;
}

describe("fixture OIDC provider", () => {
  it("signs a fixture account in with the claims that the cloud requires", async () => {
    const redirect = await signIn();
    expect(redirect.status).toBe(303);
    const location = new URL(redirect.headers.get("Location") ?? "");
    expect(`${location.origin}${location.pathname}`).toBe(REDIRECT);
    expect(location.searchParams.get("state")).toBe("state-1");

    const response = await exchange(codeOf(redirect));
    expect(response.status).toBe(200);
    expect(await idTokenClaims(response)).toMatchObject({
      iss: "https://accounts.google.com",
      aud: "fixture-client",
      email: "phone@e2e.example",
      email_verified: true,
      nonce: "nonce-1",
      auth_time: NOW,
      iat: NOW + 5,
      exp: NOW + 305,
    });
  });

  it("keeps one subject for each email", async () => {
    const subject = async (email: string) =>
      (await idTokenClaims(await exchange(codeOf(await signIn({ email }))))).sub;
    expect(await subject("Phone@e2e.example")).toBe(await subject("phone@e2e.example"));
    expect(await subject("other@e2e.example")).not.toBe(await subject("phone@e2e.example"));
  });

  it("publishes only the public half of the key", async () => {
    const response = await handleFixtureOidc(new Request(`${ORIGIN}/jwks`), env, NOW);
    const { keys } = (await response.json()) as { keys: object[] };
    expect(keys.map(key => Object.keys(key).toSorted())).toEqual([
      ["alg", "e", "kid", "kty", "n", "use"],
    ]);
  });

  it.each([
    ["a wrong access code", { access_code: "wrong" }],
    ["an email of another domain", { email: "person@company.example" }],
  ])("gives no code for %s", async (_name, fields) => {
    const response = await signIn(fields);
    expect(response.status).toBe(401);
    expect(response.headers.get("Location")).toBeNull();
  });

  it("never redirects to an address that is not configured", async () => {
    const response = await signIn({ redirect_uri: "https://attacker.example/callback" });
    expect(response.status).toBe(400);
    expect(response.headers.get("Location")).toBeNull();
  });

  it("escapes the request values in the page", async () => {
    const query = new URLSearchParams({ ...authorizeParams, state: `"><script>x</script>` });
    const response = await handleFixtureOidc(new Request(`${ORIGIN}/authorize?${query}`), env, NOW);
    expect(response.status).toBe(200);
    expect(await response.text()).not.toContain("<script>");
  });

  it.each([
    ["a wrong verifier", { code_verifier: "x".repeat(64) }, NOW + 5, 400],
    ["an expired code", {}, NOW + 61, 400],
    ["a wrong client secret", { client_secret: "wrong" }, NOW + 5, 401],
  ])("refuses the exchange with %s", async (_name, fields, now, status) => {
    const response = await exchange(codeOf(await signIn()), fields, now);
    expect(response.status).toBe(status);
  });

  it("refuses a changed code", async () => {
    const [payload = "", mac = ""] = codeOf(await signIn()).split(".");
    const record = JSON.parse(Buffer.from(payload, "base64url").toString()) as object;
    const changed = Buffer.from(JSON.stringify({ ...record, email: "x@e2e.example" }));
    const response = await exchange(`${changed.toString("base64url")}.${mac}`);
    expect(response.status).toBe(400);
  });

  it.each([
    ["the production cloud", { FIXTURE_OIDC_REDIRECT_URI: "https://cloud.compozy.com/v1/x" }],
    ["a short access code", { FIXTURE_OIDC_ACCESS_CODE: "short" }],
    ["no signing key", { FIXTURE_OIDC_SIGNING_JWK: undefined }],
  ])("serves nothing when it is configured with %s", async (_name, change) => {
    const request = new Request(`${ORIGIN}/jwks`);
    const response = await handleFixtureOidc(request, { ...env, ...change }, NOW);
    expect(response.status).toBe(503);
  });
});
