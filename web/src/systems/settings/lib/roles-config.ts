import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import type { ReasoningEffort, RuntimeSpeed } from "@/lib/api-contract";
import type { RuntimeACPOptionSelection } from "@/systems/runtime";

import type { RoleFallbackEntry, RoleName, SettingsRolesConfig } from "../types";

/**
 * Fixed product display order, independent of the API's lexical sort
 * (`GET /api/roles` returns roles sorted by name).
 */
export const ROLE_ORDER: readonly RoleName[] = ["auto_title", "action_review", "background"];

/** Sentence-case role names for panel headers. */
export const ROLE_LABELS = (locale: Locale): Record<RoleName, string> => ({
  action_review: m.settings_providers_action_review({}, { locale }),
  background: m.settings_providers_background_work({}, { locale }),
  auto_title: m.settings_providers_auto_title({}, { locale }),
});

/** One-line description of what each background role does. */
export const ROLE_DESCRIPTIONS = (locale: Locale): Record<RoleName, string> => ({
  action_review: m.settings_providers_action_review_help({}, { locale }),
  background: m.settings_providers_background_work_help({}, { locale }),
  auto_title: m.settings_providers_names_new_sessions_from_their_first_exchange({}, { locale }),
});

export type RoleFieldKind = "switch" | "text" | "select" | "number";

export interface RoleFieldDescriptor {
  /** Config field key under `roles.<role>`. */
  key: string;
  label: string;
  description?: string;
  kind: RoleFieldKind;
  placeholder?: string;
  /** Minimum for `number` controls. */
  min?: number;
  /** Render the text control in the mono family (ids, durations, model refs). */
  mono?: boolean;
}

const NO_FIELDS: readonly RoleFieldDescriptor[] = [];

/**
 * Editable policy fields per role. Routing (`enabled`, `agent`, `provider`,
 * `model`, `reasoning_effort`) is not listed here — it is owned by the role
 * header switch, the agent picker, and the runtime selector.
 */
export const ROLE_FIELDS: Record<RoleName, readonly RoleFieldDescriptor[]> = {
  auto_title: NO_FIELDS,
  action_review: NO_FIELDS,
  background: NO_FIELDS,
};

const REASONING_VALUES = [
  "none",
  "minimal",
  "low",
  "medium",
  "high",
  "xhigh",
  "max",
] as const satisfies readonly ReasoningEffort[];

export function isReasoningEffortOptionValue(value: string): boolean {
  return value === "" || (REASONING_VALUES as readonly string[]).includes(value);
}

/**
 * Immutably set one scalar role field, returning a new full section config.
 * The cast is contained here: `ROLE_FIELDS` guarantees `field` is a valid key
 * for `role` and `value`'s runtime kind matches the descriptor.
 */
export function applyRoleFieldEdit(
  config: SettingsRolesConfig,
  role: RoleName,
  field: string,
  value: string | number | boolean
): SettingsRolesConfig {
  return {
    ...config,
    [role]: { ...config[role], [field]: value },
  } as SettingsRolesConfig;
}

/** The three routing keys the runtime selector owns as one decision. */
export interface RoleRuntimeValue {
  provider: string;
  model: string;
  reasoning_effort: string;
  speed: RuntimeSpeed | "";
  acp_options?: RuntimeACPOptionSelection[];
}

export const EMPTY_ROLE_RUNTIME: RoleRuntimeValue = {
  provider: "",
  model: "",
  reasoning_effort: "",
  speed: "",
  acp_options: undefined,
};

/**
 * Write provider, model and reasoning effort together. The runtime selector
 * resolves them as one route, so they are never left half-applied.
 */
export function applyRoleRuntimeEdit(
  config: SettingsRolesConfig,
  role: RoleName,
  value: RoleRuntimeValue
): SettingsRolesConfig {
  if (role !== "auto_title") {
    const current = config[role];
    if (!current) return config;
    return {
      ...config,
      [role]: {
        enabled: current.enabled,
        provider: value.provider,
        model: value.model,
        reasoning_effort: value.reasoning_effort,
      },
    };
  }
  const nextRole = {
    ...config[role],
    provider: value.provider,
    model: value.model,
    reasoning_effort: value.reasoning_effort,
    acp_options: value.acp_options ?? [],
  } as SettingsRolesConfig["auto_title"] & { speed?: RuntimeSpeed };
  if (value.speed) nextRole.speed = value.speed;
  else delete nextRole.speed;
  return {
    ...config,
    [role]: nextRole,
  } as SettingsRolesConfig;
}

/** Clear the route so the role inherits again. */
export function clearRoleRuntime(config: SettingsRolesConfig, role: RoleName): SettingsRolesConfig {
  return applyRoleRuntimeEdit(config, role, EMPTY_ROLE_RUNTIME);
}

export function emptyFallbackEntry(): RoleFallbackEntry {
  return { provider: "", model: "", reasoning_effort: "", acp_options: [], command: "" };
}

function applyRoleFallbackChain(
  config: SettingsRolesConfig,
  role: RoleName,
  chain: RoleFallbackEntry[]
): SettingsRolesConfig {
  return {
    ...config,
    [role]: { ...config[role], fallback_chain: chain },
  } as SettingsRolesConfig;
}

export function addFallbackEntry(config: SettingsRolesConfig, role: RoleName): SettingsRolesConfig {
  if (role !== "auto_title") return config;
  return applyRoleFallbackChain(config, role, [
    ...config[role].fallback_chain,
    emptyFallbackEntry(),
  ]);
}

export function removeFallbackEntry(
  config: SettingsRolesConfig,
  role: RoleName,
  index: number
): SettingsRolesConfig {
  if (role !== "auto_title") return config;
  return applyRoleFallbackChain(
    config,
    role,
    config[role].fallback_chain.filter((_entry, entryIndex) => entryIndex !== index)
  );
}

/**
 * Replace one fallback route's runtime — the selector emits all three keys. The route's
 * account `command` is not part of the runtime selection, so it is preserved.
 */
export function setFallbackRuntime(
  config: SettingsRolesConfig,
  role: RoleName,
  index: number,
  value: RoleRuntimeValue
): SettingsRolesConfig {
  if (role !== "auto_title") return config;
  const chain = config[role].fallback_chain.map((entry, entryIndex) => {
    if (entryIndex !== index) return entry;
    return {
      provider: value.provider,
      model: value.model,
      reasoning_effort: value.reasoning_effort,
      acp_options: value.acp_options ?? [],
      command: entry.command ?? "",
      ...(value.speed ? { speed: value.speed } : {}),
    };
  });
  return applyRoleFallbackChain(config, role, chain);
}
