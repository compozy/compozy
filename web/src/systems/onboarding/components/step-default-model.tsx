import * as m from "@compozy/i18n/messages/onboarding";
import { useLocale } from "@compozy/i18n/react";
import { Fragment } from "react";
import { Check, KeyRound } from "@compozy/ui/icons";

import {
  Eyebrow,
  Field,
  FieldLabel,
  Input,
  RadioCard,
  Skeleton,
  SkeletonRegion,
} from "@compozy/ui";

import type { OnboardingDefaultModelApi } from "../hooks/use-onboarding-default-model";
import type { OnboardingModelFact } from "../lib/model-facts";
import { ONBOARDING_SUMMARY_ID } from "../lib/onboarding-summary";
import type { OnboardingAuthMode } from "../stores/use-onboarding-draft-store";
import { RuntimeSelector } from "@/systems/runtime";

function ModelFacts({ facts }: { facts: OnboardingModelFact[] }) {
  if (facts.length === 0) return null;
  return (
    <p
      data-testid="onboarding-model-facts"
      className="mt-2.5 flex flex-wrap items-center gap-x-1.5 gap-y-1 text-form-hint text-muted-foreground"
    >
      {facts.map((fact, index) => (
        <Fragment key={fact.id}>
          {index > 0 ? (
            <span aria-hidden="true" className="size-0.5 flex-none rounded-full bg-faint" />
          ) : null}
          <span>
            {fact.value === null ? null : (
              <span className="font-medium text-fg">{fact.value} </span>
            )}
            {fact.label}
          </span>
        </Fragment>
      ))}
    </p>
  );
}

interface StepDefaultModelProps {
  model: OnboardingDefaultModelApi;
}

export function StepDefaultModel({ model }: StepDefaultModelProps) {
  const locale = useLocale();
  const AUTH_OPTIONS: { mode: OnboardingAuthMode; title: string; description: string }[] = [
    {
      mode: "native_cli",
      title: m.onboarding_use_my_existing_sign_in({}, { locale }),
      description: m.onboarding_reuse_the_sign_in_already_on_this_computer({}, { locale }),
    },
    {
      mode: "bound_secret",
      title: m.onboarding_use_an_api_key({}, { locale }),
      description: m.onboarding_read_a_key_from_your_computers_settings_or({}, { locale }),
    },
  ];
  return (
    <div className="mt-5.5 flex flex-col gap-5.5" data-testid="onboarding-step-default-model">
      <section>
        <Eyebrow id="onboarding-runtime-label" className="mb-2.5 block text-subtle">
          {m.onboarding_model({}, { locale })}
        </Eyebrow>
        {model.providersLoading ? (
          <SkeletonRegion label={m.onboarding_loading_providers({}, { locale })}>
            <Skeleton className="h-button-lg w-64 rounded-pill" />
          </SkeletonRegion>
        ) : model.providersError ? (
          <p className="text-small-body text-destructive" role="alert">
            {model.providersError}
          </p>
        ) : (
          <RuntimeSelector
            acpOptions={[]}
            value={model.runtimeValue}
            onChange={model.onRuntimeChange}
            providers={model.runtimeProviders}
            models={model.runtimeModels}
            loading={model.catalogLoading}
            refreshing={model.catalogRefreshing}
            onRefreshCatalog={model.onRefreshCatalog}
            speed={model.speed}
            onSpeedChange={model.onSpeedChange}
            disabled={model.runtimeProviders.length === 0}
            ariaLabelledby="onboarding-runtime-label"
            triggerTestId="onboarding-runtime-select"
          />
        )}
        <ModelFacts facts={model.facts} />
        {model.catalogError ? (
          <p className="mt-2 text-form-hint text-destructive" role="alert">
            {model.catalogError}
          </p>
        ) : null}
      </section>

      <section>
        <Eyebrow id="onboarding-auth-label" className="mb-2.5 block text-subtle">
          {m.onboarding_sign_in({}, { locale })}
        </Eyebrow>
        <div
          role="radiogroup"
          aria-labelledby="onboarding-auth-label"
          className="grid grid-cols-1 gap-2.5 sm:grid-cols-2"
        >
          {AUTH_OPTIONS.map(option => {
            const selected = option.mode === model.authMode;
            return (
              <RadioCard
                key={option.mode}
                selected={selected}
                onSelect={() => model.onAuthModeChange(option.mode)}
                title={option.title}
                titleClassName="min-w-0 flex-1"
                description={option.description}
                badge={
                  <Check
                    aria-hidden="true"
                    className={selected ? "size-3.5 text-fg" : "size-3.5 opacity-0"}
                  />
                }
                className="p-3"
                data-testid={`onboarding-auth-${option.mode}`}
              />
            );
          })}
        </div>

        {model.authMode === "bound_secret" ? (
          <div className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2">
            <Field>
              <FieldLabel>{m.onboarding_key_name_environment_variable({}, { locale })}</FieldLabel>
              <Input
                value={model.envVar}
                spellCheck={false}
                autoComplete="off"
                onChange={event => model.onEnvVarChange(event.currentTarget.value)}
                placeholder="PROVIDER_API_KEY"
                aria-invalid={model.missingEnvVar}
                aria-describedby={model.missingEnvVar ? ONBOARDING_SUMMARY_ID : undefined}
                className="font-mono"
                data-testid="onboarding-env-var"
              />
            </Field>
            <Field>
              <FieldLabel>
                {m.onboarding_api_key({}, { locale })}{" "}
                <span className="font-normal text-faint">
                  {m.onboarding_optional({}, { locale })}
                </span>
              </FieldLabel>
              <div className="relative">
                <KeyRound className="pointer-events-none absolute top-1/2 start-2.5 size-3.5 -translate-y-1/2 text-subtle" />
                <Input
                  type="password"
                  value={model.apiKey}
                  spellCheck={false}
                  autoComplete="off"
                  onChange={event => model.onApiKeyChange(event.currentTarget.value)}
                  placeholder="sk-…"
                  className="ps-8"
                  data-testid="onboarding-api-key"
                />
              </div>
            </Field>
          </div>
        ) : null}
      </section>
    </div>
  );
}
