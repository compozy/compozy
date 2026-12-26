import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
/**
 * Transport for the `window-manager` settings section.
 *
 * Bindings and aliases are mutated here and nowhere else: the daemon owns the
 * keymap, decides which command loses a contested chord, and echoes the whole
 * section back, so the client never computes a binding outcome of its own
 * (ADR-006, US-022.AC-2).
 */
import {
  apiClient,
  apiErrorMessage,
  apiRequestFailed,
  requireResponseData,
} from "@/lib/api-client";

import {
  LAYOUT_SHORTCUT_MEDIA_TYPE,
  parseSettingsWindowManagerSection,
  type WindowManagerSettingsSection,
} from "../lib/window-manager-settings-section";
import {
  parseWindowManagerSettingsApply,
  windowManagerApplyFailed,
  windowManagerApplyMessage,
  type WindowManagerSettingsApply,
} from "../lib/window-manager-settings-result";
import type {
  WindowManagerGlobalShortcutMap,
  WindowManagerShortcutMap,
} from "../lib/window-manager-shortcut-types";

/** Reads and writes address one scope; mixing them would split binding truth. */
export interface WindowManagerSettingsScopeInput {
  /** Empty or null reads user scope — the daemon then answers for core ids only. */
  workspaceId: string | null;
  /** Shell attachment whose registration truth should be projected. */
  clientId?: string;
  clientProfile?: string;
}

export interface WindowManagerBindingUpdate extends WindowManagerSettingsScopeInput {
  shortcuts?: WindowManagerShortcutMap;
  globalShortcuts?: WindowManagerGlobalShortcutMap;
  aliases?: Readonly<Record<string, string>>;
  /** Transfers a contested chord or alias away from its current owner. */
  overwrite?: boolean;
  /** Optimistic concurrency revision token from the loaded section. */
  expectedRevision?: string;
}

/** The daemon replaces the map wholesale, so the wire copy is always complete. */
function shortcutsBody(shortcuts: WindowManagerShortcutMap | undefined) {
  if (shortcuts === undefined) return undefined;
  return Object.fromEntries(
    Object.entries(shortcuts).map(([commandId, binding]) => [commandId, [...binding]])
  );
}

export type WindowManagerMutationCode =
  | "shortcut_conflict"
  | "alias_conflict"
  | "invalid_alias"
  | "settings_stale";

/**
 * A refused binding mutation, carrying the daemon's own naming of the clash.
 *
 * `owner` is a command id: the settings surface resolves it to a title through
 * the section's command list rather than inventing a label for it.
 */
export class WindowManagerSettingsError extends Error {
  constructor(
    message: string,
    public readonly status: number,
    public readonly code: WindowManagerMutationCode | null = null,
    public readonly owner: string | null = null,
    public readonly chord: string | null = null,
    public readonly alias: string | null = null,
    public readonly currentRevision: string | null = null
  ) {
    super(message);
    this.name = "WindowManagerSettingsError";
  }
}

function scopeQuery({ workspaceId, clientId, clientProfile }: WindowManagerSettingsScopeInput) {
  const normalized = workspaceId?.trim() ?? "";
  const normalizedClientId = clientId?.trim();
  if (normalized === "") {
    return {
      scope: "user",
      ...(normalizedClientId ? { client_id: normalizedClientId } : {}),
      ...(clientProfile?.trim() ? { client_profile: clientProfile.trim() } : {}),
    } as const;
  }
  return {
    scope: "workspace",
    workspace_id: normalized,
    ...(normalizedClientId ? { client_id: normalizedClientId } : {}),
    ...(clientProfile?.trim() ? { client_profile: clientProfile.trim() } : {}),
  } as const;
}

function mutationCode(value: unknown): WindowManagerMutationCode | null {
  return value === "shortcut_conflict" ||
    value === "alias_conflict" ||
    value === "invalid_alias" ||
    value === "settings_stale"
    ? value
    : null;
}

function optionalText(value: unknown): string | null {
  return typeof value === "string" && value.trim() !== "" ? value : null;
}

function settingsError(response: Response, error: unknown, fallback: string) {
  const payload = error != null && typeof error === "object" ? error : {};
  const code =
    mutationCode(Reflect.get(payload, "code")) ?? mutationCode(Reflect.get(payload, "error"));
  // Other bodies have only internal text, so the fallback names the action that failed.
  const readable = code !== null || optionalText(Reflect.get(payload, "message")) !== null;
  const message = readable ? apiErrorMessage(payload) : undefined;
  return new WindowManagerSettingsError(
    message && message !== code ? message : fallback,
    response.status,
    code,
    optionalText(Reflect.get(payload, "owner")),
    optionalText(Reflect.get(payload, "chord")),
    optionalText(Reflect.get(payload, "alias")),
    optionalText(Reflect.get(payload, "current_revision"))
  );
}

/** Load and validate canonical settings for the requesting workspace and shell client. */
export async function fetchWindowManagerSettings(
  scope: WindowManagerSettingsScopeInput,
  signal?: AbortSignal
): Promise<WindowManagerSettingsSection> {
  const { data, error, response } = await apiClient.GET("/api/settings/window-manager", {
    headers: { Accept: LAYOUT_SHORTCUT_MEDIA_TYPE },
    params: { query: scopeQuery(scope) },
    signal,
  });
  const fallback = m.shell_commands_unable_to_load_window_management_settings(
    {},
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) {
    throw settingsError(response, error, fallback);
  }
  return parseSettingsWindowManagerSection(
    requireResponseData(data, response, fallback),
    response.headers.get("content-type")
  );
}

/** Canonical saved bindings and their separate runtime application outcome. */
export interface WindowManagerBindingsResult {
  section: WindowManagerSettingsSection;
  apply: WindowManagerSettingsApply;
}

/** Preserves the saved section when persistence succeeded but runtime application failed. */
export class WindowManagerBindingsApplyError extends Error {
  constructor(public readonly result: WindowManagerBindingsResult) {
    super(windowManagerApplyMessage(result.apply, getLocale()));
    this.name = "WindowManagerBindingsApplyError";
  }
}

/**
 * Applies a whole desired map — the daemon replaces `shortcuts`/`aliases`
 * wholesale — and returns the section it produced, so callers never have to
 * predict the result of an overwrite.
 */
export async function updateWindowManagerBindings(
  update: WindowManagerBindingUpdate,
  signal?: AbortSignal
): Promise<WindowManagerBindingsResult> {
  const { data, error, response } = await apiClient.PATCH("/api/settings/window-manager", {
    headers: { Accept: LAYOUT_SHORTCUT_MEDIA_TYPE },
    body: {
      shortcuts: shortcutsBody(update.shortcuts),
      global_shortcuts:
        update.globalShortcuts === undefined ? undefined : { ...update.globalShortcuts },
      aliases: update.aliases === undefined ? undefined : { ...update.aliases },
      ...(update.overwrite === true ? { overwrite: true } : {}),
      ...(update.expectedRevision?.trim()
        ? { expected_revision: update.expectedRevision.trim() }
        : {}),
    },
    params: { query: scopeQuery(update) },
    signal,
  });
  const fallback = m.shell_commands_unable_to_save_the_keyboard_shortcut(
    {},
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) {
    throw settingsError(response, error, fallback);
  }
  const { apply, ...section } = requireResponseData(data, response, fallback);
  const result = {
    section: parseSettingsWindowManagerSection(section, response.headers.get("content-type")),
    apply: parseWindowManagerSettingsApply(apply),
  };
  if (windowManagerApplyFailed(result.apply)) throw new WindowManagerBindingsApplyError(result);
  return result;
}
