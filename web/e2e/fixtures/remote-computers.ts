import { execFile, spawn } from "node:child_process";
import { once } from "node:events";
import { readFile, writeFile } from "node:fs/promises";
import http from "node:http";
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

import { expect, test as base, type Page } from "@playwright/test";

import { ArtifactCollector } from "./artifacts";
import { BrowserArtifactSession } from "./browser-artifact-session";

const execFileAsync = promisify(execFile);
const repo = fileURLToPath(new URL("../../../", import.meta.url));

type Scenario =
  | "gateway-upgrade"
  | "ssh-add"
  | "account-add"
  | "revoke-device"
  | "remote-session"
  | "browser-purchase"
  | "hosted-purchase"
  | "hosted-browser"
  | "free-upgrade"
  | "sign-in-first-run"
  | "sign-in-sign-out"
  | "remote-link-signed-out"
  | "account-delete-pro"
  | "session-move"
  | "agent-reach";

const CONTROLLER_ONLY_SCENARIOS: ReadonlySet<Scenario> = new Set([
  "browser-purchase",
  "sign-in-first-run",
  "sign-in-sign-out",
  "remote-link-signed-out",
  "account-delete-pro",
  "gateway-upgrade",
]);

interface Daemon {
  web_url: string;
  socket: string;
  home: string;
  operator_home: string;
  device_id: string;
}

interface Computer {
  id?: string;
  name: string;
  socket: string;
  container?: string;
}

export interface RemoteComputersLab {
  scenario: Scenario;
  cloud_url: string;
  controller: Daemon;
  cli_controller?: Daemon;
  computers: Computer[];
  email: string;
  session_id?: string;
  session_title?: string;
  workspace_id?: string;
  /** The session of the first linked computer, when the scenario also has a local session. */
  remote_session_id?: string;
  remote_session_title?: string;
  remote_workspace_id?: string;
  hostname?: string;
  project_file?: string;
  project_file_content?: string;
  edge_port?: number;
  hosted_url?: string;
  stripe_url?: string;
  source_computer?: string;
  source_worktree?: string;
  target_project?: string;
  /** Session move fixture barriers: a gated step continues once the test creates its file. */
  barrier_dir?: string;
}

export const test = base.extend<{ scenario: Scenario; lab: RemoteComputersLab }>({
  scenario: ["ssh-add", { option: true }],
  lab: [
    async ({ scenario }, use, testInfo) => {
      const binary = process.env.COMPOZY_E2E_REMOTETEST_BIN;
      if (!binary) {
        throw new Error("Run the Remote Computers scenarios through make test-e2e-web.");
      }
      const child = spawn(binary, ["-scenario", scenario, "-repo", repo], { cwd: repo });
      child.stdin.end();
      const closed = once(child, "close");
      const lines = createInterface({ input: child.stdout });
      let diagnostics = "";
      child.stderr.setEncoding("utf8").on("data", (chunk: string) => {
        diagnostics = (diagnostics + chunk).slice(-64_000);
      });
      let lab: RemoteComputersLab | undefined;
      let exitCode: number | null = null;
      try {
        const line = await Promise.race([
          once(lines, "line").then(([line]) => String(line)),
          closed.then(([code, signal]) => {
            throw new Error(
              `remotetest exited before readiness (${code ?? signal})\n${diagnostics}`
            );
          }),
        ]);
        lab = JSON.parse(line) as RemoteComputersLab;
        if (
          lab.scenario !== scenario ||
          !lab.controller.web_url ||
          (!CONTROLLER_ONLY_SCENARIOS.has(scenario) && !lab.computers.length)
        ) {
          throw new Error(`Invalid manifest for remotetest scenario ${scenario}`);
        }
        await use(lab);
      } finally {
        lines.close();
        const failed = testInfo.status !== testInfo.expectedStatus || !lab;
        const daemons = failed && lab ? [lab.controller, lab.cli_controller] : [];
        const logs = await Promise.all(
          daemons.map(
            daemon => daemon && readFile(`${daemon.home}/daemon.log`).catch(() => undefined)
          )
        );
        if (child.exitCode === null && child.signalCode === null) child.kill("SIGTERM");
        [exitCode] = await closed;
        for (const [index, log] of logs.entries()) {
          if (log) {
            const path = testInfo.outputPath(`remotetest-daemon-${index}.log`);
            await writeFile(path, log);
            await testInfo.attach(`remotetest-daemon-${index}`, {
              path,
              contentType: "text/plain",
            });
          }
        }
        if (diagnostics && (failed || exitCode !== 0)) {
          await testInfo.attach("remotetest", { body: diagnostics, contentType: "text/plain" });
        }
      }
      if (exitCode !== 0) {
        throw new Error(`remotetest teardown failed (${exitCode})\n${diagnostics}`);
      }
    },
    { timeout: 540_000 },
  ],
  baseURL: async ({ lab }, use) => {
    await use(lab.controller.web_url);
  },
  page: async ({ page, context }, use, testInfo) => {
    const collector = await ArtifactCollector.create(testInfo.outputPath("compozy-artifacts"));
    const artifacts = await BrowserArtifactSession.start({ collector, context });
    try {
      await use(page);
    } finally {
      if (testInfo.status !== testInfo.expectedStatus) {
        await artifacts.persist(page);
      } else {
        await context.tracing.stop();
      }
    }
  },
});

