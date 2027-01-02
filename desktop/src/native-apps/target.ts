import { execFile } from "node:child_process";
import { createHash, randomUUID } from "node:crypto";
import { promisify } from "node:util";

import { fields, records, type Call, type Fields, type Reply } from "./bounded-service";
import type { App, Command, Snapshot } from "./protocol";

export function stale(): never {
  throw new Error("stale_target");
}

export async function permissions(call: Call) {
  const { data } = await call("check_permissions", { prompt: false });
  return {
    accessibility: data.accessibility === true,
    screen_recording: data.screen_recording === true,
    ...(typeof data.input_monitoring === "boolean"
      ? { input_monitoring: data.input_monitoring }
      : {}),
  };
}

export function missingPermission(state: Awaited<ReturnType<typeof permissions>>) {
  if (!state.accessibility) return "accessibility";
  if (!state.screen_recording) return "screen_recording";
  if (state.input_monitoring === false) return "input_monitoring";
  return undefined;
}

export async function installed(call: Call): Promise<App[]> {
  const apps = new Map<string, App>();
  for (const item of records((await call("list_apps")).data.apps)) {
    const id = item.bundle_id;
    if (typeof id !== "string" || !id || id.length > 255 || apps.has(id)) continue;
    apps.set(id, {
      app_id: id,
      display_name: typeof item.name === "string" && item.name ? item.name.slice(0, 256) : id,
    });
  }
  return [...apps.values()].sort((a, b) => a.display_name.localeCompare(b.display_name));
}

// NSRunningApplication supplies both the bundle and the launch date, including fractions of a second.
// The script is constant. The bundle ID is a separate argument and cannot supply script source.
const identityScript = `
ObjC.import('AppKit')
function run(argv) {
  const apps = $.NSRunningApplication.runningApplicationsWithBundleIdentifier(argv[0])
  if (apps.count !== 1) return '{}'
  const app = apps.objectAtIndex(0)
  const start = app.launchDate
  if (!start || !start.timeIntervalSince1970) return '{}'
  return JSON.stringify({bundle:ObjC.unwrap(app.bundleIdentifier), pid:app.processIdentifier, started:start.timeIntervalSince1970})
}
`;

export async function processIdentity(id: string) {
  const { stdout } = await promisify(execFile)(
    "/usr/bin/osascript",
    ["-l", "JavaScript", "-e", identityScript, "--", id],
    { timeout: 2500, maxBuffer: 2048 }
  );
  const app = fields(JSON.parse(stdout));
  if (
    app.bundle !== id ||
    typeof app.pid !== "number" ||
    !Number.isSafeInteger(app.pid) ||
    app.pid <= 0 ||
    typeof app.started !== "number" ||
    app.started <= 0
  )
    return stale();
  return { pid: app.pid, process_started_at: new Date(app.started * 1000).toISOString() };
}

const securityOwners = new Set([
  "SecurityAgent",
  "universalAccessAuthWarn",
  "coreautha",
  "CoreServicesUIAgent",
  "CoreLocationAgent",
  "UserNotificationCenter",
  "loginwindow",
  "authorizationhost",
]);

export async function checkWindow(call: Call, target?: Target) {
  const windows = records((await call("list_windows", { on_screen_only: true })).data.windows);
  if (windows.some(row => securityOwners.has(String(row.app_name)))) stale();
  if (
    target &&
    !windows.some(
      row =>
        row.pid === target.snapshot.pid &&
        String(row.window_id) === target.snapshot.window_id &&
        digest(row.title ?? "") === target.title
    )
  )
    stale();
}

export async function guard(call: Call, target?: Target) {
  await checkWindow(call, target);
  const { data } = await call("check_permissions", { prompt: false });
  if (
    data.accessibility !== true ||
    data.screen_recording !== true ||
    data.input_monitoring === false ||
    data.secure_event_input_enabled !== false
  )
    stale();
  const lock = (await call("screen_lock")).data;
  if (lock.state !== "unlocked" || lock.screen_locked !== false) stale();
}

type Identity = Awaited<ReturnType<typeof processIdentity>>;

export async function windowsFor(call: Call, pid: number) {
  const { data } = await call("list_windows", { pid });
  return records(data.windows)
    .filter(
      row =>
        row.pid === pid &&
        typeof row.window_id === "number" &&
        Number.isSafeInteger(row.window_id) &&
        row.window_id > 0 &&
        row.kind !== "window_sharing_indicator" &&
        row.kind !== "passive_popup"
    )
    .map(row => ({
      window_id: String(row.window_id),
      title: typeof row.title === "string" ? row.title : "",
    }));
}

interface Element {
  identity: string;
  token: string;
}

export interface Target {
  snapshot: Snapshot;
  handles: Map<string, Element>;
  secure: boolean;
  revision: string;
  focus: string;
  title: string;
  treeRevision?: number;
}

function digest(values: unknown) {
  return createHash("sha256").update(JSON.stringify(values)).digest("hex");
}

