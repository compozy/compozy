import { randomUUID } from "node:crypto";
import {
  lstat,
  mkdir,
  mkdtemp,
  readdir,
  readFile,
  rename,
  rm,
  stat,
  writeFile,
} from "node:fs/promises";
import { homedir, tmpdir } from "node:os";
import { basename, join } from "node:path";

import { create as createTar } from "tar";

import { rotatedLogPath } from "../files/log-file";
import type { DiagnosticReport } from "../state/app-state";
import { publicSafeText } from "../state/public-safe-text";

// `compozy app diagnose --bundle` refuses an archive above these limits, so they must stay equal to
// the ones in internal/cli/app_diagnose_bundle_archive.go.
const MAXIMUM_LOG_BYTES = 16 * 1024;
const MAXIMUM_CONTENT_BYTES = 48 * 1024;
const REDACTED = "[redacted]";
const NON_SHAREABLE = /authorization|credential|password|secret|token|compozy\.db|sqlite/iu;

export interface DiagnosticBundleResult {
  readonly bundle_path: string;
  readonly bytes: number;
}

interface DiagnosticExportOptions {
  readonly home: string;
  readonly logs: string;
  readonly report: DiagnosticReport;
  readonly now?: Date;
}

async function readLogLines(path: string): Promise<string[]> {
  let metadata;
  try {
    metadata = await lstat(path);
  } catch (error) {
    if (error instanceof Error && "code" in error && error.code === "ENOENT") return [];
    throw error;
  }
  if (!metadata.isFile() || metadata.isSymbolicLink()) return [];
  return (await readFile(path, "utf8")).split(/\r?\n/u);
}

/** A text of a log line without home paths. Text about credentials or databases stays out. */
function shareableText(value: string, home: string): string {
  if (NON_SHAREABLE.test(value)) return "";
  let text = value;
  for (const path of [home, homedir()]) {
    if (path.length > 1) text = text.replaceAll(path, REDACTED);
  }
  return publicSafeText(text, "");
}

/** One log line as the bundle shows it, or `null` for a line of another run or an unsafe line. */
function shareableLine(line: string, home: string, bootIds: ReadonlySet<unknown>): string | null {
  let value: unknown;
  try {
    value = JSON.parse(line);
  } catch {
    return null;
  }
  if (!value || typeof value !== "object" || Array.isArray(value)) return null;
  const record = value as Record<string, unknown>;
  if (
    !bootIds.has(record.boot_id) ||
    typeof record.timestamp !== "string" ||
    !Number.isFinite(Date.parse(record.timestamp)) ||
    typeof record.level !== "string" ||
    typeof record.message !== "string"
  ) {
    return null;
  }
  const message = shareableText(record.message, home);
  if (!message) return null;
  const details: Record<string, string> = {};
  for (const name of ["error", "step", "phase", "status"]) {
    const detail = record[name];
    if (typeof detail !== "string" || !detail.trim()) continue;
    details[name] = shareableText(detail, home) || REDACTED;
  }
  return JSON.stringify({
    timestamp: new Date(record.timestamp).toISOString(),
    level: record.level.toLowerCase(),
    boot_id: record.boot_id,
    message,
    ...details,
  });
}

/** The newest shareable lines of a log, oldest first. An earlier rotation can hold the start. */
async function safeLogTail(
  path: string,
  home: string,
  bootIds: ReadonlySet<unknown>
): Promise<string> {
  const newest: string[] = [];
  let bytes = 0;
  for (const file of [path, rotatedLogPath(path)]) {
    for (const line of (await readLogLines(file)).toReversed()) {
      const shareable = shareableLine(line, home, bootIds);
      if (shareable === null) continue;
      bytes += Buffer.byteLength(shareable) + 1;
      if (bytes > MAXIMUM_LOG_BYTES) return newest.toReversed().join("");
      newest.push(`${shareable}\n`);
    }
  }
  return newest.toReversed().join("");
}

// A published archive is an operator export. Reclaim only partial archives that this exporter
// left behind after a crash. Refuse directories, symlinks and incomplete name matches.
async function expireInterruptedExports(folder: string, now: Date) {
  const partial =
    /^\.compozyos-desktop-diagnostics-\d{8}T\d{9}Z-[\da-f]{8}(?:-[\da-f]{4}){3}-[\da-f]{12}\.tar\.gz\.tmp$/u;
  const cutoff = now.getTime() - 24 * 60 * 60_000;
  for (const name of await readdir(folder)) {
    if (!partial.test(name)) continue;
    const file = join(folder, name);
    const info = await lstat(file).catch(() => undefined);
    if (info?.isFile() && info.mtimeMs < cutoff) await rm(file, { force: true });
  }
}

function bundleName(now: Date): string {
  const stamp = now.toISOString().replaceAll(/[-:.]/gu, "");
  return `compozyos-desktop-diagnostics-${stamp}-${randomUUID()}.tar.gz`;
}

export async function exportDiagnostics(
  options: DiagnosticExportOptions
): Promise<DiagnosticBundleResult> {
  const support = join(options.home, "support-bundles");
  await mkdir(support, { recursive: true, mode: 0o700 });
  await expireInterruptedExports(support, options.now ?? new Date()).catch(() => undefined);
  const staging = await mkdtemp(join(tmpdir(), "compozy-desktop-diagnostics-"));
  const name = bundleName(options.now ?? new Date());
  const output = join(support, name);
  const temporary = join(support, `.${name}.tmp`);
  try {
    const manifest = {
      schema_version: 1,
      kind: "compozyos_desktop_diagnostics",
      generated_at: (options.now ?? new Date()).toISOString(),
      report: options.report,
    };
    const manifestText = `${JSON.stringify(manifest, null, 2)}\n`;
    await writeFile(join(staging, "manifest.json"), manifestText, {
      encoding: "utf8",
      mode: 0o600,
    });
    const entries = ["manifest.json"];
    const bootIds = new Set([options.report.boot_id, options.report.previous_crash?.boot_id]);
    bootIds.delete(undefined);
    let total = Buffer.byteLength(manifestText);
    for (const source of ["desktop.log", "desktop-bootstrap.jsonl"] as const) {
      const tail = await safeLogTail(join(options.logs, source), options.home, bootIds);
      total += Buffer.byteLength(tail);
      if (!tail || total > MAXIMUM_CONTENT_BYTES) continue;
      await writeFile(join(staging, source), tail, { encoding: "utf8", mode: 0o600 });
      entries.push(source);
    }
    await createTar({ cwd: staging, file: temporary, gzip: true, portable: true }, entries);
    await rename(temporary, output);
    const metadata = await stat(output);
    return { bundle_path: output, bytes: metadata.size };
  } catch (error) {
    await rm(temporary, { force: true });
    throw new Error(`Diagnostics could not be exported to ${basename(output)}.`, { cause: error });
  } finally {
    await rm(staging, { recursive: true, force: true });
  }
}
