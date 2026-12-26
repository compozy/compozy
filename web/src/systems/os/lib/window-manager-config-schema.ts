import { getLocale } from "@compozy/i18n";
import { z } from "zod";

import { shortcutBindingProblem, type ShortcutBinding } from "./window-manager-shortcuts";
import type { WindowManagerShortcutMap } from "./window-manager-shortcut-types";
import type { WindowManagerConfig, WindowManagerWorkspaceConfig } from "./window-manager-types";

const gapsSchema = z.strictObject({
  inner: z.number().finite().nonnegative(),
  top: z.number().finite().nonnegative(),
  right: z.number().finite().nonnegative(),
  bottom: z.number().finite().nonnegative(),
  left: z.number().finite().nonnegative(),
});

const shortcutBindingSchema = z
  .union([z.string(), z.array(z.string())])
  .transform((binding): ShortcutBinding => {
    if (typeof binding === "string") return binding.trim() === "" ? [] : [binding];
    return binding;
  });

function shortcutMapSchema(stored: boolean) {
  return z
    .record(z.string(), shortcutBindingSchema)
    .superRefine((shortcuts, context) => {
      for (const [actionId, binding] of Object.entries(shortcuts)) {
        const problem = shortcutBindingProblem(actionId, binding, getLocale(), stored);
        if (problem) context.addIssue({ code: "custom", message: problem, path: [actionId] });
      }
    })
    .transform((shortcuts): WindowManagerShortcutMap => shortcuts);
}

export const shortcutsSchema = shortcutMapSchema(false);
const storedShortcutsSchema = shortcutMapSchema(true);

// The daemon migrates stored overrides before it publishes a snapshot.
const newWindowPolicySchema = z.enum(["beside_focus", "tab"]);

export const windowManagerWorkspaceConfigSchema = z
  .strictObject({
    new_window_policy: newWindowPolicySchema.optional(),
    small_viewport_policy: z.enum(["stack", "reject"]).optional(),
    focus_policy: z.enum(["click_directional", "directional"]).optional(),
    focus_wrap: z.boolean().optional(),
    focus_follows_pointer: z.boolean().optional(),
    swap_modifier: z.enum(["alt", "control", "meta", "shift", "none"]).optional(),
    history_limit: z.number().int().positive().optional(),
    nav_stack_limit: z.number().int().min(1).max(200).optional(),
    closed_entry_limit: z.number().int().min(1).max(100).optional(),
    desktop_transition: z.enum(["slide", "crossfade", "instant"]).optional(),
    gaps: gapsSchema.optional(),
    shortcuts: storedShortcutsSchema.optional(),
    global_shortcuts: z.record(z.string(), z.string()).optional(),
  })
  .transform((config): WindowManagerWorkspaceConfig => ({
    newWindowPolicy: config.new_window_policy,
    smallViewportPolicy: config.small_viewport_policy,
    focusPolicy: config.focus_policy,
    focusWrap: config.focus_wrap,
    focusFollowsPointer: config.focus_follows_pointer,
    swapModifier: config.swap_modifier,
    historyLimit: config.history_limit,
    navStackLimit: config.nav_stack_limit,
    closedEntryLimit: config.closed_entry_limit,
    desktopTransition: config.desktop_transition,
    gaps: config.gaps,
    shortcuts: config.shortcuts,
    globalShortcuts: config.global_shortcuts,
  }));

export const windowManagerWireConfigSchema = z.strictObject({
  new_window_policy: newWindowPolicySchema,
  small_viewport_policy: z.enum(["stack", "reject"]),
  focus_policy: z.enum(["click_directional", "directional"]),
  focus_wrap: z.boolean(),
  focus_follows_pointer: z.boolean(),
  swap_modifier: z.enum(["alt", "control", "meta", "shift", "none"]),
  history_limit: z.number().int().min(1).max(500),
  nav_stack_limit: z.number().int().min(1).max(200),
  closed_entry_limit: z.number().int().min(1).max(100),
  desktop_transition: z.enum(["slide", "crossfade", "instant"]),
  gaps: gapsSchema,
  shortcuts: storedShortcutsSchema,
  global_shortcuts: z.record(z.string(), z.string()),
});

export function toWindowManagerConfig(
  config: z.output<typeof windowManagerWireConfigSchema>,
  defaults: WindowManagerShortcutMap,
  effective: WindowManagerShortcutMap
): WindowManagerConfig {
  return {
    newWindowPolicy: config.new_window_policy,
    smallViewportPolicy: config.small_viewport_policy,
    focusPolicy: config.focus_policy,
    focusWrap: config.focus_wrap,
    focusFollowsPointer: config.focus_follows_pointer,
    swapModifier: config.swap_modifier,
    historyLimit: config.history_limit,
    navStackLimit: config.nav_stack_limit,
    closedEntryLimit: config.closed_entry_limit,
    desktopTransition: config.desktop_transition,
    gaps: config.gaps,
    shortcuts: config.shortcuts,
    shortcutDefaults: defaults,
    effectiveShortcuts: effective,
    globalShortcuts: config.global_shortcuts,
  };
}
