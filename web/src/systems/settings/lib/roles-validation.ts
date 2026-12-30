import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import type { RoleName, SettingsRolesConfig } from "../types";
import { isReasoningEffortOptionValue, ROLE_ORDER } from "./roles-config";

export interface RoleFieldError {
  /** Deterministic field id shared with the rendered control's `data-field`. */
  id: string;
  message: string;
}

/** Stable id for a scalar role field control (`auto_title.agent`). */
export function roleFieldId(role: RoleName, field: string): string {
  return `${role}.${field}`;
}

/**
 * Stable id for one fallback route (`auto_title.fallback.0`). A route is a single
 * decision made through one runtime selector, so it carries a single id.
 */
export function fallbackFieldId(role: RoleName, index: number): string {
  return `${role}.fallback.${index}`;
}

/** The role a fallback error belongs to, so a collapsed role can be forced open. */
export function roleFromFieldId(id: string): string {
  return id.split(".")[0] ?? "";
}

/**
 * Validate every fallback route across all roles in visual order (product role
 * order, then entry order). Order is load-bearing: the first element is the
 * deterministic "first invalid field" the save flow focuses. A route needs both
 * a provider and a model; reasoning must be empty or a valid enum value.
 */
export function collectRoleValidationErrors(
  config: SettingsRolesConfig,
  locale: Locale = getLocale()
): RoleFieldError[] {
  const errors: RoleFieldError[] = [];
  for (const role of ROLE_ORDER) {
    if (role !== "auto_title") continue;
    config[role].fallback_chain.forEach((entry, index) => {
      const id = fallbackFieldId(role, index);
      if (entry.provider.trim() === "" || entry.model.trim() === "") {
        errors.push({
          id,
          message: m.settings_providers_choose_a_provider_and_model({}, { locale }),
        });
        return;
      }
      if (!isReasoningEffortOptionValue(entry.reasoning_effort)) {
        errors.push({
          id,
          message: m.settings_providers_choose_a_valid_reasoning_effort({}, { locale }),
        });
      }
    });
  }
  return errors;
}

/** Field-id → message map (first message wins per id). */
export function toRoleErrorMap(errors: RoleFieldError[]): Record<string, string> {
  const map: Record<string, string> = {};
  for (const error of errors) {
    if (!(error.id in map)) {
      map[error.id] = error.message;
    }
  }
  return map;
}

/** The first invalid field in visual order, or null when the draft is valid. */
export function firstRoleFieldError(errors: RoleFieldError[]): RoleFieldError | null {
  return errors[0] ?? null;
}
