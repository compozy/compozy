import { chmod, mkdir, open, rename, rm } from "node:fs/promises";
import { dirname, join } from "node:path";
import { randomUUID } from "node:crypto";

import { ensurePrivateDirectory } from "./private-directory";

/**
 * Replaces a file in one step. Windows folders keep their permissions, because most callers write
 * directly in the home. The owner of a private folder calls `ensurePrivateDirectory` first.
 */
export async function writeFileAtomic(
  path: string,
  data: string | Uint8Array,
  mode: number
): Promise<void> {
  const parent = dirname(path);
  if (process.platform === "win32") await mkdir(parent, { recursive: true });
  else await ensurePrivateDirectory(parent);
  const temporary = join(parent, `.${randomUUID()}.tmp`);
  const file = await open(temporary, "wx", mode);
  let failure: unknown;
  try {
    await file.writeFile(data);
    await file.sync();
  } catch (error) {
    failure = error;
  }
  try {
    await file.close();
  } catch (error) {
    failure = failure ? new AggregateError([failure, error]) : error;
  }
  if (failure) {
    try {
      await rm(temporary, { force: true });
    } catch (cleanupError) {
      throw new AggregateError([failure, cleanupError], "The atomic write and its cleanup failed.");
    }
    throw failure;
  }
  try {
    await chmod(temporary, mode);
    await rename(temporary, path);
  } catch (error) {
    try {
      await rm(temporary, { force: true });
    } catch (cleanupError) {
      throw new AggregateError([error, cleanupError], "Atomic finalization and cleanup failed.");
    }
    throw error;
  }
}
