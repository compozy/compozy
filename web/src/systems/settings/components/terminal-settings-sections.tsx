import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import type { Dispatch, SetStateAction } from "react";

import { SettingsAdvancedFold } from "./settings-advanced-fold";
import { TerminalAppearanceSettingsSection } from "./terminal-appearance-settings-section";
import { TerminalLimitsSettingsSection } from "./terminal-limits-settings-section";
import { TerminalRecordingSettingsSection } from "./terminal-recording-settings-section";
import { TerminalRetentionSettingsSection } from "./terminal-retention-settings-section";
import { TerminalShellSettingsSection } from "./terminal-shell-settings-section";
import type { PatchTerminalSetting } from "./terminal-settings-section-types";
import type { TerminalSettingsConfig } from "../lib/terminal-settings-types";

export type { TerminalSettingsConfig } from "../lib/terminal-settings-types";

/**
 * The terminal and emulator settings projected from the daemon.
 *
 * Agent-autonomy policy is deliberately absent: the allowlist and its tiers live
 * with the permissions surfaces where all agent-approval policy lives, and
 * projecting them here would create a second policy editor.
 */
export interface TerminalSettingsSectionsProps {
  draft: Partial<TerminalSettingsConfig>;
  resetRevision?: number;
  setDraft: Dispatch<SetStateAction<Partial<TerminalSettingsConfig> | null>>;
  /** Per-key refusals from config validation, keyed by the TOML key. */
  validationErrors: Record<string, string | null>;
  onValidationError?: (key: keyof TerminalSettingsConfig, message: string | null) => void;
}

export function TerminalSettingsSections({
  draft,
  resetRevision,
  setDraft,
  validationErrors,
  onValidationError,
}: TerminalSettingsSectionsProps) {
  const locale = useLocale();

  const patch: PatchTerminalSetting = (key, value) => {
    setDraft(current => (current === null ? current : { ...current, [key]: value }));
  };
  const sectionProps = { draft, onValidationError, patch, resetRevision, validationErrors };

  return (
    <>
      <TerminalShellSettingsSection {...sectionProps} />
      <TerminalAppearanceSettingsSection {...sectionProps} />
      <TerminalRetentionSettingsSection {...sectionProps} />
      <TerminalRecordingSettingsSection {...sectionProps} />
      <SettingsAdvancedFold
        data-testid="settings-page-terminal-advanced"
        label={m.settings_forms_advanced_limits({}, { locale })}
        padded
      >
        <TerminalLimitsSettingsSection {...sectionProps} />
      </SettingsAdvancedFold>
    </>
  );
}
