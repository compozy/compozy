import { copyFile, mkdir, mkdtemp, readFile, rm, symlink, writeFile } from "node:fs/promises";
import { createWriteStream, existsSync, rmSync } from "node:fs";
import { spawn, type ChildProcessWithoutNullStreams } from "node:child_process";
import type { Server } from "node:http";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

import { ArtifactCollector } from "./artifacts";
import {
  linkManagedChromium,
  loginImportDaemonBinary,
  seedChromeLogins,
  type ChromeLogin,
} from "./login-import";
import { provisionChromium } from "./runtime-chromium";
import { seedRuntimeDatabase } from "./runtime-database";
import {
  closeExtensionRegistryServer,
  startExtensionRegistryServer,
} from "./extension-registry-server";
import { closeMarketplaceCatalogServer, startMarketplaceCatalogServer } from "./marketplace-server";
import {
  applyBrowserRuntimeSeed,
  seedBrowserRuntimeHome,
  type BrowserRuntimeSeed,
  type BrowserRuntimeSeedResult,
  type WorkspacePayload,
} from "./runtime-seed";
import {
  assertDaemonServedHTML,
  buildLaunchRuntimeEnv,
  buildResolveWorkspaceRequest,
  prependPath,
  requiresHTTPAPIReadinessProbe,
  hermeticTerminalShell,
  isLaunchRuntimeReady,
  renderRuntimeConfig,
  resolveRuntimeMode,
  runtimeURL,
  type RuntimeMode,
} from "./runtime-helpers";
import { stopBrowserDaemonProcess, stopSpawnedDaemonProcess } from "./runtime-process";

const DEFAULT_HOST = "127.0.0.1";
const DEFAULT_READY_TIMEOUT_MS = 30_000;
const DEFAULT_READY_POLL_MS = 200;
const DAEMON_BINARY_ENV_VAR = "COMPOZY_TEST_DAEMON_BIN";
const RUNTIME_CONTROL_ENV_VARS = [
  "COMPOZY_E2E_BASE_URL",
  "COMPOZY_TEST_ACPMOCK_DRIVER_BIN",
  DAEMON_BINARY_ENV_VAR,
  "COMPOZY_WEB_DIST_DIR",
] as const;
const RUNTIME_PATH_REMOVE_OPTIONS = {
  force: true,
  recursive: true,
  maxRetries: 5,
  retryDelay: 100,
} as const;

let daemonBinaryPromise: Promise<string> | undefined;
let daemonBinaryBuildDir: string | undefined;

export interface RuntimePaths {
  homeDir: string;
  operatorHomeDir: string;
  workspaceDir: string;
  configFile: string;
  daemonSocket: string;
  daemonLog: string;
  cliShim: string;
}

export interface BrowserRuntimeOptions {
  artifactRootDir: string;
  /** Gives the daemon the pinned Chromium, so its Browser tabs load real pages. */
  chromium?: boolean;
  env?: NodeJS.ProcessEnv;
  extensionsAllowUnverified?: boolean;
  host?: string;
  /** Gives the daemon a synthetic Chrome with these logins, and a synthetic Keychain. */
  chromeLogins?: readonly ChromeLogin[];
  /** Runs the daemon that has a synthetic 1Password connection: vault Agents, item Demo. */
  credentialSource?: boolean;
  modelsDevEnabled?: boolean;
  /** Pins `window_manager.new_window_policy` for specs whose invariants need one placement. */
  newWindowPolicy?: "beside_focus" | "tab";
  readyTimeoutMs?: number;
  seed?: BrowserRuntimeSeed;
  seedDefaultWorkspace?: boolean;
  toolsExternalDefault?: "disabled" | "ask" | "enabled";
  /** `[session.voice].endpoint` for composer dictation specs. */
  voiceEndpoint?: string;
}

