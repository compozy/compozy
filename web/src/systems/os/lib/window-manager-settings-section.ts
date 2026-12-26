/**
 * The `window-manager` settings section as the client reads it.
 *
 * The daemon serves the whole bindable registry here — every command with its
 * title, section and source, the effective keymap it resolved, and the aliases
 * in force — so no surface has to assemble a command list of its own (ADR-006).
 * Read at workspace scope the list spans core plus `ext.*`; read at user scope the
 * daemon can only answer for core ids, and says so by titling them with their id.
 */
import { z } from "zod";

import {
  shortcutsSchema,
  toWindowManagerConfig,
  windowManagerWireConfigSchema,
} from "./window-manager-config-schema";
import { globalShortcutProjectionSchema } from "./window-manager-global-shortcut-schema";
import type { ShortcutBinding } from "./window-manager-shortcuts";
import type { WindowManagerConfig } from "./window-manager-types";
import type { WindowManagerGlobalShortcutRegistration } from "./window-manager-shortcut-types";

export type WindowManagerSettingsScope = "user" | "workspace";

/** One bindable command, exactly as the registry names it. */
export interface WindowManagerShortcutCommand {
  id: string;
  title: string;
  section: string;
  /** `core` or `ext.<name>`, verbatim from the registry. */
  source: string;
}

/**
 * An extension's declared default binding. `dormant` means the daemon withheld
 * it because `conflictWith` already owns the chord (US-029.AC-2).
 */
export interface WindowManagerExtensionDefault {
  commandId: string;
  binding: ShortcutBinding;
  dormant: boolean;
  conflictWith: string | null;
}

/** A stored override the daemon tolerated but could not resolve (US-022.EC-3). */
export interface WindowManagerShortcutDiagnostic {
  commandId: string;
  message: string;
}

export type WindowManagerAliasMap = Readonly<Record<string, string>>;

// v0.8.19 accepts plain physical codes only. Negotiate markers on both reads and writes.
// Remove the v0.8.19 response fallback in v0.9.0.
export const LAYOUT_SHORTCUT_MEDIA_TYPE = "application/json; shortcuts=layout-v1";

export interface WindowManagerSettingsSection {
  layoutShortcuts?: boolean;
  scope: WindowManagerSettingsScope;
  availableScopes: readonly WindowManagerSettingsScope[];
  workspaceId: string | null;
  revision?: string;
  config: WindowManagerConfig;
  commands: readonly WindowManagerShortcutCommand[];
  aliases: WindowManagerAliasMap;
  extensionDefaults: readonly WindowManagerExtensionDefault[];
  diagnostics: readonly WindowManagerShortcutDiagnostic[];
  globalShortcuts: readonly WindowManagerGlobalShortcutRegistration[];
}

const scopeSchema = z.enum(["user", "workspace"]);

const commandSchema = z.strictObject({
  id: z.string(),
  title: z.string(),
  section: z.string(),
  source: z.string(),
});

const extensionDefaultSchema = z.strictObject({
  command: z.string(),
  binding: z.union([z.string(), z.array(z.string())]),
  dormant: z.boolean(),
  conflict_with: z.string().optional(),
});

const diagnosticSchema = z.strictObject({
  command_id: z.string(),
  message: z.string(),
});

const settingsWindowManagerSectionSchema = z.strictObject({
  // Typed as the daemon's open section enum so the generated payload stays
  // assignable here, then pinned at runtime: parsing another section's envelope
  // as this one would be a routing bug, not a tolerable variation.
  section: z.string().refine(value => value === "window-manager", {
    message: "not the window-manager settings section",
  }),
  scope: scopeSchema,
  available_scopes: z.array(scopeSchema),
  workspace_id: z.string().optional(),
  revision: z.string().optional(),
  config: windowManagerWireConfigSchema,
  defaults: shortcutsSchema,
  effective_shortcuts: shortcutsSchema,
  aliases: z.record(z.string(), z.string()),
  commands: z.array(commandSchema),
  extension_defaults: z.array(extensionDefaultSchema),
  diagnostics: z.array(diagnosticSchema).optional(),
  global_shortcuts: z.array(globalShortcutProjectionSchema),
});

/**
 * The parser input type derived from the local wire schema. Runtime parsing
 * remains the contract check.
 */
export type WindowManagerSettingsWire = z.input<typeof settingsWindowManagerSectionSchema>;

function toBinding(binding: string | string[]): ShortcutBinding {
  if (typeof binding === "string") return binding.trim() === "" ? [] : [binding];
  return binding;
}

export function parseSettingsWindowManagerSection(
  payload: unknown,
  mediaType?: string | null
): WindowManagerSettingsSection {
  const response = settingsWindowManagerSectionSchema.parse(payload);
  return {
    ...(mediaType === LAYOUT_SHORTCUT_MEDIA_TYPE ? { layoutShortcuts: true } : {}),
    scope: response.scope,
    availableScopes: response.available_scopes,
    workspaceId: response.workspace_id ?? null,
    ...(response.revision !== undefined ? { revision: response.revision } : {}),
    config: toWindowManagerConfig(response.config, response.defaults, response.effective_shortcuts),
    commands: response.commands,
    aliases: response.aliases,
    extensionDefaults: response.extension_defaults.map(entry => ({
      commandId: entry.command,
      binding: toBinding(entry.binding),
      dormant: entry.dormant,
      conflictWith: entry.conflict_with ?? null,
    })),
    diagnostics: (response.diagnostics ?? []).map(entry => ({
      commandId: entry.command_id,
      message: entry.message,
    })),
    globalShortcuts: response.global_shortcuts.map(entry => ({
      commandId: entry.command_id,
      intendedChord: entry.intended_chord,
      activeChord: entry.active_chord ?? null,
      status: entry.status ?? "pending",
      reason: entry.reason ?? null,
      settingsUrl: entry.settings_url ?? null,
    })),
  };
}
