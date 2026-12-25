// SPDX-License-Identifier: FSL-1.1-MIT

// Fixture OpenID Connect provider for the staging cloud. Mobile E2E runs sign in through it in
// place of Google (COMPOZY_CLOUD_GOOGLE_{AUTHORIZE,TOKEN,JWKS}_URL). It has no storage: the
// authorization code is a signed record that lives for one minute and needs the client secret and
// the PKCE verifier. Production never uses it, and the cloud refuses the override there.

export interface FixtureOidcEnv {
  FIXTURE_OIDC_CLIENT_ID?: string;
  FIXTURE_OIDC_REDIRECT_URI?: string;
  FIXTURE_OIDC_EMAIL_DOMAIN?: string;
  FIXTURE_OIDC_CLIENT_SECRET?: string;
  /** Every person who has this code can sign in to staging as a fixture account. */
  FIXTURE_OIDC_ACCESS_CODE?: string;
  /** Private RSA JWK with `kid`. */
  FIXTURE_OIDC_SIGNING_JWK?: string;
}

interface Config {
  clientId: string;
  clientSecret: string;
  redirectUri: string;
  emailDomain: string;
  accessCode: string;
  jwk: JsonWebKey & { kid: string; n: string; e: string };
}

interface AuthorizeRequest {
  state: string;
  nonce: string;
  challenge: string;
}

interface CodeRecord {
  email: string;
  nonce: string;
  challenge: string;
  authTime: number;
}

// The cloud accepts only the Google issuer, also when the endpoints point here.
const ISSUER = "https://accounts.google.com";
const PRODUCTION_HOST = "cloud.compozy.com";
const CODE_TTL_SECONDS = 60;
const TOKEN_TTL_SECONDS = 300;
const MIN_SECRET_LENGTH = 32;
const MAX_FORM_BYTES = 8 << 10;
const RSA = { name: "RSASSA-PKCS1-v1_5", hash: "SHA-256" };
const AUTHORIZE_FIELDS = [
  "client_id",
  "redirect_uri",
  "response_type",
  "scope",
  "state",
  "nonce",
  "code_challenge",
  "code_challenge_method",
] as const;

const encoder = new TextEncoder();

function base64url(data: ArrayBuffer | string): string {
  const bytes = typeof data === "string" ? encoder.encode(data) : new Uint8Array(data);
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary).replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/, "");
}

function decodeBase64url(value: string): string {
  const binary = atob(value.replaceAll("-", "+").replaceAll("_", "/"));
  return new TextDecoder().decode(Uint8Array.from(binary, char => char.charCodeAt(0)));
}

async function sha256(value: string): Promise<string> {
  return base64url(await crypto.subtle.digest("SHA-256", encoder.encode(value)));
}

/** Compares digests, so the time does not depend on the position of the first difference. */
async function sameSecret(left: string, right: string): Promise<boolean> {
  const [a, b] = await Promise.all([sha256(left), sha256(right)]);
  let difference = 0;
  for (let index = 0; index < a.length; index += 1) {
    difference |= a.charCodeAt(index) ^ b.charCodeAt(index);
  }
  return difference === 0;
}

/** Returns null when a value is missing or weak. The Worker then serves nothing. */
export function readConfig(env: FixtureOidcEnv): Config | null {
  const clientId = env.FIXTURE_OIDC_CLIENT_ID ?? "";
  const clientSecret = env.FIXTURE_OIDC_CLIENT_SECRET ?? "";
  const accessCode = env.FIXTURE_OIDC_ACCESS_CODE ?? "";
  const emailDomain = (env.FIXTURE_OIDC_EMAIL_DOMAIN ?? "").toLowerCase();
  const redirect = URL.parse(env.FIXTURE_OIDC_REDIRECT_URI ?? "");
  if (!clientId || !/^[a-z0-9-]+(\.[a-z0-9-]+)+$/.test(emailDomain)) return null;
  if (clientSecret.length < MIN_SECRET_LENGTH || accessCode.length < MIN_SECRET_LENGTH) return null;
  if (redirect?.protocol !== "https:" || redirect.hostname === PRODUCTION_HOST) return null;
  let jwk: Partial<Config["jwk"]>;
  try {
    jwk = JSON.parse(env.FIXTURE_OIDC_SIGNING_JWK ?? "") as Partial<Config["jwk"]>;
  } catch {
    return null;
  }
  const { kid, n, e, kty, d } = jwk ?? {};
  if (kty !== "RSA" || !kid || !n || !e || !d) return null;
  return {
    clientId,
    clientSecret,
    redirectUri: redirect.href,
    emailDomain,
    accessCode,
    jwk: { ...jwk, kty, kid, n, e },
  };
}