export interface BrowserRuntime {
  readonly mode: RuntimeMode["kind"];
  readonly baseURL: string;
  readonly artifactCollector: ArtifactCollector;
  readonly paths?: RuntimePaths;
  readonly seeded: BrowserRuntimeSeedResult;

  url(pathname?: string): string;
  requestJSON<T>(pathname: string, init?: RequestInit): Promise<T>;
  requestOperatorJSON?<T>(pathname: string, init?: RequestInit): Promise<T>;
  resolveWorkspace(rootDir: string): Promise<WorkspacePayload>;
  replaceMarketplaceCatalog(seed: NonNullable<BrowserRuntimeSeed["marketplaceCatalog"]>): void;
  replaceExtensionRelease(tag: string, archive: Buffer): void;
  dispose(): Promise<void>;
}
export {
  browserAutomationOperatorFlowScenario,
  browserSettingsOperatorFlowScenario,
  cleanupBrowserSettingsFixtures,
  seedBrowserAutomationOperatorFlow,
  seedBrowserSettingsFixtures,
  waitForSeedSessionActive,
  type BrowserAutomationOperatorFlowResult,
  type BrowserAutomationOperatorFlowSeed,
  type BrowserSettingsFixturesResult,
  type BrowserSettingsFixturesSeed,
  type BrowserSettingsHookSeed,
  type BrowserSettingsMCPServerSeed,
  type BrowserSettingsProviderSeed,
  seedBrowserRuntimeHome,
  type BrowserRuntimeSeed,
  type BrowserRuntimeSeedResult,
  type WorkspacePayload,
} from "./runtime-seed";
interface RuntimeLaunchState {
  extensionRegistryServer?: Server;
  marketplaceCatalogServer?: Server;
  replaceMarketplaceCatalog?: BrowserRuntime["replaceMarketplaceCatalog"];
  replaceExtensionRelease?: BrowserRuntime["replaceExtensionRelease"];
  process: ChildProcessWithoutNullStreams;
  repoRoot: string;
}

export async function createBrowserRuntime(
  options: BrowserRuntimeOptions
): Promise<BrowserRuntime> {
  for (let attempt = 1; ; attempt++) {
    try {
      return await createBrowserRuntimeAttempt(options);
    } catch (error) {
      // Match the Go runtime harness: retry only a confirmed bind collision after
      // the failed attempt has cleaned up its process, servers, and home.
      if (
        attempt >= 3 ||
        !(error instanceof Error) ||
        !error.message.startsWith("daemon exited before readiness") ||
        !/start http server: .*listen tcp .*bind: address already in use/.test(error.message)
      ) {
        throw error;
      }
    }
  }
}

