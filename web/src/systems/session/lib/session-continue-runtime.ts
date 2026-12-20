import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_management";
import type { RuntimeSpeed } from "@/lib/api-contract";
import {
  type AgentPayload,
  normalizeRuntimeSpeed,
  resolveAgentSessionRuntimeValue,
} from "@/systems/agent";
import {
  modelSupportsReasoningEffort,
  normalizeRuntimeSelectorValue,
  runtimeACPSelectionsEqual,
  sanitizeRuntimeACPSelections,
  type RuntimeACPOption,
  type RuntimeACPOptionSelection,
  type RuntimeModelOption,
  type RuntimeProviderOption,
  type RuntimeSelectorValue,
} from "@/systems/runtime";

import type { ContinueSessionRequest } from "../adapters/session-derive-api";

/** Route 0 uses the target agent's setup, with optional runtime overrides. */
export const SESSION_CONTINUE_DEFAULT_ROUTE = 0;

export interface SessionContinueRuntimeOverride {
  value: RuntimeSelectorValue;
  speed: RuntimeSpeed;
}

/** An inherited selection left as-is stays daemon-owned instead of becoming an override. */
function isUnchangedInherited(
  selection: RuntimeACPOptionSelection,
  value: RuntimeSelectorValue,
  inherited: RuntimeSelectorValue
): boolean {
  return (
    value.provider === inherited.provider &&
    (inherited.acp_options ?? []).some(option => runtimeACPSelectionsEqual([selection], [option]))
  );
}

/** The provider's advertised default for an option, when it names a valid value. */
function advertisedDefault(option: RuntimeACPOption): RuntimeACPOptionSelection | null {
  if (option.kind === "boolean" && typeof option.current_bool === "boolean") {
    return { id: option.id, bool_value: option.current_bool };
  }
  const value = option.current_value_id?.trim();
  return option.kind === "select" && value && option.values?.some(item => item.value === value)
    ? { id: option.id, value_id: value }
    : null;
}

/**
 * Inherited options the operator returned to the provider default. An omitted option keeps
 * inheriting from the agent, so a reset travels as the advertised default value. Selector
 * normalization only removes selections the descriptors cannot honor, so a still-valid inherited
 * option that is absent was cleared by the operator.
 */
function providerDefaultResets(
  value: RuntimeSelectorValue,
  inherited: RuntimeSelectorValue,
  options: readonly RuntimeACPOption[] | undefined
) {
  const resets: RuntimeACPOptionSelection[] = [];
  const unknown: RuntimeACPOption[] = [];
  if (!options || value.provider !== inherited.provider) return { resets, unknown };
  const optionsByID = new Map(options.map(option => [option.id, option]));
  const selectedIDs = new Set(value.acp_options?.map(selection => selection.id));
  for (const selection of inherited.acp_options ?? []) {
    const option = optionsByID.get(selection.id);
    if (
      !option ||
      selectedIDs.has(selection.id) ||
      !sanitizeRuntimeACPSelections([selection], options)
    ) {
      continue;
    }
    const reset = advertisedDefault(option);
    if (!reset) unknown.push(option);
    else if (!runtimeACPSelectionsEqual([reset], [selection])) resets.push(reset);
  }
  return { resets, unknown };
}

/** Serialize the confirmed runtime without converting omitted speed into agent inheritance. */
function runtimeRequest(
  override: SessionContinueRuntimeOverride,
  inherited: RuntimeSelectorValue,
  resets: readonly RuntimeACPOptionSelection[]
): ContinueSessionRequest["runtime"] {
  const provider = override.value.provider.trim();
  if (provider === "") return undefined;
  const model = override.value.model.trim();
  // Keep inherited values visible, but leave unchanged defaults daemon-owned.
  const acpOverrides = [
    ...(override.value.acp_options ?? []).filter(
      selection => !isUnchangedInherited(selection, override.value, inherited)
    ),
    ...resets,
  ];
  return {
    provider,
    ...(model ? { model } : {}),
    ...(override.value.reasoning_effort
      ? { reasoning_effort: override.value.reasoning_effort }
      : {}),
    // Always explicit: an omitted speed inherits the agent's default, so a
    // fast-default agent switched to normal would still run fast.
    speed: override.speed,
    ...(acpOverrides.length > 0 ? { acp_options: acpOverrides } : {}),
  };
}

/** Match daemon effort inheritance: only the same provider and model keep the agent's effort. */
function continuedRuntimeEffort(value: RuntimeSelectorValue, inherited: RuntimeSelectorValue) {
  if (value.reasoning_effort) return value.reasoning_effort;
  return value.provider === inherited.provider && value.model === inherited.model
    ? inherited.reasoning_effort
    : "";
}

/** Thinking as the daemon resolves it: the selection, then the advertised value, else off. */
function cursorThinking(
  model: RuntimeModelOption,
  selections: readonly RuntimeACPOptionSelection[] | undefined
): boolean {
  const selected = selections?.find(selection => selection.id === "thinking")?.bool_value;
  return (
    selected ?? model.acp_options?.find(option => option.id === "thinking")?.current_bool ?? false
  );
}

