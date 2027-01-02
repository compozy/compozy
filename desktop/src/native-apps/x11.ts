import { execFile } from "node:child_process";
import { open, realpath } from "node:fs/promises";
import { promisify } from "node:util";

import type { Fields } from "./bounded-service";

export function environmentRefusal(env: NodeJS.ProcessEnv) {
  if (
    env.WAYLAND_DISPLAY !== undefined ||
    env.WAYLAND_SOCKET !== undefined ||
    env.XDG_SESSION_TYPE !== "x11" ||
    !env.DISPLAY
  )
    return "unsupported_platform";
  if (env.SSH_CONNECTION || env.SSH_CLIENT || env.SSH_TTY || !/^:\d+(?:\.\d+)?$/u.test(env.DISPLAY))
    return "remote_session";
  // GNOME Shell draws its own authentication modal without an X client window.
  if (
    /gnome|ubuntu|pop:|cinnamon/iu.test(
      [env.XDG_CURRENT_DESKTOP, env.XDG_SESSION_DESKTOP, env.DESKTOP_SESSION].join(":")
    )
  )
    return "unsupported_platform";
  return undefined;
}

export function sessionRefusal(report: string, display: string, uid: number) {
  const values = new Map<string, string>();
  for (const line of report.split("\n")) {
    const [key, value] = line.split("=");
    if (key && value) values.set(key, value);
  }
  if (values.get("Remote") === "yes") return "remote_session";
  if (
    values.get("Type") !== "x11" ||
    values.get("Remote") !== "no" ||
    !values.get("Seat") ||
    values.get("User") !== String(uid) ||
    values.get("Display") !== display.replace(/\.0$/u, "") ||
    /gnome|ubuntu|cinnamon/iu.test(values.get("Desktop") ?? "")
  )
    return "unsupported_platform";
  if (values.get("Active") !== "yes" || values.get("LockedHint") !== "no") return "stale_target";
  return undefined;
}

export async function checkSession() {
  const refusal = environmentRefusal(process.env);
  if (refusal) throw new Error(refusal);
  const session = process.env.XDG_SESSION_ID ?? "auto";
  if (!/^[a-z0-9]+$/iu.test(session) || !process.getuid) throw new Error("unsupported_platform");
  const { stdout } = await promisify(execFile)(
    "/usr/bin/loginctl",
    [
      "show-session",
      session,
      "--no-pager",
      ...["Remote", "Type", "Seat", "User", "Display", "Desktop", "Active", "LockedHint"].map(
        key => "--property=" + key
      ),
    ],
    { timeout: 1500, maxBuffer: 2048 }
  );
  const reason = sessionRefusal(stdout, process.env.DISPLAY ?? "", process.getuid());
  if (reason) throw new Error(reason);
}

export function systemPath(row: Fields) {
  if (
    row.kind !== "desktop" ||
    typeof row.launch_path !== "string" ||
    typeof row.bundle_id !== "string" ||
    !row.bundle_id ||
    !/^(?:\/usr\/bin\/)?[a-z0-9_+.-]{1,128}$/iu.test(row.launch_path)
  )
    return;
  const name = row.launch_path.replace(/^\/usr\/bin\//u, "");
  if (name === "." || name === "..") return;
  if (/^(?:flatpak|snap|env|sh|bash|wine|appimage|gtk-launch|xdg-open)$|\.appimage$/iu.test(name))
    return;
  return "/usr/bin/" + name;
}

export function nativeImage(header: Buffer) {
  // AppImage files use the ELF container and mark bytes 8 and 9 with AI.
  return (
    header.length >= 12 &&
    header.readUInt32BE(0) === 0x7f454c46 &&
    header.readUInt16BE(8) !== 0x4149
  );
}

export async function systemExecutable(path: string) {
  if ((await realpath(path)) !== path) return false;
  const file = await open(path, "r");
  try {
    const stat = await file.stat();
    if (!stat.isFile() || stat.uid !== 0 || stat.mode & 0o6022 || !(stat.mode & 0o001))
      return false;
    const header = Buffer.alloc(12);
    const { bytesRead } = await file.read(header, 0, header.length, 0);
    return bytesRead === header.length && nativeImage(header);
  } finally {
    await file.close();
  }
}
