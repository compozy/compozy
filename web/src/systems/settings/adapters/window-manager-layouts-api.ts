import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_layout";
import {
  parseWindowManagerSettingsApply,
  parseSettingsWindowManagerSection,
  fetchWindowManagerSnapshot,
  type WindowManagerConfig,
  windowManagerApplyFailed,
  windowManagerApplyMessage,
  type WindowManagerSettingsApply,
} from "@/systems/os";

import { apiBaseUrl, daemonFetch } from "@/lib/api-client";

import {
  parseWindowManagerLayoutApply,
  parseWindowManagerLayoutDocument,
  parseWindowManagerLayoutPreview,
  parseWindowManagerLayoutResource,
  parseWindowManagerLayoutResources,
  parseWindowManagerLayoutValidation,
  windowManagerLayoutDocumentToWire,
  windowManagerProfileToWire,
} from "../lib/window-manager-layout-schema";
import { windowManagerSettingsConfigToWire } from "../lib/window-manager-settings-wire";
import type {
  WindowManagerLayoutApplyResult,
  WindowManagerLayoutDocument,
  WindowManagerLayoutPreview,
  WindowManagerLayoutProfile,
  WindowManagerLayoutResourceRecord,
  WindowManagerLayoutScopeKind,
  WindowManagerLayoutState,
  WindowManagerLayoutValidation,
} from "../lib/window-manager-layout-types";
import { windowManagerSnapshotToLayoutState } from "../lib/window-manager-layout-projection";

export class WindowManagerLayoutsApiError extends Error {
  constructor(
    message: string,
    public readonly status: number,
    /** The daemon's error code (`window_manager_revision_conflict`, `profile_not_found`, `settings_stale`), when it sent one. */
    public readonly code: string | null = null,
    public readonly currentRevision?: string
  ) {
    super(message);
    this.name = "WindowManagerLayoutsApiError";
  }
}

function workspacePath(workspaceId: string): string {
  const normalized = workspaceId.trim();
  if (normalized === "") {
    throw new WindowManagerLayoutsApiError(
      m.settings_layout_workspace_id_is_required({}, { locale: getLocale() }),
      400
    );
  }
  return `/api/workspaces/${encodeURIComponent(normalized)}/window-manager`;
}

/**
 * Layouts are read and applied against one profile's desks, so the profile is
 * named on every call rather than left to the daemon's `default` fallback.
 */
function layoutUrl(workspaceId: string, profile: string, suffix: string): string {
  const normalizedProfile = profile.trim();
  if (normalizedProfile === "") {
    throw new WindowManagerLayoutsApiError(
      m.settings_layout_profile_is_required({}, { locale: getLocale() }),
      400
    );
  }
  const query = new URLSearchParams({ profile: normalizedProfile });
  return `${workspacePath(workspaceId)}${suffix}?${query.toString()}`;
}

async function responseJson(response: Response): Promise<unknown> {
  try {
    return await response.json();
  } catch {
    throw new WindowManagerLayoutsApiError(
      m.settings_layout_compozyos_returned_invalid_json({}, { locale: getLocale() }),
      response.status
    );
  }
}

function errorMessage(value: unknown, fallback: string): string {
  if (value !== null && typeof value === "object") {
    const candidate = Reflect.get(value, "error");
    if (typeof candidate === "string" && candidate.trim() !== "") return candidate;
  }
  return fallback;
}

/** Window-manager answers carry `code` at the top; profile answers nest it under `error`. */
function errorCode(value: unknown): string | null {
  if (value === null || typeof value !== "object") return null;
  const top: unknown = Reflect.get(value, "code");
  if (typeof top === "string" && top.trim() !== "") return top;
  const nested: unknown = Reflect.get(value, "error");
  if (nested === null || typeof nested !== "object") return null;
  const code: unknown = Reflect.get(nested, "code");
  return typeof code === "string" && code.trim() !== "" ? code : null;
}

