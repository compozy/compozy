import { basename } from "node:path";

import type { AppOperationState } from "./operation-contract";

function normalizedVersion(version: string): string {
  return version.trim().replace(/^v/u, "");
}

/** Reports whether a feed version is the release the daemon recorded for this operation. */
export function isRecordedVersion(version: string, operation: AppOperationState): boolean {
  return normalizedVersion(version) === normalizedVersion(operation.to_version);
}

export function recordedUpdateAsset(
  updateInfo: { readonly version: string; readonly files: readonly { readonly url: string }[] },
  operation: AppOperationState
): string {
  if (!isRecordedVersion(updateInfo.version, operation)) {
    throw new Error("The update feed does not match the recorded app release.");
  }
  const recordedAsset = operation.asset.trim();
  if (!updateInfo.files.some(file => basename(file.url) === recordedAsset)) {
    throw new Error("The update feed does not contain the recorded app asset.");
  }
  return recordedAsset;
}

/**
 * A deb, pacman or rpm install refused by the system: the password prompt was dismissed, no
 * polkit agent answered, or `sudo` had no terminal. The shell was never torn down, so the app
 * keeps running on its current version.
 */
export class PackageInstallError extends Error {
  constructor(cause: unknown) {
    const reason = cause instanceof Error ? cause.message : String(cause);
    super(withoutHostPaths(reason), { cause });
    this.name = "PackageInstallError";
  }
}

/** Keeps the file name of each absolute path, so a journaled error names no host directory. */
export function withoutHostPaths(message: string): string {
  return message.replace(/(?<![\w:/.~])\/[^\s'"]+/gu, path => basename(path));
}

/**
 * Reports whether an update error, or any error it aggregates or wraps, is a refused package
 * install. A refusal whose outcome could not be journaled must still keep the app running.
 */
export function isPackageInstallRefusal(error: unknown, depth = 0): boolean {
  if (error instanceof PackageInstallError) return true;
  if (!(error instanceof Error) || depth > 4) return false;
  if (error instanceof AggregateError) {
    return error.errors.some(inner => isPackageInstallRefusal(inner, depth + 1));
  }
  return isPackageInstallRefusal(error.cause, depth + 1);
}
