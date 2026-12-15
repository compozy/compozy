import { execFile } from "node:child_process";
import { existsSync } from "node:fs";
import { chmod, copyFile, mkdir, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { promisify } from "node:util";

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

export async function registerLinuxDesktop(
  executable: string,
  version: string,
  dataHome: string,
  iconSourcePath?: string,
  onIconError?: (error: unknown) => void,
  timeoutMs = LINUX_MIME_REGISTRATION_TIMEOUT_MS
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
  await promisify(execFile)(
    "xdg-mime",
    ["default", "compozyos.desktop", "x-scheme-handler/compozyos"],
    { timeout: timeoutMs, killSignal: "SIGKILL" }
  );
}