async function createBrowserRuntimeAttempt(
  options: BrowserRuntimeOptions
): Promise<BrowserRuntime> {
  const artifactCollector = await ArtifactCollector.create(options.artifactRootDir);
  const env = resolveBrowserRuntimeEnv(options.env);
  const mode = resolveRuntimeMode(env);

  if (mode.kind === "attach") {
    if ((options.seed?.mockAgents?.length ?? 0) > 0) {
      throw new Error(
        "attach mode does not support mock-agent runtime seeding; launch mode is required"
      );
    }
    await validateDaemonServedRuntime(mode.baseURL);
    const runtime = new ActiveBrowserRuntime({
      mode: "attach",
      baseURL: mode.baseURL,
      artifactCollector,
    });
    const seeded = await applyBrowserRuntimeSeed(runtime, options.seed);
    return runtime.withSeeded(seeded);
  }

  const repoRoot = await findRepoRoot();
  const binaryPath = await runtimeDaemonBinary(options, repoRoot);
  const paths = await createRuntimePaths();
  const boundHost = options.host ?? DEFAULT_HOST;
  let marketplaceCatalog: Awaited<ReturnType<typeof startMarketplaceCatalogServer>> = undefined;
  let extensionRegistry: Awaited<ReturnType<typeof startExtensionRegistryServer>> = undefined;
  let runtime: RuntimeLaunchState | undefined;

  try {
    await seedRuntimeDatabase(repoRoot, paths.homeDir);
    extensionRegistry = await startExtensionRegistryServer(options.seed?.extensionRegistry);
    marketplaceCatalog = await startMarketplaceCatalogServer(
      options.seed?.marketplaceCatalog === undefined
        ? undefined
        : resolveMarketplaceCatalogSeed(options.seed.marketplaceCatalog, extensionRegistry)
    );
    await seedBrowserRuntimeHome(
      {
        homeDir: paths.homeDir,
        repoRoot,
      },
      options.seed
    );
    const chromeEnv = options.chromeLogins
      ? await seedChromeLogins(binaryPath, paths.homeDir, options.chromeLogins)
      : {};
    let executablePath = options.chromium ? await provisionChromium(repoRoot) : undefined;
    if (executablePath && options.chromeLogins) {
      await linkManagedChromium(executablePath, paths.operatorHomeDir);
      executablePath = undefined;
    }
    const httpPort = await reserveFreePort();
    await writeFile(
      paths.configFile,
      renderRuntimeConfig({
        chromium: options.chromium
          ? {
              executablePath,
              // The runner does not permit the user namespaces that the sandbox needs.
              sandbox: env.GITHUB_ACTIONS !== "true",
            }
          : undefined,
        extensionsAllowUnverified: options.extensionsAllowUnverified,
        extensionsGitHubBaseURL: extensionRegistry?.baseURL,
        host: boundHost,
        includeMockAgentProvider: (options.seed?.mockAgents?.length ?? 0) > 0,
        modelsDevEnabled: options.modelsDevEnabled,
        marketplaceCatalogBaseURL: marketplaceCatalog?.baseURL,
        newWindowPolicy: options.newWindowPolicy,
        port: httpPort,
        socketPath: paths.daemonSocket,
        toolsExternalDefault: options.toolsExternalDefault,
        terminalDefaultShell: hermeticTerminalShell(env),
        voiceEndpoint: options.voiceEndpoint,
      }),
      "utf8"
    );

    const runtimeEnv = await createRuntimeEnv(paths, binaryPath, repoRoot, {
      ...env,
      ...chromeEnv,
      ...(options.credentialSource ? { COMPOZY_TEST_CREDENTIAL_SOURCE: "1" } : {}),
    });
    runtime = startDaemonProcess(binaryPath, repoRoot, runtimeEnv, paths.daemonLog);
    runtime.marketplaceCatalogServer = marketplaceCatalog?.server;
    const catalog = marketplaceCatalog;
    if (catalog) {
      runtime.replaceMarketplaceCatalog = seed =>
        catalog.replace(resolveMarketplaceCatalogSeed(seed, extensionRegistry));
    }
    runtime.extensionRegistryServer = extensionRegistry?.server;
    runtime.replaceExtensionRelease = extensionRegistry?.replaceArchive;
    const baseURL = `http://${DEFAULT_HOST}:${httpPort}`;
    const requireHTTPAPIStatus = requiresHTTPAPIReadinessProbe(boundHost);
    await waitForRuntimeReady(
      baseURL,
      runtime.process,
      paths.daemonLog,
      path.join(paths.homeDir, "daemon.json"),
      options.readyTimeoutMs,
      requireHTTPAPIStatus
    );
    await validateDaemonServedRuntime(baseURL, requireHTTPAPIStatus);

    const activeRuntime = new ActiveBrowserRuntime({
      mode: "launch",
      baseURL,
      artifactCollector,
      paths,
      launchState: runtime,
    });
    const fallbackWorkspace =
      options.seedDefaultWorkspace === false ? undefined : paths.workspaceDir;
    const seeded = await applyBrowserRuntimeSeed(activeRuntime, options.seed, fallbackWorkspace);
    return activeRuntime.withSeeded(seeded);
  } catch (error) {
    return await cleanupFailedRuntimeLaunch(
      error,
      runtime,
      paths,
      marketplaceCatalog,
      extensionRegistry
    );
  }
}

