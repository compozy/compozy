import type { IpcMainInvokeEvent, WebContents } from "electron";
import { describe, expect, it, vi } from "vitest";

import { createBootControl, releaseNotesURL } from "../boot-control";

function bootDocument() {
  const mainFrame = {};
  const page = { mainFrame } as unknown as WebContents;
  const event = { sender: page, senderFrame: mainFrame } as unknown as IpcMainInvokeEvent;
  return { page, event };
}

function control(targetVersion: string | undefined, configFailure = "") {
  const boot = bootDocument();
  let bootPage: WebContents | null = boot.page;
  const quit = vi.fn();
  const openExternal = vi.fn(async (_url: string) => {});
  const forward = vi.fn(async () => ({ accepted: true }));
  const bootControl = createBootControl({
    bootPage: () => bootPage,
    openLogs: async () => "",
    openConfig: async () => configFailure,
    openExternal,
    targetVersion: () => targetVersion,
    quit,
    forward,
  });
  const handle = async (method: string, params: unknown, event = boot.event) =>
    await bootControl(event, method, params);
  return {
    handle,
    openExternal,
    forward,
    quit,
    page: boot.page,
    closeWindow: () => {
      bootPage = null;
    },
  };
}

// Invariant: only the boot page runs boot actions, each action does only what it names, and release notes open
// only the GitHub release of the version this boot moves to.
// Owner: desktop boot control boundary. Canonical suite: boot-control.test.ts.
describe("boot control", () => {
  it("Should open the release notes of the target version", async () => {
    const { handle, openExternal } = control("0.6.0");
    await expect(handle("open_release_notes", {})).resolves.toEqual({ opened: true });
    expect(openExternal).toHaveBeenCalledWith(
      "https://github.com/compozy/compozy/releases/tag/v0.6.0"
    );
  });

  it.each([undefined, "", "0.6", "0.6.0/../../evil", "https://example.com"])(
    "Should refuse release notes for %j",
    async version => {
      const { handle, openExternal } = control(version);
      await expect(handle("open_release_notes", {})).rejects.toThrow("no release notes");
      expect(openExternal).not.toHaveBeenCalled();
    }
  );

  it("Should open the config file and report why it could not open", async () => {
    await expect(control("0.6.0").handle("open_config", {})).resolves.toEqual({ opened: true });
    await expect(
      control("0.6.0", "No application opens this file.").handle("open_config", {})
    ).rejects.toThrow("No application opens this file.");
  });

  it("Should open the hardcoded GitHub issues page for open_issues", async () => {
    const { handle, openExternal } = control(undefined);
    await expect(handle("open_issues", {})).resolves.toEqual({ opened: true });
    expect(openExternal).toHaveBeenCalledWith("https://github.com/compozy/compozy/issues");
  });

  it("Should forward retry and refuse unknown actions", async () => {
    const { handle, forward } = control("0.6.0");
    await expect(handle("retry", {})).resolves.toEqual({ accepted: true });
    expect(forward).toHaveBeenCalledWith("retry", {});
    await expect(handle("format_disk", {})).rejects.toThrow("not supported");
  });

  it("Should refuse every sender that is not the top document of the open boot window", async () => {
    const run = control("0.6.0");
    const subframe = { sender: run.page, senderFrame: {} } as unknown as IpcMainInvokeEvent;
    for (const method of ["quit", "retry", "open_logs", "open_issues"]) {
      for (const event of [bootDocument().event, subframe]) {
        await expect(run.handle(method, {}, event)).rejects.toThrow("not allowed from this frame");
      }
    }
    run.closeWindow();
    await expect(run.handle("quit", {})).rejects.toThrow("not allowed from this frame");
    expect(run.quit).not.toHaveBeenCalled();
    expect(run.forward).not.toHaveBeenCalled();
    expect(run.openExternal).not.toHaveBeenCalled();
  });

  it("Should accept prerelease and v-prefixed versions", () => {
    expect(releaseNotesURL("v0.7.0-beta.2")).toBe(
      "https://github.com/compozy/compozy/releases/tag/v0.7.0-beta.2"
    );
  });
});
