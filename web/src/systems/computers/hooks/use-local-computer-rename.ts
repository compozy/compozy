import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/computers";
import { useEffect, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import { onAccountScopeEvicted } from "@/lib/computer-scope";

import { accountKeys } from "@/systems/account";

import { patchRemoteStatus } from "../adapters/remote-host-api";
import { computerRegistryKeys } from "../lib/query-keys";

export interface LocalComputerRenameState {
  open: boolean;
  error: string | null;
  isPending: boolean;
  setOpen: (open: boolean) => void;
  clearError: () => void;
  rename: (name: string) => void;
}

/**
 * Renames this computer on CompozyOS Cloud through PATCH /api/remote. The new
 * name is what your other devices, including the hosted browser on a phone,
 * show for this computer.
 */
export function useLocalComputerRename(): LocalComputerRenameState {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const [open, setOpenState] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // Bumped on account scope eviction so a late result from the old account is dropped.
  const scope = useRef(0);

  useEffect(
    () =>
      onAccountScopeEvicted(() => {
        scope.current += 1;
        setOpenState(false);
        setError(null);
      }),
    []
  );

  const mutation = useMutation({
    mutationFn: ({ name }: { name: string; scope: number }) => patchRemoteStatus({ name }),
    onSuccess: (status, vars) => {
      if (vars.scope !== scope.current) return;
      setOpenState(false);
      setError(null);
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteStatus() });
      void queryClient.invalidateQueries({ queryKey: accountKeys.status() });
      toast.success(m.computers_renamed_this_computer_to_name({ name: status.name }, { locale }));
    },
    onError: (err, vars) => {
      if (vars.scope !== scope.current) return;
      setError(
        err instanceof Error
          ? err.message
          : m.computers_couldnt_rename_this_computer({}, { locale })
      );
    },
  });

  return {
    open,
    error,
    isPending: mutation.isPending,
    setOpen: next => {
      setOpenState(next);
      if (!next) setError(null);
    },
    clearError: () => setError(null),
    rename: name => {
      setError(null);
      mutation.mutate({ name, scope: scope.current });
    },
  };
}
