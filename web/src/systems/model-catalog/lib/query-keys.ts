import { computerQueryKey, type ComputerId } from "@/lib/computer-scope";

function modelCatalogKeysFor(computerId?: ComputerId, profile?: string, workspaceId?: string) {
  const scopeKey = [
    ...(profile ? ["profile", profile] : []),
    ...(workspaceId ? ["workspace", workspaceId] : []),
  ];
  const all = computerQueryKey(computerId, "model-catalog", ...scopeKey);
  const providers = () => [...all, "providers"] as const;
  const providerRoot = (providerId: string) => [...providers(), providerId.trim()] as const;
  return {
    all,
    refreshAll: [...all, "refresh", "all"] as const,
    /** One browser-lifetime readiness refresh, separate from catalog invalidation. */
    initialReadiness: computerQueryKey(
      computerId,
      "model-catalog-readiness",
      "initial",
      ...scopeKey
    ),
    /** Aggregate cross-provider list (`GET /api/model-catalog/models`). */
    allModels: (
      view?: "curated" | "all",
      providerId?: string,
      sourceId?: string,
      includeStale?: boolean
    ) =>
      [
        ...all,
        "models",
        view ?? "curated",
        providerId ?? "",
        sourceId ?? "",
        Boolean(includeStale),
      ] as const,
    sourceStatus: [...all, "sources", "status"] as const,
    providers,
    providerRoot,
    providerModels: (
      providerId: string,
      sourceId?: string,
      includeStale?: boolean,
      view?: "curated" | "all"
    ) =>
      [
        ...providerRoot(providerId),
        "models",
        sourceId ?? "",
        Boolean(includeStale),
        view ?? "curated",
      ] as const,
    providerStatus: (providerId: string) => [...providerRoot(providerId), "status"] as const,
  };
}

export const modelCatalogKeys = { ...modelCatalogKeysFor(), forComputer: modelCatalogKeysFor };