function resolveMarketplaceCatalogSeed(
  seed: NonNullable<BrowserRuntimeSeed["marketplaceCatalog"]>,
  extensionRegistry: Awaited<ReturnType<typeof startExtensionRegistryServer>>
): NonNullable<BrowserRuntimeSeed["marketplaceCatalog"]> {
  if (!seed?.extensions) return seed;
  return {
    ...seed,
    extensions: seed.extensions.map(entry => {
      const { digest_release_tag: digestReleaseTag, ...catalogEntry } = entry;
      if (!digestReleaseTag) return catalogEntry;
      if (!extensionRegistry) {
        throw new Error(
          `marketplace extension ${entry.entry_id} requires an extension registry digest`
        );
      }
      return {
        ...catalogEntry,
        artifact_url: extensionRegistry.artifactURLFor(digestReleaseTag),
        digest_sha256: extensionRegistry.digestFor(digestReleaseTag),
      };
    }),
  };
}

export function resolveBrowserRuntimeEnv(
  overrides: NodeJS.ProcessEnv | undefined,
  ambient: NodeJS.ProcessEnv = process.env
): NodeJS.ProcessEnv {
  if (overrides === undefined) {
    return ambient;
  }

  const resolved = { ...overrides };
  for (const name of RUNTIME_CONTROL_ENV_VARS) {
    if (resolved[name] === undefined && ambient[name] !== undefined) {
      resolved[name] = ambient[name];
    }
  }
  return resolved;
}

class ActiveBrowserRuntime implements BrowserRuntime {
  readonly mode: RuntimeMode["kind"];
  readonly baseURL: string;
  readonly artifactCollector: ArtifactCollector;
  readonly paths?: RuntimePaths;
  readonly seeded: BrowserRuntimeSeedResult;

  private readonly launchState?: RuntimeLaunchState;

  constructor(input: {
    mode: RuntimeMode["kind"];
    baseURL: string;
    artifactCollector: ArtifactCollector;
    paths?: RuntimePaths;
    seeded?: BrowserRuntimeSeedResult;
    launchState?: RuntimeLaunchState;
  }) {
    this.mode = input.mode;
    this.baseURL = input.baseURL;
    this.artifactCollector = input.artifactCollector;
    this.paths = input.paths;
    this.seeded = input.seeded ?? {};
    this.launchState = input.launchState;
  }

  withSeeded(seeded: BrowserRuntimeSeedResult): ActiveBrowserRuntime {
    return new ActiveBrowserRuntime({
      mode: this.mode,
      baseURL: this.baseURL,
      artifactCollector: this.artifactCollector,
      paths: this.paths,
      launchState: this.launchState,
      seeded,
    });
  }

  url(pathname = "/"): string {
    return runtimeURL(this.baseURL, pathname);
  }

  replaceMarketplaceCatalog(seed: NonNullable<BrowserRuntimeSeed["marketplaceCatalog"]>): void {
    if (!this.launchState?.replaceMarketplaceCatalog) {
      throw new Error("catalog replacement requires a launch-mode seeded catalog");
    }
    this.launchState.replaceMarketplaceCatalog(seed);
  }

  replaceExtensionRelease(tag: string, archive: Buffer): void {
    if (!this.launchState?.replaceExtensionRelease) {
      throw new Error("release replacement requires a launch-mode seeded extension registry");
    }
    this.launchState.replaceExtensionRelease(tag, archive);
  }

  async requestJSON<T>(pathname: string, init?: RequestInit): Promise<T> {
    const headers = new Headers(init?.headers);
    if (!headers.has("content-type") && init?.body !== undefined) {
      headers.set("content-type", "application/json");
    }

    const response = await fetch(this.url(pathname), {
      ...init,
      headers,
    });
    if (!response.ok) {
      const payload = await response.text();
      throw new Error(`request ${pathname} failed with ${response.status}: ${payload.trim()}`);
    }
    return (await response.json()) as T;
  }

