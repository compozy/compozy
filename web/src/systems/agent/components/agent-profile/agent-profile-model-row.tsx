import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
/** The Model row of the setup list: the runtime selector itself, so a pick applies at once. */
import { useId } from "react";
import { Bot } from "@compozy/ui/icons";

import { Button, cn } from "@compozy/ui";

import type { UseAgentRuntimeEditorResult } from "../../hooks/use-agent-runtime-editor";
import { RuntimeSelector } from "@/systems/runtime";
import {
  HOME_RUN_ROW_CLASS,
  HOME_RUN_SUBTITLE_CLASS,
  HOME_RUN_TITLE_CLASS,
} from "@/systems/dashboard/components/home-zone-shape";

export function AgentSetupModelRow({
  model,
  readOnly,
}: {
  model: UseAgentRuntimeEditorResult;
  readOnly: boolean;
}) {
  const locale = useLocale();

  const labelId = useId();
  const triggerId = useId();
  const saveProblem = model.conflictMessage ?? model.error;
  return (
    <div className="px-4 py-3" data-testid="agent-setup-model">
      <div className={cn(HOME_RUN_ROW_CLASS, "p-0")}>
        <span className="min-w-0">
          <span className={HOME_RUN_TITLE_CLASS}>
            <Bot aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
            <span className="truncate" id={labelId}>
              {m.agent_model({}, { locale })}
            </span>
          </span>
          {model.overridden ? null : (
            <span className={HOME_RUN_SUBTITLE_CLASS}>
              <span className="wrap-anywhere ps-6">
                {m.agent_uses_your_default({}, { locale })}
              </span>
            </span>
          )}
        </span>
        {model.overridden && !readOnly ? (
          <Button
            data-testid="agent-setup-model-use-default"
            disabled={model.isPending}
            onClick={model.onUseDefault}
            size="xs"
            type="button"
            variant="link"
          >
            {m.agent_use_default({}, { locale })}
          </Button>
        ) : null}
      </div>
      <div className="mt-2 ps-6">
        <RuntimeSelector
          ariaLabelledby={labelId}
          disabled={model.isPending || model.providersLoading || model.providerOptions.length === 0}
          loading={model.modelCatalogLoading}
          models={model.runtimeModels}
          onChange={model.onChange}
          onOpenProviderSettings={model.onOpenProviderSettings}
          onRefreshCatalog={model.onRefreshCatalog}
          onSpeedChange={model.onSpeedChange}
          providers={model.providerOptions}
          readOnly={readOnly}
          refreshing={model.modelCatalogRefreshing}
          speed={model.speed}
          triggerId={triggerId}
          triggerTestId="agent-setup-model-select"
          value={model.value}
          variant="small"
          {...(model.modelCatalogError ? { catalogStatus: model.modelCatalogError } : {})}
        />
      </div>
      {/* A failed conflict reread or provider load leaves nothing to pick from; each can retry. */}
      <ModelRowProblem
        message={saveProblem}
        onRetry={model.onReload}
        testId="agent-setup-model-error"
      />
      <ModelRowProblem
        message={model.providerSourceError}
        onRetry={model.onRetryProviderSource}
        testId="agent-setup-model-provider-error"
      />
    </div>
  );
}

function ModelRowProblem({
  message,
  onRetry,
  testId,
}: {
  message: string | null;
  onRetry: (() => void) | null;
  testId: string;
}) {
  const locale = useLocale();

  if (!message) return null;
  return (
    <div className="mt-2 flex min-w-0 flex-wrap items-center gap-1.5 ps-6" role="alert">
      <p className="text-small-body wrap-anywhere text-destructive" data-testid={testId}>
        {message}
      </p>
      {onRetry ? (
        <Button className="shrink-0" onClick={onRetry} size="xs" type="button" variant="ghost">
          {m.agent_retry({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}
