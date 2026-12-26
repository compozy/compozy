// Suite: window-manager settings section adapter
// Invariant: every read and write is scoped to one trimmed workspace/client, a
// refused mutation keeps the daemon's conflict names, and a 200 that is not a
// window-manager section is not treated as a usable section.
// Owning layer: unit. Canonical suite for this adapter's envelope — layouts
// snapshot/CAS stays on window-manager-layouts-api.test.ts; general settings
// fetch stays on settings-api.test.ts; the shortcut table spies the write.
// Boundary IN: fetchWindowManagerSettings / updateWindowManagerBindings.
// Boundary OUT: React Query cache and the settings shortcut surfaces.
// Not duplicating: cmd-palette-api.test.ts (palette view/catalog transport).

import type { paths } from "@compozy/client";
import type { Client } from "openapi-fetch";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ZodError } from "zod";

import {
  fetchWindowManagerSettings,
  parseSettingsWindowManagerSection,
  updateWindowManagerBindings,
  WindowManagerSettingsError,
  WindowManagerBindingsApplyError,
  type WindowManagerSettingsWire,
} from "@/systems/os";

import { settingsReloadAppliedFixture } from "../../mocks/fixtures";
import { settingsWindowManagerSectionFixture } from "../../mocks/window-manager-fixtures";

type SettingsTransport<Method extends "GET" | "PATCH"> = (
  ...args: Parameters<Client<Pick<paths, "/api/settings/window-manager">>[Method]>
) => Promise<{ response: Response; data?: unknown; error?: unknown }>;

const apiClient = vi.hoisted(() => ({
  GET: vi.fn<SettingsTransport<"GET">>(),
  PATCH: vi.fn<SettingsTransport<"PATCH">>(),
}));

vi.mock("@/lib/api-client", async importOriginal => {
  const actual = await importOriginal<typeof import("@/lib/api-client")>();
  return { ...actual, apiClient };
});

/** Clone the wire fixture so malformed-response cases cannot leak into another test. */
function sectionWire(): WindowManagerSettingsWire {
  return structuredClone(settingsWindowManagerSectionFixture) as WindowManagerSettingsWire;
}