async function requireJson(response: Response, fallback: string): Promise<unknown> {
  const body = await responseJson(response);
  if (response.ok) return body;
  throw new WindowManagerLayoutsApiError(
    errorMessage(body, `${fallback} (${response.status})`),
    response.status,
    errorCode(body)
  );
}

/** Encode a settings mutation as JSON while preserving cancellation at the transport boundary. */
function jsonRequest(body: unknown, signal?: AbortSignal): RequestInit {
  return {
    body: JSON.stringify(body),
    headers: { "content-type": "application/json" },
    signal,
  };
}

function errorCurrentRevision(value: unknown): string | undefined {
  if (value === null || typeof value !== "object") return undefined;
  const revision = Reflect.get(value, "current_revision");
  return typeof revision === "string" && revision.trim() !== "" ? revision.trim() : undefined;
}

export interface WindowManagerSettingsSaveResult {
  config: WindowManagerConfig;
  revision?: string;
  apply: WindowManagerSettingsApply;
}

/** Keeps the canonical saved config available when only runtime application failed. */
export class WindowManagerSettingsApplyError extends Error {
  constructor(public readonly result: WindowManagerSettingsSaveResult) {
    super(windowManagerApplyMessage(result.apply, getLocale()));
    this.name = "WindowManagerSettingsApplyError";
  }
}

/** Persist behavior without replacing live-edited shortcuts and preserve the daemon apply receipt. */
export async function updateWindowManagerSettings(
  config: WindowManagerConfig,
  signal?: AbortSignal,
  expectedRevision?: string
): Promise<WindowManagerSettingsSaveResult> {
  let response: Response;
  const trimmedRevision = expectedRevision?.trim();
  try {
    response = await daemonFetch(`${apiBaseUrl}/api/settings/window-manager`, {
      ...jsonRequest(
        {
          config: windowManagerSettingsConfigToWire(config),
          preserve_shortcuts: true,
          ...(trimmedRevision ? { expected_revision: trimmedRevision } : {}),
        },
        signal
      ),
      method: "PATCH",
    });
  } catch (cause) {
    if (signal?.aborted) throw cause;
    throw new WindowManagerLayoutsApiError(
      m.settings_layout_unable_to_reach_compozyos_check_the_connection_and(
        {},
        { locale: getLocale() }
      ),
      0
    );
  }
  const body = await responseJson(response);
  if (!response.ok) {
    const code = errorCode(body);
    const currentRevision = errorCurrentRevision(body);
    const detail = errorMessage(
      body,
      m.settings_layout_unable_to_save_settings_status(
        { status: response.status },
        { locale: getLocale() }
      )
    );
    const message =
      code === "settings_stale"
        ? detail
        : m.settings_layout_detail_your_changes_are_kept_retry_when_the(
            { detail },
            { locale: getLocale() }
          );
    throw new WindowManagerLayoutsApiError(message, response.status, code, currentRevision);
  }
  if (body === null || typeof body !== "object") {
    throw new WindowManagerLayoutsApiError(
      m.settings_layout_compozyos_returned_an_invalid_settings_result({}, { locale: getLocale() }),
      response.status
    );
  }
  const { apply, ...section } = body as Record<string, unknown>;
  let result: WindowManagerSettingsSaveResult;
  try {
    const parsed = parseSettingsWindowManagerSection(section);
    result = {
      config: parsed.config,
      ...(parsed.revision !== undefined ? { revision: parsed.revision } : {}),
      apply: parseWindowManagerSettingsApply(apply),
    };
  } catch {
    throw new WindowManagerLayoutsApiError(
      m.settings_layout_the_save_result_could_not_be_verified_reload({}, { locale: getLocale() }),
      response.status
    );
  }
  if (windowManagerApplyFailed(result.apply)) throw new WindowManagerSettingsApplyError(result);
  return result;
}

