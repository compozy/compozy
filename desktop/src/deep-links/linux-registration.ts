import { execFile } from "node:child_process";
import { existsSync } from "node:fs";
import { chmod, copyFile, mkdir, writeFile } from "node:fs/promises";
import { join } from "node:path";

export function linuxDesktopEntry(executable: string, version: string): string {
  if (/[\r\n]/u.test(executable + version)) throw new Error("Invalid desktop entry value.");
  const quoted = executable
    .replaceAll("%", "%%")
    .replace(/[\\"`$]/gu, "\\$&")
    .replaceAll("\\", "\\\\");
  return `[Desktop Entry]\nType=Application\nName=CompozyOS\nComment=CompozyOS Electron desktop shell\nExec="${quoted}" %u\nIcon=compozyos\nTerminal=false\nCategories=Development;\nMimeType=x-scheme-handler/compozyos;\nStartupWMClass=compozyos\nX-Compozy-Version=${version}\nX-AppImage-Version=${version}\n`;
}

export function linuxDesktopIconTarget(dataHome: string): string {
  return join(dataHome, "icons", "hicolor", "512x512", "apps", "compozyos.png");
}

export const LINUX_MIME_REGISTRATION_TIMEOUT_MS = 5_000;

export interface LinuxDesktopRegistrationOptions {
  timeoutMs?: number;
  onSpawn?: (pid: number) => void;
}

export async function registerLinuxDesktop(
  executable: string,
  version: string,
  dataHome: string,
  iconSourcePath?: string,
  onIconError?: (error: unknown) => void,
  options: LinuxDesktopRegistrationOptions = {}
): Promise<void> {
  const applications = join(dataHome, "applications");
  await mkdir(applications, { recursive: true });
  await writeFile(join(applications, "compozyos.desktop"), linuxDesktopEntry(executable, version), {
    mode: 0o644,
  });
  if (iconSourcePath && existsSync(iconSourcePath)) {
    try {
      const iconTarget = linuxDesktopIconTarget(dataHome);
      await mkdir(join(dataHome, "icons", "hicolor", "512x512", "apps"), { recursive: true });
      await copyFile(iconSourcePath, iconTarget);
      await chmod(iconTarget, 0o644);
    } catch (error) {
      // Dock icon installation is best-effort and must never block URI handler registration.
      onIconError?.(error);
    }
  }
  const timeout = options.timeoutMs ?? LINUX_MIME_REGISTRATION_TIMEOUT_MS;
  await new Promise<void>((resolve, reject) => {
    const child = execFile(
      "xdg-mime",
      ["default", "compozyos.desktop", "x-scheme-handler/compozyos"],
      { timeout, killSignal: "SIGKILL" },
      error => {
        if (error) reject(error);
        else resolve();
      }
    );
    if (child.pid !== undefined) {
      options.onSpawn?.(child.pid);
    }
  });
}
