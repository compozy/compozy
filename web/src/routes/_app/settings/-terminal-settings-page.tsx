import { AlwaysOnSettings } from "@/systems/settings/components/always-on-settings";
import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { useState, type SetStateAction } from "react";

import { useSettingsGeneralPage } from "@/systems/settings/hooks/use-settings-general-page";
import {
  SettingsPageFrame,
  SettingsPageState,
  SettingsSaveBar,
  TerminalSettingsSections,
  readTerminalSettings,
  terminalSettingsInvalidKeyMessage,
  useSettingsSaveBarState,
  useSettingsTopbar,
  type TerminalSettingsConfig,
  type TerminalSettingsKey,
} from "@/systems/settings";

export function TerminalSettingsPage() {
  const page = useSettingsGeneralPage();
  useSettingsTopbar();
  const [validationErrors, setValidationErrors] = useState<Record<string, string | null>>({});
  const setValidationError = (key: string) => (message: string | null) => {
    setValidationErrors(current =>
      current[key] === message ? current : { ...current, [key]: message }
    );
  };
  const projection = page.draft ? readTerminalSettings(page.draft) : null;
  const formInvalid =
    Object.values(validationErrors).some(message => message !== null) ||
    (projection !== null && projection.invalidKeys.length > 0);
  const saveBarState = useSettingsSaveBarState({
    isDirty: page.isDirty,
    isInvalid: formInvalid,
    isSaving: page.isSaving,
    isConflict: page.isSaveConflict,
    error: page.saveError,
    warnings: page.warnings,
    lastAppliedLabel: page.lastAppliedLabel,
  });

  if (page.isLoading) {
    return <SettingsPageState slug="terminal" state="loading" />;
  }

  if (page.error || !page.envelope || !page.draft || !projection) {
    return (
      <SettingsPageState
        error={page.error}
        onRetry={page.handleRetry}
        slug="terminal"
        state="error"
      />
    );
  }

  return (
    <TerminalSettingsLoaded
      draft={page.draft}
      projection={projection}
      restart={page.restart}
      resetRevision={page.resetRevision}
      saveBarState={saveBarState}
      setDraft={page.setDraft}
      setValidationError={setValidationError}
      validationErrors={validationErrors}
      onReset={() => {
        setValidationErrors({});
        page.handleReset();
      }}
      onReload={() => {
        setValidationErrors({});
        page.handleReloadLatest();
      }}
      onReapply={page.handleReapply}
      onSave={page.handleSave}
    />
  );
}

function TerminalSettingsLoaded({
  draft,
  projection,
  restart,
  resetRevision,
  saveBarState,
  setDraft,
  setValidationError,
  validationErrors,
  onReset,
  onReload,
  onReapply,
  onSave,
}: {
  draft: NonNullable<ReturnType<typeof useSettingsGeneralPage>["draft"]>;
  projection: ReturnType<typeof readTerminalSettings>;
  restart: ReturnType<typeof useSettingsGeneralPage>["restart"];
  resetRevision: number;
  saveBarState: ReturnType<typeof useSettingsSaveBarState>;
  setDraft: ReturnType<typeof useSettingsGeneralPage>["setDraft"];
  setValidationError: (key: string) => (message: string | null) => void;
  validationErrors: Record<string, string | null>;
  onReset: () => void;
  onReload: () => void;
  onReapply: () => void;
  onSave: () => void;
}) {
  const locale = useLocale();

  const mergedErrors = mergeTerminalSettingsErrors(
    validationErrors,
    projection.invalidKeys,
    locale
  );

  return (
    <SettingsPageFrame
      description={m.web_routes_terminal_changes({}, { locale })}
      restart={restart}
      saveBar={
        <SettingsSaveBar
          slug="terminal"
          state={saveBarState}
          onSave={onSave}
          onReset={onReset}
          onReload={onReload}
          onReapply={onReapply}
        />
      }
      slug="terminal"
    >
      {projection.status === "ready" ? (
        <TerminalSettingsSections
          draft={projection.values}
          resetRevision={resetRevision}
          setDraft={update =>
            setDraft(previous => {
              const current = previous ?? draft;
              return mergeTerminalDraft(current, projection.values, update);
            })
          }
          onValidationError={(key, message) => setValidationError(key)(message)}
          validationErrors={mergedErrors}
        />
      ) : null}
      <AlwaysOnSettings panel="inspection" />
    </SettingsPageFrame>
  );
}

function mergeTerminalSettingsErrors(
  validationErrors: Record<string, string | null>,
  invalidKeys: readonly TerminalSettingsKey[],
  locale: Locale = getLocale()
): Record<string, string | null> {
  const next = { ...validationErrors };
  for (const key of invalidKeys) {
    if (next[key] == null) next[key] = terminalSettingsInvalidKeyMessage(key, locale);
  }
  return next;
}

function mergeTerminalDraft(
  current: NonNullable<ReturnType<typeof useSettingsGeneralPage>["draft"]>,
  viewed: Partial<TerminalSettingsConfig>,
  update: SetStateAction<Partial<TerminalSettingsConfig> | null>
): NonNullable<ReturnType<typeof useSettingsGeneralPage>["draft"]> {
  const next = typeof update === "function" ? update(viewed) : update;
  if (next === null) return current;
  const existing = current.terminal;
  if (existing == null || typeof existing !== "object") {
    return current;
  }
  return { ...current, terminal: { ...existing, ...next } };
}
