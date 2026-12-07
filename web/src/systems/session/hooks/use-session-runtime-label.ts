import { use } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import type { ProviderModelPayload } from "@/systems/model-catalog";
import type { ProviderSummary } from "@/systems/providers";

import { SessionRuntimeCatalogContext } from "./use-session-catalog-metadata";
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

const PROVIDER_NAMES = new WeakMap<readonly ProviderSummary[], Map<string, string>>();
const MODEL_NAMES = new WeakMap<
  readonly ProviderModelPayload[],
  Map<string, Map<string, string>>
>();

function providerDisplayName(
  providers: readonly ProviderSummary[] | undefined,
  provider: string
): string | undefined {
  if (!providers || !provider) return undefined;
  let index = PROVIDER_NAMES.get(providers);
  if (!index) {
    index = new Map();
    for (const entry of providers) {
      if (!index.has(entry.name)) {
        const displayName = entry.display_name?.trim();
        if (displayName) index.set(entry.name, displayName);
      }
    }
    PROVIDER_NAMES.set(providers, index);
  }
  return index.get(provider);
}

function modelDisplayName(
  models: readonly ProviderModelPayload[] | undefined,
  provider: string,
  model: string
) {
  if (!models || !provider || !model) return "";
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
  const useRuntimeCatalog = use(SessionRuntimeCatalogContext);
  const { providers, models } = useRuntimeCatalog(computerId, { hasProvider, hasModel });
  const label = runtimeLabel(
    current,
    providerDisplayName(providers, provider),
    modelDisplayName(models, provider, model)
  );
  const pending = runtimeLabel(
    next,
    providerDisplayName(providers, nextProvider),
    modelDisplayName(models, nextProvider, nextModel)
  );
  return label && pending ? { ...label, next: pending } : label;
}