/** Check Cursor's observed effort, speed and thinking axes as one configuration. */
function cursorConfigurationError(
  model: RuntimeModelOption,
  effort: RuntimeSelectorValue["reasoning_effort"],
  speed: RuntimeSpeed,
  selections: readonly RuntimeACPOptionSelection[] | undefined,
  locale: Locale = getLocale()
): string | null {
  // The daemon matches an omitted effort against the model default; the wire keeps it omitted.
  const resolvedEffort = effort || model.default_effort || "";
  const pairs = (model.configurations ?? []).filter(
    configuration =>
      (!resolvedEffort ||
        !configuration.reasoning_effort ||
        configuration.reasoning_effort === resolvedEffort) &&
      (configuration.fast === true) === (speed === "fast")
  );
  if (pairs.length === 0) {
    return m.session_management_choose_a_supported_reasoning_effort_and_speed_combination(
      {},
      { locale }
    );
  }
  const thinking = cursorThinking(model, selections);
  return pairs.some(pair => pair.thinking == null || pair.thinking === thinking)
    ? null
    : m.session_management_choose_a_thinking_setting_supported_by_this_reasoning({}, { locale });
}

/** Validate observed runtime combinations; unknown capability data stays daemon-owned. */
function runtimeCompatibilityError(
  model: RuntimeModelOption | undefined,
  effort: RuntimeSelectorValue["reasoning_effort"],
  speed: RuntimeSpeed,
  provider: string,
  selections: readonly RuntimeACPOptionSelection[] | undefined,
  locale: Locale = getLocale()
): string | null {
  if (!model) return null;
  if (model.efforts.length > 0 && effort !== "" && !modelSupportsReasoningEffort(model, effort)) {
    return model.efforts.some(level => level !== "none")
      ? m.session_management_choose_a_reasoning_effort_supported_by_this_model({}, { locale })
      : m.session_management_this_model_does_not_support_the_configured_reasoning({}, { locale });
  }
  return provider === "cursor" && model.configurations?.length
    ? cursorConfigurationError(model, effort, speed, selections, locale)
    : null;
}

/** The option's display label, falling back to its ID once its descriptor is gone. */
function optionLabel(id: string, options: readonly RuntimeACPOption[]): string {
  return options.find(option => option.id === id)?.label?.trim() || id;
}

/** Refuse advanced choices the current descriptors rule out instead of dropping them silently. */
function advancedOptionsError(
  requested: RuntimeSelectorValue,
  inherited: RuntimeSelectorValue,
  options: readonly RuntimeACPOption[] | undefined,
  unknownDefaults: readonly RuntimeACPOption[],
  locale: Locale = getLocale()
): string | null {
  if (!options) return null;
  const stale = requested.acp_options?.find(
    selection =>
      !isUnchangedInherited(selection, requested, inherited) &&
      !sanitizeRuntimeACPSelections([selection], options)
  );
  if (stale) {
    return m.session_management_this_model_no_longer_offers_the_value_setting(
      {
        value: optionLabel(stale.id, options),
      },
      { locale }
    );
  }
  const unknown = unknownDefaults[0];
  return unknown
    ? m.session_management_this_provider_doesnt_advertise_a_default_for_value(
        {
          value: optionLabel(unknown.id, options),
        },
        { locale }
      )
    : null;
}

/**
 * Resolve the displayed selection and validate the wire override against the same catalog.
 * `baseline` is the runtime the daemon fills omitted values from: the agent's by default. A value
 * equal to the baseline stays daemon-owned, and a value that differs from it is sent explicitly.
 */
export function resolveSessionContinueRuntime(
  {
    agent,
    override,
    models,
    providers,
    route,
    baseline,
  }: {
    agent: AgentPayload | undefined;
    override: SessionContinueRuntimeOverride | null;
    models: readonly RuntimeModelOption[];
    providers: readonly RuntimeProviderOption[];
    route: number;
    baseline?: RuntimeSelectorValue;
  },
  locale: Locale = getLocale()
) {
  const agentRuntime = resolveAgentSessionRuntimeValue(agent);
  const inherited = baseline ?? agentRuntime;
  const value = override?.value ?? agentRuntime;
  const speed =
    override?.speed ?? (normalizeRuntimeSpeed(agent?.effective_runtime?.speed) || "normal");
  if (route !== SESSION_CONTINUE_DEFAULT_ROUTE)
    return { value, speed, error: null, request: undefined };

  const model = models.find(
    option => option.provider === value.provider && option.id === value.model
  );
  const normalized = normalizeRuntimeSelectorValue(value, model);
  const effort = continuedRuntimeEffort(value, inherited);
  const provider = providers.find(option => option.id === value.provider);
  const options = model?.acp_options;
  const { resets, unknown } = providerDefaultResets(value, inherited, options);
  const error =
    runtimeCompatibilityError(
      model,
      effort,
      speed,
      provider?.runtime_provider ?? value.provider,
      normalized.acp_options,
      locale
    ) ?? advancedOptionsError(value, inherited, options, unknown, locale);
  // Catalog refreshes cannot erase an explicit choice; ACP validates unknown support.
  const request = runtimeRequest(
    { value: { ...normalized, reasoning_effort: effort }, speed },
    inherited,
    resets
  );
  return { value, speed, error, request };
}

export function sessionContinueRequest(
  {
    agentName,
    replaceSource,
    idempotencyKey,
    message,
    route,
  }: {
    agentName: string;
    replaceSource: boolean;
    idempotencyKey: string;
    message: string;
    route: number;
  },
  runtime: ContinueSessionRequest["runtime"]
): ContinueSessionRequest {
  const text = message.trim();
  return {
    agent_name: agentName,
    ...(replaceSource ? { replace_source: true } : {}),
    idempotency_key: idempotencyKey,
    ...(text ? { message: text } : {}),
    ...(route !== SESSION_CONTINUE_DEFAULT_ROUTE ? { route } : {}),
    ...(runtime ? { runtime } : {}),
  };
}
