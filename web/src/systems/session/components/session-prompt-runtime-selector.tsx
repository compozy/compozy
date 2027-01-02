import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { use, useId } from "react";

import { cn } from "@/lib/utils";

import { SessionPromptRuntimeSessionContext } from "../contexts/session-prompt-runtime-context-value";
import { useSessionPromptRuntimeContext } from "../hooks/use-session-prompt-runtime-context";
import { useSessionPromptRuntime } from "../hooks/use-session-prompt-runtime";
import { RuntimeSelector } from "@/systems/runtime";
import { SessionLimitFallbackChip } from "./session-limit-fallback-chip";

export interface SessionPromptRuntimeSelectorProps {
  canPrompt: boolean;
}

/**
 * Runtime control in the session composer. A saved change reaches a live agent when
 * its provider accepts session config changes; the note says when it takes effect. The main and
 * side chat composers can share a window, so its ids are per instance.
 */
export function SessionPromptRuntimeSelector({ canPrompt }: SessionPromptRuntimeSelectorProps) {
  const locale = useLocale();

  const triggerId = useId();
  const labelId = `${triggerId}-label`;
  const session = use(SessionPromptRuntimeSessionContext);
  const runtimeStore = useSessionPromptRuntimeContext();
  const runtime = useSessionPromptRuntime(runtimeStore);
  const disabled = !canPrompt || !runtime.canSelectRuntime;
  const catalogStatus =
    runtime.catalog.refreshError ||
    runtime.catalog.error ||
    (runtime.catalog.stale && Object.keys(runtime.catalog.providerIssues).length === 0
      ? m.composer_model_catalog_may_be_out_of_date({}, { locale })
      : null);

  return (
    <div className="flex min-w-0 max-w-full flex-wrap items-center gap-1">
      <span id={labelId} className="sr-only">
        {m.composer_agent_and_model_for_this_session({}, { locale })}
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
      {session?.limit_fallback ? (
        <SessionLimitFallbackChip
          disabled={!canPrompt}
          fallback={session.limit_fallback}
          isSaving={runtime.isSaving}
          onChoose={runtime.onRuntimeChange}
          runtime={session.runtime}
        />
      ) : null}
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
            aria-label={m.composer_runtime_availability_error({}, { locale })}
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
            {m.composer_retry({}, { locale })}
          </Button>
        </div>
      ) : null}
    </div>
  );
}