export async function exportWindowManagerLayout(
  workspaceId: string,
  profile: string,
  signal?: AbortSignal
): Promise<WindowManagerLayoutDocument> {
  const response = await daemonFetch(`${apiBaseUrl}${layoutUrl(workspaceId, profile, "/layout")}`, {
    signal,
  });
  return parseWindowManagerLayoutDocument(
    await requireJson(
      response,
      m.settings_layout_unable_to_export_the_current_layout({}, { locale: getLocale() })
    )
  );
}

export async function getWindowManagerLayoutState(
  workspaceId: string,
  profile: string,
  signal?: AbortSignal
): Promise<WindowManagerLayoutState> {
  return windowManagerSnapshotToLayoutState(
    await fetchWindowManagerSnapshot(workspaceId, profile, signal)
  );
}

export async function validateWindowManagerLayout(
  workspaceId: string,
  profile: string,
  document: WindowManagerLayoutDocument,
  signal?: AbortSignal
): Promise<WindowManagerLayoutValidation> {
  const response = await daemonFetch(
    `${apiBaseUrl}${layoutUrl(workspaceId, profile, "/layout/validate")}`,
    {
      ...jsonRequest(
        {
          workspace_id: workspaceId,
          document: windowManagerLayoutDocumentToWire({
            ...document,
            workspaceId,
          }),
        },
        signal
      ),
      method: "POST",
    }
  );
  return parseWindowManagerLayoutValidation(
    await requireJson(
      response,
      m.settings_layout_unable_to_validate_the_layout({}, { locale: getLocale() })
    )
  );
}

function previewRequest(
  workspaceId: string,
  revision: number,
  document: Record<string, unknown>,
  clientId?: string
) {
  return {
    workspace_id: workspaceId,
    command_id: "layout.replace",
    expected_revision: revision,
    ...(clientId ? { client_id: clientId } : {}),
    actor: { kind: "web", id: clientId ?? "settings" },
    origin: "web-settings",
    payload: { document: { ...document, workspace_id: workspaceId } },
  };
}

async function postLayoutPreview(
  workspaceId: string,
  profile: string,
  body: unknown,
  fallback: string,
  signal?: AbortSignal
): Promise<WindowManagerLayoutPreview> {
  const response = await daemonFetch(
    `${apiBaseUrl}${layoutUrl(workspaceId, profile, "/preview")}`,
    { ...jsonRequest(body, signal), method: "POST" }
  );
  return parseWindowManagerLayoutPreview(await requireJson(response, fallback));
}

export async function previewWindowManagerLayout(
  workspaceId: string,
  profile: string,
  revision: number,
  document: WindowManagerLayoutDocument,
  clientId?: string,
  signal?: AbortSignal
): Promise<WindowManagerLayoutPreview> {
  return postLayoutPreview(
    workspaceId,
    profile,
    previewRequest(workspaceId, revision, windowManagerLayoutDocumentToWire(document), clientId),
    m.settings_layout_unable_to_preview_the_layout({}, { locale: getLocale() }),
    signal
  );
}

/**
 * Turns a layout document of any accepted version (4, 5 or 6) into the
 * version 6 document the daemon would hold, without applying it: the validate
 * route returns the input in canonical form, with the file's own routes and
 * navigation history, so the web never converts a document itself and the
 * live layout (a window with the same id open on another route) never leaks
 * in. An invalid document fails as a refusal of the document (422), carrying
 * the daemon's first diagnostic, and changes nothing.
 */
