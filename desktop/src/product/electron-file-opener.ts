import { spawn } from "node:child_process";
import { constants } from "node:fs";
import { open, realpath, stat } from "node:fs/promises";
import { homedir, userInfo } from "node:os";

import { dialog, shell } from "electron";

import { ElectronFileOpener, type FileOpener } from "./file-opener";
import { isExecutableFile, resolveLoginShellPath, runBoundedCommand } from "./login-shell-path";

function accountShell(): string | null {
  try {
    return userInfo().shell;
  } catch {
    return null;
  }
}

/** Never blocks on a FIFO that replaced the checked file; Windows has no such flag, which is 0. */
const HEAD_FLAGS = constants.O_RDONLY | constants.O_NONBLOCK;

async function readHead(path: string, length: number): Promise<Uint8Array> {
  const file = await open(path, HEAD_FLAGS);
  try {
    const { buffer, bytesRead } = await file.read(new Uint8Array(length), 0, length, 0);
    return buffer.subarray(0, bytesRead);
  } finally {
    await file.close();
  }
}

/** Wires the opener to Electron's native dialog and the real process, fs, and fetch boundaries. */
export function createElectronFileOpener(options: {
  origin: () => string | null;
  log: (message: string, fields: Record<string, unknown>) => void;
}): FileOpener {
  return new ElectronFileOpener({
    showItemInFolder: path => shell.showItemInFolder(path),
    openPath: async path => await shell.openPath(path),
    readHead,
    platform: process.platform,
    homedir,
    env: process.env,
    fs: { realpath, stat },
    showMessageBox: async (window, messageBox) =>
      window
        ? await dialog.showMessageBox(window, messageBox)
        : await dialog.showMessageBox(messageBox),
    origin: options.origin,
    fetch: async (input, init) => await fetch(input, init),
    spawn,
    run: runBoundedCommand,
    loginShellPath: async () =>
      await resolveLoginShellPath({
        env: process.env,
        accountShell,
        run: runBoundedCommand,
        isExecutable: isExecutableFile,
        defaultShell: process.platform === "darwin" ? "/bin/zsh" : "/bin/sh",
      }),
    isExecutable: isExecutableFile,
    log: options.log,
  });
}
