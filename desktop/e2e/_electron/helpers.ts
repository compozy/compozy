import { mkdir, readFile } from "node:fs/promises";
import { join } from "node:path";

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