  async requestOperatorJSON<T>(pathname: string, init?: RequestInit): Promise<T> {
    if (!this.paths?.daemonSocket) {
      throw new Error(
        `operator request ${pathname} requires a launch-mode browser runtime with a daemon socket`
      );
    }

    return await requestJSONOverUnixSocket<T>(this.paths.daemonSocket, pathname, init);
  }

  async resolveWorkspace(rootDir: string): Promise<WorkspacePayload> {
    const payload = await this.requestJSON<{ workspace: WorkspacePayload }>(
      "/api/workspaces/resolve",
      {
        method: "POST",
        body: JSON.stringify(buildResolveWorkspaceRequest(rootDir)),
      }
    );
    return payload.workspace;
  }

  async dispose(): Promise<void> {
    if (this.launchState === undefined) {
      return;
    }

    const cleanupErrors: Error[] = [];
    try {
      if (this.paths === undefined) {
        await stopSpawnedDaemonProcess(this.launchState.process);
      } else {
        await stopBrowserDaemonProcess(this.launchState.process, {
          cliShim: this.paths.cliShim,
          homeDir: this.paths.homeDir,
          operatorHomeDir: this.paths.operatorHomeDir,
          repoRoot: this.launchState.repoRoot,
        });
      }
    } catch (error) {
      cleanupErrors.push(errorFromUnknown(error));
    }

    const serverResults = await Promise.allSettled([
      closeMarketplaceCatalogServer(this.launchState.marketplaceCatalogServer),
      closeExtensionRegistryServer(this.launchState.extensionRegistryServer),
    ]);
    for (const result of serverResults) {
      if (result.status === "rejected") cleanupErrors.push(errorFromUnknown(result.reason));
    }

    if (this.paths !== undefined) {
      try {
        await cleanupBrowserRuntimePaths(this.paths);
      } catch (error) {
        cleanupErrors.push(errorFromUnknown(error));
      }
    }

    if (cleanupErrors.length > 0) {
      throw new AggregateError(cleanupErrors, "browser runtime cleanup reported errors");
    }
  }
}

async function validateDaemonServedRuntime(
  baseURL: string,
  requireHTTPAPIStatus = true
): Promise<void> {
  if (requireHTTPAPIStatus) {
    const statusResponse = await fetch(runtimeURL(baseURL, "/api/status"));
    if (!statusResponse.ok) {
      throw new Error(
        `runtime status probe failed for ${baseURL}: received ${statusResponse.status}`
      );
    }
  }

  const htmlResponse = await fetch(runtimeURL(baseURL, "/"));
  if (!htmlResponse.ok) {
    throw new Error(`root page probe failed for ${baseURL}: received ${htmlResponse.status}`);
  }
  const html = await htmlResponse.text();
  assertDaemonServedHTML(html, baseURL);
}

async function cleanupFailedRuntimeLaunch(
  cause: unknown,
  runtime: RuntimeLaunchState | undefined,
  paths: RuntimePaths,
  marketplaceCatalog: Awaited<ReturnType<typeof startMarketplaceCatalogServer>>,
  extensionRegistry: Awaited<ReturnType<typeof startExtensionRegistryServer>>
): Promise<never> {
  const cleanupErrors: Error[] = [];
  if (runtime !== undefined) {
    try {
      await stopSpawnedDaemonProcess(runtime.process);
    } catch (error) {
      cleanupErrors.push(errorFromUnknown(error));
    }
  }

  try {
    await closeMarketplaceCatalogServer(marketplaceCatalog?.server);
  } catch (error) {
    cleanupErrors.push(errorFromUnknown(error));
  }
  try {
    await closeExtensionRegistryServer(extensionRegistry?.server);
  } catch (error) {
    cleanupErrors.push(errorFromUnknown(error));
  }
  try {
    await cleanupBrowserRuntimePaths(paths);
  } catch (error) {
    cleanupErrors.push(errorFromUnknown(error));
  }

  if (cleanupErrors.length > 0) {
    throw new AggregateError(
      [cause, ...cleanupErrors],
      "browser runtime launch failed and cleanup reported errors"
    );
  }
  throw cause;
}

