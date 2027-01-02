import { describe, it, expect } from "vitest";
import { environmentRefusal, sessionRefusal, systemPath, nativeImage } from "../x11";
import { project } from "../target";
import { executableID, windowsPath } from "../executable-target";
import type { Command } from "../protocol";

describe("Desktop targets", () => {
  const path = "C:\\Program Files\\Editor\\Editor.exe";
  const id = executableID(path);
  const request: Command = { op: "snapshot", app_id: id, grants: [], window_id: "17", epoch: 3 };
  const identity = { pid: 71, process_started_at: "2026-12-20T21:30:22.123Z" };
  const row = { element_index: 0, role: "AXTextArea", automation_id: "body", value: "sample" };
  const data = { pid: identity.pid, window_id: 17, elements: [row], snapshot_id: "s00000001" };

  it("hides secure fields, their children and images and enforces the byte and row budgets", () => {
    const image = "/9j/AA==";
    const reply = {
      image,
      data: {
        ...data,
        elements: [
          { ...row, subrole: "AXSecureTextField", value: "secret" },
          { ...row, element_index: 1, parent_index: 0, value: "secret" },
        ],
      },
    };
    const withImage = { ...request, include_image: true };
    const hidden = project(withImage, identity, reply);
    expect(hidden.snapshot.elements).toEqual([]);
    expect(hidden.snapshot.image).toBeUndefined();
    expect(hidden.handles.size).toBe(0);
    expect(project(request, identity, { data, image }).snapshot.image).toBeUndefined();
    expect(project(withImage, identity, { data, image }).snapshot.image).toBe(image);
    expect(
      project(withImage, identity, { data: { ...data, truncated: true }, image }).snapshot.image
    ).toBeUndefined();
    for (const value of ["x", "漢".repeat(100)]) {
      const elements = Array.from({ length: 550 }, (_, element_index) => ({
        ...row,
        value,
        element_index,
      }));
      const { snapshot } = project(request, identity, { data: { ...data, elements } });
      expect(snapshot.truncated).toBe(true);
      expect(snapshot.elements.length).toBeLessThanOrEqual(500);
      expect(Buffer.byteLength(JSON.stringify(snapshot))).toBeLessThanOrEqual(65536);
    }
  });
  it("uses a direct executable instead of a shortcut, package host or display name", () => {
    const row = { kind: "desktop", bundle_id: path, launch_path: path, name: "Chrome" };
    expect(windowsPath(row)).toBe(path);
    expect(executableID(path.toLowerCase())).toBe(id);
    expect(executableID(path.replace("Editor\\", "Other\\"))).not.toBe(id);
    for (const candidate of [
      { ...row, kind: "uwp" },
      { ...row, launch_path: path + " --app" },
      { ...row, bundle_id: "other" },
      ...[
        "C:\\Windows\\System32\\wscript.exe",
        "C:\\Program Files\\WindowsApps\\host.exe",
        "C:\\Program Files\\x\\..\\fake.exe",
        "shell:AppsFolder\\package!app",
      ].map(value => ({ ...row, bundle_id: value, launch_path: value })),
    ])
      expect(windowsPath(candidate)).toBeUndefined();
  });
});

describe("Local X11", () => {
  const env = { XDG_SESSION_TYPE: "x11", DISPLAY: ":0", XDG_CURRENT_DESKTOP: "Xfce" };
  const local =
    "Remote=no\nType=x11\nSeat=seat0\nUser=1000\nDisplay=:0\nActive=yes\nLockedHint=no\nDesktop=xfce";
  it("rejects Wayland, XWayland, hidden shell prompts and forwarded displays", () => {
    expect(environmentRefusal(env)).toBeUndefined();
    for (const changed of [
      { XDG_SESSION_TYPE: "wayland" },
      { WAYLAND_DISPLAY: "wayland-0" },
      { WAYLAND_SOCKET: "3" },
      { XDG_CURRENT_DESKTOP: "ubuntu:GNOME" },
    ]) {
      expect(environmentRefusal({ ...env, ...changed })).toBe("unsupported_platform");
    }
    expect(environmentRefusal({ ...env, DISPLAY: "localhost:11.0" })).toBe("remote_session");
    expect(environmentRefusal({ ...env, SSH_TTY: "/dev/pts/1" })).toBe("remote_session");
  });
  it("requires an active, unlocked session for this user and display", () => {
    expect(sessionRefusal(local, ":0.0", 1000)).toBeUndefined();
    expect(sessionRefusal(local, ":1", 1000)).toBe("unsupported_platform");
    expect(sessionRefusal(local, ":0", 1001)).toBe("unsupported_platform");
    for (const [key, expected] of [
      ["Remote=yes", "remote_session"],
      ["Type=wayland", "unsupported_platform"],
      ["Active=no", "stale_target"],
      ["LockedHint=yes", "stale_target"],
    ] as const) {
      const report = local
        .split("\n")
        .map(line => (line.split("=")[0] === key.split("=")[0] ? key : line))
        .join("\n");
      expect(sessionRefusal(report, ":0", 1000)).toBe(expected);
    }
    expect(sessionRefusal(local.replace("LockedHint=no", ""), ":0", 1000)).toBe("stale_target");
  });
  it("uses only an installed native executable and never a launcher", () => {
    const row = { kind: "desktop", bundle_id: "editor", launch_path: "mousepad" };
    expect(systemPath(row)).toBe("/usr/bin/mousepad");
    expect(executableID("/usr/bin/Mousepad")).not.toBe(executableID("/usr/bin/mousepad"));
    for (const launch_path of [
      "flatpak",
      "snap",
      "env",
      "sh",
      "/tmp/editor",
      "/usr/bin/flatpak run x",
      "/snap/bin/editor",
      "editor.AppImage",
      "/usr/bin/../bin/editor",
    ]) {
      expect(systemPath({ ...row, launch_path })).toBeUndefined();
    }
    const header = Buffer.alloc(12);
    header.writeUInt32BE(0x7f454c46);
    expect(nativeImage(header)).toBe(true);
    header.write("AI", 8);
    expect(nativeImage(header)).toBe(false);
    expect(nativeImage(Buffer.from("#!/bin/bash\n"))).toBe(false);
  });
});
