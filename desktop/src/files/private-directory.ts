import { chmod, mkdir } from "node:fs/promises";

import { protectWindowsDirectory } from "./windows-permissions";

/**
 * Gives the current user sole access to a folder that the app owns completely. Never use it on the
 * home: Windows then rewrites the permissions of each file below it, which includes the worktrees.
 */
export async function ensurePrivateDirectory(
  path: string,
  refreshPermissions = false
): Promise<void> {
  await mkdir(path, { recursive: true, mode: 0o700 });
  if (process.platform === "win32") await protectWindowsDirectory(path, refreshPermissions);
  else await chmod(path, 0o700);
}
