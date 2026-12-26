// Suite: window-manager wire schemas
// Invariant: strict event parsing recognizes window.navigate and client presentation frames only
// when the frame revision matches the client revision; v6 frames carry tabs and the client's
// active tab. The stream accepts only commands in the current contract.
// Owning layer: the Web window-manager wire decoder.
import { describe, expect, it } from "vitest";

import {
  parseWindowManagerCommandResult,
  parseWindowManagerRegisteredClientView,
} from "../window-manager-schemas";
import { parseWindowManagerStreamFrame } from "../window-manager-stream-schema";

function eventFrame(commandId: string) {
  return {
    type: "event",
    workspace_id: "workspace:test",
    revision: 4,
    event: {
      workspace_id: "workspace:test",
      revision: 4,
      command_id: commandId,
      changes: {},
      actor: { kind: "web", id: "client:web" },
      origin: "web",
      occurred_at: "2026-07-22T00:00:00Z",
    },
  };
}

function clientFrame(frameRevision: number, presentationRevision: number) {
  return {
    type: "client",
    workspace_id: "workspace:test",
    revision: frameRevision,
    client: {
      workspace_id: "workspace:test",
      client_id: "client:web",
      kind: "browser",
      presentation_revision: presentationRevision,
      context_revision: 1,
      active_desktop_id: "desktop:main",
      focus_order: [],
      active_tab: { "desktop:main": "tab:main" },
      palette_context: {
        window_focused: false,
        window_in_split: false,
        desktop_window_count: 0,
        scope_global: false,
        shell_desktop: false,
        workspace_trusted: true,
      },
      connected_at: "2026-07-22T00:00:00Z",
      global_shortcuts: [],
    },
  };
}

function snapshotFrame() {
  return {
    type: "snapshot",
    workspace_id: "workspace:test",
    revision: 4,
    snapshot: {
      version: 6,
      workspace_id: "workspace:test",
      revision: 4,
      desktops: [
        {
          id: "desktop:main",
          name: "Main",
          order: 0,
          tabs: [
            {
              id: "tab:main",
              pinned: false,
              root: { id: "leaf:main", kind: "leaf", window_id: "window:main" },
            },
          ],
          active_tab_id: "tab:main",
        },
      ],
      windows: {
        "window:main": {
          id: "window:main",
          app: "dashboard",
          route: { pathname: "/", search: {} },
          nav_stack: [],
          desktop_id: "desktop:main",
          tab_id: "tab:main",
        },
      },
      closed_entry_count: 0,
      overrides: {},
      updated_at: "2026-07-22T00:00:00Z",
    },
  };
}

