import { beforeEach, describe, expect, it, vi } from "vitest";

import { ExecutableTargets, executableID } from "../executable-target";
import { DesktopInput } from "../relay";
import { watchInput, type InputObserver } from "../detector";
import { DesktopDriver } from "../desktop-driver";
import { capabilityManifest, type Call, type Fields } from "../bounded-service";
import { processIdentity } from "../target";
import type { App, Command } from "../protocol";

vi.mock("../detector", async importOriginal => ({
  ...(await importOriginal<typeof import("../detector")>()),
  watchInput: vi.fn(),
}));
vi.mock("../../browser/uds-transport", () => ({ openNativeAppTransport: vi.fn() }));
vi.mock("../x11", async importOriginal => ({
  ...(await importOriginal<typeof import("../x11")>()),
  environmentRefusal: () => undefined,
}));

const service = vi.hoisted(() => ({
  call: vi.fn<Call>(),
  close: vi.fn(),
  manifests: [] as string[],
}));
vi.mock("../bounded-service", async importOriginal => ({
  ...(await importOriginal<typeof import("../bounded-service")>()),
  BoundedService: class {
    available = true;
    call = service.call;
    close = service.close;
    constructor(_directory: string, manifest: string) {
      service.manifests.push(manifest);
    }
  },
}));
vi.mock("../target", async importOriginal => ({
  ...(await importOriginal<typeof import("../target")>()),
  processIdentity: vi.fn(),
}));

const grant: App = { app_id: "com.apple.TextEdit", display_name: "TextEdit", access: "control" };
const request: Command = {
  op: "snapshot",
  app_id: grant.app_id,
  window_id: "17",
  epoch: 3,
  grants: [grant],
};
const identity = { pid: 71, process_started_at: "2026-12-20T21:30:22.123Z" };
const row = { element_index: 0, role: "AXTextArea", automation_id: "body", value: "sample" };
const data = { pid: identity.pid, window_id: 17, elements: [row], snapshot_id: "s00000001" };

function fixture(platform: NodeJS.Platform = "darwin") {
  const driver = new DesktopDriver("resources", platform);
  const state = {
    lock: "unlocked",
    secureInput: false,
    securityWindow: false,
    screen: true,
    windows: [{ pid: identity.pid, window_id: 17, title: "Document" }],
    elements: [{ ...row }] as Fields[],
    revision: 0,
    effect: "confirmed",
    fail: false,
  };
  const writes: { name: string; args: Fields }[] = [];
  service.call.mockImplementation(async (name, args = {}, beforeInput) => {
    switch (name) {
      case "list_apps":
        return {
          data: {
            apps: [
              {
                bundle_id: grant.app_id,
                name: grant.display_name,
                pid: identity.pid,
                launch_path: "private",
              },
              { bundle_id: "org.example.Other", name: "Other", running: false },
            ],
          },
        };
      case "check_permissions":
        return {
          data: {
            accessibility: true,
            screen_recording: state.screen,
            secure_event_input_enabled: state.secureInput,
          },
        };
      case "screen_lock":
        return { data: { state: state.lock, screen_locked: state.lock === "locked" } };
      case "list_windows":
        return {
          data: {
            windows:
              args.on_screen_only && state.securityWindow
                ? [{ app_name: "SecurityAgent" }]
                : state.windows,
          },
        };
      case "get_window_state":
        state.revision++;
        return {
          data: {
            ...data,
            snapshot_id: "s" + state.revision.toString(16).padStart(8, "0"),
            elements: state.elements,
          },
        };
      default:
        if (!beforeInput) throw new Error("missing_input_guard");
        beforeInput();
        writes.push({ name, args });
        if (state.fail) throw new Error("private driver diagnostics");
        return {
          data: {
            effect: state.effect,
            summary: "private",
            pid: identity.pid,
            bundle_id: grant.app_id,
            running: true,
          },
        };
    }
  });
  const snapshot = async (): Promise<Command> => {
    const result = await driver.execute(request, vi.fn());
    if (!result.snapshot) throw new Error("missing_snapshot");
    return {
      ...request,
      op: "act",
      snapshot_id: result.snapshot.snapshot_id,
      action: "type_text",
      element_id: "0",
      text: "x",
    };
  };
  return { driver, state, writes, snapshot };
}

