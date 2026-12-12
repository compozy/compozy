import { Button } from "@compozy/ui";
import { useId } from "react";

import { cn } from "@/lib/utils";

import { useSessionPromptRuntimeContext } from "../hooks/use-session-prompt-runtime-context";
import { useSessionPromptRuntime } from "../hooks/use-session-prompt-runtime";
import { RuntimeSelector } from "@/systems/runtime";

export interface SessionPromptRuntimeSelectorProps {
  canPrompt: boolean;
}

/**
 * Runtime control in the session composer. A saved change reaches a live agent when
 * its provider accepts session config changes; the note says when it takes effect. The main and
 * side chat composers can share a window, so its ids are per instance.
 */
export function SessionPromptRuntimeSelector({ canPrompt }: SessionPromptRuntimeSelectorProps) {
  const triggerId = useId();
  const labelId = `${triggerId}-label`;
  const runtimeStore = useSessionPromptRuntimeContext();
  const runtime = useSessionPromptRuntime(runtimeStore);
  const disabled = !canPrompt || !runtime.canSelectRuntime;
  const catalogStatus =
    runtime.catalog.refreshError ||
    runtime.catalog.error ||
    (runtime.catalog.stale && Object.keys(runtime.catalog.providerIssues).length === 0
      ? "Model catalog may be out of date."
      : null);

  return (
    <div className="flex min-w-0 max-w-full flex-wrap items-center gap-1">
      <span id={labelId} className="sr-only">
        Agent and model for this session
      </span>
      <RuntimeSelector
        ariaLabelledby={labelId}
        catalogStatus={catalogStatus}
        providerCatalogIssues={runtime.catalog.providerIssues}
        disabled={disabled}
        loading={runtime.catalog.loading}
        models={runtime.catalog.models}
        onChange={runtime.onRuntimeChange}
        onRefreshCatalog={runtime.catalog.refresh}
        onSpeedChange={runtime.onSpeedChange}
        providers={runtime.catalog.providers}
        refreshing={runtime.catalog.refreshing}
        speed={runtime.speed}
        triggerId={triggerId}
        triggerTestId="session-prompt-runtime-select"
        value={runtime.value}
        variant="composer"
      />
      {runtime.applyNotice && !runtime.availabilityError ? (
        <p
          role="status"
          data-testid="session-prompt-runtime-apply-notice"
          className={cn(
            "min-w-0 text-form-hint leading-snug wrap-anywhere",
            runtime.applyNotice.tone === "destructive" ? "text-destructive" : "text-subtle"
          )}
        >
          {runtime.applyNotice.text}
        </p>
      ) : null}
      {runtime.availabilityError ? (
        <div className="flex min-w-0 max-w-full items-center gap-1.5">
          <div
            role="region"
            aria-label="Runtime availability error"
            tabIndex={0}
            className="max-h-[4lh] min-w-0 overflow-y-auto overscroll-contain rounded-xs px-1 text-form-hint leading-snug whitespace-pre-wrap wrap-anywhere text-destructive select-text focus-visible:shadow-focus-ring focus-visible:outline-none"
          >
            <p role="status">{runtime.availabilityError}</p>
          </div>
          <Button
            type="button"
            variant="ghost"
            size="xs"
            className="shrink-0 pointer-coarse:min-h-11"
            onClick={runtime.onRetryProviders}
          >
            Retry
          </Button>
        </div>
      ) : null}
    </div>
  );
}
