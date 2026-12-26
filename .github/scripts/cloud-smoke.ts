import { RolloutHealth } from "../../infra/cloud-edge/src/rollout-health";

const origin = process.env.CLOUD_ORIGIN;
const revision = process.env.CLOUD_REVISION;
const generation = process.env.CLOUD_GENERATION;
if (!generation) throw new Error("CLOUD_GENERATION is required");
const rollout = `${revision}.${process.env.GITHUB_RUN_ID}.${process.env.GITHUB_RUN_ATTEMPT}`;
if (!origin || !revision) throw new Error("CLOUD_ORIGIN and CLOUD_REVISION are required");

async function fetchCloud(path: string, init: RequestInit, timeoutMs = 10_000) {
  const headers = new Headers(init.headers);
  const token = process.env.EDGE_MAINTENANCE_TOKEN;
  if (token) headers.set("X-Compozy-Maintenance-Token", token);
  return fetch(new URL(path, origin), {
    ...init,
    headers,
    redirect: "error",
    signal: AbortSignal.timeout(timeoutMs),
  });
}

async function request(path: string, init: RequestInit = {}) {
  const response = await fetchCloud(path, init);
  if (!response.ok) throw new Error(`Cloud smoke check returned HTTP ${response.status}`);
  return response;
}

async function waitForRevision() {
  const deadline = Date.now() + 15 * 60_000;
  const replicas = new RolloutHealth(rollout, generation);
  while (Date.now() < deadline) {
    const remaining = deadline - Date.now();
    const health = await fetchCloud("/healthz", {}, Math.min(10_000, remaining)).catch(
      () => undefined
    );
    if (await replicas.observe(health)) return;
    await Bun.sleep(Math.max(0, Math.min(3_000, deadline - Date.now())));
  }
  throw new Error(replicas.failure());
}

await waitForRevision();

const jwks: { keys?: { kid?: string; kty?: string; crv?: string; x?: string }[] } = await (
  await request("/.well-known/jwks.json")
).json();
if (!jwks.keys?.some(key => key.kty === "OKP" && key.crv === "Ed25519" && key.kid && key.x)) {
  throw new Error("Cloud JWKS has no usable Ed25519 verification key");
}

const flow: { device_code?: string; user_code?: string; verification_uri?: string } = await (
  await request("/v1/device-flow", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      provider: "github",
      client_name: "Cloud deployment smoke",
      client_platform: "linux",
      installation_id: crypto.randomUUID(),
    }),
  })
).json();
if (!flow.device_code) throw new Error("Cloud device flow did not issue a code");
await request(`/v1/device-flow/${encodeURIComponent(flow.device_code)}`, { method: "DELETE" });
if (
  !flow.user_code ||
  new URL(flow.verification_uri ?? "/", origin).href !== new URL("/activate", origin).href
) {
  throw new Error("Cloud device flow returned invalid activation details");
}
console.log("Cloud readiness, JWKS and device-flow start and cancellation passed.");
