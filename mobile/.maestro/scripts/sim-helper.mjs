// Host helper for the iOS simulator. Maestro cannot answer a Face ID prompt, so the flows call
// this server and it posts the simulator's biometric notifications. The purchase flow also uses it to
// turn the hosted route of a local computer on or off. The password flow uses it to confirm the phone
// on that computer. COMPOZY_BIN and COMPOZY_HOME select the computer. That computer must never be the
// one that you work on. The push flow sends the app a notification with encrypted text, as a computer
// does.
//
//   node .maestro/scripts/sim-helper.mjs start   starts the server in the background and waits for it
//   node .maestro/scripts/sim-helper.mjs         runs the server in the foreground
//
// It listens on the loopback interface only and stops by itself after one hour.
import { execFile, spawn } from "node:child_process";
import {
  createCipheriv,
  createHash,
  createPublicKey,
  diffieHellman,
  generateKeyPairSync,
  randomBytes,
  randomUUID,
} from "node:crypto";
import { createServer } from "node:http";
import { json } from "node:stream/consumers";
import { setTimeout as sleep } from "node:timers/promises";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

const PORT = 47850;
const ORIGIN = `http://127.0.0.1:${PORT}`;
const LIFETIME_MS = 60 * 60 * 1000;
// A match that arrives before the Face ID prompt has no effect, so the helper repeats it.
const MATCH_ATTEMPTS = 5;
const MATCH_INTERVAL_MS = 1000;

const run = promisify(execFile);
const notify = (...args) => run("xcrun", ["simctl", "spawn", "booted", "notifyutil", ...args]);

/** Requires an explicit COMPOZY_HOME, so a run cannot change the computer of the developer. */
async function compozy(...args) {
  if (!process.env.COMPOZY_HOME) throw new Error("Set COMPOZY_HOME to the home of a test computer");
  return run(process.env.COMPOZY_BIN || "compozy", args);
}

/** Confirms the phone only when the computer shows the same code as the phone. */
async function confirmPhone(request) {
  const code = (await json(request)).code.replaceAll(" ", "");
  const { stdout } = await compozy("credential", "approver", "list", "-o", "json");
  const waiting = JSON.parse(stdout).approvers.find(
    approver => approver.state === "pending" && approver.code === code
  );
  if (!waiting) throw new Error("No approval device of the computer waits with this code");
  await compozy("credential", "approver", "confirm", waiting.key_id, "--code", code);
}

const encode = data => Buffer.from(data).toString("base64url");
const uint32 = value => {
  const bytes = Buffer.alloc(4);
  bytes.writeUInt32BE(value);
  return bytes;
};

/** Encrypts the text for one phone, as internal/mobilepush/seal.go does (ECDH-ES, A256GCM). */
function seal(jwk, payload) {
  const ephemeral = generateKeyPairSync("ec", { namedCurve: "P-256" });
  const { kty, crv, x, y } = ephemeral.publicKey.export({ format: "jwk" });
  const header = encode(
    JSON.stringify({ alg: "ECDH-ES", enc: "A256GCM", epk: { kty, crv, x, y } })
  );
  const secret = diffieHellman({
    privateKey: ephemeral.privateKey,
    publicKey: createPublicKey({ key: jwk, format: "jwk" }),
  });
  // Concat KDF (RFC 7518 section 4.6.2) with empty party data.
  const algorithm = Buffer.from("A256GCM");
  const key = createHash("sha256")
    .update(uint32(1))
    .update(secret)
    .update(uint32(algorithm.length))
    .update(algorithm)
    .update(Buffer.concat([uint32(0), uint32(0), uint32(256)]))
    .digest();
  const iv = randomBytes(12);
  const cipher = createCipheriv("aes-256-gcm", key, iv).setAAD(Buffer.from(header));
  const text = Buffer.concat([cipher.update(JSON.stringify(payload)), cipher.final()]);
  return [header, "", encode(iv), encode(text), encode(cipher.getAuthTag())].join(".");
}