export { expect };

interface ComputerStatus {
  status?: string;
  code?: string;
  diagnosis?: { code: string };
}

export async function cliComputerStatus(
  lab: RemoteComputersLab,
  name: string
): Promise<ComputerStatus> {
  const binary = process.env.COMPOZY_TEST_DAEMON_BIN;
  const device = lab.cli_controller;
  if (!binary || !device) throw new Error("The scenario requires the second CLI controller.");
  const failureOutput = (error: unknown): string => {
    if (!(error instanceof Error)) throw error;
    const command = error as Error & { stdout?: string; stderr?: string };
    const output = command.stdout?.trim() || command.stderr?.trim();
    if (!output) throw error;
    return output;
  };
  const output = await execFileAsync(binary, ["computer", "status", name, "--json"], {
    cwd: device.operator_home,
    env: {
      ...process.env,
      HOME: device.operator_home,
      COMPOZY_HOME: device.home,
      COMPOZY_CLOUD_URL: lab.cloud_url,
      COMPOZY_SESSION_ID: "",
      COMPOZY_AGENT: "",
      COMPOZY_PROFILE: "",
      COMPOZY_WORKSPACE: "",
    },
    timeout: 1_000,
  }).then(result => result.stdout, failureOutput);
  return JSON.parse(output) as ComputerStatus;
}

export async function cliOnboardingComplete(lab: RemoteComputersLab): Promise<void> {
  const binary = process.env.COMPOZY_TEST_DAEMON_BIN;
  if (!binary) throw new Error("COMPOZY_TEST_DAEMON_BIN is required for CLI onboarding complete.");
  const device = lab.controller;
  await execFileAsync(binary, ["onboarding", "complete", "--json"], {
    cwd: device.operator_home,
    env: {
      ...process.env,
      HOME: device.operator_home,
      COMPOZY_HOME: device.home,
      COMPOZY_CLOUD_URL: lab.cloud_url,
      COMPOZY_SESSION_ID: "",
      COMPOZY_AGENT: "",
      COMPOZY_PROFILE: "",
      COMPOZY_WORKSPACE: "",
    },
    timeout: 15_000,
  });
}

/**
 * Sends a prompt through the CLI. The command returns only when the turn it starts ends, so a
 * caller that must act during the turn starts it without awaiting and joins it later. `queue`
 * queues the prompt behind a running turn. `timeout` bounds the whole turn.
 */