// The desktop owns the last read before each input and the private vendor boundary.
describe("DesktopDriver", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    service.call.mockReset();
    service.manifests.length = 0;
    service.close.mockReset();
    vi.mocked(processIdentity).mockReset().mockResolvedValue(identity);
  });

  it("replaces a failed observer once on the same relay and waits for fresh quiet time", async () => {
    vi.useFakeTimers();
    const physical = vi.fn();
    const relay = new DesktopInput(physical, "resources");
    const observers: InputObserver[] = [];
    const retire = vi.fn();
    vi.mocked(watchInput).mockImplementation((_directory, observer) => {
      observers.push(observer);
      return retire;
    });
    const close = vi.spyOn(DesktopDriver.prototype, "close").mockResolvedValue(undefined);
    const status = vi.spyOn(DesktopDriver.prototype, "status").mockImplementation(async ready => ({
      state: ready() ? "ready" : "driver_stopped",
      apps: [],
    }));
    const execute = vi
      .spyOn(DesktopDriver.prototype, "execute")
      .mockResolvedValue({ effect: "confirmed" });
    const poll = { op: "status", quiet_ms: 3000 } as const;
    const open = { ...request, op: "open", quiet_ms: 3000 } as const;
    try {
      await relay.run(poll);
      const first = observers[0];
      if (!first) throw new Error("missing observer");
      first.ready();
      await relay.run(poll);
      first.unavailable();
      expect(physical).toHaveBeenCalledOnce();
      expect(retire).toHaveBeenCalledOnce();
      expect(close).toHaveBeenCalledOnce();
      vi.advanceTimersByTime(999);
      await relay.run(open);
      expect(observers).toHaveLength(1);
      vi.advanceTimersByTime(1);
      await Promise.all([relay.run(poll), relay.run(poll)]);
      expect(observers).toHaveLength(2);
      expect(status.mock.contexts.at(-1)).not.toBe(status.mock.contexts[0]);
      first.ready();
      vi.advanceTimersByTime(4000);
      await relay.run(open);
      expect(execute).not.toHaveBeenCalled();
      const second = observers[1];
      if (!second) throw new Error("missing replacement observer");
      second.ready();
      vi.advanceTimersByTime(2999);
      await expect(relay.run(open)).rejects.toThrow("operator_active");
      expect(execute).not.toHaveBeenCalled();
      vi.advanceTimersByTime(1);
      await expect(relay.run(open)).resolves.toEqual({ effect: "confirmed" });
      expect(execute).toHaveBeenCalledOnce();
    } finally {
      relay.stop();
      vi.useRealTimers();
    }
  });

  it("keeps the macOS permission rows if the detector exits during the first status read", async () => {
    vi.useFakeTimers();
    const { writes } = fixture();
    const observers: InputObserver[] = [];
    vi.mocked(watchInput).mockImplementation((_directory, observer) => {
      observers.push(observer);
      if (observers.length === 2) observer.ready();
      return vi.fn();
    });
    const relay = new DesktopInput(vi.fn(), "resources", "darwin");
    const poll = { op: "status", quiet_ms: 3000 } as const;
    const open = { ...request, op: "open", quiet_ms: 3000 } as const;
    service.call.mockImplementationOnce(async name => {
      expect(name).toBe("check_permissions");
      observers[0]?.unavailable();
      await Promise.resolve();
      expect(service.close).not.toHaveBeenCalled();
      return { data: { accessibility: true, screen_recording: true, input_monitoring: false } };
    });
    const permissions = [
      { name: "accessibility", granted: true },
      { name: "screen_recording", granted: true },
      { name: "input_monitoring", granted: false },
    ];
    try {
      const first = await relay.run(poll);
      expect(first).toMatchObject({ status: { state: "permission_missing", permissions } });
      expect(service.close).toHaveBeenCalledOnce();
      vi.advanceTimersByTime(999);
      expect(await relay.run(poll)).toEqual(first);
      expect(await relay.run(open)).toEqual({ error: { code: "permission_missing" } });
      expect(observers).toHaveLength(1);
      expect(writes).toEqual([]);
      vi.advanceTimersByTime(1);
      expect(await relay.run(poll)).toMatchObject({
        status: {
          state: "operator_active",
          permissions: permissions.map(row => ({ ...row, granted: true })),
        },
      });
      expect(observers).toHaveLength(2);
      vi.advanceTimersByTime(3000);
      expect(await relay.run(poll)).toMatchObject({ status: { state: "ready" } });
    } finally {
      relay.stop();
      vi.useRealTimers();
    }
  });

  it("clears a field with an explicit empty value", async () => {
    const { driver, snapshot, writes } = fixture();
    const command = await snapshot();
    const result = await driver.execute({ ...command, action: "set_value", text: "" }, vi.fn());
    expect(result.effect).toBe("confirmed");
    expect(writes).toEqual([
      { name: "set_value", args: { pid: 71, element_token: "s00000002:0", value: "" } },
    ]);
  });

  it("lists installed apps without process metadata and names missing permissions", async () => {
    const { driver, state } = fixture();
    state.screen = false;
    expect(await driver.status(() => true)).toEqual({
      state: "permission_missing",
      permissions: [
        { name: "accessibility", granted: true },
        { name: "screen_recording", granted: false },
        { name: "input_monitoring", granted: true },
      ],
      apps: [
        { app_id: "org.example.Other", display_name: "Other" },
        { app_id: grant.app_id, display_name: "TextEdit" },
      ],
    });
    expect(service.manifests).toEqual([capabilityManifest()]);
  });

  it("isolates the target and restarts on a change to any grant", async () => {
    const { driver, snapshot, writes } = fixture();
    const command = await snapshot();
    const read: App = { ...grant, access: "read" };
    await driver.execute({ ...request, grants: [read] }, vi.fn());
    expect(service.close).toHaveBeenCalledTimes(1);
    expect(JSON.parse(service.manifests[1] ?? "")).toEqual({
      version: 3,
      expires_after: "1h",
      idle_timeout: "15m",
      allow: {
        tools: [
          "check_permissions",
          "screen_lock",
          "list_apps",
          "list_windows",
          "get_window_state",
        ],
      },
      resources: {
        desktop: { display: false },
        apps: [{ bundle_id: grant.app_id, windows: "all", launch: false }],
      },
    });
    expect((await driver.execute({ ...command, grants: [read] }, vi.fn())).error?.code).toBe(
      "native_app_not_allowed"
    );
    expect((await driver.execute(command, vi.fn())).error?.code).toBe("stale_target");
    expect(writes).toEqual([]);
  });

  it.each([
    "pid",
    "start",
    "window",
    "snapshot",
    "epoch",
    "element",
    "lock",
    "unknown",
    "prompt",
    "secure",
  ])("refuses a changed %s before input", async change => {
    const { driver, snapshot, state, writes } = fixture();
    const command = await snapshot();
    switch (change) {
      case "pid":
        vi.mocked(processIdentity).mockResolvedValue({ ...identity, pid: 72 });
        break;
      case "start":
        vi.mocked(processIdentity).mockResolvedValue({ ...identity, process_started_at: "later" });
        break;
      case "window":
        state.windows = [];
        break;
      case "snapshot":
        await snapshot();
        break;
      case "epoch":
        command.epoch++;
        break;
      case "element":
        state.elements = [{ ...row, automation_id: "other" }];
        break;
      case "lock":
        state.lock = "locked";
        break;
      case "unknown":
        state.lock = "unknown";
        break;
      case "prompt":
        state.securityWindow = true;
        break;
      case "secure":
        state.secureInput = true;
        break;
    }
    expect((await driver.execute(command, vi.fn())).error).toMatchObject({
      code: "stale_target",
      effect_may_have_committed: false,
    });
    expect(writes).toEqual([]);
  });

  it.each([0, 32])("stops after %i characters and invalidates the snapshot", async count => {
    const { driver, snapshot, writes } = fixture();
    const command = { ...(await snapshot()), text: "😀".repeat(40) };
    const result = await driver.execute(command, () => {
      if (writes.length * 32 >= count) throw new Error("operator_active");
    });
    expect(result.error).toEqual({
      code: "operator_active",
      characters_sent: count,
      effect_may_have_committed: count > 0,
    });
    expect(writes).toHaveLength(count / 32);
    expect((await driver.execute(command, vi.fn())).error?.code).toBe("stale_target");
  });

  it("uses fresh private tokens for each part and returns the final window", async () => {
    const { driver, snapshot, writes } = fixture();
    const command = { ...(await snapshot()), text: "😀".repeat(33) };
    const result = await driver.execute(command, vi.fn());
    expect(writes).toEqual([
      {
        name: "type_text",
        args: { pid: 71, element_token: "s00000002:0", text: "😀".repeat(32), literal: true },
      },
      {
        name: "type_text",
        args: { pid: 71, element_token: "s00000003:0", text: "😀", literal: true },
      },
    ]);
    expect(result.effect).toBe("confirmed");
    expect(result.snapshot?.snapshot_id).not.toBe(command.snapshot_id);
    expect(JSON.stringify(result)).not.toMatch(/s0000000|private/u);
  });

  it("does not repeat input or return diagnostics after an unknown result", async () => {
    const { driver, snapshot, writes, state } = fixture();
    const command = await snapshot();
    state.fail = true;
    const result = await driver.execute(command, vi.fn());
    expect(result.error).toEqual({
      code: "native_apps_unavailable",
      characters_sent: 0,
      effect_may_have_committed: true,
    });
    expect(writes).toHaveLength(1);
    expect(service.close).toHaveBeenCalledOnce();
  });

  it("launches only the permitted bundle and reads its windows", async () => {
    const { driver, writes } = fixture();
    const command: Command = { ...request, op: "open" };
    expect((await driver.execute({ ...command, grants: [] }, vi.fn())).error?.code).toBe(
      "native_app_not_allowed"
    );
    expect(await driver.execute(command, vi.fn())).toEqual({
      effect: "confirmed",
      windows: [{ window_id: "17", title: "Document" }],
    });
    expect(writes).toEqual([{ name: "launch_app", args: { bundle_id: grant.app_id } }]);
    await driver.close();
    expect(service.close).toHaveBeenCalledOnce();
  });

  it.each([
    { action: "press", name: "click", args: { element_token: "s00000002:0", action: "press" } },
    {
      action: "press_key",
      name: "press_key",
      args: { element_token: "s00000002:0", key: "return" },
    },
    { action: "set_value", name: "set_value", args: { element_token: "s00000002:0", value: "x" } },
    {
      action: "scroll",
      name: "scroll",
      args: { element_token: "s00000002:0", direction: "down", amount: 3 },
    },
    { action: "menu", name: "invoke_menu", args: { window_id: 17, path: ["File", "Save"] } },
  ] as const)("maps $action to one exact target", async ({ action, name, args }) => {
    const { driver, snapshot, writes } = fixture();
    const command = await snapshot();
    if (action === "menu") delete command.element_id;
    const result = await driver.execute(
      { ...command, action, key: "return", direction: "down", menu: ["File", "Save"] },
      vi.fn()
    );
    expect(result.effect).toBe("confirmed");
    expect(writes).toEqual([{ name, args: { pid: 71, ...args } }]);
  });

  it.each(["unverifiable", "partial", "suspected_noop"])(
    "never reports %s as success",
    async effect => {
      const { driver, snapshot, state, writes } = fixture();
      const command = await snapshot();
      state.effect = effect;
      const result = await driver.execute(command, vi.fn());
      expect(result.error?.effect_may_have_committed).toBe(true);
      expect(result.effect).toBeUndefined();
      expect((await driver.execute(command, vi.fn())).error?.code).toBe("stale_target");
      expect(writes).toHaveLength(1);
    }
  );

  it("refuses a scroll over 50 before input", async () => {
    const { driver, snapshot, writes } = fixture();
    const result = await driver.execute(
      { ...(await snapshot()), action: "scroll", direction: "up", amount: 51 },
      vi.fn()
    );
    expect(result.error?.code).toBe("stale_target");
    expect(writes).toHaveLength(0);
  });

  it.each([true, false])(
    "revalidates the approved content after focus changes, changed=%s",
    async changed => {
      const { driver, snapshot, state, writes } = fixture();
      const command = await snapshot();
      state.elements = [
        { ...row, focused: false, ...(changed ? { value: "another document" } : {}) },
      ];
      const result = await driver.execute({ ...command, epoch: 4, approved_epoch: 3 }, vi.fn());
      expect(writes.length).toBe(changed ? 0 : 1);
      if (changed) expect(result.error?.code).toBe("stale_target");
      else expect(result.effect).toBe("confirmed");
    }
  );

  it("keeps typing when TextEdit grows the same text area", async () => {
    const { driver, snapshot, state, writes } = fixture();
    const command = await snapshot();
    const result = await driver.execute({ ...command, text: "x".repeat(40) }, () => {
      if (writes.length === 1)
        state.elements = [{ ...row, frame: [0, 0, 800, 900], label: "new label" }];
    });
    expect(result.effect).toBe("confirmed");
    expect(writes).toHaveLength(2);
  });

  it("returns the count before the deadline and refuses excessive typing", async () => {
    const { driver, snapshot, writes } = fixture();
    const command = await snapshot();
    expect(
      (await driver.execute({ ...command, text: "x".repeat(1001) }, vi.fn())).error?.code
    ).toBe("stale_target");
    expect(writes).toHaveLength(0);
    const now = vi.spyOn(Date, "now").mockReturnValue(10000);
    try {
      const next = await snapshot();
      const result = await driver.execute(
        { ...next, deadline_ms: 20000, text: "x".repeat(70) },
        () => {
          if (writes.length === 1) now.mockReturnValue(20001);
        }
      );
      expect(writes).toHaveLength(1);
      expect(result.error).toEqual({
        code: "action_timeout",
        characters_sent: 32,
        effect_may_have_committed: true,
      });
    } finally {
      now.mockRestore();
    }
  });

  it("stops text when the driver cannot confirm delivery", async () => {
    const { driver, snapshot, state, writes } = fixture();
    const command = await snapshot();
    state.effect = "unverifiable";
    const result = await driver.execute({ ...command, text: "a".repeat(64) }, vi.fn());
    expect(result.error?.effect_may_have_committed).toBe(true);
    expect(writes).toHaveLength(1);
  });
});

