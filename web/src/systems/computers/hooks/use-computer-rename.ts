import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/computers";
import { useEffect, useRef, useState } from "react";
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
  const locale = useLocale();

  const queryClient = useQueryClient();
  const [target, setTargetState] = useState<ComputerFixture | null>(null);
  const [error, setError] = useState<string | null>(null);
  // Bumped on account scope eviction so a late result from the old account is dropped.
  const scope = useRef(0);

  useEffect(
    () =>
      onAccountScopeEvicted(() => {
        scope.current += 1;
        setTargetState(null);
        setError(null);
      }),
    []
  );

  const mutation = useMutation({
    mutationFn: ({ id, name }: { id: string; name: string; scope: number }) =>
      patchComputer(id, { name }),
    onSuccess: (_data, vars) => {
      if (vars.scope !== scope.current) return;
      setTargetState(null);
      setError(null);
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
      toast.success(m.computers_renamed_computer_to_name({ name: vars.name }, { locale }));
    },
    onError: (err, vars) => {
      if (vars.scope !== scope.current) return;
      setError(
        err instanceof Error ? err.message : m.computers_couldnt_rename_the_computer({}, { locale })
      );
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
      mutation.mutate({ id: computer.id, name, scope: scope.current });
    },
  };
}
