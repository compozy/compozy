import { execFile } from "node:child_process";
import { promisify } from "node:util";

const execFileAsync = promisify(execFile);
let executable: Promise<string> | undefined;

/**
 * Installs the pinned Chromium in the runner's own cache and returns its path. The isolated daemon
 * has another home directory, so it cannot find that cache.
 */
export function provisionChromium(repoRoot: string): Promise<string> {
  executable ??= execFileAsync("go", ["run", "./internal/browser/driver/headless/cmd/chromium"], {
    cwd: repoRoot,
  }).then(
    ({ stdout }) => stdout.trim(),
    error => {
      executable = undefined;
      throw error;
    }
  );
  return executable;
}
