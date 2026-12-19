import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";

import {
  Button,
  cn,
  Eyebrow,
  Field,
  FieldDescription,
  FieldError,
  FieldHeader,
  HelpTip,
} from "@compozy/ui";

import type { AgentCreateDialogDraft } from "../lib/agent-create-draft";
import { hasAgentRuntimeOverride } from "../lib/agent-effective-runtime";
import {
  type RuntimeModelOption,
  type RuntimeProviderOption,
  RuntimeSelector,
  type RuntimeSelectorValue,
} from "@/systems/runtime";

export interface AgentCreateRuntimeFieldsProps extends ComponentProps<"div"> {
  draft: AgentCreateDialogDraft;
  errors: Record<string, string | undefined>;
  modelCatalogError: string | null;
  modelCatalogLoading: boolean;
  modelCatalogRefreshing: boolean;
  onDraftChange: (draft: AgentCreateDialogDraft) => void;
  onRefreshCatalog: () => void;
  onOpenProviderSettings: () => void;
  providerOptions: RuntimeProviderOption[];
  providersLoading: boolean;
  runtimeModels: RuntimeModelOption[];
}

/**
 * The side panel's Model: the runtime selector.
 *
 * Catalog state stays visible rather than moving into the help tip: a panel
 * that hides catalog truth would let someone submit against a stale or failed
 * catalog without knowing it.
 */
export function AgentCreateRuntimeFields({
  draft,
  errors,
  modelCatalogError,
  modelCatalogLoading,
  modelCatalogRefreshing,
  onDraftChange,
  onRefreshCatalog,
  onOpenProviderSettings,
  providerOptions,
  providersLoading,
  runtimeModels,
  className,
  ...props
}: AgentCreateRuntimeFieldsProps) {
  const locale = useLocale();

  const runtimeValue: RuntimeSelectorValue = {
    provider: draft.provider,
    model: draft.model,
    reasoning_effort: draft.reasoningEffort,
    ...(draft.acpOptions ? { acp_options: draft.acpOptions } : {}),
  };
  const hasRuntimeOverride = hasAgentRuntimeOverride(draft);
  return (
    <div
      className={cn("grid min-w-0 gap-4.5", className)}
      data-testid="agent-create-runtime"
      {...props}
    >
      <Field data-invalid={Boolean(errors.provider || errors.reasoningEffort)}>
        <FieldHeader className="w-full">
          <Eyebrow id="agent-create-runtime-label">{m.agent_model({}, { locale })}</Eyebrow>
          <HelpTip label={m.agent_about_model({}, { locale })}>
            {m.agent_provider_model_reasoning_fast_and_advanced_options_come({}, { locale })}
          </HelpTip>
          {hasRuntimeOverride ? (
            <Button
              className="ml-auto -my-1"
              data-testid="agent-create-runtime-use-project-defaults"
              onClick={() =>
                onDraftChange({
                  ...draft,
                  provider: "",
                  model: "",
                  reasoningEffort: "",
                  speed: "",
                  acpOptions: undefined,
                })
              }
              size="sm"
              type="button"
              variant="link"
            >
              {m.agent_use_project_defaults({}, { locale })}
            </Button>
          ) : null}
        </FieldHeader>
        {draft.provider.trim().length === 0 ? (
          <FieldDescription data-testid="agent-create-runtime-inherited">
            {m.agent_choose_a_model_or_leave_blank_to_use({}, { locale })}
          </FieldDescription>
        ) : null}
        <RuntimeSelector
          ariaLabelledby="agent-create-runtime-label"
          className="w-full justify-start bg-card shadow-card [&>svg:last-child]:ml-auto"
          disabled={providersLoading || providerOptions.length === 0}
          loading={modelCatalogLoading}
          models={runtimeModels}
          onChange={(next, normalizedSpeed) =>
            onDraftChange({
              ...draft,
              provider: next.provider,
              model: next.model,
              reasoningEffort: next.reasoning_effort,
              acpOptions: next.acp_options,
              ...(normalizedSpeed ? { speed: normalizedSpeed } : {}),
            })
          }
          onOpenProviderSettings={onOpenProviderSettings}
          onRefreshCatalog={onRefreshCatalog}
          providers={providerOptions}
          refreshing={modelCatalogRefreshing}
          speed={draft.speed || "normal"}
          onSpeedChange={speed => onDraftChange({ ...draft, speed })}
          triggerId="agent-create-runtime-trigger"
          triggerTestId="agent-create-runtime-select"
          value={runtimeValue}
        />
        <FieldError data-testid="agent-create-provider-error">
          {errors.provider ?? errors.reasoningEffort}
        </FieldError>
        {modelCatalogError ? (
          <p className="text-form-hint text-warning" data-testid="agent-create-model-error">
            {modelCatalogError}
          </p>
        ) : null}
      </Field>
    </div>
  );
}
