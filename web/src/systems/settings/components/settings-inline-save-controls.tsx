import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { Button, Spinner } from "@compozy/ui";

export interface SettingsInlineSaveControlsProps {
  testId: string;
  controlTestIdPrefix?: string;
  saveLabel: string;
  isDirty: boolean;
  isSaving: boolean;
  isConflict?: boolean;
  error: string | null;
  warnings?: string[];
  lastAppliedLabel?: string | null;
  canSave?: boolean;
  onSave: () => void;
  onReset: () => void;
  onReload?: () => void;
  onReapply?: () => void;
}

interface InlineSaveState {
  isDirty: boolean;
  isSaving: boolean;
  error: string | null;
  warnings: string[];
  lastAppliedLabel?: string | null;
}

/** The one status line beside the controls: error, then warnings, then progress. */
function inlineSaveMessage(
  { error, warnings, isSaving, isDirty, lastAppliedLabel }: InlineSaveState,
  locale: Locale = getLocale()
): string | null | undefined {
  if (error) return error;
  if (warnings.length > 0)
    return lastAppliedLabel ?? m.settings_forms_saved_with_warnings({}, { locale });
  if (isSaving) return m.settings_forms_saving_9({}, { locale });
  if (isDirty) return m.settings_forms_unsaved_changes({}, { locale });
  return lastAppliedLabel;
}

function inlineSaveMessageClass(error: string | null, warnings: string[]): string {
  if (error) return "text-form-hint wrap-anywhere text-destructive";
  if (warnings.length > 0) return "text-form-hint wrap-anywhere text-warning";
  return "text-form-hint wrap-anywhere text-muted-foreground";
}

function InlineSaveMessage({ testIdPrefix, ...state }: InlineSaveState & { testIdPrefix: string }) {
  const locale = useLocale();

  const message = inlineSaveMessage(state, locale);
  if (!message) return null;
  return (
    <span
      aria-live={state.error ? "assertive" : "polite"}
      className={inlineSaveMessageClass(state.error, state.warnings)}
      data-testid={`${testIdPrefix}-message`}
    >
      {message}
      {state.warnings.length > 0 ? ` · ${state.warnings.join(" · ")}` : ""}
    </span>
  );
}

function InlineSaveActions({
  testIdPrefix,
  saveLabel,
  isDirty,
  isSaving,
  isConflict,
  canSave,
  onSave,
  onReset,
  onReload,
  onReapply,
}: {
  testIdPrefix: string;
  saveLabel: string;
  isDirty: boolean;
  isSaving: boolean;
  isConflict: boolean;
  canSave: boolean;
  onSave: () => void;
  onReset: () => void;
  onReload?: () => void;
  onReapply?: () => void;
}) {
  const locale = useLocale();

  if (isConflict && onReload && onReapply) {
    return (
      <>
        <Button
          data-testid={`${testIdPrefix}-reload`}
          disabled={isSaving}
          onClick={onReload}
          size="sm"
          type="button"
          variant="ghost"
        >
          {m.settings_forms_reload_latest({}, { locale })}
        </Button>
        <Button
          data-testid={`${testIdPrefix}-reapply`}
          disabled={isSaving || !isDirty || !canSave}
          onClick={onReapply}
          size="sm"
          type="button"
        >
          {isSaving ? (
            <>
              <Spinner className="size-3.5" />
              {m.settings_forms_saving_9({}, { locale })}
            </>
          ) : (
            m.settings_forms_reapply_changes({}, { locale })
          )}
        </Button>
      </>
    );
  }
  const idle = isDirty && !isSaving;
  return (
    <>
      <Button
        data-testid={`${testIdPrefix}-reset`}
        disabled={!idle}
        onClick={onReset}
        size="sm"
        type="button"
        variant="ghost"
      >
        {m.settings_forms_discard({}, { locale })}
      </Button>
      <Button
        data-testid={`${testIdPrefix}-save`}
        disabled={!idle || !canSave}
        onClick={onSave}
        size="sm"
        type="button"
      >
        {isSaving ? (
          <>
            <Spinner className="size-3.5" />
            {m.settings_forms_saving_9({}, { locale })}
          </>
        ) : (
          saveLabel
        )}
      </Button>
    </>
  );
}

export function SettingsInlineSaveControls({
  testId,
  controlTestIdPrefix = testId,
  saveLabel,
  isDirty,
  isSaving,
  isConflict = false,
  error,
  warnings = [],
  lastAppliedLabel,
  canSave = true,
  onSave,
  onReset,
  onReload,
  onReapply,
}: SettingsInlineSaveControlsProps) {
  return (
    <div className="flex flex-wrap items-center gap-2" data-dirty={isDirty} data-testid={testId}>
      <InlineSaveMessage
        error={error}
        isDirty={isDirty}
        isSaving={isSaving}
        lastAppliedLabel={lastAppliedLabel}
        testIdPrefix={controlTestIdPrefix}
        warnings={warnings}
      />
      <InlineSaveActions
        canSave={canSave}
        isConflict={isConflict}
        isDirty={isDirty}
        isSaving={isSaving}
        onReapply={onReapply}
        onReload={onReload}
        onReset={onReset}
        onSave={onSave}
        saveLabel={saveLabel}
        testIdPrefix={controlTestIdPrefix}
      />
    </div>
  );
}