export async function cliSessionPrompt(
  lab: RemoteComputersLab,
  sessionId: string,
  message: string,
  options: { queue?: boolean; timeout?: number } = {}
): Promise<void> {
  const binary = process.env.COMPOZY_TEST_DAEMON_BIN;
  if (!binary) throw new Error("COMPOZY_TEST_DAEMON_BIN is required for CLI session prompts.");
  const device = lab.controller;
  const args = ["session", "prompt", sessionId, message, ...(options.queue ? ["--queue"] : [])];
  await execFileAsync(binary, args, {
    cwd: device.operator_home,
    env: {
      ...process.env,
      HOME: device.operator_home,
      COMPOZY_HOME: device.home,
      COMPOZY_CLOUD_URL: lab.cloud_url,
      COMPOZY_SESSION_ID: "",
      COMPOZY_AGENT: "",
      COMPOZY_PROFILE: "",
      COMPOZY_WORKSPACE: "",
    },
    timeout: options.timeout ?? 15_000,
  });
}

export async function hostUdsJson<T>(
  socketPath: string,
  method: "GET" | "PATCH" | "POST",
  reqPath: string,
  body?: unknown
): Promise<{ status: number; data: T }> {
  const payload = body === undefined ? undefined : JSON.stringify(body);
  return await new Promise((resolve, reject) => {
    const req = http.request(
      {
        socketPath,
        path: reqPath,
        method,
        headers: {
          Accept: "application/json",
          ...(payload
            ? {
                "Content-Type": "application/json",
                "Content-Length": Buffer.byteLength(payload),
              }
            : {}),
        },
      },
      res => {
        const chunks: Buffer[] = [];
        res.on("data", chunk => chunks.push(Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk)));
        res.on("end", () => {
          const text = Buffer.concat(chunks).toString("utf8");
          try {
            resolve({
              status: res.statusCode ?? 0,
              data: (text ? JSON.parse(text) : {}) as T,
            });
          } catch (err) {
            reject(new Error(`Invalid JSON from host UDS ${reqPath} (${res.statusCode}): ${err}`));
          }
        });
      }
    );
    req.on("error", reject);
    if (payload) req.write(payload);
    req.end();
  });
}

export async function setHostRemoteEnabled(socketPath: string, enabled: boolean): Promise<void> {
  const res = await hostUdsJson<{ enabled?: boolean }>(socketPath, "PATCH", "/api/remote", {
    enabled,
  });
  expect(res.status).toBeGreaterThanOrEqual(200);
  expect(res.status).toBeLessThan(300);
  expect(res.data.enabled).toBe(enabled);
}

export async function reconnectComputer(
  page: Page,
  hostSocket: string,
  computerId: string
): Promise<void> {
  await setHostRemoteEnabled(hostSocket, true);
  await waitForComputerStatus(page, computerId, "connected");
}

export async function waitForComputerStatus(
  page: Page,
  computerId: string,
  expected: "connected" | "offline"
): Promise<void> {
  await expect
    .poll(
      async () => {
        const res = await page.request.get("/api/computers");
        if (!res.ok()) return `http_${res.status()}`;
        const body = (await res.json()) as {
          computers?: Array<{
            id: string;
            status: string;
            enabled?: boolean;
            diagnosis?: { code?: string };
          }>;
        };
        const peer = body.computers?.find(item => item.id === computerId);
        if (!peer) return "missing";
        if (peer.status === expected) return expected;
        return `${peer.status}(enabled=${String(peer.enabled)},diag=${peer.diagnosis?.code ?? "none"})`;
      },
      // Re-enabling a host with ephemeral listener (`127.0.0.1:0`) publishes a new direct port;
      // the controller's `watchScope` refreshes cloud routes on `betterRouteInterval` (60s).
      { timeout: expected === "connected" ? 75_000 : 25_000, intervals: [250, 500, 1_000] }
    )
    .toBe(expected);
}
