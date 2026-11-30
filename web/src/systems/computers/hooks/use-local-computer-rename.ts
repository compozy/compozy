import { useEffect, useState } from "react";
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
  const queryClient = useQueryClient();
  const [open, setOpenState] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(
    () =>
      onAccountScopeEvicted(() => {
        setOpenState(false);
        setError(null);
      }),
    []
  );

  const mutation = useMutation({
    mutationFn: (name: string) => patchRemoteStatus({ name }),
    onSuccess: status => {
      setOpenState(false);
      setError(null);
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteStatus() });
      void queryClient.invalidateQueries({ queryKey: accountKeys.status() });
      toast.success(`Renamed this computer to ${status.name}.`);
    },
    onError: err => {
      setError(err instanceof Error ? err.message : "Couldn't rename this computer.");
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
      mutation.mutate(name);
    },
  };
}
