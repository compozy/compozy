import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle } from "@compozy/ui/icons";

import { Button, cn, Pill, Spinner } from "@compozy/ui";

import type { SettingsSaveBarState } from "../lib/save-state";

interface SettingsSaveBarProps {
  slug: string;
  state: SettingsSaveBarState;
  onSave: () => void;
  onReset: () => void;
  onReload?: () => void;
  onReapply?: () => void;
  className?: string;
}

/** Keep daemon warnings visible in both applied and dirty save states. */
function warningsFor(state: SettingsSaveBarState): string[] {
  return state.kind === "dirty" || state.kind === "invalid" || state.kind === "warning"
    ? state.warnings
    : [];
}

/** Choose the status message from the save lifecycle without losing supplied diagnostics. */
function messageFor(
  state: Exclude<SettingsSaveBarState, { kind: "idle" }>,
  locale: Locale = getLocale()
): string {
  switch (state.kind) {
    case "dirty":
      return m.settings_forms_unsaved_changes({}, { locale });
    case "invalid":
      return m.settings_forms_resolve_validation_errors_before_saving({}, { locale });
    case "saving":
      return m.settings_forms_saving_9({}, { locale });
    case "conflict":
    case "error":
    case "saved":
    case "warning":
      return state.message;
  }
}

type VisibleSaveBarState = Exclude<SettingsSaveBarState, { kind: "idle" }>;

/** Render the leading status indicator for the active save lifecycle state. */
function SaveBarStatusIcon({ state }: { state: VisibleSaveBarState }) {
  if (state.kind === "saving") {
    return <Spinner className="size-3 shrink-0 text-warning" />;
  }
  if (state.kind === "error" || state.kind === "conflict") {
    return (
      <AlertCircle
        aria-hidden="true"
        className={cn(
          "size-3.5 shrink-0",
          state.kind === "conflict" ? "text-warning" : "text-destructive"
        )}
      />
    );
  }
  return (
    <Pill.Dot
      className="size-settings-save-dot"
      tone={state.kind === "saved" ? "success" : "warning"}
    />
  );
}

/** Render either conflict recovery buttons or standard discard/save controls. */
function SaveBarActions({
  slug,
  state,
  onSave,
  onReset,
  onReload,
  onReapply,
}: Pick<SettingsSaveBarProps, "slug" | "onSave" | "onReset" | "onReload" | "onReapply"> & {
  state: VisibleSaveBarState;
}) {
  const locale = useLocale();

  if (state.kind === "conflict") {
    return (
      <>
        <Button
          data-testid={`settings-page-${slug}-reload`}
          disabled={state.canReload === false}
          onClick={onReload ?? onReset}
          size="sm"
          type="button"
          variant="ghost"
        >
          {m.settings_forms_reload_latest({}, { locale })}
        </Button>
        <Button
          data-testid={`settings-page-${slug}-reapply`}
          disabled={!state.canReapply}
          onClick={onReapply ?? onSave}
          size="sm"
          type="button"
        >
          {m.settings_forms_reapply_changes({}, { locale })}
        </Button>
      </>
    );
  }

  const isDirty = state.kind === "dirty" || state.kind === "invalid";
  const canDiscard = isDirty || (state.kind === "error" && state.canDiscard);
  const canSave = state.kind === "dirty" || (state.kind === "error" && state.canRetry);

  return (
    <>
      <Button
        data-testid={`settings-page-${slug}-reset`}
        disabled={!canDiscard}
        onClick={onReset}
        size="sm"
        type="button"
        variant="ghost"
      >
        {m.settings_forms_discard({}, { locale })}
      </Button>
      <Button
        data-testid={`settings-page-${slug}-save`}
        disabled={!canSave}
        onClick={onSave}
        size="sm"
        type="button"
      >
        {m.settings_forms_save_changes({}, { locale })}
      </Button>
    </>
  );
}

/** Pure save-state renderer. Mutation and saved-flash orchestration live in route hooks. */
function SettingsSaveBar({
  slug,
  state,
  onSave,
  onReset,
  onReload,
  onReapply,
  className,
}: SettingsSaveBarProps) {
  const locale = useLocale();

  if (state.kind === "idle") return null;

  const isDirty = state.kind === "dirty" || state.kind === "invalid";
  const isError = state.kind === "error" || state.kind === "conflict";
  const warnings = warningsFor(state);

  return (
    <div
      className={cn(
        "pointer-events-none sticky bottom-3 z-10 flex min-w-0 justify-center @md:bottom-6 @md:px-4",
        className
      )}
    >
      <div
        aria-atomic="true"
        aria-live={isError ? "assertive" : "polite"}
        className="pointer-events-auto flex w-full max-w-settings-save-bar flex-wrap items-center gap-x-3 gap-y-2 rounded-lg bg-popover py-2.5 pe-3 ps-4 shadow-pop"
        data-dirty={isDirty ? "true" : "false"}
        data-state={state.kind}
        data-testid={`settings-page-${slug}-save-bar`}
        role="status"
      >
        <span className="flex min-w-0 grow basis-44 items-center gap-2.5 text-small-body text-fg">
          <SaveBarStatusIcon state={state} />
          <span className="flex min-w-0 flex-col gap-1 wrap-anywhere">
            <span
              className={cn(
                "min-w-0",
                state.kind === "error" && "text-destructive",
                state.kind === "conflict" && "text-warning"
              )}
              data-testid={`settings-page-${slug}-save-message`}
            >
              {messageFor(state, locale)}
            </span>
            {warnings.length > 0 ? (
              <span
                className="text-form-hint text-warning"
                data-testid={`settings-page-${slug}-save-warnings`}
              >
                {warnings.join(" · ")}
              </span>
            ) : null}
          </span>
        </span>
        <div className="ms-auto flex min-w-0 flex-wrap justify-end gap-2">
          <SaveBarActions
            onReapply={onReapply}
            onReload={onReload}
            onReset={onReset}
            onSave={onSave}
            slug={slug}
            state={state}
          />
        </div>
      </div>
    </div>
  );
}

export { SettingsSaveBar };
export type { SettingsSaveBarProps };
