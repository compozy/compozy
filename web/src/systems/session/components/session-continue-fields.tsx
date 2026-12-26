import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import {
  Field,
  FieldDescription,
  FieldLabel,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Textarea,
} from "@compozy/ui";

import { AgentCommandSelect } from "@/systems/agent";
import { RuntimeSelector } from "@/systems/runtime";

import {
  SESSION_CONTINUE_DEFAULT_ROUTE,
  type SessionContinueDialogModel,
} from "../hooks/use-session-continue-dialog";
import type { SessionContinueRuntimeOptions } from "../hooks/use-session-continue-runtime-options";

const getDefaultRouteLabel = m.session_dialogs_default;

export interface SessionContinueFieldsProps {
  model: SessionContinueDialogModel;
  runtimeOptions: SessionContinueRuntimeOptions;
}

/** Agent · Runtime XOR Route · First message — the Continue dialog's choices. */
export function SessionContinueFields({ model, runtimeOptions }: SessionContinueFieldsProps) {
  const locale = useLocale();

  const disabled = model.isSubmitting;
  const routeSelected = model.route !== SESSION_CONTINUE_DEFAULT_ROUTE;
  const routeLabel =
    model.routes.find(option => option.route === model.route)?.label ??
    getDefaultRouteLabel({}, { locale });

  return (
    <>
      <Field>
        <FieldLabel htmlFor="session-continue-agent">
          {m.session_dialogs_agent({}, { locale })}
        </FieldLabel>
        <AgentCommandSelect
          agents={model.agents}
          disabled={disabled}
          error={model.agentsError}
          fieldLabel={m.session_dialogs_agent({}, { locale })}
          loading={model.agentsLoading}
          onChange={next => {
            if (next) model.selectAgent(next);
          }}
          triggerId="session-continue-agent"
          triggerTestId="session-continue-agent-select"
          value={model.agentName || null}
        />
        {model.agentsError ? (
          <FieldDescription role="alert">{model.agentsError}</FieldDescription>
        ) : null}
      </Field>

      {routeSelected ? null : (
        <Field>
          <FieldLabel id="session-continue-runtime-label">
            {m.session_dialogs_runtime({}, { locale })}
          </FieldLabel>
          <RuntimeSelector
            variant="field"
            ariaLabelledby="session-continue-runtime-label"
            disabled={disabled || runtimeOptions.providers.length === 0}
            loading={runtimeOptions.loading}
            models={runtimeOptions.models}
            onChange={model.onRuntimeChange}
            onRefreshCatalog={runtimeOptions.refresh}
            onSpeedChange={model.onRuntimeSpeedChange}
            providers={runtimeOptions.providers}
            refreshing={runtimeOptions.refreshing}
            speed={model.runtimeSpeed}
            triggerTestId="session-continue-runtime-select"
            value={model.runtimeSelectorValue}
            retainUnavailableOptions
            {...(runtimeOptions.catalogError ? { catalogStatus: runtimeOptions.catalogError } : {})}
          />
          {runtimeOptions.providerError ? (
            <FieldDescription role="alert">{runtimeOptions.providerError}</FieldDescription>
          ) : null}
        </Field>
      )}

      {model.routes.length > 0 ? (
        <Field>
          <FieldLabel htmlFor="session-continue-route">
            {m.session_dialogs_route({}, { locale })}
          </FieldLabel>
          <Select
            disabled={disabled}
            onValueChange={next => {
              if (typeof next === "string" && next !== "") model.onRouteChange(Number(next));
            }}
            value={String(model.route)}
          >
            <SelectTrigger
              className="w-full"
              data-testid="session-continue-route-select"
              id="session-continue-route"
            >
              <SelectValue>{routeLabel}</SelectValue>
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={String(SESSION_CONTINUE_DEFAULT_ROUTE)}>
                {getDefaultRouteLabel({}, { locale })}
              </SelectItem>
              {model.routes.map(option => (
                <SelectItem key={option.route} value={String(option.route)}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <FieldDescription>
            {m.session_dialogs_default_uses_the_agents_own_provider_model_and({}, { locale })}
          </FieldDescription>
        </Field>
      ) : null}

      <Field>
        <FieldLabel htmlFor="session-continue-message">
          {m.session_dialogs_first_message({}, { locale })}
        </FieldLabel>
        <Textarea
          data-testid="session-continue-message"
          disabled={disabled}
          id="session-continue-message"
          onChange={event => model.onMessageChange(event.target.value)}
          placeholder={m.session_dialogs_optional_sent_after_the_carried_context({}, { locale })}
          rows={3}
          value={model.message}
        />
      </Field>
    </>
  );
}
