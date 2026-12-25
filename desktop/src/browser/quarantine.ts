import { execFile } from "node:child_process";
import { randomUUID } from "node:crypto";

/**
 * Tells macOS that a file came from the Internet. Gatekeeper checks only a file with this mark, and
 * Electron does not set it. `LSFileQuarantineEnabled` would mark each file that the app writes.
 */
export async function quarantine(path: string): Promise<void> {
  if (process.platform !== "darwin") return;
  const seconds = Math.floor(Date.now() / 1000).toString(16);
  const mark = ["0081", seconds, "CompozyOS", randomUUID().toUpperCase()].join(";");
  await new Promise<void>((resolve, reject) => {
    execFile(
      "/usr/bin/xattr",
      ["-w", "com.apple.quarantine", mark, path],
      { timeout: 10_000 },
      error => {
        // The message of the command contains the name of the file, and the log must not have it.
        if (error)
          reject(
            new Error(`Could not mark a download (${error.code ?? error.signal ?? "unknown"}).`)
          );
        else resolve();
      }
    );
  });
}
