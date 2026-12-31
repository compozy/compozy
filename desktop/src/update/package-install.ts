import { spawn } from "node:child_process";
import { access, constants } from "node:fs/promises";
import { join } from "node:path";

/** Linux installs that update through a privileged package command. */
export type LinuxPackageType = "deb" | "pacman";

export function isLinuxPackage(type: string | undefined): type is LinuxPackageType {
  return type === "deb" || type === "pacman";
}

/**
 * Where the elevator, the shell tools and the package managers are looked up. The inherited
 * `PATH` is never used: a writable directory early in it could substitute a program run as root.
 */
const SYSTEM_DIRECTORIES: readonly string[] = ["/usr/bin", "/usr/sbin", "/bin", "/sbin"];

/** The environment of the privileged command; English output keeps the journaled error stable. */
const COMMAND_ENV = { PATH: "/usr/sbin:/usr/bin:/sbin:/bin", LC_ALL: "C" };

/**
 * Installs exactly the verified package file. electron-updater's DebUpdater runs the same
 * `dpkg -i` synchronously and, when it fails, reports success after `apt-get install -f` even
 * though the requested file was not installed; here only a zero exit of this command counts.
 */
const INSTALL_COMMANDS: Record<LinuxPackageType, { tool: string; args: readonly string[] }> = {
  deb: { tool: "dpkg", args: ["-i"] },
  pacman: { tool: "pacman", args: ["-U", "--noconfirm"] },
};

/** The exit status the install script uses when the copied package fails its digest check. */
const DIGEST_MISMATCH_EXIT = 65;

/**
 * Runs as root. The downloaded package sits in a directory its user can write, so a process of
 * that user could replace it after the digest check and before the package manager reads it.
 * The script copies it into a fresh root-owned directory, verifies the copy's sha256, installs
 * that copy and removes it. Every value arrives as a positional argument, never as script text.
 */
const INSTALL_SCRIPT = [
  "set -eu",
  "src=$1 digest=$2 mktemp=$3 install=$4 sha256sum=$5 rm=$6 tool=$7",
  "shift 7",
  'dir=$("$mktemp" -d /var/tmp/compozy-update.XXXXXXXXXX)',
  'trap \'"$rm" -rf "$dir"\' EXIT',
  'copy="$dir/${src##*/}"',
  '"$install" -m 0600 "$src" "$copy"',
  'sum=$("$sha256sum" "$copy")',
  'if [ "${sum%% *}" != "$digest" ]; then',
  '  echo "compozy: package digest mismatch" >&2',
  `  exit ${DIGEST_MISMATCH_EXIT}`,
  "fi",
  '"$tool" "$@" "$copy"',
].join("\n");

const SCRIPT_TOOLS = ["mktemp", "install", "sha256sum", "rm"] as const;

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
  digest: string,
  signal: AbortSignal,
  options: LinuxPackageInstallOptions = {}
): Promise<void> {
  signal.throwIfAborted();
  const sha256 = /^sha256:([0-9a-f]{64})$/u.exec(digest.trim().toLowerCase())?.[1];
  if (!sha256) throw new Error("The recorded package digest is not a sha256 digest.");
  const directories = options.directories ?? SYSTEM_DIRECTORIES;
  const install = INSTALL_COMMANDS[type];
  const shell = await requireProgram("sh", directories);
  const scriptPrograms: string[] = [];
  for (const name of [...SCRIPT_TOOLS, install.tool]) {
    scriptPrograms.push(await requireProgram(name, directories));
  }
  const pkexec = await systemProgram("pkexec", directories);
  const sudo = pkexec ? null : await systemProgram("sudo", directories);
  const elevate = pkexec ? [pkexec, "--disable-internal-agent"] : sudo ? [sudo, "-n"] : null;
  const [command, ...elevateArgs] = elevate ?? [];
  if (!command) throw new Error("Neither pkexec nor sudo is installed.");
  const label = `${pkexec ? "pkexec" : "sudo"} ${install.tool}`;
  const args = [
    ...elevateArgs,
    shell,
    "-c",
    INSTALL_SCRIPT,
    "sh",
    path,
    sha256,
    ...scriptPrograms,
    ...install.args,
  ];
  signal.throwIfAborted();
  await runElevated(command, args, label, signal);
}

async function runElevated(
  command: string,
  args: readonly string[],
  label: string,
  signal: AbortSignal
): Promise<void> {
  await new Promise<void>((resolve, reject) => {
    const child = spawn(command, args, {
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
      if (code === DIGEST_MISMATCH_EXIT && stderr.includes("compozy: package digest mismatch")) {
        reject(
          new Error("The update package does not match the recorded digest; nothing was installed.")
        );
        return;
      }
      const status =
        code === null ? `stopped by ${exitSignal ?? "a signal"}` : `exited with code ${code}`;
      const detail = stderr.trim().split("\n").at(-1)?.trim();
      reject(new Error(`Command ${label} ${status}${detail ? `: ${detail}` : ""}`));
    });
  });
}

async function requireProgram(name: string, directories: readonly string[]): Promise<string> {
  const program = await systemProgram(name, directories);
  if (!program) throw new Error(`The ${name} command is not installed.`);
  return program;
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
