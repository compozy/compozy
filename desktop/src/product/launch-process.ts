import type { ChildProcess, SpawnOptions } from "node:child_process";

/** How long the Linux `gtk-launch` fallback may take to report a broken desktop entry. */
export const LAUNCHER_EXIT_TIMEOUT_MS = 5_000;

export type Spawner = (command: string, args: string[], options: SpawnOptions) => ChildProcess;

interface LaunchOptions {
  executable: string;
  args: string[];
  env: NodeJS.ProcessEnv;
  cwd?: string;
  /** Wait for the launcher's exit status (bounded) instead of returning at `spawn`. */
  awaitExit: boolean;
  /** The error to report when the process does not start or its awaited exit fails. */
  failed: () => Error;
}

/**
 * Starts a detached program without a shell. It spawns synchronously, so a caller can enter it
 * straight after the final target check.
 */
export async function launchProcess(spawn: Spawner, options: LaunchOptions): Promise<void> {
  await new Promise<void>((resolve, reject) => {
    let child: ChildProcess;
    try {
      child = spawn(options.executable, options.args, {
        shell: false,
        detached: true,
        stdio: "ignore",
        env: options.env,
        windowsHide: false,
        ...(options.cwd === undefined ? {} : { cwd: options.cwd }),
      });
    } catch {
      reject(options.failed());
      return;
    }
    // Stays attached: an `error` after launch must not crash main, and is not tracked.
    child.on("error", () => reject(options.failed()));
    child.once("spawn", () => {
      child.unref();
      if (!options.awaitExit) {
        resolve();
        return;
      }
      // A launcher still running after the bound is treated as opened.
      const timer = setTimeout(resolve, LAUNCHER_EXIT_TIMEOUT_MS);
      child.once("exit", code => {
        clearTimeout(timer);
        if (code === 0) resolve();
        else reject(options.failed());
      });
    });
  });
}