describe("window-manager settings API adapter", () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it("Should reject a 200 that omits the required command list [RA0252]", async () => {
    const wire = sectionWire();
    delete (wire as { commands?: unknown }).commands;
    apiClient.GET.mockResolvedValue({
      data: wire,
      error: undefined,
      response: new Response(null, { status: 200 }),
    });

    await expect(
      fetchWindowManagerSettings({ workspaceId: "workspace:alpha" })
    ).rejects.toBeInstanceOf(ZodError);
  });

  it("Should reject an empty 200 instead of inventing a section [RA0252]", async () => {
    apiClient.GET.mockResolvedValue({
      data: undefined,
      error: undefined,
      response: new Response(null, { status: 200 }),
    });

    await expect(fetchWindowManagerSettings({ workspaceId: "workspace:alpha" })).rejects.toThrow(
      /Unable to load window-management settings\.: empty response \(200\)/
    );
  });

  it("Should keep daemon conflict code, owner, chord, and alias [RA0252]", async () => {
    apiClient.PATCH.mockResolvedValue({
      data: undefined,
      error: {
        error: "shortcut_conflict",
        message: "⌘N is already used by New session",
        owner: "session.new",
        chord: "meta+KeyN",
        alias: "ns",
      },
      response: new Response(null, { status: 409 }),
    });

    await expect(
      updateWindowManagerBindings({
        workspaceId: "workspace:alpha",
        shortcuts: { "ext.notes.capture": ["meta+KeyN"] },
      })
    ).rejects.toMatchObject({
      name: WindowManagerSettingsError.name,
      status: 409,
      code: "shortcut_conflict",
      owner: "session.new",
      chord: "meta+KeyN",
      alias: "ns",
      message: "⌘N is already used by New session",
    });
  });

  it("Should drop blank conflict names and unknown mutation codes [RA0252]", async () => {
    apiClient.PATCH.mockResolvedValue({
      data: undefined,
      error: {
        error: "not_a_settings_code",
        owner: "   ",
        chord: "",
        alias: "  ",
      },
      response: new Response(null, { status: 500 }),
    });

    await expect(
      updateWindowManagerBindings({ workspaceId: "workspace:alpha", aliases: {} })
    ).rejects.toMatchObject({
      name: WindowManagerSettingsError.name,
      status: 500,
      code: null,
      owner: null,
      chord: null,
      alias: null,
      message: "Unable to save the keyboard shortcut.",
    });
  });

  it("Should negotiate layout markers on both the initial read and the mutation receipt", async () => {
    const accept = "application/json; shortcuts=layout-v1";
    const scope = { workspaceId: null };
    const wire = sectionWire();
    const shortcuts = { "layout.undo": ["layout:meta+KeyZ", "meta+KeyQ"] };
    wire.config.shortcuts = shortcuts;
    wire.effective_shortcuts["layout.undo"] = ["meta+KeyZ", "meta+KeyQ"];
    const ok = () => new Response(null, { headers: { "Content-Type": accept } });
    apiClient.GET.mockResolvedValueOnce({ data: wire, response: ok() });
    apiClient.PATCH.mockResolvedValueOnce({
      data: { ...wire, apply: settingsReloadAppliedFixture },
      response: ok(),
    });
    const loaded = await fetchWindowManagerSettings(scope);
    expect(loaded.layoutShortcuts).toBe(true);
    expect(loaded.config.shortcuts).toEqual(shortcuts);
    expect(apiClient.GET.mock.calls[0]?.[1]).toMatchObject({ headers: { Accept: accept } });
    const { section } = await updateWindowManagerBindings({
      ...scope,
      shortcuts: loaded.config.shortcuts,
    });
    expect(apiClient.PATCH.mock.calls[0]?.[1]).toMatchObject({
      headers: { Accept: accept },
      body: { shortcuts },
    });
    expect(section.layoutShortcuts).toBe(true);
    expect(section.config.shortcuts).toEqual(shortcuts);
    expect(section.config.effectiveShortcuts["layout.undo"]).toEqual(["meta+KeyZ", "meta+KeyQ"]);
  });

  it("Should refuse layout markers in the daemon defaults and the effective keymap", () => {
    for (const field of ["defaults", "effective_shortcuts"] as const) {
      const wire = sectionWire();
      wire[field]["layout.undo"] = ["layout:meta+KeyZ"];
      expect(() => parseSettingsWindowManagerSection(wire)).toThrow(ZodError);
    }
  });

  it("Should encode trimmed workspace and client on the query [RA0252]", async () => {
    const wire = sectionWire();
    apiClient.GET.mockResolvedValue({
      data: wire,
      error: undefined,
      response: new Response(null, { status: 200 }),
    });

    const section = await fetchWindowManagerSettings({
      workspaceId: "  workspace:alpha  ",
      clientId: "  shell-1  ",
      clientProfile: "  marketing  ",
    });

    expect(apiClient.GET).toHaveBeenCalledWith(
      "/api/settings/window-manager",
      expect.objectContaining({
        params: {
          query: {
            scope: "workspace",
            workspace_id: "workspace:alpha",
            client_id: "shell-1",
            client_profile: "marketing",
          },
        },
      })
    );
    expect(section.workspaceId).toBe(wire.workspace_id);
    expect(section.commands).toHaveLength(wire.commands.length);
    expect(section).toEqual(parseSettingsWindowManagerSection(wire));
  });

  it("Should encode global scope when the workspace token is empty [RA0252]", async () => {
    apiClient.GET.mockResolvedValue({
      data: sectionWire(),
      error: undefined,
      response: new Response(null, { status: 200 }),
    });

    await fetchWindowManagerSettings({ workspaceId: "   " });

    expect(apiClient.GET).toHaveBeenLastCalledWith(
      "/api/settings/window-manager",
      expect.objectContaining({
        params: { query: { scope: "user" } },
      })
    );
  });

  it("Should send complete maps and keep overwrite off the wire until asked [RA0252]", async () => {
    const wire = sectionWire();
    apiClient.PATCH.mockResolvedValue({
      data: { ...wire, apply: settingsReloadAppliedFixture },
      error: undefined,
      response: new Response(null, { status: 200 }),
    });

    await updateWindowManagerBindings({
      workspaceId: "workspace:alpha",
      shortcuts: { "window.close": ["meta+KeyW"] },
      globalShortcuts: { "palette.summon.global": "meta+shift+KeyK" },
      aliases: { "session.new": "ns" },
    });

    expect(apiClient.PATCH).toHaveBeenCalledWith(
      "/api/settings/window-manager",
      expect.objectContaining({
        params: { query: { scope: "workspace", workspace_id: "workspace:alpha" } },
        body: {
          shortcuts: { "window.close": ["meta+KeyW"] },
          global_shortcuts: { "palette.summon.global": "meta+shift+KeyK" },
          aliases: { "session.new": "ns" },
        },
      })
    );

    await updateWindowManagerBindings({
      workspaceId: "workspace:alpha",
      shortcuts: { "window.close": ["meta+KeyW"] },
      overwrite: true,
    });

    expect(apiClient.PATCH).toHaveBeenLastCalledWith(
      "/api/settings/window-manager",
      expect.objectContaining({
        body: expect.objectContaining({ overwrite: true }),
      })
    );
  });
  it.each([
    { applied: false, next_action: "retry" },
    {
      partial_failures: [
        {
          subsystem: "window-manager",
          diagnostic: { title: "Apply failed", message: "Renderer unavailable" },
        },
      ],
    },
    { applied: false },
  ])("Should retain canonical saved bindings when application fails: %j", async patch => {
    const wire = sectionWire();
    wire.config.shortcuts = { "window.close": ["meta+KeyW"] };
    const apply = { ...settingsReloadAppliedFixture, ...patch };
    apiClient.PATCH.mockResolvedValue({
      data: { ...wire, apply },
      response: new Response(null, { status: 200 }),
    });
    const failure = await updateWindowManagerBindings({
      workspaceId: "workspace:alpha",
      shortcuts: { "window.close": ["meta+KeyW"] },
    }).catch(error => error);
    expect(failure).toBeInstanceOf(WindowManagerBindingsApplyError);
    expect(failure.result).toEqual({ section: parseSettingsWindowManagerSection(wire), apply });
    expect(failure.message).toMatch(/saved.*(failed|not applied)/);
  });

  it.each(["restart-daemon", "new-session"])(
    "Should retain pending %s actions and warnings",
    async next_action => {
      const wire = sectionWire();
      const apply = {
        ...settingsReloadAppliedFixture,
        applied: false,
        next_action,
        warnings: ["Some shortcuts await application"],
      };
      apiClient.PATCH.mockResolvedValue({
        data: { ...wire, apply },
        response: new Response(null, { status: 200 }),
      });
      await expect(
        updateWindowManagerBindings({ workspaceId: null, aliases: {} })
      ).resolves.toEqual({ section: parseSettingsWindowManagerSection(wire), apply });
    }
  );

  it("Should reject a successful HTTP response without a verifiable apply receipt", async () => {
    apiClient.PATCH.mockResolvedValue({
      data: sectionWire(),
      response: new Response(null, { status: 200 }),
    });
    await expect(
      updateWindowManagerBindings({ workspaceId: null, aliases: {} })
    ).rejects.toBeInstanceOf(ZodError);
  });

  it("Should parse section revision, forward expected_revision, and surface 409 settings_stale", async () => {
    const wire = { ...sectionWire(), revision: "sha256:wm-rev-1" };
    apiClient.GET.mockResolvedValueOnce({
      data: wire,
      error: undefined,
      response: new Response(null, { status: 200 }),
    });
    const loaded = await fetchWindowManagerSettings({ workspaceId: "workspace:alpha" });
    expect(loaded.revision).toBe("sha256:wm-rev-1");

    apiClient.PATCH.mockResolvedValueOnce({
      data: undefined,
      error: {
        code: "settings_stale",
        error: "Settings changed since you last loaded this section.",
        current_revision: "sha256:wm-rev-2",
      },
      response: new Response(null, { status: 409 }),
    });

    await expect(
      updateWindowManagerBindings({
        workspaceId: "workspace:alpha",
        shortcuts: { "window.close": ["meta+KeyW"] },
        expectedRevision: "sha256:wm-rev-1",
      })
    ).rejects.toMatchObject({
      name: WindowManagerSettingsError.name,
      status: 409,
      code: "settings_stale",
      currentRevision: "sha256:wm-rev-2",
    });
    expect(apiClient.PATCH).toHaveBeenCalledWith(
      "/api/settings/window-manager",
      expect.objectContaining({
        body: expect.objectContaining({ expected_revision: "sha256:wm-rev-1" }),
      })
    );
  });
});
