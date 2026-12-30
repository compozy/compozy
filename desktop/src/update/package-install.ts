import { spawn } from "node:child_process";
import { access, constants } from "node:fs/promises";
import { join } from "node:path";

/** Linux installs that update through a privileged package command. */
export type LinuxPackageType = "deb" | "pacman";

export function isLinuxPackage(type: string | undefined): type is LinuxPackageType {
  return type === "deb" || type === "pacman";
}

/**
 * Where the elevator and package managers are looked up. The inherited `PATH` is never used: a
 * writable directory early in it could substitute the program that runs as root.
 */
const SYSTEM_DIRECTORIES: readonly string[] = ["/usr/bin", "/usr/sbin", "/bin", "/sbin"];

/** The environment of the privileged command; English output keeps the journaled error stable. */
const COMMAND_ENV = { PATH: "/usr/sbin:/usr/bin:/sbin:/bin", LC_ALL: "C" };

/**
 * Installs exactly the verified package file. electron-updater's DebUpdater runs the same
 * `dpkg -i` synchronously and, when it fails, reports success after `apt-get install -f` even
 * though the requested file was not installed; here only a zero exit of this command counts.
 */
const INSTALL_COMMANDS: Record<
  LinuxPackageType,
  { tool: string; args: (path: string) => string[] }
> = {
  deb: { tool: "dpkg", args: path => ["-i", path] },
  pacman: { tool: "pacman", args: path => ["-U", "--noconfirm", path] },
};

const STDERR_LIMIT = 4_000;

export interface LinuxPackageInstallOptions {
  /** Test seam: the directories searched instead of the system directories. */
  readonly directories?: readonly string[];
}

/**
 * Runs the package manager through the system password prompt and settles only when that process
 * exits, with success only for a zero exit.
 *
 * `pkexec --disable-internal-agent` asks through the desktop's polkit agent and fails at once
 * without one, never on a terminal. A host without pkexec uses `sudo -n`, which works only with
 * passwordless sudo. An abort signals the command but still waits for it: once authenticated it
 * runs as root, may ignore the signal, and its real exit is the outcome.
 */
export async function installLinuxPackage(
  type: LinuxPackageType,
  path: string,
  signal: AbortSignal,
  options: LinuxPackageInstallOptions = {}
): Promise<void> {
  signal.throwIfAborted();
  const directories = options.directories ?? SYSTEM_DIRECTORIES;
  const install = INSTALL_COMMANDS[type];
  const tool = await systemProgram(install.tool, directories);
  if (!tool) throw new Error(`The ${install.tool} command is not installed.`);
  const pkexec = await systemProgram("pkexec", directories);
  const sudo = pkexec ? null : await systemProgram("sudo", directories);
  const elevate = pkexec ? [pkexec, "--disable-internal-agent"] : sudo ? [sudo, "-n"] : null;
  if (!elevate) throw new Error("Neither pkexec nor sudo is installed.");
  const [command, ...elevateArgs] = elevate;
  if (!command) throw new Error("The package install command is empty.");
  const label = `${pkexec ? "pkexec" : "sudo"} ${install.tool}`;
  signal.throwIfAborted();

  await new Promise<void>((resolve, reject) => {
    const child = spawn(command, [...elevateArgs, tool, ...install.args(path)], {
      env: COMMAND_ENV,
      stdio: ["ignore", "ignore", "pipe"],
    });
    let stderr = "";
    const stop = () => {
      // An authenticated root process refuses the signal; its exit still settles the install.
      child.kill("SIGTERM");
    };
    signal.addEventListener("abort", stop, { once: true });
    child.stderr?.setEncoding("utf8");
    child.stderr?.on("data", (chunk: string) => {
      stderr = (stderr + chunk).slice(-STDERR_LIMIT);
    });
    child.on("error", error => {
      // A refused kill also reports here; only a command that never started settles.
      if (child.pid === undefined) {
        signal.removeEventListener("abort", stop);
        reject(error);
      }
    });
    child.once("close", (code, exitSignal) => {
      signal.removeEventListener("abort", stop);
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

async function systemProgram(name: string, directories: readonly string[]): Promise<string | null> {
  for (const directory of directories) {
    const candidate = join(directory, name);
    try {
      await access(candidate, constants.X_OK);
      return candidate;
    } catch {
      // Not in this directory.
    }
  }
  return null;
}