function errorFromUnknown(error: unknown): Error {
  return error instanceof Error ? error : new Error(String(error));
}

async function waitForRuntimeReady(
  baseURL: string,
  child: ChildProcessWithoutNullStreams,
  daemonLogPath: string,
  daemonInfoPath: string,
  timeoutMs = DEFAULT_READY_TIMEOUT_MS,
  requireHTTPAPIStatus = true
): Promise<void> {
  const deadline = Date.now() + timeoutMs;

  while (Date.now() < deadline) {
    if (child.exitCode !== null) {
      const daemonLog = await safeReadFile(daemonLogPath);
      throw new Error(
        `daemon exited before readiness with code ${child.exitCode}\n${daemonLog}`.trim()
      );
    }

    try {
      const response = await fetch(runtimeURL(baseURL, requireHTTPAPIStatus ? "/api/status" : "/"));
      if (response.ok) {
        if (!requireHTTPAPIStatus) {
          assertDaemonServedHTML(await response.text(), baseURL);
        }
        // An HTTP listener may serve during boot, before daemon.json exists.
        // A fixture stopping in that window would miss this process and then
        // race its discovery publication when starting the seeded replacement.
        const info: unknown = JSON.parse(await readFile(daemonInfoPath, "utf8"));
        if (isLaunchRuntimeReady(info, child.pid)) return;
      }
    } catch {
      // Keep polling until the timeout or process exit.
    }

    await delay(DEFAULT_READY_POLL_MS);
  }

  const daemonLog = await safeReadFile(daemonLogPath);
  throw new Error(`timed out waiting for daemon readiness at ${baseURL}\n${daemonLog}`.trim());
}

async function runtimeDaemonBinary(
  options: BrowserRuntimeOptions,
  repoRoot: string
): Promise<string> {
  if (options.chromeLogins) return loginImportDaemonBinary();
  if (!options.credentialSource) return ensureDaemonBinary(repoRoot);
  const binary = process.env.COMPOZY_E2E_CREDENTIAL_DAEMON_BIN?.trim();
  if (!binary) throw new Error("Run the credential scenario through make test-e2e-web.");
  return binary;
}

async function ensureDaemonBinary(repoRoot: string): Promise<string> {
  const override = process.env[DAEMON_BINARY_ENV_VAR]?.trim();
  if (override) {
    return path.isAbsolute(override) ? override : path.resolve(repoRoot, override);
  }

  daemonBinaryPromise ??= buildDaemonBinary(repoRoot);
  return daemonBinaryPromise;
}

async function buildDaemonBinary(repoRoot: string): Promise<string> {
  await runCommand("bun", ["run", "build"], path.join(repoRoot, "web"));

  const buildDir = await mkdtemp(path.join(os.tmpdir(), "compozy-playwright-build-"));
  const binaryName = process.platform === "win32" ? "compozy.exe" : "compozy";
  const binaryPath = path.join(buildDir, binaryName);
  try {
    await runCommand("go", ["build", "-o", binaryPath, "./cmd/compozy"], repoRoot);
  } catch (error) {
    await rm(buildDir, { force: true, recursive: true });
    throw error;
  }
  daemonBinaryBuildDir = buildDir;
  return binaryPath;
}

process.once("exit", () => {
  if (daemonBinaryBuildDir === undefined) return;
  try {
    rmSync(daemonBinaryBuildDir, RUNTIME_PATH_REMOVE_OPTIONS);
  } catch (error) {
    process.stderr.write(
      `failed to remove browser daemon build: ${errorFromUnknown(error).message}\n`
    );
  }
});

