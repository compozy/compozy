import type { LimitRoute } from "@compozy/client-core/transcript";
import { use } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useWindowQuery } from "@/hooks/use-window-query";
import { allModelsListOptions } from "@/systems/model-catalog";
import { providerListOptions } from "@/systems/providers";

import { sessionWorkspacePath } from "../adapters/session-workspace-path";
import { SessionPromptRuntimeSessionContext } from "../contexts/session-prompt-runtime-context-value";
import type { LimitChangeNames } from "../lib/limit-fallback";
import { userRuntimeProfile } from "../lib/user-runtime-profile";

/**
 * The names of the two models of a limit change, from the lists that the model selector reads.
 * `null` while a list loads, so a live region speaks the sentence one time and with its final words.
 */
export function useLimitRouteNames(from: LimitRoute, to: LimitRoute): LimitChangeNames | null {
  const computerId = useCurrentComputerId();
  const session = use(SessionPromptRuntimeSessionContext);
  const profile = userRuntimeProfile(
    sessionWorkspacePath(session?.workspace_id ?? ""),
    session?.profile_name
  );
  const providers = useWindowQuery(providerListOptions({ computerId, profile }));
  const models = useWindowQuery(
    allModelsListOptions({
      view: "all",
      includeStale: true,
      computerId,
      ...(profile ? { profile } : {}),
    })
  );
  if (providers.isLoading || models.isLoading) return null;

  const modelName = ({ provider, model }: LimitRoute) =>
    models.data?.models
      .find(entry => entry.provider_id === provider && entry.model_id === model)
      ?.display_name?.trim() || model;
  const providerName = (id: string) =>
    providers.data?.providers.find(entry => entry.name === id)?.display_name?.trim();

  // A limit belongs to an account, so a change of provider names the provider that stopped.
  const limited = from.provider === to.provider ? undefined : providerName(from.provider);
  return {
    from: limited || modelName(from) || providerName(from.provider) || from.provider,
    to: modelName(to) || providerName(to.provider) || to.provider,
  };
}
