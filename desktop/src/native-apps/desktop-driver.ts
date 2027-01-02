import {
  capabilityManifest,
  BoundedService,
  type Call,
  type Fields,
  type InputTool,
} from "./bounded-service";
import {
  capture,
  guard,
  installed,
  missingPermission,
  permissions,
  processIdentity,
  stale,
  windowsFor,
  type Target,
} from "./target";
import { ExecutableTargets } from "./executable-target";
import type { App, Command, Result } from "./protocol";

interface Status {
  state: string;
  permissions?: { name: string; granted: boolean }[];
  apps: App[];
}

function grantFor(request: Command) {
  const grant = request.grants.find(app => app.app_id === request.app_id);
  if (
    !grant ||
    grant.refusal ||
    (grant.access !== "control" &&
      !(grant.access === "read" && ["snapshot", "windows"].includes(request.op)))
  ) {
    throw new Error("native_app_not_allowed");
  }
  return grant;
}

function input(request: Command, target: Target, text: string): [InputTool, Fields] {
  const { pid, window_id } = target.snapshot;
  const token = request.element_id ? target.handles.get(request.element_id)?.token : undefined;
  if (request.element_id && !token) stale();
  const window = { pid, window_id: Number(window_id) };
  const address = token ? { pid, element_token: token } : window;
  switch (request.action) {
    case "press":
      if (!token) stale();
      return ["click", { ...address, action: "press" }];
    case "set_value":
      if (!token || typeof request.text !== "string") stale();
      return ["set_value", { ...address, value: text }];
    case "press_key":
      if (!request.key) stale();
      return ["press_key", { ...address, key: request.key }];
    case "type_text":
      if (!text) stale();
      return ["type_text", { ...address, text, literal: true }];
    case "scroll":
      if (!request.direction || !["up", "down", "left", "right"].includes(request.direction))
        stale();
      if (
        request.amount !== undefined &&
        (!Number.isInteger(request.amount) || request.amount < 1 || request.amount > 50)
      )
        stale();
      return ["scroll", { ...address, direction: request.direction, amount: request.amount ?? 3 }];
    case "menu":
      if (
        token ||
        !Array.isArray(request.menu) ||
        !request.menu.length ||
        request.menu.length > 12 ||
        request.menu.some(item => typeof item !== "string" || !item)
      )
        stale();
      return ["invoke_menu", { ...window, path: request.menu }];
    default:
      return stale();
  }
}

function verifyTarget(
  request: Command,
  prior: Target | undefined,
  current: Target,
  first: boolean
) {
  if (!prior || prior.secure || current.secure) stale();
  const before = prior.snapshot;
  const after = current.snapshot;
  if (
    before.app_id !== request.app_id ||
    before.window_id !== request.window_id ||
    before.snapshot_id !== request.snapshot_id ||
    before.epoch !== (request.approved_epoch ?? request.epoch) ||
    after.epoch !== request.epoch ||
    (first && request.approved_epoch === undefined && prior.focus !== current.focus) ||
    before.pid !== after.pid ||
    before.process_started_at !== after.process_started_at ||
    (first && prior.revision !== current.revision)
  )
    stale();
  if (request.element_id) {
    const handle = prior.handles.get(request.element_id);
    if (!handle || current.handles.get(request.element_id)?.identity !== handle.identity) stale();
  }
}

function identityFor(app: string, targets?: ExecutableTargets, window?: string) {
  return targets ? targets.identity(app, window) : processIdentity(app);
}

async function verifyProcess(target: Target, targets?: ExecutableTargets) {
  const current = await identityFor(target.snapshot.app_id, targets, target.snapshot.window_id);
  if (
    current.pid !== target.snapshot.pid ||
    current.process_started_at !== target.snapshot.process_started_at
  )
    stale();
}

interface Progress {
  dispatched: boolean;
  sent: number;
}

