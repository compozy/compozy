import { access, chmod, copyFile, mkdir, rename, rm } from "node:fs/promises";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { runCommand } from "./process";

const electronDir = dirname(fileURLToPath(import.meta.url));
const desktopRoot = resolve(electronDir, "../..");
const repositoryRoot = resolve(desktopRoot, "..");
const fixtureCacheDir = join(desktopRoot, ".artifacts", "e2e-go-fixtures");
const executableSuffix = process.platform === "win32" ? ".exe" : "";

const inFlightBuilds = new Map<string, Promise<string>>();

function sanitizeCacheKey(value: string): string {
  return value.replace(/[^0-9A-Za-z._-]/gu, "_");
}

async function fileExists(path: string): Promise<boolean> {
  try {
    await access(path);
    return true;
  } catch {
    return false;
  }
}

async function ensureCachedGoBinary(
  cacheName: string,
  buildArgs: (outputPath: string) => readonly string[],
  errorLabel: string
): Promise<string> {
  const cachedPath = join(fixtureCacheDir, `${sanitizeCacheKey(cacheName)}${executableSuffix}`);
  if (await fileExists(cachedPath)) return cachedPath;

  const existing = inFlightBuilds.get(cachedPath);
  if (existing) return await existing;

  const buildPromise = (async () => {
    await mkdir(fixtureCacheDir, { recursive: true, mode: 0o700 });
    const stagedPath = join(
      fixtureCacheDir,
      `${sanitizeCacheKey(cacheName)}.tmp-${process.pid}-${Date.now()}${executableSuffix}`
    );
    try {
      // Always compile with the runner's real process.env so Go reuses its warm
      // GOCACHE/GOMODCACHE rather than rebuilding under an isolated test HOME.
      const build = await runCommand("go", [...buildArgs(stagedPath)], {
        cwd: repositoryRoot,
        env: process.env,
      });
      if (build.exitCode !== 0) {
        throw new Error(build.stderr.trim() || `${errorLabel} build failed.`);
      }
      if (process.platform !== "win32") await chmod(stagedPath, 0o700);
      try {
        await rename(stagedPath, cachedPath);
      } catch (renameError) {
        if (await fileExists(cachedPath)) {
          await rm(stagedPath, { force: true }).catch(() => {});
          return cachedPath;
        }
        throw renameError;
      }
      return cachedPath;
    } catch (error) {
      await rm(stagedPath, { force: true }).catch(() => {});
      throw error;
    }
  })();

  inFlightBuilds.set(cachedPath, buildPromise);
  try {
    return await buildPromise;
  } finally {
    inFlightBuilds.delete(cachedPath);
  }
}

async function copyExecutable(sourcePath: string, outputPath: string): Promise<void> {
  await mkdir(dirname(outputPath), { recursive: true, mode: 0o700 });
  await copyFile(sourcePath, outputPath);
  if (process.platform !== "win32") await chmod(outputPath, 0o700);
}

/** Clears cached Go fixture binaries at the start of a Playwright run so edits never go stale. */
export async function resetGoFixtureCache(): Promise<void> {
  inFlightBuilds.clear();
  await rm(fixtureCacheDir, { recursive: true, force: true });
}

export async function installAcpMockDriver(outputPath: string): Promise<void> {
  const cached = await ensureCachedGoBinary(
    "acpmock-driver",
    target => ["build", "-o", target, "./internal/testutil/acpmock/cmd/acpmock-driver"],
    "ACP provider fixture"
  );
  await copyExecutable(cached, outputPath);
}

export async function ensureAppStageBinary(): Promise<string> {
  return await ensureCachedGoBinary(
    "appstage",
    target => ["build", "-tags", "e2e", "-o", target, "./desktop/e2e/fixtures/appstage"],
    "App stage fixture"
  );
}

export async function installRuntimeUpdateCoordinator(outputPath: string): Promise<void> {
  const cached = await ensureCachedGoBinary(
    "runtimeupdate",
    target => ["build", "-tags", "e2e", "-o", target, "./desktop/e2e/fixtures/runtimeupdate"],
    "Update coordinator fixture"
  );
  await copyExecutable(cached, outputPath);
}

export async function installRuntimeFixture(outputPath: string, version: string): Promise<void> {
  const ldflags = [
    `-X github.com/compozy/compozy/internal/version.Version=${version}`,
    "-X github.com/compozy/compozy/internal/version.Commit=e2e",
    "-X github.com/compozy/compozy/internal/version.BuildDate=2026-08-16T00:00:00Z",
    "-X github.com/compozy/compozy/internal/version.MinAppVersion=0.0.0",
  ].join(" ");
  // The version-skew fixture needs the earlier Forge manifest. Typed inputs require 0.7.9.
  const overlay =
    version === "0.3.0-beta.1"
      ? ["-overlay=desktop/e2e/fixtures/runtime-0.3.0-beta.1/overlay.json"]
      : [];
  const cached = await ensureCachedGoBinary(
    `compozy-${version}`,
    target => [
      "build",
      ...overlay,
      "-trimpath",
      "-ldflags",
      ldflags,
      "-o",
      target,
      "./cmd/compozy",
    ],
    `Runtime fixture (${version})`
  );
  await copyExecutable(cached, outputPath);
}
