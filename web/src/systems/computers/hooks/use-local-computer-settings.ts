import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/computers";
import { useCallback, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import { patchComputer, patchLocalComputer } from "../adapters/computers-api";
import { computerRegistryKeys } from "../lib/query-keys";
import { activeLocalSessionsCountOptions } from "../lib/query-options";
import type { LoadBalancingWeight } from "../lib/remote-computers-types";
import type { ComputerListResponse, PatchLocalComputerRequest } from "../types";

/**
 * Owns `PATCH /api/computers/local` (`run_agents`, `load_balancing`, `load_balancing_weight`,
 * `distribute_subagents`), per-computer `PATCH /api/computers/{id}` weight updates, and the active local session count
 * driving the "Stop running agents on this computer?" confirmation dialog (US-014, US-015).
 */
export function useLocalComputerSettings(options: { signedIn: boolean; localRunAgents: boolean }) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const [disableAgentsOpen, setDisableAgentsOpen] = useState(false);

  const activeSessionsQuery = useQuery(
    activeLocalSessionsCountOptions(options.signedIn && options.localRunAgents)
  );

  const activeLocalSessions = activeSessionsQuery.data ?? 0;

  const patchLocalMutation = useMutation({
    mutationFn: (body: PatchLocalComputerRequest) => patchLocalComputer(body),
    onSuccess: (updated, vars) => {
      queryClient.setQueryData<ComputerListResponse>(computerRegistryKeys.list(), prev =>
        prev ? { ...prev, local: updated } : prev
      );
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
      if (vars.run_agents !== undefined) {
        toast.message(
          vars.run_agents
            ? m.computers_this_computer_can_now_run_agents({}, { locale })
            : m.computers_stopped_starting_new_agents_on_this_computer({}, { locale })
        );
      } else if (vars.load_balancing !== undefined) {
        toast.message(
          vars.load_balancing
            ? m.computers_load_balancing_turned_on({}, { locale })
            : m.computers_load_balancing_turned_off({}, { locale })
        );
      }
    },
    onError: err => {
      toast.error(
        err instanceof Error
          ? err.message
          : m.computers_failed_to_update_local_computer_settings_9({}, { locale })
      );
    },
  });

  const computerWeightMutation = useMutation({
    mutationFn: ({ id, weight }: { id: string; weight: LoadBalancingWeight }) =>
      patchComputer(id, { load_balancing_weight: weight }),
    onSuccess: updated => {
      queryClient.setQueryData<ComputerListResponse>(computerRegistryKeys.list(), prev =>
        prev
          ? {
              ...prev,
              computers: prev.computers.map(item => (item.id === updated.id ? updated : item)),
            }
          : prev
      );
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
    },
    onError: err => {
      toast.error(
        err instanceof Error
          ? err.message
          : m.computers_failed_to_update_load_balancing_preference({}, { locale })
      );
    },
  });

  const handleRequestToggleRunAgents = useCallback(
    (next: boolean) => {
      if (!next && activeLocalSessions > 0) {
        setDisableAgentsOpen(true);
        return;
      }
      patchLocalMutation.mutate({ run_agents: next });
    },
    [activeLocalSessions, patchLocalMutation]
  );

  const handleConfirmDisableAgents = useCallback(() => {
    patchLocalMutation.mutate(
      { run_agents: false },
      {
        onSettled: () => setDisableAgentsOpen(false),
      }
    );
  }, [patchLocalMutation]);

  const handleToggleLoadBalancing = useCallback(
    (next: boolean) => {
      patchLocalMutation.mutate({ load_balancing: next });
    },
    [patchLocalMutation]
  );

  const handleToggleDistributeSubagents = useCallback(
    (next: boolean) => {
      patchLocalMutation.mutate({ distribute_subagents: next });
    },
    [patchLocalMutation]
  );

  const handleChangeLocalWeight = useCallback(
    (weight: LoadBalancingWeight) => {
      patchLocalMutation.mutate({ load_balancing_weight: weight });
    },
    [patchLocalMutation]
  );

  const handleChangeComputerWeight = useCallback(
    (computerId: string, weight: LoadBalancingWeight) => {
      computerWeightMutation.mutate({ id: computerId, weight });
    },
    [computerWeightMutation]
  );

  return {
    activeLocalSessions,
    disableAgentsOpen,
    setDisableAgentsOpen,
    isUpdatingLocalSettings: patchLocalMutation.isPending,
    isUpdatingLoadBalancing: patchLocalMutation.isPending || computerWeightMutation.isPending,
    handleRequestToggleRunAgents,
    handleConfirmDisableAgents,
    handleToggleLoadBalancing,
    handleToggleDistributeSubagents,
    handleChangeLocalWeight,
    handleChangeComputerWeight,
  };
}