describe.each(["win32", "linux"] as const)("Executable targets on %s", platform => {
  const path = platform === "win32" ? "C:\\Program Files\\Editor\\Editor.exe" : "/usr/bin/editor";
  const id = executableID(path);
  const app: App = { app_id: id, display_name: "Editor", access: "control" };
  beforeEach(() => {
    vi.restoreAllMocks();
    service.call.mockReset();
    service.manifests.length = 0;
  });

  it.each([
    "ready",
    "remote_session",
    "stale_target",
    "native_app_not_allowed",
    "unsupported_platform",
  ])("checks the desktop again at dispatch with guard result %s", async state => {
    const { driver, writes } = fixture(platform);
    const targets = ExecutableTargets.prototype;
    vi.spyOn(targets, "installed").mockResolvedValue([{ app_id: id, display_name: "Editor" }]);
    vi.spyOn(targets, "path").mockReturnValue(path);
    vi.spyOn(targets, "identity").mockResolvedValue(identity);
    const guard = vi.spyOn(targets, "guard").mockImplementation(async () => {
      if (state !== "ready") throw new Error(state);
    });
    const command: Command = { ...request, app_id: id, grants: [app] };
    expect(await driver.status(() => true)).toEqual({
      state: "ready",
      apps: [{ app_id: id, display_name: "Editor" }],
    });
    const { snapshot } = await driver.execute(command, vi.fn());
    if (!snapshot) throw new Error("missing_snapshot");
    const result = await driver.execute(
      {
        ...command,
        op: "act",
        action: "type_text",
        text: "x",
        element_id: "0",
        snapshot_id: snapshot.snapshot_id,
      },
      vi.fn()
    );
    expect(guard).toHaveBeenCalledOnce();
    expect(writes).toHaveLength(state === "ready" ? 1 : 0);
    if (state === "ready") expect(result.effect).toBe("confirmed");
    else expect(result.error).toMatchObject({ code: state, effect_may_have_committed: false });
    const manifest = JSON.parse(service.manifests.at(-1) ?? "");
    expect(manifest.resources.apps).toEqual([
      { executable: path, windows: "all", launch: true },
      ...(platform === "win32"
        ? [{ executable: "\\\\?\\" + path, windows: "all", launch: false }]
        : []),
    ]);
    expect(new ExecutableTargets("resources", platform).launch(id)).toEqual(
      platform === "win32" ? { path } : { launch_path: path }
    );
    expect(service.call.mock.calls.some(([name]) => name === "check_permissions")).toBe(false);
  });
});
