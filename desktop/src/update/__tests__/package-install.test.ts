import { execFileSync } from "node:child_process";
import { chmod, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { afterEach, describe, expect, it } from "vitest";

import { installLinuxPackage } from "../package-install";

const directories: string[] = [];

/**
 * A directory holding only the given shell scripts, passed through the explicit `directories`
 * seam so the real spawn path runs without root and a host pkexec or sudo never runs.
 */
async function fakeSystem(scripts: Record<string, string>) {
  const directory = await mkdtemp(join(tmpdir(), "compozy-package-install-"));
  directories.push(directory);
  const log = join(directory, "calls.log");
  for (const [name, body] of Object.entries(scripts)) {
    const file = join(directory, name);
    await writeFile(file, `#!/bin/sh\necho "${name} $*" >> "${log}"\n${body}\n`);
    await chmod(file, 0o755);
  }
  const calls = async () =>
    (await readFile(log, "utf8").catch(() => ""))
      .trim()
      .split("\n")
      .filter(Boolean)
      .map(line => line.replaceAll(`${directory}/`, ""));
  return { options: { directories: [directory] }, calls };
}

/** A named pipe the test and a fake command use to signal each other without timing. */
async function fifo(): Promise<string> {
  const directory = await mkdtemp(join(tmpdir(), "compozy-package-fifo-"));
  directories.push(directory);
  const path = join(directory, "pipe");
  execFileSync("mkfifo", [path]);
  return path;
}

/** Stands in for pkexec after authentication: drops its own flag and runs the program. */
const PKEXEC_RUNS = 'shift; exec "$@"';

// Invariant: only a zero exit of the privileged package command for the verified file counts as
// installed, the programs come from the trusted directories, and an abort settles only when the
// command really exits.
// Owner: desktop Linux package installer. Canonical suite: package-install.test.ts.
describe.skipIf(process.platform !== "linux")("installLinuxPackage", () => {
  afterEach(async () => {
    await Promise.all(directories.splice(0).map(d => rm(d, { recursive: true, force: true })));
  });

  it.each([
    [
      "deb",
      [
        "pkexec --disable-internal-agent dpkg -i /tmp/CompozyOS-1.1.0-linux-x64.deb",
        "dpkg -i /tmp/CompozyOS-1.1.0-linux-x64.deb",
      ],
    ],
    [
      "pacman",
      [
        "pkexec --disable-internal-agent pacman -U --noconfirm /tmp/CompozyOS-1.1.0-linux-x64.pacman",
        "pacman -U --noconfirm /tmp/CompozyOS-1.1.0-linux-x64.pacman",
      ],
    ],
  ] as const)("Should install the %s file through pkexec", async (type, expected) => {
    const { options, calls } = await fakeSystem({
      pkexec: PKEXEC_RUNS,
      dpkg: "exit 0",
      pacman: "exit 0",
    });
    const file = `/tmp/CompozyOS-1.1.0-linux-x64.${type}`;
    await installLinuxPackage(type, file, new AbortController().signal, options);
    expect(await calls()).toEqual(expected);
  });

  it.each([
    [126, "Error executing command as another user: Request dismissed"],
    [127, "Error executing command as another user: No authentication agent found."],
  ])("Should report a refused prompt (exit %s) without running dpkg", async (code, message) => {
    const { options, calls } = await fakeSystem({
      pkexec: `echo "${message}" >&2; exit ${code}`,
      dpkg: "exit 0",
    });
    await expect(
      installLinuxPackage("deb", "/tmp/a.deb", new AbortController().signal, options)
    ).rejects.toThrow(`Command pkexec dpkg exited with code ${code}: ${message}`);
    // Each fake logs its own call; only pkexec ran, never the fake dpkg.
    expect(await calls()).toEqual(["pkexec --disable-internal-agent dpkg -i /tmp/a.deb"]);
  });

  it("Should fail when dpkg rejects the file even if a fallback could succeed", async () => {
    const { options } = await fakeSystem({
      pkexec: PKEXEC_RUNS,
      dpkg: 'echo "dpkg: dependency problems prevent configuration of compozyos" >&2; exit 1',
      "apt-get": "exit 0",
    });
    await expect(
      installLinuxPackage("deb", "/tmp/a.deb", new AbortController().signal, options)
    ).rejects.toThrow("Command pkexec dpkg exited with code 1: dpkg: dependency problems");
  });

  it("Should use non-interactive sudo when pkexec is not installed", async () => {
    const { options, calls } = await fakeSystem({
      sudo: 'echo "sudo: a password is required" >&2; exit 1',
      dpkg: "exit 0",
    });
    await expect(
      installLinuxPackage("deb", "/tmp/a.deb", new AbortController().signal, options)
    ).rejects.toThrow("Command sudo dpkg exited with code 1: sudo: a password is required");
    expect(await calls()).toEqual(["sudo -n dpkg -i /tmp/a.deb"]);
  });

  it("Should refuse to run when the package manager is not in a system directory", async () => {
    const { options } = await fakeSystem({ pkexec: PKEXEC_RUNS });
    await expect(
      installLinuxPackage("deb", "/tmp/a.deb", new AbortController().signal, options)
    ).rejects.toThrow("The dpkg command is not installed.");
  });

  it("Should stop a prompt that is still waiting when the deadline passes", async () => {
    const ready = await fifo();
    const { options } = await fakeSystem({
      pkexec: `echo ready > "${ready}"; exec /bin/sleep 30`,
      dpkg: "exit 0",
    });
    const controller = new AbortController();
    const installing = installLinuxPackage("deb", "/tmp/a.deb", controller.signal, options);
    await readFile(ready, "utf8");
    controller.abort(new Error("deadline"));
    await expect(installing).rejects.toThrow("Command pkexec dpkg stopped by SIGTERM");
  });

  it("Should wait for an authenticated install that outlives the deadline", async () => {
    // A root process ignores the desktop's signal; its real exit decides the outcome.
    const ready = await fifo();
    const release = await fifo();
    const { options, calls } = await fakeSystem({
      pkexec: `trap "" TERM; echo ready > "${ready}"; read line < "${release}"; ${PKEXEC_RUNS}`,
      dpkg: "exit 0",
    });
    const controller = new AbortController();
    let settled = false;
    const installing = installLinuxPackage("deb", "/tmp/a.deb", controller.signal, options).finally(
      () => {
        settled = true;
      }
    );
    await readFile(ready, "utf8");
    controller.abort(new Error("deadline"));
    // The command blocks on the release pipe, so nothing can have settled yet.
    expect(settled).toBe(false);
    await writeFile(release, "go\n");
    await expect(installing).resolves.toBeUndefined();
    expect(await calls()).toContain("dpkg -i /tmp/a.deb");
  });
});