export async function convertWindowManagerLayoutDocument(
  workspaceId: string,
  profile: string,
  wire: Readonly<Record<string, unknown>>,
  signal?: AbortSignal
): Promise<WindowManagerLayoutDocument> {
  const response = await daemonFetch(
    `${apiBaseUrl}${layoutUrl(workspaceId, profile, "/layout/validate")}`,
    {
      ...jsonRequest(
        { workspace_id: workspaceId, document: { ...wire, workspace_id: workspaceId } },
        signal
      ),
      method: "POST",
    }
  );
  const validation = parseWindowManagerLayoutValidation(
    await requireJson(
      response,
      m.settings_layout_unable_to_read_the_layout_file({}, { locale: getLocale() })
    )
  );
  if (validation.valid && validation.document) return validation.document;
  throw new WindowManagerLayoutsApiError(
    validation.diagnostics[0]?.message ??
      m.settings_layout_the_layout_file_is_not_a_valid_layout({}, { locale: getLocale() }),
    422
  );
}

export async function applyWindowManagerLayout(
  workspaceId: string,
  profile: string,
  revision: number,
  document: WindowManagerLayoutDocument,
  clientId?: string,
  signal?: AbortSignal
): Promise<WindowManagerLayoutApplyResult> {
  const response = await daemonFetch(`${apiBaseUrl}${layoutUrl(workspaceId, profile, "/layout")}`, {
    ...jsonRequest(
      {
        workspace_id: workspaceId,
        expected_revision: revision,
        ...(clientId ? { client_id: clientId } : {}),
        actor: { kind: "web", id: clientId ?? "settings" },
        origin: "web-settings",
        document: windowManagerLayoutDocumentToWire({
          ...document,
          workspaceId,
        }),
      },
      signal
    ),
    method: "PUT",
  });
  return parseWindowManagerLayoutApply(
    await requireJson(
      response,
      m.settings_layout_unable_to_apply_the_layout({}, { locale: getLocale() })
    )
  );
}

export async function listWindowManagerLayoutProfiles(
  workspaceId: string,
  profile: string,
  signal?: AbortSignal
): Promise<WindowManagerLayoutResourceRecord[]> {
  const response = await daemonFetch(
    `${apiBaseUrl}${layoutUrl(workspaceId, profile, "/layout-profiles")}`,
    {
      signal,
    }
  );
  return parseWindowManagerLayoutResources(
    await requireJson(
      response,
      m.settings_layout_unable_to_list_layout_profiles({}, { locale: getLocale() })
    )
  );
}

export async function putWindowManagerLayoutProfile(
  profile: WindowManagerLayoutProfile,
  scope: WindowManagerLayoutScopeKind,
  workspaceId: string,
  ownerProfile: string,
  expectedVersion: number,
  signal?: AbortSignal
): Promise<WindowManagerLayoutResourceRecord> {
  const scopedDocument = {
    ...profile.document,
    workspaceId: scope === "workspace" ? workspaceId : "",
  };
  const response = await daemonFetch(
    `${apiBaseUrl}${layoutUrl(workspaceId, ownerProfile, `/layout-profiles/${encodeURIComponent(profile.id)}`)}`,
    {
      ...jsonRequest(
        {
          scope: {
            kind: scope,
            ...(scope === "workspace" ? { id: workspaceId } : {}),
          },
          expected_version: expectedVersion,
          spec: windowManagerProfileToWire({
            ...profile,
            document: scopedDocument,
          }),
        },
        signal
      ),
      method: "PUT",
    }
  );
  return parseWindowManagerLayoutResource(
    await requireJson(
      response,
      m.settings_layout_unable_to_save_the_layout_profile({}, { locale: getLocale() })
    )
  );
}

export async function deleteWindowManagerLayoutProfile(
  workspaceId: string,
  ownerProfile: string,
  id: string,
  expectedVersion: number,
  signal?: AbortSignal
): Promise<void> {
  const response = await daemonFetch(
    `${apiBaseUrl}${layoutUrl(workspaceId, ownerProfile, `/layout-profiles/${encodeURIComponent(id)}`)}`,
    {
      ...jsonRequest({ expected_version: expectedVersion }, signal),
      method: "DELETE",
    }
  );
  if (response.status === 204) return;
  await requireJson(
    response,
    m.settings_layout_unable_to_delete_the_layout_profile({}, { locale: getLocale() })
  );
}