describe("parseWindowManagerStreamFrame", () => {
  it("Should accept window.navigate as a strict topology event command", () => {
    const parsed = parseWindowManagerStreamFrame(eventFrame("window.navigate"));

    expect(parsed).toMatchObject({
      type: "event",
      workspaceId: "workspace:test",
      revision: 4,
      event: { commandId: "window.navigate" },
    });
  });

  it.each([
    "window.stack.group",
    "window.stack.reorder",
    "window.resize",
    "window.zoom",
    "layout.frame_resize",
  ])("Should reject a retired command in a live event (%s)", command => {
    expect(() => parseWindowManagerStreamFrame(eventFrame(command))).toThrow();
  });

  it("Should parse a v6 snapshot into tabs with the desktop's default tab", () => {
    const parsed = parseWindowManagerStreamFrame(snapshotFrame());
    if (parsed.type !== "snapshot") throw new Error("expected snapshot frame");

    expect(parsed.snapshot.desktops[0]).toEqual({
      id: "desktop:main",
      name: "Main",
      order: 0,
      tabs: [
        {
          id: "tab:main",
          pinned: false,
          root: { id: "leaf:main", kind: "leaf", windowId: "window:main" },
        },
      ],
      activeTabId: "tab:main",
    });
    expect(parsed.snapshot.windows["window:main"]?.tabId).toBe("tab:main");
    expect(parsed.snapshot.migration).toBeNull();
  });

  it("Should parse a desktop with no tabs as an empty desktop (#1799)", () => {
    const base = snapshotFrame();
    const frame = {
      ...base,
      snapshot: {
        ...base.snapshot,
        desktops: [{ id: "desktop:main", name: "Main", order: 0, tabs: [], active_tab_id: "" }],
        windows: {},
      },
    };
    const parsed = parseWindowManagerStreamFrame(frame);
    if (parsed.type !== "snapshot") throw new Error("expected snapshot frame");

    expect(parsed.snapshot.desktops[0]).toMatchObject({ tabs: [], activeTabId: "" });
  });

  it("Should reject command IDs outside the semantic registry", () => {
    expect(() => parseWindowManagerStreamFrame(eventFrame("window.teleport"))).toThrow();
  });

  it("Should reject snapshot and event identities that disagree with their envelopes", () => {
    const snapshotWorkspaceMismatch = snapshotFrame();
    snapshotWorkspaceMismatch.snapshot.workspace_id = "workspace:other";
    expect(() => parseWindowManagerStreamFrame(snapshotWorkspaceMismatch)).toThrow(
      "Snapshot frame workspace must match snapshot workspace_id."
    );

    const snapshotRevisionMismatch = snapshotFrame();
    snapshotRevisionMismatch.snapshot.revision = 3;
    expect(() => parseWindowManagerStreamFrame(snapshotRevisionMismatch)).toThrow(
      "Snapshot frame revision must match snapshot revision."
    );

    const eventWorkspaceMismatch = eventFrame("window.navigate");
    eventWorkspaceMismatch.event.workspace_id = "workspace:other";
    expect(() => parseWindowManagerStreamFrame(eventWorkspaceMismatch)).toThrow(
      "Event frame workspace must match event workspace_id."
    );

    const eventRevisionMismatch = eventFrame("window.navigate");
    eventRevisionMismatch.event.revision = 3;
    expect(() => parseWindowManagerStreamFrame(eventRevisionMismatch)).toThrow(
      "Event frame revision must match event revision."
    );
  });

  it("Should read the client's active tabs and require them on every client view", () => {
    const parsed = parseWindowManagerStreamFrame(clientFrame(3, 3));
    expect(parsed.type === "client" ? parsed.client.activeTab : undefined).toEqual({
      "desktop:main": "tab:main",
    });

    const legacy = clientFrame(3, 3);
    const withoutActiveTab: Record<string, unknown> = { ...legacy.client };
    delete withoutActiveTab.active_tab;
    expect(() => parseWindowManagerStreamFrame({ ...legacy, client: withoutActiveTab })).toThrow();
  });

  it("Should accept a client frame only when both presentation revisions match", () => {
    expect(parseWindowManagerStreamFrame(clientFrame(3, 3))).toMatchObject({
      type: "client",
      revision: 3,
      client: {
        workspaceId: "workspace:test",
        clientId: "client:web",
        presentationRevision: 3,
      },
    });
    expect(() => parseWindowManagerStreamFrame(clientFrame(4, 3))).toThrow(
      "Client frame revision must match presentation_revision."
    );
  });

  it("Should omit attachment tokens from stream client projections", () => {
    const frame = clientFrame(3, 3);
    const parsed = parseWindowManagerStreamFrame({
      ...frame,
      client: { ...frame.client, attachment_token: "tok-1" },
    });
    expect(parsed.type).toBe("client");
    expect(parsed.type === "client" ? parsed.client : undefined).not.toHaveProperty(
      "attachmentToken"
    );
  });

  it("Should accept only strict daemon-to-client command envelopes", () => {
    expect(
      parseWindowManagerStreamFrame({
        type: "client_command",
        workspace_id: "workspace:test",
        command_id: "invocation-a",
        op: "palette.open",
        payload: { args: {} },
      })
    ).toEqual({
      type: "client_command",
      workspaceId: "workspace:test",
      command: {
        commandId: "invocation-a",
        op: "palette.open",
        payload: { args: {} },
      },
    });
    expect(() =>
      parseWindowManagerStreamFrame({
        type: "client_command",
        workspace_id: "workspace:test",
        command_id: "invocation-a",
        op: "palette.open",
        unexpected: true,
      })
    ).toThrow();
  });
});

describe("parseWindowManagerCommandResult", () => {
  it("Should read tab changes with or without warnings and reject retired change fields", () => {
    const response = {
      snapshot: snapshotFrame().snapshot,
      applied: true,
      changes: { tab_split: ["tab:test"] },
    };
    const result = parseWindowManagerCommandResult(response);
    expect(result.changes.tabSplit).toEqual(["tab:test"]);
    expect(result.snapshot.version).toBe(6);
    expect(parseWindowManagerCommandResult({ ...response, deprecations: [] })).toEqual(result);
    expect(
      parseWindowManagerCommandResult({
        ...response,
        deprecations: [
          {
            code: "window_manager_surface_deprecated",
            surface: "window.stack.group",
            removal_release: "v0.8.0",
            message: "Use window.move.",
          },
        ],
      })
    ).toEqual(result);
    expect(() => parseWindowManagerCommandResult({ ...response, deprecations: [{}] })).toThrow();
    expect(() =>
      parseWindowManagerCommandResult({ ...response, changes: { group_ids: ["old"] } })
    ).toThrow();
  });
});

describe("parseWindowManagerRegisteredClientView", () => {
  it("Should require a non-empty attachment token on registration", () => {
    const client = clientFrame(1, 1).client;
    expect(() => parseWindowManagerRegisteredClientView(client)).toThrow(
      "Window-manager registration omitted attachment_token."
    );
    expect(
      parseWindowManagerRegisteredClientView({ ...client, attachment_token: "tok-1" })
        .attachmentToken
    ).toBe("tok-1");
  });
});