function sensitive(row: Fields) {
  return (
    row.secure === true ||
    row.is_password === true ||
    row.password === true ||
    row.protected === true ||
    row.is_protected === true ||
    row.is_secure === true ||
    [row.role, row.subrole, row.automation_id, row.label, row.title, row.description].some(
      item => typeof item === "string" && /secure[ _-]?text|password|passcode|senha/iu.test(item)
    )
  );
}

export function project(
  request: Command,
  identity: Identity,
  reply: Reply,
  windowTitle = ""
): Target {
  const { data } = reply;
  if (
    data.pid !== identity.pid ||
    String(data.window_id) !== request.window_id ||
    typeof data.snapshot_id !== "string" ||
    !/^s[0-9a-f]{8}$/u.test(data.snapshot_id) ||
    data.security_prompt ||
    data.screen_locked
  )
    stale();
  const snapshot: Snapshot = {
    app_id: request.app_id,
    window_id: String(data.window_id),
    ...identity,
    epoch: request.epoch,
    snapshot_id: randomUUID(),
    elements: [],
  };
  const handles = new Map<string, Element>();
  const rows = records(data.elements);
  const observations = records(data.observations ?? []);
  const hidden = new Set(rows.filter(sensitive).map(row => row.element_index));
  // A child can precede its parent in the driver reply.
  const parents = new Map(rows.map(row => [row.element_index, row.parent_index]));
  const safe = new Set<unknown>();
  for (const row of rows) {
    let parent: unknown = row.element_index;
    const seen = new Set<unknown>();
    while (parents.has(parent) && !safe.has(parent) && !hidden.has(parent)) {
      if (seen.has(parent)) stale();
      seen.add(parent);
      parent = parents.get(parent);
    }
    const group = hidden.has(parent) ? hidden : safe;
    for (const index of seen) group.add(index);
  }
  const secure = hidden.size > 0 || observations.some(sensitive);
  const incomplete =
    data.truncated ||
    data.observations_truncated ||
    data.elements_complete === false ||
    data.degraded ||
    data.tree_truncated ||
    data.accessibility_tree_truncated ||
    data.elements_truncated ||
    rows.length + observations.length >= 500;
  if (incomplete) snapshot.truncated = true;
  if (
    request.include_image &&
    !secure &&
    !incomplete &&
    reply.image &&
    reply.image.length <= 48 * 1024 &&
    /^\/9j\/[A-Za-z0-9+/]*={0,2}$/u.test(reply.image)
  )
    snapshot.image = reply.image;
  else if (request.include_image) snapshot.truncated = true;

  let size = Buffer.byteLength(JSON.stringify(snapshot)) + 32;
  const identities: string[] = [];
  const focus: unknown[] = [];
  for (const [i, row] of [...rows, ...observations].entries()) {
    const index = row.element_index;
    const actionable = i < rows.length;
    if (
      typeof row.role !== "string" ||
      (actionable && (typeof index !== "number" || !Number.isSafeInteger(index) || index < 0))
    )
      stale();
    if (
      sensitive(row) ||
      hidden.has(index) ||
      hidden.has(row.parent_index) ||
      (secure && !actionable)
    ) {
      if (actionable) hidden.add(index);
      continue;
    }
    const element_id = actionable ? String(index) : "read-" + i;
    const element: Snapshot["elements"][number] = { element_id, role: row.role };
    if (typeof row.label === "string") element.label = row.label;
    if (typeof row.value === "string") element.value = row.value;
    const key = digest([element_id, row.role, row.subrole, row.automation_id, row.parent_index]);
    identities.push(digest([key, row.frame, row.label, row.enabled, row.value, row.selected]));
    focus.push(row.focused);
    size += Buffer.byteLength(JSON.stringify(element)) + 1;
    if (size > 64 * 1024 || snapshot.elements.length >= 500) {
      snapshot.truncated = true;
      continue;
    }
    if (actionable) {
      if (handles.has(element_id)) stale();
      const token = data.snapshot_id + ":" + element_id;
      if (row.element_token !== undefined && row.element_token !== token) stale();
      handles.set(element_id, { identity: key, token });
    }
    snapshot.elements.push(element);
  }
  return {
    snapshot,
    handles,
    secure,
    title: digest(windowTitle),
    focus: digest(focus),
    revision: digest([windowTitle, data.window_title, data.window_bounds, identities]),
    ...(typeof data.ui_tree_revision === "number" && Number.isSafeInteger(data.ui_tree_revision)
      ? { treeRevision: data.ui_tree_revision }
      : {}),
  };
}

export async function capture(call: Call, request: Command, identity: Identity) {
  const windows = await windowsFor(call, identity.pid);
  const window = request.window_id
    ? windows.find(item => item.window_id === request.window_id)
    : windows.length === 1
      ? windows[0]
      : undefined;
  if (!window) return stale();
  const reply = await call("get_window_state", {
    pid: identity.pid,
    window_id: Number(window.window_id),
    tree_format: "elements",
    include_accessibility_tree: true,
    max_elements: 500,
    include_screenshot: request.include_image === true,
    ...(request.include_image
      ? { screenshot_format: "jpeg", screenshot_quality: 55, max_image_dimension: 480 }
      : {}),
  });
  return project({ ...request, window_id: window.window_id }, identity, reply, window.title);
}
