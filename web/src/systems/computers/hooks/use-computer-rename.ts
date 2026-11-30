import { useEffect, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import { onAccountScopeEvicted } from "@/lib/computer-scope";

import { patchComputer } from "../adapters/computers-api";
import { computerRegistryKeys } from "../lib/query-keys";
import type { ComputerFixture } from "../mocks/remote-computers-types";

export interface ComputerRenameState {
  target: ComputerFixture | null;
  error: string | null;
  isPending: boolean;
  setTarget: (computer: ComputerFixture | null) => void;
  clearError: () => void;
  confirm: (computer: ComputerFixture, name: string) => void;
}

/**
 * Renames an added computer through PATCH /api/computers/{id}, which renames it on
 * CompozyOS Cloud first. A refusal stays in the dialog as an inline error.
 */
export function useComputerRename(): ComputerRenameState {
  const queryClient = useQueryClient();
  const [target, setTargetState] = useState<ComputerFixture | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(
    () =>
      onAccountScopeEvicted(() => {
        setTargetState(null);
        setError(null);
      }),
    []
  );

  const mutation = useMutation({
    mutationFn: ({ id, name }: { id: string; name: string }) => patchComputer(id, { name }),
    onSuccess: (_data, vars) => {
      setTargetState(null);
      setError(null);
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
      toast.success(`Renamed computer to ${vars.name}.`);
    },
    onError: err => {
      setError(err instanceof Error ? err.message : "Couldn't rename the computer.");
    },
  });

  return {
    target,
    error,
    isPending: mutation.isPending,
    setTarget: computer => {
      setTargetState(computer);
      setError(null);
    },
    clearError: () => setError(null),
    confirm: (computer, name) => {
      setError(null);
      mutation.mutate({ id: computer.id, name });
    },
  };
}
