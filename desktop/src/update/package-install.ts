import { spawn } from "node:child_process";
import { access, constants } from "node:fs/promises";
import { basename, delimiter, join } from "node:path";

/** Linux installs that update through a privileged package command. */
export type LinuxPackageType = "deb" | "pacman";

export function isLinuxPackage(type: string | undefined): type is LinuxPackageType {
  return type === "deb" || type === "pacman";
}

/**
 * Installs exactly the verified package file. electron-updater's DebUpdater runs the same
 * `dpkg -i` synchronously and, when it fails, reports success after `apt-get install -f` even
 * though the requested file was not installed; here only a zero exit of this command counts.
 */
const INSTALL_COMMANDS: Record<LinuxPackageType, (path: string) => string[]> = {
  deb: path => ["dpkg", "-i", path],
  pacman: path => ["pacman", "-U", "--noconfirm", path],
};

const STDERR_LIMIT = 4_000;

/**
 * Runs the package manager through the system password prompt and resolves only when it exits
 * with 0. The command runs asynchronously, so the window stays responsive and the update lease
 * keeps renewing while the prompt is open. `pkexec` asks through the desktop's polkit agent; a
 * host without it uses `sudo -n`, which fails at once instead of waiting for a terminal.
 */
export async function installLinuxPackage(
  type: LinuxPackageType,
  path: string,
  signal: AbortSignal,
  env: NodeJS.ProcessEnv = process.env
): Promise<void> {
  const elevate = (await onPath("pkexec", env)) ? ["pkexec"] : ["sudo", "-n"];
  const [command, ...args] = [...elevate, ...INSTALL_COMMANDS[type](path)];
  if (!command) throw new Error("The package install command is empty.");
  const label = `${command} ${INSTALL_COMMANDS[type]("")[0]}`;
  await new Promise<void>((resolve, reject) => {
    const child = spawn(command, args, { env, signal, stdio: ["ignore", "ignore", "pipe"] });
    let stderr = "";
    child.stderr?.setEncoding("utf8");
    child.stderr?.on("data", (chunk: string) => {
      stderr = (stderr + chunk).slice(-STDERR_LIMIT);
    });
    child.once("error", reject);
    child.once("close", (code, exitSignal) => {
      if (code === 0) {
        resolve();
        return;
      }
      const status =
        code === null ? `stopped by ${exitSignal ?? "a signal"}` : `exited with code ${code}`;
      const detail = stderr.trim().split("\n").at(-1)?.trim();
      reject(new Error(`Command ${label} ${status}${detail ? `: ${detail}` : ""}`));
    });
  });
}

async function onPath(program: string, env: NodeJS.ProcessEnv): Promise<boolean> {
  for (const directory of (env.PATH ?? "").split(delimiter)) {
    if (!directory) continue;
    try {
      await access(join(directory, basename(program)), constants.X_OK);
      return true;
    } catch {
      // Not in this directory.
    }
  }
  return false;
}
