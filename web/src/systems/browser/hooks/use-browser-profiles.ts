import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { OperationRequestBody } from "@/lib/api-contract";
import { browserQueries } from "../lib/query-options";
import { browserApi } from "../adapters/browser-api";
import { browserKeys } from "../lib/query-keys";
import type { BrowserScope, BrowserImportRequest } from "../types";
export function useBrowserProfiles(scope: BrowserScope, enabled = true) {
  const client = useQueryClient();
  const query = useQuery({
    ...browserQueries.profiles(scope),
    enabled: enabled && Boolean(scope.workspaceId),
  });
  const onSuccess = () => client.invalidateQueries({ queryKey: browserKeys.profiles(scope) });
  const create = useMutation({
    mutationFn: (input: OperationRequestBody<"browserProfileCreate">) =>
      browserApi.createProfile(scope, input),
    onSuccess,
  });
  const clear = useMutation({
    mutationFn: (id: string) => browserApi.clearProfile(scope, id),
    onSuccess,
  });
  const remove = useMutation({
    mutationFn: (id: string) => browserApi.deleteProfile(scope, id),
    onSuccess,
  });
  const importCookies = useMutation({
    mutationFn: ({ id, input }: { id: string; input: BrowserImportRequest }) =>
      browserApi.importCookies(scope, id, input),
    onSuccess,
    gcTime: 0,
  });
  return { ...query, profiles: query.data?.profiles ?? [], create, clear, remove, importCookies };
}
export function useBrowserImportSources(scope: BrowserScope, enabled = true) {
  return useQuery({
    ...browserQueries.importSources(scope),
    enabled: enabled && Boolean(scope.workspaceId),
  });
}
