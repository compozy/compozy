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
function messageFor(state: Exclude<SettingsSaveBarState, { kind: "idle" }>): string {
  switch (state.kind) {
    case "dirty":
      return "Unsaved changes";
    case "invalid":
      return "Resolve validation errors before saving";
    case "saving":
      return "Saving…";
    case "conflict":
    case "error":
    case "saved":
    case "warning":
      return state.message;
  }
}

/** Pure save-state renderer. Mutation and saved-flash orchestration live in route hooks. */
/** Render save status and only the recovery actions allowed by the owning editor. */
function SettingsSaveBar({
  slug,
  state,
  onSave,
  onReset,
  onReload,
  onReapply,
  className,
}: SettingsSaveBarProps) {
  if (state.kind === "idle") return null;

  const isDirty = state.kind === "dirty" || state.kind === "invalid";
  const isSaving = state.kind === "saving";
  const isConflict = state.kind === "conflict";
  const isError = state.kind === "error" || isConflict;
  const warnings = warningsFor(state);
  const liveRegion = isError ? "assertive" : "polite";
  const dotTone = state.kind === "saved" ? "success" : "warning";

  return (
    <div
      className={cn("pointer-events-none sticky bottom-6 z-10 flex justify-center px-4", className)}
    >
      <div
        aria-atomic="true"
        aria-live={liveRegion}
        className="pointer-events-auto flex w-full max-w-settings-save-bar items-center gap-3 rounded-lg bg-popover py-2.5 pr-3 pl-4 shadow-pop"
        data-dirty={isDirty ? "true" : "false"}
        data-state={state.kind}
        data-testid={`settings-page-${slug}-save-bar`}
        role="status"
      >
        <span className="flex min-w-0 flex-1 items-center gap-2.5 text-small-body text-fg">
          {isSaving ? (
            <Spinner className="size-3 shrink-0 text-warning" />
          ) : isError ? (
            <AlertCircle
              aria-hidden="true"
              className={cn("size-3.5 shrink-0", isConflict ? "text-warning" : "text-destructive")}
            />
          ) : (
            <Pill.Dot className="size-settings-save-dot" tone={dotTone} />
          )}
          <span
            className={cn(
              "min-w-0 break-words",
              state.kind === "error" && "text-destructive",
              isConflict && "text-warning"
            )}
            data-testid={`settings-page-${slug}-save-message`}
          >
            {messageFor(state)}
          </span>
          {warnings.length > 0 ? (
            <span
              className="min-w-0 break-words text-form-hint text-warning"
              data-testid={`settings-page-${slug}-save-warnings`}
            >
              {warnings.join(" · ")}
            </span>
          ) : null}
        </span>
        {isConflict ? (
          <>
            <Button
              data-testid={`settings-page-${slug}-reload`}
              disabled={state.canReload === false || isSaving}
              onClick={onReload ?? onReset}
              size="sm"
              type="button"
              variant="ghost"
            >
              Reload latest
            </Button>
            <Button
              data-testid={`settings-page-${slug}-reapply`}
              disabled={!state.canReapply || isSaving}
              onClick={onReapply ?? onSave}
              size="sm"
              type="button"
            >
              Reapply changes
            </Button>
          </>
        ) : (
          <>
            <Button
              data-testid={`settings-page-${slug}-reset`}
              disabled={!(isDirty || (state.kind === "error" && state.canDiscard)) || isSaving}
              onClick={onReset}
              size="sm"
              type="button"
              variant="ghost"
            >
              Discard
            </Button>
            <Button
              data-testid={`settings-page-${slug}-save`}
              disabled={state.kind !== "dirty" && !(state.kind === "error" && state.canRetry)}
              onClick={onSave}
              size="sm"
              type="button"
            >
              Save changes
            </Button>
          </>
        )}
      </div>
    </div>
  );
}

export { SettingsSaveBar };
export type { SettingsSaveBarProps };