export async function cleanupBrowserRuntimePaths(paths: RuntimePaths): Promise<void> {
  await Promise.all([
    rm(paths.homeDir, RUNTIME_PATH_REMOVE_OPTIONS),
    rm(paths.operatorHomeDir, RUNTIME_PATH_REMOVE_OPTIONS),
    rm(paths.workspaceDir, RUNTIME_PATH_REMOVE_OPTIONS),
    rm(paths.daemonSocket, { force: true }),
  ]);
}

async function createRuntimePaths(): Promise<RuntimePaths> {
  const [homeDir, operatorHomeDir, workspaceDir] = await Promise.all([
    mkdtemp(path.join(os.tmpdir(), "compozy-playwright-home-")),
    mkdtemp(path.join(os.tmpdir(), "compozy-playwright-operator-home-")),
    mkdtemp(path.join(os.tmpdir(), "compozy-playwright-workspace-")),
  ]);
  const configFile = path.join(homeDir, "config.toml");
  const daemonSocket = path.join(
    os.tmpdir(),
    `compozy-playwright-${process.pid}-${Date.now()}-${Math.round(Math.random() * 1000)}.sock`
  );
  const daemonLog = path.join(homeDir, "logs", "daemon-process.log");
  const cliShim = path.join(
    homeDir,
    "bin",
    process.platform === "win32" ? "compozy.exe" : "compozy"
  );

  await mkdir(path.join(homeDir, "agents"), { recursive: true });
  await mkdir(path.join(homeDir, "skills"), { recursive: true });
  await mkdir(path.join(homeDir, "sessions"), { recursive: true });
  await mkdir(path.join(homeDir, "logs"), { recursive: true });
  await mkdir(path.join(homeDir, "bin"), { recursive: true });

  return {
    homeDir,
    operatorHomeDir,
    workspaceDir,
    configFile,
    daemonSocket,
    daemonLog,
    cliShim,
  };
}

async function createRuntimeEnv(
  paths: RuntimePaths,
  binaryPath: string,
  repoRoot: string,
  env: NodeJS.ProcessEnv
): Promise<NodeJS.ProcessEnv> {
  await installCLIShim(binaryPath, paths.cliShim);

  return buildLaunchRuntimeEnv(repoRoot, {
    ...env,
    COMPOZY_E2E_CLI_BIN: paths.cliShim,
    [DAEMON_BINARY_ENV_VAR]: binaryPath,
    COMPOZY_HOME: paths.homeDir,
    HOME: paths.operatorHomeDir,
    PATH: prependPath(path.dirname(paths.cliShim), env.PATH),
  });
}

async function installCLIShim(binaryPath: string, targetPath: string): Promise<void> {
  await mkdir(path.dirname(targetPath), { recursive: true });
  try {
    if (!existsSync(targetPath)) {
      await symlink(binaryPath, targetPath);
      return;
    }
  } catch {
    // Fall through to copy.
  }

  await copyFile(binaryPath, targetPath);
  if (process.platform !== "win32") {
    const { chmod } = await import("node:fs/promises");
    await chmod(targetPath, 0o755);
  }
}

function startDaemonProcess(
  binaryPath: string,
  repoRoot: string,
  env: NodeJS.ProcessEnv,
  daemonLogPath: string
): RuntimeLaunchState {
  const daemonLog = createWriteStream(daemonLogPath, { flags: "a" });
  const child = spawn(binaryPath, ["daemon", "start", "--foreground"], {
    cwd: repoRoot,
    env,
    stdio: "pipe",
  });

  child.stdout.pipe(daemonLog);
  child.stderr.pipe(daemonLog);
  child.once("close", () => {
    daemonLog.end();
  });

  return {
    process: child,
    repoRoot,
  };
}

