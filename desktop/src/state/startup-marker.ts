import { rmSync, writeFileSync } from "node:fs";
import { lstat, readFile, rm } from "node:fs/promises";

import { writeFileAtomic } from "../files/atomic-write";

const MAXIMUM_MARKER_BYTES = 4 * 1024;

export interface StartupMarker {
  readonly boot_id: string;
  readonly boot_phase: string;
  readonly started_at: string;
}

function validMarker(value: unknown): value is StartupMarker {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const marker = value as Record<string, unknown>;
  return (
    typeof marker.boot_id === "string" &&
    marker.boot_id.trim() !== "" &&
    typeof marker.boot_phase === "string" &&
    marker.boot_phase.trim() !== "" &&
    typeof marker.started_at === "string" &&
    Number.isFinite(Date.parse(marker.started_at))
  );
}

export async function readStartupMarker(path: string): Promise<StartupMarker | null> {
  let metadata;
  try {
    metadata = await lstat(path);
  } catch (error) {
    if (error instanceof Error && "code" in error && error.code === "ENOENT") return null;
    throw error;
  }
  if (!metadata.isFile() || metadata.isSymbolicLink() || metadata.size > MAXIMUM_MARKER_BYTES) {
    return null;
  }
  let value: unknown;
  try {
    value = JSON.parse(await readFile(path, "utf8"));
  } catch {
    return null;
  }
  if (!validMarker(value)) return null;
  // A publication can finish after Windows sends session-end. Ignore only that exact boot.
  const ended = await readFile(path + ".ended", "utf8").catch(() => undefined);
  return ended === value.boot_id ? null : value;
}

export async function writeStartupMarker(path: string, marker: StartupMarker): Promise<void> {
  await writeFileAtomic(path, `${JSON.stringify(marker)}\n`, 0o600);
}

export async function removeStartupMarker(path: string): Promise<void> {
  await rm(path, { force: true });
}

/** Windows can end the process as soon as this notification returns. */
export function markWindowsSessionEnd(path: string, bootID: string): void {
  const receipt = path + ".ended";
  rmSync(receipt, { force: true });
  writeFileSync(receipt, bootID, { mode: 0o600, flag: "wx" });
  rmSync(path, { force: true });
}
