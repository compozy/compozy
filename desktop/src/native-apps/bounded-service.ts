import { spawn, type ChildProcess } from "node:child_process";
import { randomUUID } from "node:crypto";
import { tmpdir } from "node:os";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { createConnection, type Socket } from "node:net";
import { join, win32 } from "node:path";

import { verifyExecutablePackage } from "./executable-package";
import { packagedDriver } from "./driver";
import { verifyMacPackage } from "./mac-package";
import type { App } from "./protocol";

const reads = [
  "check_permissions",
  "screen_lock",
  "list_apps",
  "list_windows",
  "get_window_state",
] as const;
const writes = [
  "launch_app",
  "click",
  "set_value",
  "press_key",
  "type_text",
  "scroll",
  "invoke_menu",
] as const;
export type InputTool = (typeof writes)[number];
type Tool = (typeof reads)[number] | InputTool;
export type Fields = Record<string, unknown>;
export interface Reply {
  data: Fields;
  image?: string;
}
export type Call = (name: Tool, args?: Fields, beforeInput?: () => void) => Promise<Reply>;

export function fields(value: unknown): Fields {
  if (value === null || typeof value !== "object" || Array.isArray(value))
    throw new Error("driver_stopped");
  return value as Fields;
}

export function records(value: unknown): Fields[] {
  if (!Array.isArray(value)) throw new Error("driver_stopped");
  return value.map(fields);
}

// The vendor scopes input tools to all apps in one manifest. Never mix Read and Control there.
export function capabilityManifest(grant?: App, executable?: string, platform = process.platform) {
  const control = grant?.access === "control";
  const apps = executable
    ? [
        { executable, windows: "all", launch: control },
        ...(platform === "win32"
          ? [{ executable: win32.toNamespacedPath(executable), windows: "all", launch: false }]
          : []),
      ]
    : grant
      ? [{ bundle_id: grant.app_id, windows: "all", launch: control }]
      : [];
  return JSON.stringify({
    version: 3,
    expires_after: "1h",
    idle_timeout: "15m",
    allow: { tools: control ? [...reads, ...writes] : reads },
    resources: {
      desktop: { display: false },
      apps,
    },
  });
}

function decode(line: string): Reply {
  const envelope = fields(JSON.parse(line));
  if (envelope.ok !== true) throw new Error("driver_stopped");
  const result = fields(envelope.result);
  if (result.isError || !result.structuredContent) throw new Error("stale_target");
  const data = fields(result.structuredContent);
  if (data.refusal || data.effect === "refused") throw new Error("stale_target");
  const reply: Reply = { data };
  if (Array.isArray(result.content)) {
    const image = records(result.content).find(
      item => item.type === "image" && item.mimeType === "image/jpeg"
    );
    if (typeof image?.data === "string") reply.image = image.data;
  }
  return reply;
}

// The private service accepts one JSON line per connection. One deadline covers connect, write and read.
function exchange(socket: Socket, line: string, beforeInput?: () => void): Promise<Reply> {
  return new Promise((resolve, reject) => {
    const fail = () => reject(new Error("driver_stopped"));
    const timeout = setTimeout(() => socket.destroy(), 10_000);
    socket.once("close", () => {
      clearTimeout(timeout);
      fail();
    });
    socket.once("error", fail);
    socket.once("connect", () => {
      try {
        beforeInput?.();
        socket.write(line);
      } catch (error) {
        reject(error);
        socket.destroy();
      }
    });
    const chunks: Buffer[] = [];
    let size = 0;
    socket.on("data", (chunk: Buffer) => {
      size += chunk.length;
      if (size > 4 * 1024 * 1024) {
        socket.destroy();
        return;
      }
      const end = chunk.indexOf(10);
      if (end === -1) {
        chunks.push(chunk);
        return;
      }
      chunks.push(chunk.subarray(0, end));
      try {
        resolve(decode(Buffer.concat(chunks).toString("utf8")));
      } catch (error) {
        reject(error);
      }
      socket.destroy();
    });
  });
}

export class BoundedService {
  private child: ChildProcess | undefined;
  private closed = false;
  private readonly sockets = new Set<Socket>();
  private readonly started: Promise<string>;
  private readonly folder: Promise<string>;
  private exited: Promise<void> = Promise.resolve();
  readonly created = Date.now();

  constructor(directory: string, manifest: string) {
    // The short path also fits sockaddr_un when the user's TMPDIR is long.
    this.folder = mkdtemp(
      join(process.platform === "win32" ? tmpdir() : "/tmp", "compozy-driver-")
    );
    this.started = this.start(directory, manifest);
  }

  get available() {
    return !this.closed && Date.now() - this.created < 14 * 60_000;
  }

  private async start(directory: string, manifest: string) {
    const folder = await this.folder;
    const file = join(folder, "grants.json");
    const socket =
      process.platform === "win32"
        ? "\\\\.\\pipe\\compozy-driver-" + randomUUID()
        : join(folder, "driver.sock");
    if (process.platform === "darwin") await verifyMacPackage(directory);
    else await verifyExecutablePackage(directory);
    await writeFile(file, manifest, { mode: 0o600, flag: "wx" });
    const launch = packagedDriver(directory, socket, file);
    if (this.closed) throw new Error("driver_stopped");
    const child = spawn(launch.executable, launch.args, {
      env: launch.env,
      windowsHide: true,
      stdio: ["pipe", "ignore", "pipe"],
    });
    this.child = child;
    child.stdin.on("error", () => child.kill());
    this.exited = new Promise<void>(resolve =>
      child.once("close", () => {
        this.closed = true;
        for (const connection of this.sockets) connection.destroy();
        resolve();
      })
    );
    await new Promise<void>((resolve, reject) => {
      const failed = () => reject(new Error("driver_stopped"));
      const timeout = setTimeout(failed, 8000);
      const ready = "Cua Driver daemon listening on " + socket;
      let tail = "";
      const read = (chunk: Buffer) => {
        tail += chunk.toString("utf8");
        if (tail.includes(ready)) {
          clearTimeout(timeout);
          child.stderr.off("data", read);
          tail = "";
          child.stderr.resume();
          resolve();
        } else tail = tail.slice(-ready.length);
      };
      child.stderr.on("data", read);
      child.once("error", failed);
      child.once("close", () => {
        clearTimeout(timeout);
        failed();
      });
    });
    return socket;
  }

  readonly call: Call = async (name, args = {}, beforeInput) => {
    const path = await this.started;
    if (this.closed || (!beforeInput && writes.some(tool => tool === name)))
      throw new Error("driver_stopped");
    const socket = createConnection({ path });
    this.sockets.add(socket);
    socket.once("close", () => this.sockets.delete(socket));
    return exchange(socket, JSON.stringify({ method: "call", name, args }) + "\n", beforeInput);
  };

  async close() {
    this.closed = true;
    for (const socket of this.sockets) socket.destroy();
    const child = this.child;
    child?.stdin?.end();
    const timeout = setTimeout(() => child?.kill("SIGKILL"), 500);
    try {
      await this.started.catch(() => undefined);
      await this.exited;
    } finally {
      clearTimeout(timeout);
      const folder = await this.folder.catch(() => undefined);
      if (folder) await rm(folder, { recursive: true, force: true });
    }
  }
}
