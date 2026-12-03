import type { ComputerId } from "@/lib/computer-scope";
import { useQuery } from "@tanstack/react-query";

import { allModelsListOptions, type ProviderModelPayload } from "@/systems/model-catalog";
import { providerListOptions } from "@/systems/providers";

import type { SessionRuntimeEffective } from "../types";

export interface SessionRuntimeLabel {
  /** Registry key for the provider mark. */
  provider: string;
  /** `Provider · Model` in the names the runtime selector shows. */
  label: string;
  /** The model's name and reasoning effort, `Opus 4.1 high`; empty when the runtime names none. */
  model?: string;
  /**
   * The saved runtime the next message switches to, while it differs from this one
   * (a provider switch waits for the next message). Absent when nothing is pending.
   */
  next?: Omit<SessionRuntimeLabel, "next">;
}

type Runtime = Pick<SessionRuntimeEffective, "provider" | "model" | "reasoning_effort">;
const MODEL_NAMES = new WeakMap<
  readonly ProviderModelPayload[],
  Map<string, Map<string, string>>
>();

function modelDisplayName(
  models: readonly ProviderModelPayload[],
  provider: string,
  model: string
) {
  if (!provider || !model) return "";
  let index = MODEL_NAMES.get(models);
  if (!index) {
    index = new Map();
    for (const entry of models) {
      let names = index.get(entry.provider_id);
      if (!names) {
        names = new Map();
        index.set(entry.provider_id, names);
      }
      // Several sources can publish the same model. The first entry owns the label.
      if (!names.has(entry.model_id)) names.set(entry.model_id, entry.display_name?.trim() ?? "");
    }
    MODEL_NAMES.set(models, index);
  }
  return index.get(provider)?.get(model) ?? "";
}

function runtimeLabel(
  runtime: Runtime | null | undefined,
  providerName?: string,
  modelName?: string
): Omit<SessionRuntimeLabel, "next"> | null {
  const provider = runtime?.provider.trim();
  if (!provider) return null;
  const model = modelName || runtime?.model?.trim();
  const effort = runtime?.reasoning_effort?.trim();
  const label = providerName || provider;
  const modelLabel = model && effort ? `${model} ${effort}` : (model ?? "");
  return { provider, label: modelLabel ? `${label} · ${modelLabel}` : label, model: modelLabel };
}

/** Read the current and pending labels from the catalogs on the session's computer. */
export function useSessionRuntimeLabel(
  current: Runtime | null | undefined,
  computerId?: ComputerId,
  next?: Runtime
): SessionRuntimeLabel | null {
  const provider = current?.provider.trim() ?? "";
  const nextProvider = next?.provider.trim() ?? "";
  const model = current?.model?.trim() ?? "";
  const nextModel = next?.model?.trim() ?? "";
  const hasProvider = Boolean(provider || nextProvider);
  const hasModel = Boolean((provider && model) || (nextProvider && nextModel));
  const providers = useQuery({
    ...providerListOptions({ computerId, enabled: hasProvider }),
    subscribed: hasProvider,
    select: data => {
      const name = (id: string) =>
        id ? data.providers.find(entry => entry.name === id)?.display_name?.trim() : undefined;
      return [name(provider), name(nextProvider)] as const;
    },
  }).data;
  const models = useQuery({
    ...allModelsListOptions({ view: "all", computerId, includeStale: true, enabled: hasModel }),
    subscribed: hasModel,
    select: data =>
      [
        modelDisplayName(data.models, provider, model),
        modelDisplayName(data.models, nextProvider, nextModel),
      ] as const,
  }).data;
  const label = runtimeLabel(current, providers?.[0], models?.[0]);
  const pending = runtimeLabel(next, providers?.[1], models?.[1]);
  return label && pending ? { ...label, next: pending } : label;
}
