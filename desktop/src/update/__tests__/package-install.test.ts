import { chmod, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { afterEach, describe, expect, it } from "vitest";

import { installLinuxPackage } from "../package-install";

const directories: string[] = [];

/** A PATH holding only the given shell scripts, so the real spawn path runs without root. */
async function fakePath(scripts: Record<string, string>): Promise<{ path: string; log: string }> {
  const directory = await mkdtemp(join(tmpdir(), "compozy-package-install-"));
  directories.push(directory);
  const log = join(directory, "calls.log");
  for (const [name, body] of Object.entries(scripts)) {
    const file = join(directory, name);
    await writeFile(file, `#!/bin/sh\necho "${name} $*" >> "${log}"\n${body}\n`);
    await chmod(file, 0o755);
  }
  // Only the fakes: a host pkexec or sudo must never run.
  return { path: directory, log };
}

// Invariant: only a zero exit of the privileged package command for the verified file counts as
// installed; the prompt runs asynchronously and its refusal names the command and its error.
// Owner: desktop Linux package installer. Canonical suite: package-install.test.ts.
describe.skipIf(process.platform !== "linux")("installLinuxPackage", () => {
  afterEach(async () => {
    await Promise.all(directories.splice(0).map(d => rm(d, { recursive: true, force: true })));
  });

  it.each([
    ["deb", "pkexec dpkg -i /tmp/CompozyOS-1.1.0-linux-x64.deb"],
    ["pacman", "pkexec pacman -U --noconfirm /tmp/CompozyOS-1.1.0-linux-x64.pacman"],
  ] as const)("Should install the %s file through pkexec", async (type, call) => {
    const { path, log } = await fakePath({ pkexec: 'exec "$@"', dpkg: "exit 0", pacman: "exit 0" });
    const file = `/tmp/CompozyOS-1.1.0-linux-x64.${type}`;
    await installLinuxPackage(type, file, new AbortController().signal, { PATH: path });
    expect((await readFile(log, "utf8")).split("\n")[0]).toBe(call);
  });

  it("Should report a dismissed prompt without running the package manager", async () => {
    const { path, log } = await fakePath({
      pkexec: 'echo "Error executing command as another user: Request dismissed" >&2; exit 126',
      dpkg: "exit 0",
    });
    await expect(
      installLinuxPackage("deb", "/tmp/a.deb", new AbortController().signal, { PATH: path })
    ).rejects.toThrow(
      "Command pkexec dpkg exited with code 126: Error executing command as another user: Request dismissed"
    );
    // Each fake logs its own call; only pkexec ran, never the fake dpkg.
    const calls = (await readFile(log, "utf8")).trim().split("\n");
    expect(calls).toEqual(["pkexec dpkg -i /tmp/a.deb"]);
  });

  it("Should fail when dpkg rejects the file even if a fallback could succeed", async () => {
    const { path } = await fakePath({
      pkexec: 'exec "$@"',
      dpkg: 'echo "dpkg: dependency problems prevent configuration of compozyos" >&2; exit 1',
      "apt-get": "exit 0",
    });
    await expect(
      installLinuxPackage("deb", "/tmp/a.deb", new AbortController().signal, { PATH: path })
    ).rejects.toThrow("Command pkexec dpkg exited with code 1: dpkg: dependency problems");
  });

  it("Should use non-interactive sudo when no graphical prompt exists", async () => {
    const { path, log } = await fakePath({
      sudo: 'echo "sudo: a password is required" >&2; exit 1',
    });
    await expect(
      installLinuxPackage("deb", "/tmp/a.deb", new AbortController().signal, { PATH: path })
    ).rejects.toThrow("Command sudo dpkg exited with code 1: sudo: a password is required");
    expect(await readFile(log, "utf8")).toContain("sudo -n dpkg -i /tmp/a.deb");
  });

  it("Should stop a prompt that outlives its deadline", async () => {
    const { path } = await fakePath({ pkexec: "exec /bin/sleep 30" });
    const controller = new AbortController();
    const installing = installLinuxPackage("deb", "/tmp/a.deb", controller.signal, { PATH: path });
    controller.abort(new Error("deadline"));
    await expect(installing).rejects.toThrow();
  });
});
