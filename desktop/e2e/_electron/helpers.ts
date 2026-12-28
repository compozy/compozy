import type { ChildProcess } from "node:child_process";
import { mkdir, readdir, readFile, stat } from "node:fs/promises";
import { homedir } from "node:os";
import { basename, join } from "node:path";

import { expect, type ElectronApplication, type Page, type TestInfo } from "@playwright/test";

import type { DesktopInstance } from "./fixtures";

export async function completeOnboarding(product: Page): Promise<void> {
  const response = await product.request.post(
    new URL("/api/onboarding/complete", product.url()).toString()
  );
  expect(response.ok()).toBe(true);
  await product.reload({ waitUntil: "domcontentloaded" });
  await expect(product.getByRole("alertdialog", { name: "Set up CompozyOS" })).toHaveCount(0);
  await expect(product.getByTestId("os-desktop")).toBeVisible();
}

export async function readDiagnosticFile(path: string): Promise<string> {
  try {
    return (await readFile(path, "utf8")).trim() || "(empty)";
  } catch (error) {
    if (error instanceof Error && "code" in error && error.code === "ENOENT") return "(missing)";
    throw error;
  }
}

/**
 * Records which part of the app still answers after a failure. A screenshot cannot tell a blocked
 * main process from a blocked page.
 */
export async function attachAppState(
  app: ElectronApplication,
  testInfo: TestInfo,
  files: Readonly<Record<string, string>>
): Promise<void> {
  const state = app.evaluate(async ({ app: main, webContents }) => {
    const wait = (time: number) => new Promise<string>(done => setTimeout(done, time, "no answer"));
    // The first call starts the CPU measurement.
    main.getAppMetrics();
    const pages = await Promise.all(
      webContents.getAllWebContents().map(async page => ({
        id: page.id,
        type: page.getType(),
        pid: page.getOSProcessId(),
        url: page.getURL().split(/[?#]/u, 1)[0],
        crashed: page.isCrashed(),
        focused: page.isFocused(),
        script: await Promise.race([
          page.executeJavaScript("document.readyState").catch(String),
          wait(2_000),
        ]),
        frame: await Promise.race([
          page.executeJavaScript("new Promise(done => requestAnimationFrame(done))").catch(String),
          wait(2_000),
        ]),
      }))
    );
    const processes = main
      .getAppMetrics()
      .map(({ pid, type, cpu }) => ({ pid, type, cpu: cpu.percentCPUUsage }));
    return { pages, processes };
  });
  const answer = await Promise.race([
    state.catch(String),
    new Promise<string>(done => setTimeout(done, 10_000, "The main process did not answer.")),
  ]);
  await testInfo.attach("app-state.json", {
    body: JSON.stringify(answer, null, 2),
    contentType: "application/json",
  });
  for (const [name, body] of Object.entries(files))
    await testInfo.attach(name, { body, contentType: "text/plain" });
}

/** The reports that macOS wrote for the app and its helpers since the launch. */
async function crashReports(executablePath: string, since: number): Promise<string[]> {
  const folder = join(homedir(), "Library", "Logs", "DiagnosticReports");
  const names = await readdir(folder).catch((error: unknown) => {
    if (error instanceof Error && "code" in error && error.code === "ENOENT") return [];
    throw error;
  });
  const paths = names
    .filter(name => name.startsWith(basename(executablePath)) && name.endsWith(".ips"))
    .map(name => join(folder, name));
  const times = await Promise.all(paths.map(async path => (await stat(path)).mtimeMs));
  return paths.filter((_path, index) => (times[index] ?? 0) >= since);
}

/** Records how an app ended before the test closed it. An app that still runs has no record. */
export async function attachAppExit(
  shell: ChildProcess,
  testInfo: TestInfo,
  { executablePath, launchedAt }: { executablePath: string; launchedAt: number }
): Promise<void> {
  const { exitCode, signalCode } = shell;
  if (exitCode === null && signalCode === null) return;
  await testInfo.attach("app-exit.json", {
    body: JSON.stringify({ exitCode, signalCode }, null, 2),
    contentType: "application/json",
  });
  if (process.platform !== "darwin" || exitCode === 0) return;
  // macOS writes the report some seconds after the process ends.
  const deadline = Date.now() + 15_000;
  let reports = await crashReports(executablePath, launchedAt);
  // oxlint-disable-next-line landmines/no-unsignaled-poll -- macOS ReportCrash writes the report later and announces nothing; this only collects diagnostics after a failure.
  while (reports.length === 0 && Date.now() < deadline) {
    await new Promise(resolveDelay => setTimeout(resolveDelay, 500));
    reports = await crashReports(executablePath, launchedAt);
  }
  for (const path of reports)
    await testInfo.attach(basename(path), { path, contentType: "text/plain" });
}

export async function ensureProjectWorkspaceID(
  desktop: DesktopInstance,
  product: Page
): Promise<string> {
  let added = false;
  let workspaces: unknown = JSON.parse(
    (await desktop.cli(["workspace", "list", "-o", "json"])).stdout
  );
  if (!Array.isArray(workspaces)) throw new Error("Workspace list did not return an array.");
  if (workspaces.length === 0) {
    added = true;
    const projectRoot = join(desktop.home, "workspace");
    await mkdir(projectRoot, { recursive: true });
    await desktop.cli(["workspace", "add", projectRoot, "--name", "desktop-e2e", "-o", "json"]);
    workspaces = JSON.parse((await desktop.cli(["workspace", "list", "-o", "json"])).stdout);
  }
  if (!Array.isArray(workspaces)) throw new Error("Workspace list did not return an array.");
  const first = workspaces[0];
  if (!first || typeof first !== "object") {
    throw new Error("Workspace registration did not produce a catalog row.");
  }
  const id = Reflect.get(first, "id");
  if (typeof id !== "string" || id.trim() === "") {
    throw new Error("The first workspace has no stable id.");
  }
  if (added) {
    await product.reload({ waitUntil: "domcontentloaded" });
    await expect(product.getByTestId("os-desktop")).toBeVisible();
    // The switcher names the current destination (All projects, User, or a project).
    await product.locator('[data-slot="os-menubar-workspace"]').click();
    await product.getByTestId(`os-workspace-option-${id}`).click();
    await expect
      .poll(async () => {
        return await product.evaluate(async workspaceID => {
          const response = await fetch(
            `/api/workspaces/${encodeURIComponent(workspaceID)}/window-manager/clients`
          );
          if (!response.ok) return false;
          const payload = (await response.json()) as { clients?: unknown[] };
          return Array.isArray(payload.clients) && payload.clients.length > 0;
        }, id);
      })
      .toBe(true);
    await expect(product.getByTestId("os-global-scope-toggle")).toHaveAttribute(
      "aria-pressed",
      "false"
    );
  }
  return id;
}