/** Returns null unless each field appears exactly once with a value that the cloud sends. */
function readAuthorize(params: URLSearchParams, config: Config): AuthorizeRequest | null {
  if (AUTHORIZE_FIELDS.some(name => params.getAll(name).length !== 1)) return null;
  const field = (name: (typeof AUTHORIZE_FIELDS)[number]) => params.get(name) ?? "";
  const valid =
    field("client_id") === config.clientId &&
    field("redirect_uri") === config.redirectUri &&
    field("response_type") === "code" &&
    field("scope").split(" ").includes("openid") &&
    field("state") !== "" &&
    field("nonce") !== "" &&
    /^[A-Za-z0-9_-]{43}$/.test(field("code_challenge")) &&
    field("code_challenge_method") === "S256";
  if (!valid) return null;
  return { state: field("state"), nonce: field("nonce"), challenge: field("code_challenge") };
}

function readEmail(value: string, domain: string): string | null {
  const email = value.trim().toLowerCase();
  const [local, host, ...rest] = email.split("@");
  if (!local || host !== domain || rest.length > 0) return null;
  return /^[a-z0-9][a-z0-9._+-]{0,63}$/.test(local) ? email : null;
}

async function codeMac(payload: string, config: Config): Promise<string> {
  const algorithm = { name: "HMAC", hash: "SHA-256" };
  const secret = encoder.encode(`fixture-oidc-code\n${config.clientSecret}`);
  const key = await crypto.subtle.importKey("raw", secret, algorithm, false, ["sign"]);
  return base64url(await crypto.subtle.sign("HMAC", key, encoder.encode(payload)));
}

async function issueCode(record: CodeRecord, config: Config): Promise<string> {
  const payload = base64url(JSON.stringify(record));
  return `${payload}.${await codeMac(payload, config)}`;
}

async function readCode(code: string, config: Config, now: number): Promise<CodeRecord | null> {
  const [payload, mac, ...rest] = code.split(".");
  if (!payload || !mac || rest.length > 0) return null;
  if (!(await sameSecret(mac, await codeMac(payload, config)))) return null;
  const record = JSON.parse(decodeBase64url(payload)) as CodeRecord;
  return now - record.authTime <= CODE_TTL_SECONDS ? record : null;
}

async function issueIdToken(record: CodeRecord, config: Config, now: number): Promise<string> {
  const header = { alg: "RS256", kid: config.jwk.kid, typ: "JWT" };
  const claims = {
    iss: ISSUER,
    aud: config.clientId,
    azp: config.clientId,
    sub: `fixture-${await sha256(record.email)}`,
    email: record.email,
    email_verified: true,
    name: record.email.split("@")[0],
    nonce: record.nonce,
    auth_time: record.authTime,
    iat: now,
    exp: now + TOKEN_TTL_SECONDS,
  };
  const input = `${base64url(JSON.stringify(header))}.${base64url(JSON.stringify(claims))}`;
  const key = await crypto.subtle.importKey("jwk", config.jwk, RSA, false, ["sign"]);
  const signature = await crypto.subtle.sign(RSA.name, key, encoder.encode(input));
  return `${input}.${base64url(signature)}`;
}

const NO_STORE = { "Cache-Control": "no-store" };

