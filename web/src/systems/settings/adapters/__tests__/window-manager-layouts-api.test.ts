import { parseSettingsWindowManagerSection } from "@/systems/os";
// Suite: window-manager Settings adapter
// Invariant: the editor reads document + CAS revision from one authoritative snapshot,
// resource discovery returns the complete unbounded collection exposed by the daemon, a
// document of any accepted version becomes version 6 only through the daemon's preview,
// a refusal keeps the daemon's status and code for the caller to word, and Settings
// never writes a retired window-manager option back.
// Owning layer: Settings HTTP adapter. Boundary OUT: React Query cache and editor presentation.
import { afterEach, describe, expect, it, vi } from "vitest";

import { windowManagerSnapshotFixture } from "@/systems/os/mocks";
import {
  settingsWindowManagerSectionFixture,
  settingsWindowManagerSnapshotFixture,
  windowManagerEarlierLayoutResourceFixture,
  windowManagerLayoutDocumentFixture,
  windowManagerLayoutResourceFixture,
} from "../../mocks/window-manager-fixtures";
import {
  parseWindowManagerLayoutDocument,
  parseWindowManagerLayoutResource,
} from "../../lib/window-manager-layout-schema";
import type { WindowManagerLayoutProfile } from "../../lib/window-manager-layout-types";

import {
  updateWindowManagerSettings,
  applyWindowManagerLayout,
  convertWindowManagerLayoutDocument,
  deleteWindowManagerLayoutProfile,
  exportWindowManagerLayout,
  getWindowManagerLayoutState,
  listWindowManagerLayoutProfiles,
  previewWindowManagerLayout,
  putWindowManagerLayoutProfile,
  validateWindowManagerLayout,
} from "../window-manager-layouts-api";

const apiMocks = vi.hoisted(() => ({
  fetch: vi.fn(),
}));

vi.mock("@/lib/api-client", async importOriginal => ({
  ...(await importOriginal<typeof import("@/lib/api-client")>()),
  apiBaseUrl: "",
  daemonFetch: apiMocks.fetch,
}));

/** Return a JSON transport response for the adapter’s fetch boundary. */
function jsonResponse(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { "content-type": "application/json" },
  });
}

afterEach(() => {
  // Reset, not clear: a test that stops early must not leave queued responses
  // for the next one.
  vi.resetAllMocks();
});