async function act(
  call: Call,
  request: Command,
  prior: Target | undefined,
  check: () => void,
  progress: Progress,
  targets?: ExecutableTargets
) {
  if (
    !prior ||
    prior.snapshot.snapshot_id !== request.snapshot_id ||
    prior.snapshot.app_id !== request.app_id ||
    prior.snapshot.window_id !== request.window_id ||
    prior.snapshot.epoch !== (request.approved_epoch ?? request.epoch)
  )
    return stale();
  const identity = await identityFor(request.app_id, targets, request.window_id);
  const read = { ...request, include_image: false };
  let target = await capture(call, read, identity);
  const typing = request.action === "type_text";
  const characters = Array.from(request.text ?? "");
  if (characters.length > (typing ? 1000 : 65536)) stale();
  do {
    verifyTarget(request, prior, target, progress.sent === 0);
    const text = typing
      ? characters.slice(progress.sent, progress.sent + 32).join("")
      : (request.text ?? "");
    const [name, args] = input(request, target, text);
    check();
    if (!targets) await verifyProcess(target);
    if (name !== "invoke_menu" && target.treeRevision !== undefined) {
      args.ui_tree_revision = target.treeRevision;
    }
    if (targets) await targets.guard(call, request.app_id, target);
    else await guard(call, target);
    const { data } = await call(name, args, () => {
      check();
      progress.dispatched = true;
    });
    if (data.effect !== "confirmed") throw new Error("driver_stopped");
    if (typing) progress.sent += Array.from(text).length;
    check();
    const more = typing && progress.sent < characters.length;
    target = await capture(call, more ? read : request, identity);
    await verifyProcess(target, targets);
    check();
    if (!more) break;
  } while (progress.sent < characters.length);
  return { target, effect: "confirmed" };
}

// The relay serializes commands. A stop can invalidate a command during any asynchronous read.
export class DesktopDriver {
  private service: BoundedService | undefined;
  private key = "";
  private latest: Target | undefined;
  private generation = 0;
  private changing = Promise.resolve();
  private readonly targets: ExecutableTargets | undefined;
  constructor(
    private readonly directory: string,
    private readonly platform: NodeJS.Platform = process.platform
  ) {
    if (platform === "win32" || platform === "linux")
      this.targets = new ExecutableTargets(directory, platform);
  }

  // Status requests can overlap a grant change. Never start two helpers for the same desktop.
  private connect(grant?: App, grants: App[] = []) {
    const generation = this.generation;
    const change = this.changing.then(async () => {
      if (generation !== this.generation) return stale();
      return this.configure(grant, grants);
    });
    this.changing = change.then(
      () => undefined,
      () => undefined
    );
    return change;
  }

  private async configure(grant: App | undefined, grants: App[]) {
    const manifest = capabilityManifest(
      grant,
      grant && this.targets?.path(grant.app_id),
      this.platform
    );
    const key = JSON.stringify([manifest, grants.map(app => [app.app_id, app.access]).sort()]);
    if (this.service?.available && (!grant || key === this.key)) return this.service;
    const generation = this.generation;
    const old = this.service;
    this.latest = undefined;
    this.service = undefined;
    await old?.close();
    if (this.generation !== generation) stale();
    this.key = key;
    this.service = new BoundedService(this.directory, manifest);
    return this.service;
  }

  async status(inputMonitoring: () => boolean): Promise<Status> {
    let service: BoundedService | undefined;
    try {
      service = await this.connect();
      const { call } = service;
      if (this.targets) {
        const apps = await this.targets.installed(call);
        return { state: inputMonitoring() ? "ready" : "driver_stopped", apps };
      }
      const grants = await permissions(call);
      const apps = await installed(call);
      const states = [
        { name: "accessibility", granted: grants.accessibility },
        { name: "screen_recording", granted: grants.screen_recording },
        {
          name: "input_monitoring",
          granted: inputMonitoring() && grants.input_monitoring !== false,
        },
      ];
      return {
        state: states.every(row => row.granted) ? "ready" : "permission_missing",
        permissions: states,
        apps,
      };
    } catch (error) {
      if (service && this.service === service) await this.close();
      const state =
        error instanceof Error && ["remote_session", "unsupported_platform"].includes(error.message)
          ? error.message
          : "driver_stopped";
      return { state, apps: [] };
    }
  }