function escapeHtml(value: string): string {
  return value.replace(/[&<>"']/g, char => `&#${char.charCodeAt(0)};`);
}

function signInPage(params: URLSearchParams, status: 200 | 401): Response {
  const hidden = AUTHORIZE_FIELDS.map(
    name => `<input type="hidden" name="${name}" value="${escapeHtml(params.get(name) ?? "")}">`
  ).join("");
  const notice =
    status === 401 ? `<p role="alert">The email or access code is not correct.</p>` : "";
  // The access code is a text field, because iOS covers password fields with its own suggestions.
  const html = `<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>Fixture sign-in</title>
<style>body{font:17px system-ui;margin:24px;max-width:26rem}label,button{display:block;margin-top:20px}
input:not([type=hidden]){display:block;width:100%;box-sizing:border-box;font:inherit;padding:12px;margin-top:6px}
#code{-webkit-text-security:disc}button{font:inherit;padding:12px 20px}</style></head><body>
<h1>Fixture sign-in</h1><p>Test accounts of the staging cloud only.</p>${notice}
<form method="post" action="/authorize">${hidden}
<label for="email">Fixture email</label>
<input id="email" name="email" type="email" autocomplete="off" autocapitalize="none" spellcheck="false" required>
<label for="code">Access code</label>
<input id="code" name="access_code" type="text" autocomplete="off" autocapitalize="none" autocorrect="off" spellcheck="false" required>
<button type="submit">Use this account</button></form></body></html>`;
  return new Response(html, {
    status,
    headers: {
      ...NO_STORE,
      "Content-Type": "text/html; charset=utf-8",
      // No form-action: browsers apply it to the redirects after the form too, and those leave
      // this origin for the cloud and then for the app link.
      "Content-Security-Policy":
        "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'",
      "Referrer-Policy": "no-referrer",
      "X-Content-Type-Options": "nosniff",
      "X-Robots-Tag": "noindex",
    },
  });
}

function failure(status: number, error: string): Response {
  return Response.json({ error }, { status, headers: NO_STORE });
}

async function readForm(request: Request): Promise<URLSearchParams | null> {
  const type = request.headers.get("Content-Type")?.split(";")[0]?.trim().toLowerCase();
  if (type !== "application/x-www-form-urlencoded") return null;
  const body = await request.text();
  return body.length <= MAX_FORM_BYTES ? new URLSearchParams(body) : null;
}

async function submitSignIn(request: Request, config: Config, now: number): Promise<Response> {
  const form = await readForm(request);
  const authorize = form && readAuthorize(form, config);
  if (!form || !authorize) return failure(400, "invalid_request");
  const email = readEmail(form.get("email") ?? "", config.emailDomain);
  const allowed = await sameSecret((form.get("access_code") ?? "").trim(), config.accessCode);
  if (!email || !allowed) return signInPage(form, 401);

  const { nonce, challenge, state } = authorize;
  const location = new URL(config.redirectUri);
  location.searchParams.set(
    "code",
    await issueCode({ email, nonce, challenge, authTime: now }, config)
  );
  location.searchParams.set("state", state);
  return new Response(null, {
    status: 303,
    headers: { ...NO_STORE, Location: location.href, "Referrer-Policy": "no-referrer" },
  });
}

async function exchangeCode(request: Request, config: Config, now: number): Promise<Response> {
  const form = await readForm(request);
  if (!form) return failure(400, "invalid_request");
  const secretMatches = await sameSecret(form.get("client_secret") ?? "", config.clientSecret);
  if (form.get("client_id") !== config.clientId || !secretMatches) {
    return failure(401, "invalid_client");
  }
  if (form.get("grant_type") !== "authorization_code") {
    return failure(400, "unsupported_grant_type");
  }
  const record = await readCode(form.get("code") ?? "", config, now);
  const challenge = await sha256(form.get("code_verifier") ?? "");
  if (
    !record ||
    form.get("redirect_uri") !== config.redirectUri ||
    record.challenge !== challenge
  ) {
    return failure(400, "invalid_grant");
  }
  return Response.json(
    {
      // The cloud reads only the ID token. This provider has no API that accepts the access token.
      access_token: crypto.randomUUID(),
      token_type: "Bearer",
      expires_in: TOKEN_TTL_SECONDS,
      scope: "openid email profile",
      id_token: await issueIdToken(record, config, now),
    },
    { headers: NO_STORE }
  );
}

function publicKeys(config: Config): Response {
  const { kid, n, e } = config.jwk;
  return Response.json(
    { keys: [{ kty: "RSA", alg: "RS256", use: "sig", kid, n, e }] },
    { headers: { "Cache-Control": "public, max-age=300" } }
  );
}

export async function handleFixtureOidc(
  request: Request,
  env: FixtureOidcEnv,
  now: number = Math.floor(Date.now() / 1000)
): Promise<Response> {
  const config = readConfig(env);
  if (!config) return failure(503, "fixture_not_configured");
  const url = new URL(request.url);
  switch (`${request.method} ${url.pathname}`) {
    case "GET /healthz":
      return new Response("ok", { headers: NO_STORE });
    case "GET /jwks":
      return publicKeys(config);
    case "GET /authorize":
      return readAuthorize(url.searchParams, config)
        ? signInPage(url.searchParams, 200)
        : failure(400, "invalid_request");
    case "POST /authorize":
      return submitSignIn(request, config, now);
    case "POST /token":
      return exchangeCode(request, config, now);
    default:
      return failure(404, "not_found");
  }
}

export default {
  fetch: (request, env) => handleFixtureOidc(request, env),
} satisfies ExportedHandler<FixtureOidcEnv>;
