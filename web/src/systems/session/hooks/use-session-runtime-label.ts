import type { ComputerId } from "@/lib/computer-scope";
import { useQuery } from "@tanstack/react-query";

import { allModelsListOptions } from "@/systems/model-catalog";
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

/**
 * Names a session's effective runtime the way the runtime selector does: the
 * provider and model display names from the same shared catalog reads, and the
 * wire id only where the catalog has no name. Every row shares those two cached
 * reads, so a page of rows adds no request per row. `null` before the first bind.
 */
export function useSessionRuntimeLabel(
  effective:
    | Pick<SessionRuntimeEffective, "provider" | "model" | "reasoning_effort">
    | null
    | undefined,
  computerId?: ComputerId
): Omit<SessionRuntimeLabel, "next"> | null {
  const provider = effective?.provider.trim() ?? "";
  const model = effective?.model?.trim() ?? "";
  const effort = effective?.reasoning_effort?.trim() ?? "";
  const providerName = useQuery({
    ...providerListOptions({ computerId }),
    enabled: provider !== "",
    select: data =>
      data.providers.find(entry => entry.name === provider)?.display_name?.trim() ?? "",
  }).data;
  const modelName = useQuery({
    ...allModelsListOptions({
      view: "all",
      computerId,
      includeStale: true,
      enabled: provider !== "" && model !== "",
    }),
    select: data =>
      data.models
        .find(entry => entry.provider_id === provider && entry.model_id === model)
        ?.display_name?.trim() ?? "",
  }).data;
  if (provider === "") return null;
  const providerLabel = providerName || provider;
  const modelLabel = modelName || model;
  return {
    provider,
    label: modelLabel
      ? `${providerLabel} · ${[modelLabel, effort].filter(Boolean).join(" ")}`
      : providerLabel,
    model: modelLabel ? [modelLabel, effort].filter(Boolean).join(" ") : "",
  };
}
