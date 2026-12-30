import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import type {
  RoleFallbackEntry,
  RoleName,
  RoleResolutionMode,
  RoleStatus,
  SettingsRolesConfig,
} from "../types";
import {
  ROLE_DESCRIPTIONS,
  ROLE_FIELDS,
  ROLE_LABELS,
  ROLE_ORDER,
  type RoleFieldDescriptor,
  type RoleRuntimeValue,
} from "./roles-config";
import { normalizeRuntimeACPSelections } from "@/systems/runtime";

export interface RoleViewModel {
  role: RoleName;
  label: string;
  description: string;
  enabled: boolean;
  /** Draft agent override; empty means the role default. */
  agent: string;
  /** Draft provider/model/reasoning route, as the runtime selector reads it. */
  runtime: RoleRuntimeValue;
  /** Whether any part of the route is pinned, which is what "Clear override" acts on. */
  hasRuntimeOverride: boolean;
  /** Editable policy fields shown in the role body. */
  fields: readonly RoleFieldDescriptor[];
  /** Draft values for every scalar field, flattened at this read boundary. */
  values: Record<string, string | number | boolean>;
  /** Draft fallback routes for this role. */
  fallbackChain: RoleFallbackEntry[];
  /**
   * Effective (projected) values for routing fields — `null` means "resolves at
   * invocation" and is never replaced with a fabricated default.
   */
  effective: Record<string, string | null>;
  resolutionMode: RoleResolutionMode;
  resolutionLine: string;
  /** Projected route for the collapsed header; `null` when nothing is pinned. */
  routeSummary: string | null;
  hasDiagnostics: boolean;
  /** The raw projection — provenance, diagnostics, and null truth all read from it. */
  status: RoleStatus;
}

/**
 * The route as the daemon projects it, for the collapsed header. Only pinned
 * values are shown; a role that resolves at invocation gets no chip rather than
 * an invented one.
 */
export function computeRouteSummary(status: RoleStatus): string | null {
  const parts = [status.provider, status.model].filter(
    (part): part is string => typeof part === "string" && part.trim() !== ""
  );
  return parts.length > 0 ? parts.join(" · ") : null;
}

/** Inherit-mode roles resolve only when they run; the surface says so rather than guessing. */
export function computeResolutionLine(status: RoleStatus, locale: Locale = getLocale()): string {
  switch (status.resolution_mode) {
    case "inherit":
      return m.settings_providers_uses_your_default_agent({}, { locale });
    case "builtin":
      return status.agent
        ? m.settings_providers_built_in_agent({ agent: status.agent }, { locale })
        : m.settings_providers_built_in({}, { locale });
    case "catalog":
      return status.agent
        ? m.settings_providers_agent_agent({ agent: status.agent }, { locale })
        : m.settings_providers_uses_a_chosen_agent({}, { locale });
    default:
      return m.settings_providers_uses_your_default_agent({}, { locale });
  }
}

function buildEffective(status: RoleStatus): Record<string, string | null> {
  return {
    agent: status.agent,
    provider: status.provider,
    model: status.model,
    reasoning_effort: status.reasoning_effort,
  };
}

function buildRoleViewModel(
  role: RoleName,
  status: RoleStatus,
  config: SettingsRolesConfig,
  locale: Locale = getLocale()
): RoleViewModel {
  const fields = ROLE_FIELDS[role];
  // Flatten the union-typed role config into a descriptor-keyed value map. The
  // cast is contained to this read boundary; only scalar keys are read (never
  // `fallback_chain`), so widening through `unknown` is safe.
  const roleConfig = config[role] as unknown as Record<string, string | number | boolean>;
  const values: Record<string, string | number | boolean> = {};
  for (const field of fields) {
    values[field.key] = roleConfig[field.key];
  }
  const runtime: RoleRuntimeValue = {
    provider: String(roleConfig.provider ?? ""),
    model: String(roleConfig.model ?? ""),
    reasoning_effort: String(roleConfig.reasoning_effort ?? ""),
    speed: roleConfig.speed === "normal" || roleConfig.speed === "fast" ? roleConfig.speed : "",
    acp_options:
      role === "auto_title" ? normalizeRuntimeACPSelections(config[role].acp_options) : undefined,
  };
  return {
    role,
    label: ROLE_LABELS(locale)[role],
    description: ROLE_DESCRIPTIONS(locale)[role],
    enabled: Boolean(roleConfig.enabled),
    agent: String(roleConfig.agent ?? ""),
    runtime,
    hasRuntimeOverride:
      runtime.provider.trim() !== "" ||
      runtime.model.trim() !== "" ||
      runtime.reasoning_effort.trim() !== "" ||
      runtime.speed !== "" ||
      (runtime.acp_options?.length ?? 0) > 0,
    fields,
    values,
    fallbackChain: role === "auto_title" ? config[role].fallback_chain : [],
    effective: buildEffective(status),
    resolutionMode: status.resolution_mode,
    resolutionLine:
      role !== "auto_title" && !roleConfig.model && !roleConfig.provider
        ? m.settings_providers_automatic({}, { locale })
        : role !== "auto_title"
          ? m.settings_providers_pinned_model({}, { locale })
          : computeResolutionLine(status, locale),
    routeSummary: computeRouteSummary(status),
    hasDiagnostics: status.diagnostics.length > 0,
    status,
  };
}

/**
 * Join the read-only projection with the editable draft into the role view
 * models in fixed product order (`ROLE_ORDER`), independent of the API's lexical
 * ordering. A role absent from the projection is skipped rather than fabricated.
 */
export function buildRolesViewModel(
  statuses: readonly RoleStatus[],
  config: SettingsRolesConfig,
  locale: Locale = getLocale()
): RoleViewModel[] {
  const byRole = new Map(statuses.map(status => [status.role, status]));
  const models: RoleViewModel[] = [];
  for (const role of ROLE_ORDER) {
    const status = byRole.get(role);
    if (status && config[role]) {
      models.push(buildRoleViewModel(role, status, config, locale));
    }
  }
  return models;
}