/** The push key of the app and one waiting request. The link `e2e/push-target` makes the app send them. */
let pushTarget = null;

async function waitForPushTarget() {
  for (let attempt = 0; attempt < 45 && !pushTarget; attempt += 1) await sleep(1000);
  if (!pushTarget) throw new Error("The app sent no push target. Is a permission request waiting?");
}

/** Posts the push that the cloud sends for the waiting request (internal/cloud/push/message.go). */
async function sendPush() {
  await waitForPushTarget();
  const { key, target } = pushTarget;
  const group = `${target.computer_id}:${target.session_id}`;
  const payload = {
    aps: {
      alert: { "title-loc-key": "mobile_notifications_alert_needs_you_anonymous" },
      "mutable-content": 1,
      "thread-id": group,
      sound: "default",
    },
    compozy: {
      ...target,
      event_id: randomUUID(),
      kind: "needs_you",
      group_key: group,
      seq: "1",
      jwe: seal(key, {
        v: 1,
        title: "E2E decrypted title",
        body: "E2E decrypted text",
        ts: Math.floor(Date.now() / 1000),
      }),
    },
  };
  const directory = await mkdtemp(join(tmpdir(), "compozy-push-"));
  try {
    const file = join(directory, "push.json");
    await writeFile(file, JSON.stringify(payload));
    const app = process.env.MAESTRO_APP_ID || "com.compozy.app.preview";
    await run("xcrun", ["simctl", "push", "booted", app, file]);
  } finally {
    await rm(directory, { recursive: true, force: true });
  }
}

const actions = {
  "/push/target": async request => {
    pushTarget = await json(request);
  },
  "/push/ready": waitForPushTarget,
  "/push/reset": async () => {
    pushTarget = null;
  },
  "/push/send": sendPush,
  "/hosted-route/enable": () => compozy("remote", "cloud-route", "enable"),
  "/hosted-route/disable": () => compozy("remote", "cloud-route", "disable"),
  "/passwords/confirm-phone": confirmPhone,
  "/biometrics/enroll": async () => {
    await notify("-s", "com.apple.BiometricKit.enrollmentChanged", "1");
    await notify("-p", "com.apple.BiometricKit.enrollmentChanged");
  },
  "/biometrics/match": async () => {
    for (let attempt = 0; attempt < MATCH_ATTEMPTS; attempt += 1) {
      await notify("-p", "com.apple.BiometricKit_Sim.pearl.match");
      await sleep(MATCH_INTERVAL_MS);
    }
  },
};

async function answer(request, response) {
  if (request.url === "/healthz") {
    response.end("ok");
    return;
  }
  const action = request.method === "POST" ? actions[request.url ?? ""] : undefined;
  if (!action) {
    response.writeHead(404).end();
    return;
  }
  try {
    await action(request);
    response.writeHead(204).end();
  } catch (error) {
    response.writeHead(500).end(String(error));
  }
}

function serve() {
  const server = createServer((request, response) => void answer(request, response));
  server.listen(PORT, "127.0.0.1");
  setTimeout(() => process.exit(0), LIFETIME_MS);
}

async function isHealthy() {
  try {
    return (await fetch(`${ORIGIN}/healthz`)).ok;
  } catch {
    return false;
  }
}

/** The child gets its own session, so the end of the CI step does not stop it. */
async function start() {
  if (await isHealthy()) return;
  spawn(process.execPath, [fileURLToPath(import.meta.url)], {
    detached: true,
    stdio: "ignore",
  }).unref();
  for (let attempt = 0; attempt < 50; attempt += 1) {
    if (await isHealthy()) return;
    await sleep(100);
  }
  throw new Error(`The simulator helper did not start on ${ORIGIN}`);
}

if (process.argv[2] === "start") {
  await start();
} else {
  serve();
}