async function requestJSONOverUnixSocket<T>(
  socketPath: string,
  pathname: string,
  init?: RequestInit
): Promise<T> {
  const http = await import("node:http");
  const headers = new Headers(init?.headers);
  const body = await normalizeRequestBody(init?.body);

  if (!headers.has("content-type") && body !== undefined) {
    headers.set("content-type", "application/json");
  }

  return await new Promise<T>((resolve, reject) => {
    const request = http.request(
      {
        headers: Object.fromEntries(headers.entries()),
        method: init?.method ?? "GET",
        path: pathname,
        socketPath,
      },
      response => {
        const chunks: Buffer[] = [];

        response.on("data", chunk => {
          chunks.push(Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk));
        });
        response.on("end", () => {
          const payload = Buffer.concat(chunks).toString("utf8");
          const statusCode = response.statusCode ?? 0;

          if (statusCode < 200 || statusCode >= 300) {
            reject(
              new Error(
                `request ${pathname} failed with ${statusCode}: ${payload.trim() || "unknown error"}`
              )
            );
            return;
          }

          try {
            resolve(JSON.parse(payload) as T);
          } catch (error) {
            reject(
              error instanceof Error
                ? new Error(`request ${pathname} returned invalid JSON: ${error.message}`)
                : error
            );
          }
        });
      }
    );

    request.on("error", reject);

    if (body !== undefined) {
      request.write(body);
    }

    request.end();
  });
}

async function normalizeRequestBody(body: RequestInit["body"]): Promise<string | undefined> {
  if (body === undefined || body === null) {
    return undefined;
  }
  if (typeof body === "string") {
    return body;
  }
  if (body instanceof URLSearchParams) {
    return body.toString();
  }
  if (body instanceof Uint8Array) {
    return Buffer.from(body).toString("utf8");
  }
  if (body instanceof ArrayBuffer) {
    return Buffer.from(body).toString("utf8");
  }

  throw new Error("unsupported request body for unix-socket JSON request");
}

async function reserveFreePort(): Promise<number> {
  const net = await import("node:net");

  return await new Promise<number>((resolve, reject) => {
    const server = net.createServer();
    server.listen(0, DEFAULT_HOST, () => {
      const address = server.address();
      if (address === null || typeof address === "string") {
        server.close(() => reject(new Error("failed to resolve free TCP port")));
        return;
      }

      const { port } = address;
      server.close(error => {
        if (error) {
          reject(error);
          return;
        }
        resolve(port);
      });
    });
    server.on("error", reject);
  });
}

async function runCommand(command: string, args: string[], cwd: string): Promise<void> {
  await new Promise<void>((resolve, reject) => {
    const child = spawn(command, args, {
      cwd,
      env: process.env,
      stdio: "pipe",
    });

    let stdout = "";
    let stderr = "";
    child.stdout.on("data", chunk => {
      stdout += chunk.toString();
    });
    child.stderr.on("data", chunk => {
      stderr += chunk.toString();
    });
    child.on("error", reject);
    child.on("close", code => {
      if (code === 0) {
        resolve();
        return;
      }

      reject(
        new Error(
          `${command} ${args.join(" ")} failed with exit code ${code}\n${stdout}${stderr}`.trim()
        )
      );
    });
  });
}

async function findRepoRoot(): Promise<string> {
  let current = path.dirname(fileURLToPath(import.meta.url));
  while (current !== path.dirname(current)) {
    if (existsSync(path.join(current, "go.mod"))) {
      return current;
    }
    current = path.dirname(current);
  }

  throw new Error("failed to locate repository root for Playwright runtime");
}

async function safeReadFile(filePath: string): Promise<string> {
  try {
    return (await readFile(filePath, "utf8")).trim();
  } catch {
    return "";
  }
}

function delay(durationMs: number): Promise<void> {
  return new Promise(resolve => {
    setTimeout(resolve, durationMs);
  });
}
