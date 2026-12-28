import { execFile, type ChildProcess } from "node:child_process";
import { access, cp, mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:net";
import { homedir, tmpdir } from "node:os";
import { basename, dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import {
  _electron as electron,
  test as base,
  type ElectronApplication,
  type Page,
} from "@playwright/test";

import { attachAppExit, attachAppState, readDiagnosticFile } from "./helpers";

const repositoryRoot = resolve(fileURLToPath(new URL(".", import.meta.url)), "../../..");

interface LaunchContext {
  readonly bundleRuntimePath: string;
  readonly environment: Record<string, string>;
  readonly executablePath: string;
  readonly home: string;
  readonly resourcesPath: string;
}

interface LaunchOptions {
  readonly argv?: readonly string[];
  readonly environment?: NodeJS.ProcessEnv;
  readonly executablePath?: string;
  readonly home?: string;
  readonly nativeRelaunch?: boolean;
  readonly prepare?: (context: LaunchContext) => Promise<void>;
}

export interface DesktopInstance {
  readonly app: ElectronApplication;
  readonly boot: Page;
  readonly bundleRuntimePath: string;
  readonly environment: Readonly<Record<string, string>>;
  readonly executablePath: string;
  readonly home: string;
  readonly shellProcess: ChildProcess;
  cli(arguments_: readonly string[]): Promise<{ readonly stdout: string; readonly stderr: string }>;
  closeShell(): Promise<void>;
  product(): Promise<Page>;
  spawnSecondary(arguments_: readonly string[]): Promise<void>;
}

export interface PackagedCopy {
  readonly executablePath: string;
  readonly resourcesPath: string;
}

interface DesktopFixtures {
  copyPackagedExecutable(sourceExecutable?: string): Promise<PackagedCopy>;
  launchDesktop(options?: LaunchOptions): Promise<DesktopInstance>;
}

function packagedExecutable(): string {
  const configured = process.env.COMPOZY_DESKTOP_EXECUTABLE?.trim();
  if (configured) return resolve(configured);
  if (process.platform === "darwin") {
    const architecture = process.arch === "arm64" ? "arm64" : "x64";
    return resolve(
      `.artifacts/e2e-baseline/mac-${architecture}/CompozyOS.app/Contents/MacOS/CompozyOS`
    );
  }
  if (process.platform === "linux") {
    return resolve(".artifacts/e2e-baseline/linux-unpacked/compozyos");
  }
  return resolve(".artifacts/e2e-baseline/win-unpacked/CompozyOS.exe");
}

export function productionPackagedExecutable(): string {
  if (process.platform === "darwin") {
    const architecture = process.arch === "arm64" ? "arm64" : "x64";
    return resolve(`.artifacts/builder/mac-${architecture}/CompozyOS.app/Contents/MacOS/CompozyOS`);
  }
  if (process.platform === "linux") {
    return resolve(".artifacts/builder/linux-unpacked/compozyos");
  }
  return resolve(".artifacts/builder/win-unpacked/CompozyOS.exe");
}

interface PackagePaths extends PackagedCopy {
  readonly bundleRuntimePath: string;
}

function packagePaths(executablePath: string): PackagePaths {
  const resourcesPath =
    process.platform === "darwin"
      ? resolve(dirname(executablePath), "..", "Resources")
      : join(dirname(executablePath), "resources");
  return {
    executablePath,
    resourcesPath,
    bundleRuntimePath: join(
      resourcesPath,
      "runtime",
      process.platform === "win32" ? "compozy.exe" : "compozy"
    ),
  };
}

function compactEnvironment(environment: NodeJS.ProcessEnv): Record<string, string> {
  return Object.fromEntries(
    Object.entries(environment).filter((entry): entry is [string, string] => entry[1] !== undefined)
  );
}

const reservedLoopbackPorts = new Set<number>();
let loopbackPortCounter = 0;

export async function availableLoopbackPort(): Promise<number> {
  // Match the Go harness: avoid client ephemeral ports that may be reused after
  // the probe closes and before the detached daemon binds its listener.
  const minimum = 20_000;
  const span = 10_000;
  const start = (process.pid * 131 + ++loopbackPortCounter) % span;
  for (let attempt = 0; attempt < span; attempt++) {
    const port = minimum + ((start + attempt) % span);
    if (reservedLoopbackPorts.has(port)) continue;
    reservedLoopbackPorts.add(port);
    const server = createServer();
    try {
      await new Promise<void>((resolveListen, reject) => {
        server.once("error", reject);
        server.listen(port, "127.0.0.1", () => {
          server.off("error", reject);
          resolveListen();
        });
      });
    } catch (error) {
      reservedLoopbackPorts.delete(port);
      if (error instanceof Error && "code" in error && error.code === "EADDRINUSE") continue;
      throw error;
    }
    await new Promise<void>((resolveClose, reject) =>
      server.close(error => (error ? reject(error) : resolveClose()))
    );
    return port;
  }
  throw new Error("The desktop E2E port reservation exhausted the candidate range.");
}

async function command(
  executable: string,
  arguments_: readonly string[],
  environment: NodeJS.ProcessEnv,
  timeout = 5 * 60_000
): Promise<{ readonly stdout: string; readonly stderr: string }> {
  return await new Promise((resolveCommand, reject) => {
    execFile(
      executable,
      [...arguments_],
      { env: environment, encoding: "utf8", timeout },
      (error, stdout, stderr) => {
        if (error) {
          reject(
            new Error(stderr.trim() || `Command ${basename(executable)} failed.`, { cause: error })
          );
          return;
        }
        resolveCommand({ stdout, stderr });
      }
    );
  });
}

async function registerLinuxPackage(home: string, executablePath: string): Promise<string> {
  const operatorHome = join(home, "operator");
  const applications = join(operatorHome, ".local", "share", "applications");
  await mkdir(applications, { recursive: true, mode: 0o700 });
  await writeFile(
    join(applications, "com.compozy.os.desktop"),
    [
      "[Desktop Entry]",
      "Name=CompozyOS",
      `Exec=${executablePath}`,
      "X-Compozy-Version=0.8.0",
      "Type=Application",
      "",
    ].join("\n"),
    { encoding: "utf8", mode: 0o600 }
  );
  return operatorHome;
}

export async function terminateRuntime(
  home: string,
  environment: NodeJS.ProcessEnv
): Promise<void> {
  const runtime = join(home, "bin", process.platform === "win32" ? "compozy.exe" : "compozy");
  try {
    await access(runtime);
  } catch (error) {
    if (error instanceof Error && "code" in error && error.code === "ENOENT") return;
    throw error;
  }
  let pid: number | null = null;
  try {
    const record = JSON.parse(await readFile(join(home, "daemon.json"), "utf8")) as Record<
      string,
      unknown
    >;
    if (Number.isSafeInteger(record.pid) && Number(record.pid) > 0) pid = Number(record.pid);
  } catch (error) {
    if (!(error instanceof Error && "code" in error && error.code === "ENOENT")) throw error;
  }
  if (pid === null) {
    // A booting daemon has no discovery record yet; tear down only this lab's lock PID.
    const lockName = process.platform === "win32" ? "daemon.lock.pid" : "daemon.lock";
    try {
      const lockPID = Number((await readFile(join(home, lockName), "utf8")).trim());
      if (Number.isSafeInteger(lockPID) && lockPID > 0) {
        try {
          process.kill(lockPID, "SIGTERM");
        } catch (error) {
          if (!(error instanceof Error && "code" in error && error.code === "ESRCH")) throw error;
        }
        await waitForProcessExit(lockPID);
      }
    } catch (error) {
      if (!(error instanceof Error && "code" in error && error.code === "ENOENT")) throw error;
    }
  } else if (processIsAlive(pid)) {
    try {
      await command(runtime, ["daemon", "stop"], environment);
    } catch (error) {
      if (processIsAlive(pid)) throw error;
    }
    await waitForProcessExit(pid);
  }
  // Windows daemon stop terminates the process directly, leaving the AF_UNIX socket file behind.
  if (process.platform !== "win32") await waitForPathRemoval(join(home, "daemon.sock"));
}

function processIsAlive(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch (error) {
    if (error instanceof Error && "code" in error && error.code === "ESRCH") return false;
    throw error;
  }
}

async function waitForProcessExit(pid: number): Promise<void> {
  const deadline = Date.now() + 5_000;
  // oxlint-disable-next-line landmines/no-unsignaled-poll -- this pid belongs to a process the test did not spawn, so no exit event exists; kill(pid, 0) is the only probe.
  while (Date.now() < deadline) {
    if (!processIsAlive(pid)) return;
    await new Promise(resolveDelay => setTimeout(resolveDelay, 50));
  }
  throw new Error(`Desktop E2E process ${pid} did not stop within 5 seconds.`);
}

async function waitForPathRemoval(path: string): Promise<void> {
  const deadline = Date.now() + 5_000;
  // oxlint-disable-next-line landmines/no-unsignaled-poll -- another process removes this socket file; fs.watch does not report removals reliably on every platform.
  while (Date.now() < deadline) {
    try {
      await access(path);
    } catch (error) {
      if (error instanceof Error && "code" in error && error.code === "ENOENT") return;
      throw error;
    }
    await new Promise(resolveDelay => setTimeout(resolveDelay, 50));
  }
  throw new Error(`Desktop E2E path ${basename(path)} was not removed within 5 seconds.`);
}

export async function terminateRestartedDesktop(home: string): Promise<void> {
  let record: unknown;
  try {
    record = JSON.parse(await readFile(join(home, "app.json"), "utf8"));
  } catch (error) {
    if (error instanceof Error && "code" in error && error.code === "ENOENT") return;
    throw error;
  }
  const pid = record && typeof record === "object" ? Reflect.get(record, "pid") : undefined;
  if (!Number.isSafeInteger(pid) || Number(pid) < 1) return;
  try {
    process.kill(Number(pid), "SIGTERM");
    await waitForProcessExit(Number(pid));
    // Windows forced termination leaves the private discovery file, not a live pipe.
    if (process.platform !== "win32") await waitForPathRemoval(join(home, "app.sock"));
  } catch (error) {
    if (error instanceof Error && "code" in error && error.code === "ESRCH") return;
    const desktopLog = await readDiagnosticFile(join(home, "logs", "desktop.log")).catch(
      (readError: unknown) =>
        `(unreadable: ${readError instanceof Error ? readError.message : String(readError)})`
    );
    const processState = await command(
      "ps",
      ["-p", String(pid), "-o", "pid=,ppid=,state=,etime=,command="],
      process.env,
      1_000
    ).catch(() => ({ stdout: "(process state unavailable)", stderr: "" }));
    throw new Error(
      `Restarted desktop E2E shell ${pid} did not close.\nProcess state:\n${processState.stdout.trim()}\nDesktop log:\n${desktopLog}`,
      { cause: error }
    );
  }
}

async function createTestHome(nativeRelaunch = false): Promise<string> {
  if (!nativeRelaunch) return await mkdtemp(join(tmpdir(), "compozy-electron-e2e-"));
  if (process.platform !== "win32" || process.env.COMPOZY_HOME?.trim()) {
    throw new Error(
      "Native Windows relaunch requires a test profile without a COMPOZY_HOME override."
    );
  }
  // NSIS launches through Explorer, which cannot see Playwright's process environment.
  const home = join(homedir(), ".compozy");
  try {
    await mkdir(home, { mode: 0o700 });
  } catch (error) {
    if (error instanceof Error && "code" in error && error.code === "EEXIST") {
      throw new Error("Native Windows relaunch requires an unused default Compozy home.", {
        cause: error,
      });
    }
    throw error;
  }
  return home;
}

export const test = base.extend<DesktopFixtures>({
  launchDesktop: async ({ playwright: _playwright }, use, testInfo) => {
    const instances: DesktopInstance[] = [];
    const reports: (() => Promise<void>)[] = [];
    const homes = new Set<string>();
    await use(async (options = {}) => {
      const home = options.home ?? (await createTestHome(options.nativeRelaunch));
      if (options.home && !homes.has(home)) {
        throw new Error("A desktop E2E home can only be reused after this fixture created it.");
      }
      if (!homes.has(home)) {
        homes.add(home);
        const port = await availableLoopbackPort();
        await writeFile(
          join(home, "config.toml"),
          `[app]\nupdate_check = false\n\n[http]\nhost = "127.0.0.1"\nport = ${port}\n`,
          { flag: "wx", mode: 0o600 }
        );
      }
      const executablePath = options.executablePath ?? packagedExecutable();
      const paths = packagePaths(executablePath);
      const environment = compactEnvironment({ ...process.env, ...options.environment });
      environment.COMPOZY_DESKTOP_E2E = "1";
      // A native crash prints its stack in the process output. The signal alone names no cause.
      environment.ELECTRON_ENABLE_STACK_DUMPING = "1";
      const productReadyPath = join(home, "e2e-product-ready");
      await rm(productReadyPath, { force: true });
      environment.COMPOZY_DESKTOP_E2E_READY_FILE = productReadyPath;
      environment.COMPOZY_WEB_DIST_DIR = join(repositoryRoot, "web", "dist");
      if (process.platform === "linux") {
        environment.HOME = await registerLinuxPackage(home, executablePath);
      }
      environment.COMPOZY_HOME = home;
      const context: LaunchContext = { ...paths, environment, home };
      await options.prepare?.(context);
      await access(executablePath);
      const launchedAt = Date.now();
      const app = await electron.launch({
        executablePath,
        args: [...(options.argv ?? [])],
        env: environment,
      });
      const launchedProcess = app.process();
      const processOutput: string[] = [];
      for (const stream of [launchedProcess.stdout, launchedProcess.stderr]) {
        stream?.on("data", chunk => processOutput.push(String(chunk)));
      }
      let boot: Page;
      try {
        await writeFile(productReadyPath, "ready\n", { flag: "wx", mode: 0o600 });
        boot = await app.firstWindow();
      } catch (error) {
        try {
          await app.close();
        } catch (closeError) {
          const pid = launchedProcess.pid;
          let terminationError: unknown;
          try {
            if (!pid) throw new Error("The failed desktop launch has no process id.");
            launchedProcess.kill("SIGTERM");
            await waitForProcessExit(pid);
          } catch (killError) {
            terminationError = killError;
          }
          throw new AggregateError(
            [error, closeError, ...(terminationError ? [terminationError] : [])],
            "Desktop E2E setup failed and the application could not close cleanly."
          );
        }
        throw error;
      }
      let closed = false;
      let closing = false;
      app.on("close", () => {
        closed = true;
      });
      reports.push(async () => {
        if (closing) return;
        await attachAppExit(launchedProcess, testInfo, { executablePath, launchedAt });
        await attachAppState(app, testInfo, {
          "desktop.log": await readDiagnosticFile(join(home, "logs", "desktop.log")),
          "process-output.txt": processOutput.join("").slice(-16_384),
        });
      });
      const instance: DesktopInstance = {
        app,
        boot,
        bundleRuntimePath: paths.bundleRuntimePath,
        environment,
        executablePath,
        home,
        shellProcess: launchedProcess,
        async cli(arguments_) {
          return await command(
            join(home, "bin", process.platform === "win32" ? "compozy.exe" : "compozy"),
            arguments_,
            environment
          );
        },
        async product() {
          try {
            const deadline = Date.now() + 20_000;
            // oxlint-disable-next-line landmines/no-unsignaled-poll -- a crashed renderer stays in app.windows() without a new window event, so the loop rechecks each live window.
            while (Date.now() < deadline) {
              for (const candidate of app.windows().toReversed()) {
                if (
                  !candidate.url().startsWith("http://") &&
                  !candidate.url().startsWith("https://")
                ) {
                  continue;
                }
                try {
                  await candidate.waitForLoadState("load");
                  await candidate.title();
                  return candidate;
                } catch {
                  // A crashed renderer can remain in Playwright's page list until Electron destroys it.
                }
              }
              await new Promise(resolveDelay => setTimeout(resolveDelay, 50));
            }
            throw new Error("The desktop product page was not observable within 20 seconds.");
          } catch (error) {
            const [desktopLog, bootstrapLog] = await Promise.all([
              readDiagnosticFile(join(home, "logs", "desktop.log")),
              readDiagnosticFile(join(home, "logs", "desktop-bootstrap.jsonl")),
            ]);
            throw new Error(
              `The desktop product window did not open (exit=${launchedProcess.exitCode ?? "running"}, signal=${launchedProcess.signalCode ?? "none"}).\nProcess output:\n${processOutput.join("").trim() || "(empty)"}\nDesktop log:\n${desktopLog}\nBootstrap log:\n${bootstrapLog}`,
              { cause: error }
            );
          }
        },
        async closeShell() {
          closing = true;
          if (closed) return;
          const closeResult = app
            .close()
            .then(() => ({ error: null }))
            .catch((error: unknown) => ({ error }));
          const result = await Promise.race([
            closeResult,
            new Promise<null>(resolveTimeout => setTimeout(() => resolveTimeout(null), 5_000)),
          ]);
          if (result?.error) throw result.error;
          if (result !== null || launchedProcess.exitCode !== null) {
            closed = true;
            return;
          }
          const pid = launchedProcess.pid;
          if (!pid) throw new Error("The desktop E2E app has no process id.");
          launchedProcess.kill("SIGTERM");
          try {
            await waitForProcessExit(pid);
          } catch (error) {
            const desktopLog = await readDiagnosticFile(join(home, "logs", "desktop.log")).catch(
              (readError: unknown) =>
                `(unreadable: ${readError instanceof Error ? readError.message : String(readError)})`
            );
            throw new Error(
              `Desktop E2E shell ${pid} did not close (exit=${launchedProcess.exitCode ?? "running"}, signal=${launchedProcess.signalCode ?? "none"}).\nProcess output:\n${processOutput.join("").slice(-16_384).trim() || "(empty)"}\nDesktop log:\n${desktopLog}`,
              { cause: error }
            );
          }
          closed = true;
        },
        async spawnSecondary(arguments_) {
          await command(executablePath, arguments_, environment, 15_000);
        },
      };
      instances.push(instance);
      return instance;
    });
    let cleanupError: unknown;
    if (testInfo.status !== testInfo.expectedStatus)
      for (const report of reports) {
        try {
          await report();
        } catch (error) {
          cleanupError = error;
        }
      }
    for (const instance of instances.reverse()) {
      try {
        await instance.closeShell();
      } catch (error) {
        cleanupError = cleanupError ? new AggregateError([cleanupError, error]) : error;
      }
    }
    for (const home of homes) {
      const environment = { ...process.env, COMPOZY_HOME: home };
      for (const step of [
        async () => await terminateRestartedDesktop(home),
        async () => await terminateRuntime(home, environment),
        // Match the web fixture's bounded retry for transient directory-removal races.
        // Shell/runtime exit and persistent cleanup failures still fail the scenario.
        async () =>
          await rm(home, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 }),
      ]) {
        try {
          await step();
        } catch (error) {
          cleanupError = cleanupError ? new AggregateError([cleanupError, error]) : error;
        }
      }
    }
    if (cleanupError) throw cleanupError;
  },
  copyPackagedExecutable: async ({ playwright: _playwright }, use) => {
    const roots: string[] = [];
    await use(async sourceExecutable => {
      const source = sourceExecutable ? resolve(sourceExecutable) : packagedExecutable();
      const root = await mkdtemp(join(tmpdir(), "compozy-electron-package-"));
      roots.push(root);
      if (process.platform === "darwin") {
        const sourceApp = resolve(source, "..", "..", "..");
        const targetApp = join(root, "CompozyOS.app");
        await cp(sourceApp, targetApp, { recursive: true, verbatimSymlinks: true });
        const paths = packagePaths(join(targetApp, "Contents", "MacOS", "CompozyOS"));
        return { executablePath: paths.executablePath, resourcesPath: paths.resourcesPath };
      }
      const sourceRoot = dirname(source);
      const targetRoot = join(root, basename(sourceRoot));
      await cp(sourceRoot, targetRoot, { recursive: true, verbatimSymlinks: true });
      const paths = packagePaths(join(targetRoot, basename(source)));
      return { executablePath: paths.executablePath, resourcesPath: paths.resourcesPath };
    });
    for (const root of roots) await rm(root, { recursive: true, force: true });
  },
});

export { expect } from "@playwright/test";
