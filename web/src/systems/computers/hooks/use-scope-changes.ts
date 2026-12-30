import {
  useMutation,
  useMutationState,
  useQueryClient,
  type QueryKey,
} from "@tanstack/react-query";

import { isRemoteScope, type RemoteScope } from "../lib/remote-computers-types";

/** One permission switch of a computer or a device. */
export interface ScopeChange {
  id: string;
  name: string;
  scope: RemoteScope;
  next: boolean;
  /** The permissions that the row showed. */
  scopes: readonly RemoteScope[];
}

interface ScopeRow {
  id: string;
  scopes: readonly string[];
}

interface ScopeChangesOptions<TData, TChange extends ScopeChange> {
  /** The list that has the permissions of every row. */
  queryKey: QueryKey;
  rowsOf: (data: TData) => readonly ScopeRow[];
  withScopes: (data: TData, id: string, scopes: RemoteScope[]) => TData;
  /** Saves the whole set, because the daemon takes no single permission. */
  send: (change: TChange, scopes: RemoteScope[]) => Promise<unknown>;
  onSaved: (change: TChange) => void;
  onError: (error: Error) => void;
}

function withScope(
  scopes: readonly RemoteScope[],
  { scope, next }: Pick<ScopeChange, "scope" | "next">
): RemoteScope[] {
  const others = scopes.filter(item => item !== scope);
  return next ? [...others, scope] : others;
}

/**
 * Changes permissions one at a time. Each request replaces the whole set, so it starts from the set
 * that the last one saved. A request from an older read would undo the switch before it.
 */
export function useScopeChanges<TData, TChange extends ScopeChange = ScopeChange>({
  queryKey,
  rowsOf,
  withScopes,
  send,
  onSaved,
  onError,
}: ScopeChangesOptions<TData, TChange>) {
  const queryClient = useQueryClient();
  const mutationKey = [...queryKey, "scopes"];
  const { mutate } = useMutation({
    mutationKey,
    // The changes of one scope run in the order of the clicks.
    scope: { id: JSON.stringify(mutationKey) },
    mutationFn: async (change: TChange) => {
      const data = queryClient.getQueryData<TData>(queryKey);
      const saved = data && rowsOf(data).find(row => row.id === change.id)?.scopes;
      const scopes = withScope(saved?.filter(isRemoteScope) ?? change.scopes, change);
      await send(change, scopes);
      // A read that started before the save still has the old set.
      await queryClient.cancelQueries({ queryKey, exact: true });
      queryClient.setQueryData<TData>(
        queryKey,
        current => current && withScopes(current, change.id, scopes)
      );
    },
    onSuccess: (_data, change) => onSaved(change),
    onError,
  });
  const pending = useMutationState({
    filters: { mutationKey, exact: true, status: "pending" },
    select: mutation => mutation.state.variables as ScopeChange,
  });

  return {
    /** The permissions of a row with the switches that the daemon did not confirm yet. */
    shownScopes: (id: string, scopes: readonly RemoteScope[]): readonly RemoteScope[] =>
      pending.filter(change => change.id === id).reduce(withScope, scopes),
    changeScope: mutate,
  };
}
