import { mkdir, readFile } from "node:fs/promises";
import { join } from "node:path";

import { expect, type Page } from "@playwright/test";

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