describe("window-manager layouts API", () => {
  const receipt = {
    applied: true,
    lifecycle: "live",
    apply_record_id: "apply-1",
    active_generation: 2,
    active_config_hash: "hash",
    next_action: "none",
  };

  it("Should preserve zero gaps and global shortcuts and request current shortcut preservation", async () => {
    const config = parseSettingsWindowManagerSection(settingsWindowManagerSectionFixture).config;
    config.gaps = { inner: 0, top: 0, right: 0, bottom: 0, left: 0 };
    config.globalShortcuts = { "palette.summon.global": "meta+shift+Space" };
    apiMocks.fetch.mockResolvedValueOnce(
      jsonResponse({ ...settingsWindowManagerSectionFixture, apply: receipt })
    );
    const result = await updateWindowManagerSettings(config);
    const request = JSON.parse(apiMocks.fetch.mock.calls[0]?.[1].body);
    expect(request).toMatchObject({
      preserve_shortcuts: true,
      config: { gaps: config.gaps, global_shortcuts: config.globalShortcuts },
    });
    expect(result.apply).toEqual(receipt);
  });

  it("Should leave every retired option out of a window-manager save", async () => {
    const config = parseSettingsWindowManagerSection(settingsWindowManagerSectionFixture).config;
    apiMocks.fetch.mockResolvedValueOnce(
      jsonResponse({ ...settingsWindowManagerSectionFixture, apply: receipt })
    );

    await updateWindowManagerSettings(config);

    const sent = JSON.parse(apiMocks.fetch.mock.calls[0]?.[1].body).config;
    for (const retired of [
      "raise_on_focus",
      "drag_away_policy",
      "group_move_modifier",
      "snap",
      "bindings",
    ]) {
      expect(sent).not.toHaveProperty(retired);
    }
    expect(sent).toHaveProperty("focus_policy");
    expect(sent).toHaveProperty("shortcuts");
  });

  it.each([
    { applied: false, next_action: "retry" },
    { applied: false, next_action: "none" },
    {
      applied: true,
      partial_failures: [
        {
          subsystem: "window-manager",
          diagnostic: { title: "Apply failed", message: "Layout unavailable" },
        },
      ],
    },
  ])("Should reject HTTP success when application failed: %j", async outcome => {
    const config = parseSettingsWindowManagerSection(settingsWindowManagerSectionFixture).config;
    apiMocks.fetch.mockResolvedValueOnce(
      jsonResponse({ ...settingsWindowManagerSectionFixture, apply: { ...receipt, ...outcome } })
    );
    await expect(updateWindowManagerSettings(config)).rejects.toThrow(/Settings saved, but/);
  });

  it("Should expose failure diagnostics, warnings, and the daemon's recovery action", async () => {
    const config = parseSettingsWindowManagerSection(settingsWindowManagerSectionFixture).config;
    apiMocks.fetch.mockResolvedValueOnce(
      jsonResponse({
        ...settingsWindowManagerSectionFixture,
        apply: {
          ...receipt,
          applied: false,
          next_action: "restart-daemon",
          warnings: ["A runtime dependency is unavailable"],
          partial_failures: [
            {
              subsystem: "window-manager",
              diagnostic: {
                title: "Apply failed",
                message: "Layout unavailable",
              },
            },
          ],
        },
      })
    );
    await expect(updateWindowManagerSettings(config)).rejects.toThrow(
      "Settings saved, but apply failed. Layout unavailable · A runtime dependency is unavailable Restart CompozyOS to apply."
    );
  });

  it("Should not claim success for an unverified application receipt", async () => {
    const config = parseSettingsWindowManagerSection(settingsWindowManagerSectionFixture).config;
    apiMocks.fetch.mockResolvedValueOnce(jsonResponse(settingsWindowManagerSectionFixture));
    await expect(updateWindowManagerSettings(config)).rejects.toThrow(
      "The save result could not be verified"
    );
  });

  it.each(["restart-daemon", "new-session"])(
    "Should retain warnings and pending action %s",
    async nextAction => {
      const config = parseSettingsWindowManagerSection(settingsWindowManagerSectionFixture).config;
      const apply = {
        ...receipt,
        applied: nextAction === "new-session",
        next_action: nextAction,
        warnings: ["Action required"],
      };
      apiMocks.fetch.mockResolvedValueOnce(
        jsonResponse({ ...settingsWindowManagerSectionFixture, apply })
      );
      await expect(updateWindowManagerSettings(config)).resolves.toMatchObject({ apply });
    }
  );

  it("Should expose transport and server failures instead of success", async () => {
    const config = parseSettingsWindowManagerSection(settingsWindowManagerSectionFixture).config;
    apiMocks.fetch.mockRejectedValueOnce(new TypeError("Failed to fetch"));
    await expect(updateWindowManagerSettings(config)).rejects.toThrow(
      "Check the connection and retry"
    );
    apiMocks.fetch.mockResolvedValueOnce(
      new Response(JSON.stringify({ error: "Config write failed" }), { status: 500 })
    );
    await expect(updateWindowManagerSettings(config)).rejects.toThrow("Config write failed");
  });

  it("Should forward expected_revision, return revision, and surface 409 settings_stale on Layouts save", async () => {
    const config = parseSettingsWindowManagerSection(settingsWindowManagerSectionFixture).config;
    apiMocks.fetch.mockResolvedValueOnce(
      jsonResponse({
        ...settingsWindowManagerSectionFixture,
        revision: "sha256:wm-rev-2",
        apply: receipt,
      })
    );
    const saved = await updateWindowManagerSettings(config, undefined, "sha256:wm-rev-1");
    expect(JSON.parse(apiMocks.fetch.mock.calls[0]?.[1].body)).toMatchObject({
      expected_revision: "sha256:wm-rev-1",
    });
    expect(saved.revision).toBe("sha256:wm-rev-2");

    apiMocks.fetch.mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          code: "settings_stale",
          error: "Settings changed since you last loaded this section.",
          current_revision: "sha256:wm-rev-3",
        }),
        { status: 409, headers: { "content-type": "application/json" } }
      )
    );
    await expect(
      updateWindowManagerSettings(config, undefined, "sha256:wm-rev-1")
    ).rejects.toMatchObject({
      status: 409,
      code: "settings_stale",
      currentRevision: "sha256:wm-rev-3",
    });
  });

  it("Should derive the exported document and revision from one snapshot response", async () => {
    apiMocks.fetch.mockResolvedValueOnce(jsonResponse(windowManagerSnapshotFixture));

    const state = await getWindowManagerLayoutState(
      windowManagerSnapshotFixture.workspace_id,
      "marketing"
    );

    expect(apiMocks.fetch).toHaveBeenCalledOnce();
    expect(apiMocks.fetch).toHaveBeenCalledWith(
      `/api/workspaces/${windowManagerSnapshotFixture.workspace_id}/window-manager?profile=marketing`,
      { signal: undefined }
    );
    expect(state).toMatchObject({
      revision: windowManagerSnapshotFixture.revision,
      document: {
        version: 6,
        workspaceId: windowManagerSnapshotFixture.workspace_id,
      },
    });
    expect(state.document.desktops).toHaveLength(windowManagerSnapshotFixture.desktops.length);
    expect(Object.keys(state.document.windows)).toEqual(
      Object.keys(windowManagerSnapshotFixture.windows)
    );
  });

  it("Should request every visible layout profile without a silent client-side cap", async () => {
    apiMocks.fetch.mockResolvedValueOnce(
      jsonResponse({ records: [windowManagerLayoutResourceFixture] })
    );

    const profiles = await listWindowManagerLayoutProfiles("workspace-a", "marketing");

    expect(apiMocks.fetch).toHaveBeenCalledOnce();
    expect(apiMocks.fetch).toHaveBeenCalledWith(
      "/api/workspaces/workspace-a/window-manager/layout-profiles?profile=marketing",
      { signal: undefined }
    );
    expect(profiles.map(profile => profile.id)).toEqual([windowManagerLayoutResourceFixture.id]);
  });

  it("Should carry the profile through every layout read and mutation", async () => {
    const document = parseWindowManagerLayoutDocument(windowManagerLayoutDocumentFixture);
    // What Settings writes is always a version 6 document; a listed spec only
    // says where its stored document came from, so the save carries the draft.
    const { source: _source, ...listed } = parseWindowManagerLayoutResource({
      record: windowManagerLayoutResourceFixture,
    }).spec;
    const profile: WindowManagerLayoutProfile = { ...listed, document };
    apiMocks.fetch
      .mockResolvedValueOnce(jsonResponse(windowManagerLayoutDocumentFixture))
      .mockResolvedValueOnce(
        jsonResponse({ workspace_id: "workspace-a", valid: true, diagnostics: [] })
      )
      .mockResolvedValueOnce(
        jsonResponse({
          snapshot: { ...settingsWindowManagerSnapshotFixture, revision: 8 },
          changed: false,
          changes: {},
        })
      )
      .mockResolvedValueOnce(jsonResponse({ snapshot: { revision: 8 }, applied: true }))
      .mockResolvedValueOnce(jsonResponse({ record: windowManagerLayoutResourceFixture }))
      .mockResolvedValueOnce(new Response(null, { status: 204 }));

    await exportWindowManagerLayout("workspace-a", " marketing ");
    await validateWindowManagerLayout("workspace-a", " marketing ", document);
    await previewWindowManagerLayout("workspace-a", " marketing ", 7, document);
    await applyWindowManagerLayout("workspace-a", " marketing ", 7, document);
    await putWindowManagerLayoutProfile(profile, "workspace", "workspace-a", " marketing ", 3);
    await deleteWindowManagerLayoutProfile("workspace-a", " marketing ", profile.id, 3);

    expect(apiMocks.fetch.mock.calls.map(call => call[0])).toEqual([
      "/api/workspaces/workspace-a/window-manager/layout?profile=marketing",
      "/api/workspaces/workspace-a/window-manager/layout/validate?profile=marketing",
      "/api/workspaces/workspace-a/window-manager/preview?profile=marketing",
      "/api/workspaces/workspace-a/window-manager/layout?profile=marketing",
      "/api/workspaces/workspace-a/window-manager/layout-profiles/launch-console?profile=marketing",
      "/api/workspaces/workspace-a/window-manager/layout-profiles/launch-console?profile=marketing",
    ]);
    expect(apiMocks.fetch.mock.calls.map(call => call[1]?.method ?? "GET")).toEqual([
      "GET",
      "POST",
      "POST",
      "PUT",
      "PUT",
      "DELETE",
    ]);
  });

  it("Should reject an empty layout profile before transport", async () => {
    await expect(exportWindowManagerLayout("workspace-a", "   ")).rejects.toMatchObject({
      message: "Profile is required.",
      status: 400,
    });
    expect(apiMocks.fetch).not.toHaveBeenCalled();
  });

  it("Should replace malformed response details with the adapter's safe JSON error", async () => {
    apiMocks.fetch.mockResolvedValueOnce(
      new Response("{not-json", {
        status: 502,
        headers: { "content-type": "application/json" },
      })
    );

    await expect(listWindowManagerLayoutProfiles("workspace-a", "marketing")).rejects.toMatchObject(
      {
        message: "CompozyOS returned invalid JSON.",
        status: 502,
      }
    );
  });

  // Invariant: an imported document's routes reach the editor draft unchanged, even when a window
  // with the same id is open on another route: conversion reads the validate route's canonical
  // form of the file, never a preview of the live layout.
  it("Should convert a document of any version through the validate route, with its own routes", async () => {
    const earlier = windowManagerEarlierLayoutResourceFixture.spec.document;
    apiMocks.fetch.mockResolvedValueOnce(
      jsonResponse({
        workspace_id: "workspace-a",
        valid: true,
        diagnostics: [],
        document: windowManagerLayoutDocumentFixture,
      })
    );

    const document = await convertWindowManagerLayoutDocument("workspace-a", "marketing", earlier);

    expect(apiMocks.fetch).toHaveBeenCalledOnce();
    expect(apiMocks.fetch).toHaveBeenCalledWith(
      "/api/workspaces/workspace-a/window-manager/layout/validate?profile=marketing",
      expect.objectContaining({ method: "POST" })
    );
    const request = JSON.parse(apiMocks.fetch.mock.calls[0]?.[1].body);
    expect(request).toEqual({
      workspace_id: "workspace-a",
      document: { ...earlier, workspace_id: "workspace-a" },
    });
    expect(document).toEqual(parseWindowManagerLayoutDocument(windowManagerLayoutDocumentFixture));
  });

  it("Should refuse a document the daemon finds invalid, with its first diagnostic", async () => {
    apiMocks.fetch.mockResolvedValueOnce(
      jsonResponse({
        workspace_id: "workspace-a",
        valid: false,
        diagnostics: [{ code: "layout_invalid", path: "desktops", message: "no desktops" }],
      })
    );

    await expect(
      convertWindowManagerLayoutDocument("workspace-a", "marketing", { version: 6 })
    ).rejects.toMatchObject({
      name: "WindowManagerLayoutsApiError",
      status: 422,
      message: "no desktops",
    });
  });

  it("Should surface the daemon's refusal when a document cannot be converted", async () => {
    apiMocks.fetch.mockResolvedValueOnce(
      new Response(JSON.stringify({ error: "unsupported layout version 3" }), { status: 422 })
    );

    await expect(
      convertWindowManagerLayoutDocument("workspace-a", "marketing", { version: 3 })
    ).rejects.toThrow("unsupported layout version 3");
  });

  it.each([
    {
      name: "a window-manager refusal",
      body: { error: "window_manager_revision_conflict", code: "window_manager_revision_conflict" },
      status: 409,
      code: "window_manager_revision_conflict",
    },
    {
      name: "a profile refusal",
      body: { error: { code: "profile_not_found", message: "profile was not found" } },
      status: 404,
      code: "profile_not_found",
    },
    {
      name: "a refusal without a code",
      body: { error: "request body too large" },
      status: 413,
      code: null,
    },
  ])("Should carry the status and daemon code of $name", async ({ body, status, code }) => {
    apiMocks.fetch.mockResolvedValueOnce(new Response(JSON.stringify(body), { status }));

    await expect(
      convertWindowManagerLayoutDocument("workspace-a", "marketing", { version: 5 })
    ).rejects.toMatchObject({ name: "WindowManagerLayoutsApiError", status, code });
  });

  it("Should list a profile saved before tabs and splits as an earlier source, untouched", async () => {
    apiMocks.fetch.mockResolvedValueOnce(
      jsonResponse({
        records: [windowManagerEarlierLayoutResourceFixture, windowManagerLayoutResourceFixture],
      })
    );

    const [earlier, current] = await listWindowManagerLayoutProfiles("workspace-a", "marketing");

    expect(earlier?.scope.kind).toBe("user");
    expect(earlier?.spec.source).toEqual({
      kind: "earlier",
      version: 5,
      wire: windowManagerEarlierLayoutResourceFixture.spec.document,
    });
    expect(current?.spec.source.kind).toBe("current");
  });
});
