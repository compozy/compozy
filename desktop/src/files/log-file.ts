import { appendFile, rename, rm, stat } from "node:fs/promises";

const MAXIMUM_LOG_BYTES = 1024 * 1024;

/** The file that keeps the earlier lines of a log after a rotation. */
export function rotatedLogPath(path: string): string {
  return `${path}.1`;
}

/** Appends one line to a private log. A log that would pass 1 MiB first becomes the rotated file. */
export async function appendLogLine(path: string, line: string): Promise<void> {
  let size = 0;
  try {
    size = (await stat(path)).size;
  } catch (error) {
    if (!(error instanceof Error && "code" in error && error.code === "ENOENT")) throw error;
  }
  if (size > 0 && size + Buffer.byteLength(line) > MAXIMUM_LOG_BYTES) {
    const rotated = rotatedLogPath(path);
    await rm(rotated, { force: true });
    await rename(path, rotated);
  }
  await appendFile(path, line, { encoding: "utf8", mode: 0o600 });
}
