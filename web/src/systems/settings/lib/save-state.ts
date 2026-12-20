import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
export type SettingsSaveBarState =
  | { kind: "idle" }
  | { kind: "dirty"; warnings: string[] }
  | { kind: "invalid"; warnings: string[] }
  | { kind: "saving" }
  | { kind: "conflict"; message: string; canReload?: boolean; canReapply?: boolean }
  | { kind: "error"; message: string; canRetry?: boolean; canDiscard?: boolean }
  | { kind: "saved"; message: string }
  | { kind: "warning"; message: string; warnings: string[] };

export interface SettingsSaveStateInput {
  isDirty: boolean;
  isInvalid?: boolean;
  isSaving: boolean;
  isConflict?: boolean;
  error?: string | null;
  warnings?: string[];
  lastAppliedLabel?: string | null;
  showSaved: boolean;
}

/** Derive visible save status and recovery actions without treating an error as an immutable lock. */
export function deriveSettingsSaveBarState(
  {
    isDirty,
    isInvalid = false,
    isSaving,
    isConflict = false,
    error,
    warnings = [],
    lastAppliedLabel,
    showSaved,
  }: SettingsSaveStateInput,
  locale: Locale = getLocale()
): SettingsSaveBarState {
  if (isSaving) return { kind: "saving" };
  if (error && isConflict) {
    return {
      kind: "conflict",
      message: error,
      canReload: true,
      canReapply: isDirty && !isInvalid,
    };
  }
  if (error)
    return { kind: "error", message: error, canRetry: isDirty && !isInvalid, canDiscard: isDirty };
  if (isInvalid) return { kind: "invalid", warnings };
  if (isDirty) return { kind: "dirty", warnings };
  if (warnings.length > 0) {
    return {
      kind: "warning",
      message: lastAppliedLabel ?? m.settings_forms_saved_with_warnings({}, { locale }),
      warnings,
    };
  }
  if (showSaved)
    return { kind: "saved", message: lastAppliedLabel ?? m.settings_forms_saved({}, { locale }) };
  return { kind: "idle" };
}