  async execute(request: Command, check: () => void): Promise<Result> {
    const progress: Progress = { sent: 0, dispatched: false };
    const deadline = request.deadline_ms ?? Date.now() + 30000;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const expired = new Promise<Result>(resolve => {
      timer = setTimeout(
        () => {
          // Invalidate the service synchronously. A late OS reply cannot dispatch the next part.
          void this.close().catch(() => undefined);
          resolve({
            error: {
              code: "action_timeout",
              characters_sent: progress.sent,
              effect_may_have_committed: progress.dispatched,
            },
          });
        },
        Math.max(0, deadline - Date.now())
      );
    });
    const withinDeadline = () => {
      if (Date.now() >= deadline) throw new Error("action_timeout");
      check();
    };
    try {
      return await Promise.race([this.perform(request, withinDeadline, progress), expired]);
    } finally {
      clearTimeout(timer);
    }
  }

  private async perform(request: Command, check: () => void, progress: Progress): Promise<Result> {
    const generation = this.generation;
    try {
      const grant = grantFor(request);
      const service = await this.connect(grant, request.grants);
      const { call } = service;
      const active = () => {
        if (this.generation !== generation || this.service !== service) stale();
        check();
      };
      if (!this.targets && missingPermission(await permissions(call)))
        throw new Error("permission_missing");
      if (request.op === "windows") {
        const identity = await identityFor(request.app_id, this.targets);
        return { windows: await windowsFor(call, identity.pid) };
      }
      const prior = this.latest;
      this.latest = undefined;
      if (request.op === "open") {
        if (!this.targets && !(await installed(call)).some(app => app.app_id === request.app_id))
          stale();
        active();
        if (this.targets) await this.targets.guard(call, request.app_id);
        else await guard(call);
        const launch = this.targets?.launch(request.app_id) ?? { bundle_id: request.app_id };
        const { data } = await call("launch_app", launch, () => {
          active();
          progress.dispatched = true;
        });
        active();
        if (
          (data.effect !== undefined && data.effect !== "confirmed") ||
          (!this.targets && data.bundle_id !== request.app_id) ||
          data.running !== true
        )
          throw new Error("driver_stopped");
        const identity = await identityFor(request.app_id, this.targets);
        if (identity.pid !== data.pid) stale();
        const windows = await windowsFor(call, identity.pid);
        return { windows, effect: "confirmed" };
      }
      if (request.op === "snapshot") {
        const identity = await identityFor(request.app_id, this.targets, request.window_id);
        const target = await capture(call, request, identity);
        await verifyProcess(target, this.targets);
        if (this.generation !== generation || this.service !== service) stale();
        this.latest = target;
        return { snapshot: target.snapshot };
      }
      if (request.op !== "act") stale();
      const { target, effect } = await act(call, request, prior, active, progress, this.targets);
      this.latest = target;
      return { snapshot: target.snapshot, effect };
    } catch (error) {
      let reason = error instanceof Error ? error.message : "";
      if (reason === "stale_target" && (request.op === "act" || request.op === "open")) {
        try {
          check();
        } catch (interruption) {
          if (interruption instanceof Error && interruption.message === "operator_active") {
            reason = "operator_active";
          }
        }
      }
      const code = [
        "remote_session",
        "unsupported_platform",
        "action_timeout",
        "operator_active",
        "stale_target",
        "native_app_not_allowed",
        "permission_missing",
      ].includes(reason)
        ? reason
        : "native_apps_unavailable";
      if (code === "native_apps_unavailable" && generation === this.generation) await this.close();
      return {
        error: {
          code,
          characters_sent: progress.sent,
          effect_may_have_committed: progress.dispatched,
        },
      };
    }
  }

  async close(): Promise<void> {
    this.generation++;
    this.latest = undefined;
    const service = this.service;
    this.service = undefined;
    await service?.close();
    await this.changing;
  }
}
