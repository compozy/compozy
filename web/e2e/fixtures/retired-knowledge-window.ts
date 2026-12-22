import { execFile } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

import type { WindowManagerSnapshot } from "./os-shell-wm";
import type { BrowserRuntime } from "./runtime";
import { buildLaunchRuntimeEnv, prependPath } from "./runtime-helpers";
import { stopRegisteredDaemon } from "./runtime-process";

const execFileAsync = promisify(execFile);
const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../..");

/**
 * The previous release's stored window snapshot (version 5) exactly as the
 * seeder prints it: legacy data, not the current API snapshot. Only the
 * fields callers read are typed; a cold boot upgrades it to tabs.
 */
export interface RetiredKnowledgeLegacySnapshot {
  version: number;
  desktops: Array<{ id: string; floating: string[] }>;
  windows: Record<
    string,
    {
      app: string;
      desktop_id: string;
      placement: string;
      route: { pathname: string; search: Record<string, unknown> };
    }
  >;
}

export interface RetiredKnowledgeWindowSeed {
  workspaceId: string;
  sessionWindowId: string;
  knowledgeWindowId: string;
  profileId?: string;
  rect?: { x: number; y: number; width: number; height: number };
}

export async function seedRetiredKnowledgeWindow(
  runtime: BrowserRuntime,
  seed: RetiredKnowledgeWindowSeed
): Promise<RetiredKnowledgeLegacySnapshot> {
  const args = [
    "--workspace",
    seed.workspaceId,
    "--session-window",
    seed.sessionWindowId,
    "--knowledge-window",
    seed.knowledgeWindowId,
  ];
  if (seed.profileId !== undefined) {
    args.push("--profile", seed.profileId);
  }
  if (seed.rect !== undefined) {
    args.push(
      "--x",
      String(seed.rect.x),
      "--y",
      String(seed.rect.y),
      "--width",
      String(seed.rect.width),
      "--height",
      String(seed.rect.height)
    );
  }
  return runLegacyWindowSeeder(runtime, args);
}

/**
 * The previous release's placements for the layout upgrade: each listed window
 * leaves its single-window tab. A snapped pair merges into one split only when
 * every other window on its desktop floats or is minimized.
 */
export interface LegacyWindowLayoutSeed {
  workspaceId: string;
  floating?: readonly string[];
  minimized?: readonly string[];
  snapped?: readonly [string, string];
  pinned?: readonly string[];
}

export async function seedLegacyWindowLayout(
  runtime: BrowserRuntime,
  seed: LegacyWindowLayoutSeed
): Promise<RetiredKnowledgeLegacySnapshot> {
  return runLegacyWindowSeeder(runtime, [
    "--workspace",
    seed.workspaceId,
    "--floating",
    (seed.floating ?? []).join(","),
    "--minimized",
    (seed.minimized ?? []).join(","),
    "--snapped",
    (seed.snapped ?? []).join(","),
    "--pinned",
    (seed.pinned ?? []).join(","),
  ]);
}

/** Browser tabs that each had a window in v0.8.14, by the place of that window. */
export interface LegacyBrowserWindowsSeed {
  workspaceId: string;
  /** Windows alone in an OS tab. The first one is on screen. */
  plain: readonly string[];
  pinned: readonly string[];
  /** The window that shares the tab which was on screen before. */
  split: string;
}

/** The id of the seeded window of a Browser tab. */
export function legacyBrowserWindowId(browserTabId: string): string {
  return `legacy-${browserTabId}`;
}

/** Leaves the home as v0.8.14 saved it: one window for each tab, and tabs that name no Browser. */
export async function seedLegacyBrowserWindows(
  runtime: BrowserRuntime,
  seed: LegacyBrowserWindowsSeed
): Promise<WindowManagerSnapshot> {
  return runLegacyWindowSeeder<WindowManagerSnapshot>(runtime, [
    "--workspace",
    seed.workspaceId,
    "--browser-plain",
    seed.plain.join(","),
    "--browser-pinned",
    seed.pinned.join(","),
    "--browser-split",
    seed.split,
  ]);
}

async function runLegacyWindowSeeder<Snapshot = RetiredKnowledgeLegacySnapshot>(
  runtime: BrowserRuntime,
  seederArgs: readonly string[]
): Promise<Snapshot> {
  if (runtime.mode !== "launch" || runtime.paths === undefined) {
    throw new Error("legacy window seeding requires a launch-mode isolated runtime");
  }

  // Client state has one writer. Seed the retired topology only after the
  // isolated daemon releases its store, then let the caller inspect raw state.
  await stopRegisteredDaemon({
    cliShim: runtime.paths.cliShim,
    homeDir: runtime.paths.homeDir,
    operatorHomeDir: runtime.paths.operatorHomeDir,
    repoRoot,
  });

  const args = [
    "run",
    "./web/e2e/fixtures/retired-knowledge-window-seeder",
    "--home",
    runtime.paths.homeDir,
    ...seederArgs,
  ];
  const { stdout } = await execFileAsync("go", args, {
    cwd: repoRoot,
    maxBuffer: 16 * 1024 * 1024,
  });
  return JSON.parse(stdout) as Snapshot;
}

export async function restartRetiredKnowledgeWindowRuntime(runtime: BrowserRuntime): Promise<void> {
  if (runtime.mode !== "launch" || runtime.paths === undefined) {
    throw new Error("retired Knowledge window restart requires a launch-mode isolated runtime");
  }
  await execFileAsync(runtime.paths.cliShim, ["daemon", "start", "-o", "json"], {
    cwd: repoRoot,
    env: buildLaunchRuntimeEnv(repoRoot, {
      ...process.env,
      COMPOZY_E2E_CLI_BIN: runtime.paths.cliShim,
      COMPOZY_HOME: runtime.paths.homeDir,
      HOME: runtime.paths.operatorHomeDir,
      PATH: prependPath(path.dirname(runtime.paths.cliShim), process.env.PATH),
    }),
    maxBuffer: 1024 * 1024,
    timeout: 90_000,
  });
}
