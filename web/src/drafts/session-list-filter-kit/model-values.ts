/**
 * The Model facet's values: `provider/model` for one model, `provider/*` for any model of a
 * provider. One facet answers both "which model" and "which provider".
 */
import type { SessionPayload } from "@/systems/session/types";

import { MODELS, PROVIDERS, providerOf } from "./fixtures";

export function modelValue(provider: string, model: string): string {
  return `${provider}/${model}`;
}

export function anyModelValue(provider: string): string {
  return `${provider}/*`;
}

/** The chip labels: one option per provider-wide value and one per model. */
export const MODEL_FILTER_OPTIONS: readonly { value: string; label: string; provider: string }[] = [
  ...PROVIDERS.map(provider => ({
    value: anyModelValue(provider.id),
    label: `Any ${provider.label} model`,
    provider: provider.id,
  })),
  ...MODELS.map(model => ({
    value: modelValue(model.provider, model.id),
    label: model.label,
    provider: model.provider,
  })),
];

export function matchesModel(session: SessionPayload, values: readonly string[]): boolean {
  const provider = providerOf(session);
  const model = session.runtime.effective?.model ?? "";
  return values.includes(anyModelValue(provider)) || values.includes(modelValue(provider, model));
}
