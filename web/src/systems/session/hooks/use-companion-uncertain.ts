import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useMutationState, useQuery, useQueryClient } from "@tanstack/react-query";
import { useSessionThreadReadOnly } from "@/components/assistant-ui/hooks/use-session-thread-read-only";
import type { HeldActionScope } from "../adapters/held-actions-api";
import { SessionApiError } from "../adapters/session-api-errors";
import {
  resolveUncertainOperation,
  type ExternalOperation,
  type OperationScope,
} from "../adapters/uncertain-operations-api";
import type { CompanionScope } from "../components/always-on/companion/always-on-companion-types";
import {
  removeResolvedOperation,
  uncertainOperationsOptions,
  unresolvedOperations,
} from "../lib/uncertain-operations";
import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";

export interface CompanionUncertain {
  items: ExternalOperation[];
  pendingCount: number;
  loading: boolean;
  error?: string;
  onRetry: () => void;
  busyId?: string;
  failureId?: string;
  onResolve?: (item: ExternalOperation, sent: boolean) => void;
}

export function useCompanionUncertain({
  instance,
  computerId,
  readOnly,
  archived,
}: CompanionScope) {
  return useUncertainOperations(
    {
      computerId,
      profile: instance?.profile_name ?? "",
      instanceId: instance?.id ?? "",
    },
    !readOnly && !archived
  );
}

export function useDockUncertain(scope: HeldActionScope, instanceId?: string) {
  const runtime = useSessionRuntimeRenderContext();
  const readOnly = useSessionThreadReadOnly();
  return useUncertainOperations(
    {
      computerId: scope.computerId,
      profile: scope.profile,
      instanceId: instanceId || runtime?.sessionInstanceId || "",
    },
    !readOnly && !runtime?.sessionArchived
  );
}

interface Resolution {
  item: ExternalOperation;
  sent: boolean;
}

function useOperationResolution(scope: OperationScope) {
  const client = useQueryClient();
  const { queryKey } = uncertainOperationsOptions(scope);
  const mutationKey = [...queryKey, "resolve"] as const;
  const busy = useMutationState({
    filters: { mutationKey, exact: true, status: "pending" },
    select: mutation => (mutation.state.variables as Resolution).item.id,
  });
  const mutation = useMutation({
    mutationKey,
    mutationFn: ({ item, sent }: Resolution) => resolveUncertainOperation(scope, item.id, sent),
    retry: false,
    onSettled: async (resolved, error, { item }) => {
      if (
        resolved ||
        (error instanceof SessionApiError && error.code === "operation_not_uncertain")
      ) {
        await removeResolvedOperation(client, scope, item);
      }
      void client.invalidateQueries({ queryKey, exact: true });
    },
  });
  return {
    busyId: busy[0],
    failureId: mutation.isError ? mutation.variables.item.id : undefined,
    resolve: (item: ExternalOperation, sent: boolean) => {
      if (item.instance_id !== scope.instanceId || client.isMutating({ mutationKey, exact: true }))
        return;
      mutation.mutate({ item, sent });
    },
  };
}

function useUncertainOperations(scope: OperationScope, writable: boolean): CompanionUncertain {
  const locale = useLocale();
  const query = useQuery(uncertainOperationsOptions(scope));
  const actions = useOperationResolution(scope);
  const items = unresolvedOperations(query.data?.operations ?? [], scope.instanceId);
  return {
    items,
    pendingCount: items.length,
    loading: query.isLoading,
    error: query.isError ? m.session_background_uncertain_unavailable({}, { locale }) : undefined,
    onRetry: () => void query.refetch(),
    busyId: actions.busyId,
    failureId: actions.failureId,
    onResolve: writable ? actions.resolve : undefined,
  };
}
