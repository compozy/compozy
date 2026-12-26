import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { OperationRequestBody } from "@/lib/api-contract";
import { browserQueries } from "../lib/query-options";
import { browserApi } from "../adapters/browser-api";
import { browserKeys } from "../lib/query-keys";
import type { BrowserScope } from "../types";
export function useBrowserVaultPolicies(scope: BrowserScope, enabled = true) {
  const client = useQueryClient();
  const query = useQuery({
    ...browserQueries.policies(scope),
    enabled: enabled && Boolean(scope.workspaceId),
  });
  const onSuccess = () => client.invalidateQueries({ queryKey: browserKeys.policies(scope) });
  const put = useMutation({
    mutationFn: (input: OperationRequestBody<"browserVaultPutForProfile">) =>
      browserApi.putVaultPolicy(scope, input),
    onSuccess,
  });
  const remove = useMutation({
    mutationFn: (ref: string) => browserApi.deleteVaultPolicy(scope, ref),
    onSuccess,
  });
  return { ...query, policies: query.data?.policies ?? [], put, remove };
}
