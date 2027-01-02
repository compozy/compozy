import { describe, it, expect } from "vitest";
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
