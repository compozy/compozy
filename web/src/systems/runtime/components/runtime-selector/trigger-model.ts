import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import type { RuntimeSpeed } from "@/lib/api-contract";

import {
  reasoningEffortLabel,
  reasoningEffortPosition,
  resolveReasoningState,
  type RuntimeModelOption,
  type RuntimeProviderOption,
  type RuntimeSelectorValue,
  type RuntimeSelectorVariant,
} from "./types";

export interface RuntimeTriggerInput {
  value: RuntimeSelectorValue;
  provider: RuntimeProviderOption | undefined;
  model: RuntimeModelOption | undefined;
  variant: RuntimeSelectorVariant;
  needsAuth: boolean;
  /** Defaults to the localized "Select model" text. */
  modelPlaceholder?: string;
  speed: RuntimeSpeed | undefined;
}

export interface RuntimeTriggerMeter {
  position: number;
  hollow: boolean;
}

export interface RuntimeTriggerView {
  compact: boolean;
  providerKind: string;
  modelName: string;
  /** Present only when the model exposes selectable levels and the variant has room. */
  meter: RuntimeTriggerMeter | null;
  showFast: boolean;
  /** Sign-in or availability problem; provider-managed settings are a normal state. */
  warningLabel: string | null;
  /** The value pins a provider turned off in Settings and the variant has room for the mark. */
  showDisabledMark: boolean;
  /** Spoken value: provider/model, reasoning, speed, and warning, in reading order. */
  valueSummary: string;
}

function warningLabelFor(
  needsAuth: boolean,
  model: RuntimeModelOption | undefined,
  locale: Locale = getLocale()
): string | null {
  if (needsAuth) return m.web_core_provider_needs_sign_in({}, { locale });
  return model?.availability === "unavailable"
    ? m.web_core_model_unavailable({}, { locale })
    : null;
}

// `||` not `??`: an unset model is "" (not nullish), so the placeholder must
// still win — otherwise the trigger renders blank in the no-model state.
function triggerModelName(input: RuntimeTriggerInput, locale: Locale = getLocale()): string {
  const { model, value, provider, modelPlaceholder } = input;
  const fallback =
    provider?.runtime_strategy === "provider_managed"
      ? m.web_core_provider_managed({}, { locale })
      : (modelPlaceholder ?? m.web_core_select_model({}, { locale }));
  return model?.name || value.model || fallback;
}

// The meter mirrors the slider: the model default fills the bars while the
// wire value is ""; only a level-less model renders the hollow zero state.
function triggerMeter(
  input: RuntimeTriggerInput,
  locale: Locale = getLocale()
): {
  meter: RuntimeTriggerMeter | null;
  spoken: string | null;
} {
  const reasoning = resolveReasoningState(input.model);
  if (reasoning.mode !== "levels" || input.variant === "compact") {
    return { meter: null, spoken: null };
  }
  const currentEffort = input.value.reasoning_effort || reasoning.defaultEffort;
  if (currentEffort === "") {
    return {
      meter: { position: 0, hollow: true },
      spoken: m.web_core_reasoning_provider_default({}, { locale }),
    };
  }
  return {
    meter: { position: reasoningEffortPosition(currentEffort), hollow: false },
    spoken: m.web_core_reasoning_reasoning_effort_label(
      {
        reasoning_effort_label: String(reasoningEffortLabel(currentEffort, locale)),
      },
      { locale }
    ),
  };
}

export function runtimeTriggerView(
  input: RuntimeTriggerInput,
  locale: Locale = getLocale()
): RuntimeTriggerView {
  const { value, provider, variant } = input;
  const compact = variant === "compact";
  const providerName = provider?.name || value.provider;
  const modelName = triggerModelName(input, locale);
  const { meter, spoken: reasoningSpoken } = triggerMeter(input, locale);
  const showFast = input.speed === "fast" && !compact;
  const warningLabel = warningLabelFor(input.needsAuth, input.model, locale);
  const providerDisabled = Boolean(provider?.disabled);

  const summaryParts = [
    compact ? providerName : `${providerName} / ${modelName}`,
    reasoningSpoken,
    providerDisabled ? m.web_core_provider_disabled({}, { locale }) : null,
    showFast ? m.web_core_fast_speed_requested({}, { locale }) : null,
    warningLabel?.toLowerCase() ?? null,
  ].filter((part): part is string => part !== null);

  return {
    compact,
    providerKind: provider?.runtime_provider ?? provider?.id ?? value.provider,
    modelName,
    meter,
    showFast,
    warningLabel,
    showDisabledMark: providerDisabled && !compact,
    valueSummary: summaryParts.join(", "),
  };
}
