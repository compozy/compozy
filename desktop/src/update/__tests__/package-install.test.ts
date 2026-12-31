import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync } from "node:fs";
import { chmod, mkdtemp, readFile, rm, symlink, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { afterEach, describe, expect, it } from "vitest";

import { installLinuxPackage } from "../package-install";

const directories: string[] = [];

async function temporaryDirectory(prefix: string): Promise<string> {
  const directory = await mkdtemp(join(tmpdir(), prefix));
  directories.push(directory);
  return directory;
}

/** The host's own copy, link and checksum tools; the elevated script resolves them by path. */
function hostProgram(name: string): string {
  for (const directory of ["/usr/bin", "/bin"]) {
    const candidate = join(directory, name);
    if (existsSync(candidate)) return candidate;
  }
  throw new Error(`${name} is not available on this host`);
}

/**
 * A directory standing in for the system directories, passed through the explicit `directories`
 * seam: fake elevators and package managers next to the host's sh, install, sha256sum and rm.
 * `mktemp` logs the root-owned copy directory it creates so the tests can check its removal.
 */
async function fakeSystem(scripts: Record<string, string>) {
  const directory = await temporaryDirectory("compozy-package-install-");
  const log = join(directory, "calls.log");
  for (const tool of ["sh", "install", "sha256sum", "rm"]) {
    await symlink(hostProgram(tool), join(directory, tool));
  }
  const all: Record<string, string> = {
    mktemp: `made=$("${hostProgram("mktemp")}" "$@") || exit 1; echo "mktemp $made" >> "${log}"; echo "$made"`,
    ...scripts,
  };
  for (const [name, body] of Object.entries(all)) {
    const file = join(directory, name);
    // Elevators log only their own flag; the constant install script is not part of the record.
    const record =
      name === "pkexec" || name === "sudo"
        ? `echo "${name} $1" >> "${log}"`
        : name === "mktemp"
          ? ""
          : `echo "${name} $*" >> "${log}"`;
    await writeFile(file, `#!/bin/sh\n${record}\n${body}\n`);
    await chmod(file, 0o755);
  }
  const lines = async () => (await readFile(log, "utf8").catch(() => "")).trim().split("\n");
  const copyDirectory = async () =>
    (await lines()).find(line => line.startsWith("mktemp "))?.slice("mktemp ".length) ?? null;
  const calls = async () =>
    (await lines())
      .filter(line => line && !line.startsWith("mktemp "))
      .map(line =>
        line
          .replaceAll(`${directory}/`, "")
          .replace(/\/var\/tmp\/compozy-update\.[^/]+\//u, "<copy>/")
      );
  return { options: { directories: [directory] }, calls, copyDirectory };
}

/** A downloaded package in a user-writable directory, with its recorded sha256 digest. */
async function downloadedPackage(type: "deb" | "pacman" = "deb", content = "package bytes") {
  const directory = await temporaryDirectory("compozy-package-download-");
  const path = join(directory, `CompozyOS-1.1.0-linux-x64.${type}`);
  await writeFile(path, content);
  return { path, digest: `sha256:${createHash("sha256").update(content).digest("hex")}` };
}

/** A named pipe the test and a fake command use to signal each other without timing. */
async function fifo(): Promise<string> {
  const path = join(await temporaryDirectory("compozy-package-fifo-"), "pipe");
  execFileSync("mkfifo", [path]);
  return path;
}

/** Stands in for an elevator after authentication: drops its own flag and runs the command. */
const ELEVATED_RUNS = 'shift; exec "$@"';

// Invariant: root installs only a root-owned copy whose sha256 matches the recorded digest, the
// programs come from the trusted directories, only a zero exit counts as installed, and an abort
// settles only when the command really exits.
// Owner: desktop Linux package installer. Canonical suite: package-install.test.ts.
describe.skipIf(process.platform !== "linux")("installLinuxPackage", () => {
  afterEach(async () => {
    await Promise.all(directories.splice(0).map(d => rm(d, { recursive: true, force: true })));
  });

  it.each([
    [
      "deb",
      "pkexec",
      ["pkexec --disable-internal-agent", "dpkg -i <copy>/CompozyOS-1.1.0-linux-x64.deb"],
    ],
    [
      "pacman",
      "pkexec",
      [
        "pkexec --disable-internal-agent",
        "pacman -U --noconfirm <copy>/CompozyOS-1.1.0-linux-x64.pacman",
      ],
    ],
    ["deb", "sudo", ["sudo -n", "dpkg -i <copy>/CompozyOS-1.1.0-linux-x64.deb"]],
  ] as const)("Should install a verified %s copy through %s", async (type, elevator, expected) => {
    const download = await downloadedPackage(type);
    const { options, calls, copyDirectory } = await fakeSystem({
      [elevator]: ELEVATED_RUNS,
      dpkg: "exit 0",
      pacman: "exit 0",
    });
    await installLinuxPackage(
      type,
      download.path,
      download.digest,
      new AbortController().signal,
      options
    );
    expect(await calls()).toEqual(expected);
    // The root-owned copy is gone once the package manager exits.
    const copied = await copyDirectory();
    expect(copied).toMatch(/^\/var\/tmp\/compozy-update\./u);
    expect(existsSync(copied ?? "")).toBe(false);
  });

  it("Should refuse a copy whose digest differs without running dpkg", async () => {
    const download = await downloadedPackage("deb", "replaced after the check");
    const { options, calls, copyDirectory } = await fakeSystem({
      pkexec: ELEVATED_RUNS,
      dpkg: "exit 0",
    });
    const recorded = `sha256:${createHash("sha256").update("package bytes").digest("hex")}`;
    await expect(
      installLinuxPackage("deb", download.path, recorded, new AbortController().signal, options)
    ).rejects.toThrow(
      "The update package does not match the recorded digest; nothing was installed."
    );
    expect(await calls()).toEqual(["pkexec --disable-internal-agent"]);
    expect(existsSync((await copyDirectory()) ?? "")).toBe(false);
  });

  it("Should refuse a recorded digest that is not sha256 before asking", async () => {
    const download = await downloadedPackage();
    const { options, calls } = await fakeSystem({ pkexec: ELEVATED_RUNS, dpkg: "exit 0" });
    await expect(
      installLinuxPackage("deb", download.path, "sha256:abc", new AbortController().signal, options)
    ).rejects.toThrow("The recorded package digest is not a sha256 digest.");
    expect(await calls()).toEqual([]);
  });

  it.each([
    [126, "Error executing command as another user: Request dismissed"],
    [127, "Error executing command as another user: No authentication agent found."],
  ])("Should report a refused prompt (exit %s) without running dpkg", async (code, message) => {
    const download = await downloadedPackage();
    const { options, calls } = await fakeSystem({
      pkexec: `echo "${message}" >&2; exit ${code}`,
      dpkg: "exit 0",
    });
    await expect(
      installLinuxPackage(
        "deb",
        download.path,
        download.digest,
        new AbortController().signal,
        options
      )
    ).rejects.toThrow(`Command pkexec dpkg exited with code ${code}: ${message}`);
    // Each fake logs its own call; only pkexec ran, never the fake dpkg.
    expect(await calls()).toEqual(["pkexec --disable-internal-agent"]);
  });

  it("Should fail when dpkg rejects the copy even if a fallback could succeed", async () => {
    const download = await downloadedPackage();
    const { options } = await fakeSystem({
      pkexec: ELEVATED_RUNS,
      dpkg: 'echo "dpkg: dependency problems prevent configuration of compozyos" >&2; exit 1',
      "apt-get": "exit 0",
    });
    await expect(
      installLinuxPackage(
        "deb",
        download.path,
        download.digest,
        new AbortController().signal,
        options
      )
    ).rejects.toThrow("Command pkexec dpkg exited with code 1: dpkg: dependency problems");
  });

  it("Should report a sudo that needs a password when pkexec is not installed", async () => {
    const download = await downloadedPackage();
    const { options, calls } = await fakeSystem({
      sudo: 'echo "sudo: a password is required" >&2; exit 1',
      dpkg: "exit 0",
    });
    await expect(
      installLinuxPackage(
        "deb",
        download.path,
        download.digest,
        new AbortController().signal,
        options
      )
    ).rejects.toThrow("Command sudo dpkg exited with code 1: sudo: a password is required");
    expect(await calls()).toEqual(["sudo -n"]);
  });

  it("Should refuse to run when the package manager is not in a system directory", async () => {
    const download = await downloadedPackage();
    const { options } = await fakeSystem({ pkexec: ELEVATED_RUNS });
    await expect(
      installLinuxPackage(
        "deb",
        download.path,
        download.digest,
        new AbortController().signal,
        options
      )
    ).rejects.toThrow("The dpkg command is not installed.");
  });

  it("Should stop a prompt that is still waiting when the deadline passes", async () => {
    const download = await downloadedPackage();
    const ready = await fifo();
    const { options } = await fakeSystem({
      pkexec: `echo ready > "${ready}"; exec /bin/sleep 30`,
      dpkg: "exit 0",
    });
    const controller = new AbortController();
    const installing = installLinuxPackage(
      "deb",
      download.path,
      download.digest,
      controller.signal,
      options
    );
    await readFile(ready, "utf8");
    controller.abort(new Error("deadline"));
    await expect(installing).rejects.toThrow("Command pkexec dpkg stopped by SIGTERM");
  });

  it("Should wait for an authenticated install that outlives the deadline", async () => {
    // A root process ignores the desktop's signal; its real exit decides the outcome.
    const download = await downloadedPackage();
    const ready = await fifo();
    const release = await fifo();
    const { options, calls } = await fakeSystem({
      pkexec: `trap "" TERM; echo ready > "${ready}"; read line < "${release}"; ${ELEVATED_RUNS}`,
      dpkg: "exit 0",
    });
    const controller = new AbortController();
    let settled = false;
    const installing = installLinuxPackage(
      "deb",
      download.path,
      download.digest,
      controller.signal,
      options
    ).finally(() => {
      settled = true;
    });
    await readFile(ready, "utf8");
    controller.abort(new Error("deadline"));
    // The command blocks on the release pipe, so nothing can have settled yet.
    expect(settled).toBe(false);
    await writeFile(release, "go\n");
    await expect(installing).resolves.toBeUndefined();
    expect(await calls()).toContain("dpkg -i <copy>/CompozyOS-1.1.0-linux-x64.deb");
  });
});
