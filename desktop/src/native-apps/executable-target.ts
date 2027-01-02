import { execFile } from "node:child_process";
import { createHash } from "node:crypto";
import { realpath } from "node:fs/promises";
import { win32, posix } from "node:path";
import { promisify } from "node:util";

import { records, type Call, type Fields } from "./bounded-service";
import { checkSession, systemExecutable, systemPath } from "./x11";
import { detectorPath } from "./detector";
import type { App } from "./protocol";
import { checkWindow, stale, type Target } from "./target";

export function windowsPath(row: Fields) {
  const path = row.launch_path;
  if (
    row.kind !== "desktop" ||
    typeof path !== "string" ||
    row.bundle_id !== path ||
    !/^[a-z]:\\Program Files(?: \(x86\))?\\(?:[^\\/:*?"<>|]+\\)*[a-z0-9_+.-]+\.exe$/iu.test(path) ||
    win32.normalize(path) !== path ||
    /\\WindowsApps\\/iu.test(path)
  )
    return;
  return path;
}

export function executableID(path: string) {
  if (path.startsWith("/"))
    return (
      "linux:" +
      posix.basename(path).toLowerCase() +
      ":" +
      createHash("sha256").update(path).digest("hex")
    );
  const name = win32
    .basename(path)
    .toLowerCase()
    .replace(/\.exe$/u, "");
  const hash = createHash("sha256").update(path.toLowerCase()).digest("hex");
  return "windows:" + name + ":" + hash;
}

// Resolve only direct installations. The local path stays inside the desktop process.
export class ExecutableTargets {
  private catalog = new Map<string, string>();
  constructor(
    private readonly directory: string,
    private readonly platform: "win32" | "linux"
  ) {}

  async installed(call: Call) {
    await this.inspect();
    const paths = new Map<string, string>();
    const apps: App[] = [];
    for (const row of records((await call("list_apps")).data.apps)) {
      const candidate = this.platform === "linux" ? systemPath(row) : windowsPath(row);
      if (!candidate) continue;
      const path =
        this.platform === "linux"
          ? (await systemExecutable(candidate).catch(() => false))
            ? candidate
            : undefined
          : await realpath(candidate).catch(() => undefined);
      if (!path || path.toLowerCase() !== candidate.toLowerCase()) continue;
      const app_id = executableID(path);
      if (paths.has(app_id)) continue;
      paths.set(app_id, path);
      apps.push({
        app_id,
        display_name:
          this.platform === "linux" ? posix.basename(path) : win32.basename(path).slice(0, -4),
      });
    }
    this.catalog = paths;
    return apps.sort((a, b) => a.display_name.localeCompare(b.display_name));
  }

  path(id: string) {
    const path = this.catalog.get(id);
    if (!path) throw new Error("native_app_not_allowed");
    return path;
  }

  private async inspect(...args: string[]) {
    if (this.platform === "linux") await checkSession();
    const { stdout } = await promisify(execFile)(
      detectorPath(this.directory),
      ["--guard", ...args],
      { timeout: 2500, maxBuffer: 128, windowsHide: true }
    );
    const value = stdout.trim();
    if (["remote_session", "native_app_not_allowed", "unsupported_platform"].includes(value))
      throw new Error(value);
    if (value === "stale_target") stale();
    if (args.length === 0 || args[1] === "launch") {
      if (value !== "ready") stale();
    }
    return value;
  }

  async identity(id: string, window?: string) {
    if (window !== undefined && !/^[1-9]\d{0,15}$/u.test(window)) stale();
    const value = await this.inspect(this.path(id), ...(window ? [window] : []));
    const [pid, start] = value.split(" ");
    if (!/^[1-9]\d{0,9} [1-9]\d{0,19}$/u.test(value) || !start) return stale();
    return { pid: Number(pid), process_started_at: start };
  }

  launch(id: string) {
    return this.platform === "linux" ? { launch_path: this.path(id) } : { path: this.path(id) };
  }

  async guard(call: Call, id: string, target?: Target) {
    await checkWindow(call, target);
    const lock = (await call("screen_lock")).data;
    if (lock.state !== "unlocked" || lock.screen_locked !== false) stale();
    const path = this.path(id);
    if (
      this.platform === "linux" ? !(await systemExecutable(path)) : (await realpath(path)) !== path
    )
      stale();
    if (!target) {
      await this.inspect(path, "launch");
      return;
    }
    const current = await this.identity(id, target.snapshot.window_id);
    if (
      current.pid !== target.snapshot.pid ||
      current.process_started_at !== target.snapshot.process_started_at
    )
      stale();
  }
}
