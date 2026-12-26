import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/computers";
import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useState } from "react";

import {
  fetchComputerSetupStatus,
  openComputersStream,
  startComputerUpdate,
} from "../adapters/computers-api";
import { computerRegistryKeys } from "../lib/query-keys";
import type { ComputerFixture } from "../lib/remote-computers-types";
import type { ComputerSetupStatusPayload } from "../types";

export function useComputerUpdate() {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const [updateSetupId, setUpdateSetupId] = useState<string | null>(null);
  const [updateStatus, setUpdateStatus] = useState<ComputerSetupStatusPayload | null>(null);

  useEffect(() => {
    if (!updateSetupId) return;
    return openComputersStream({
      onComputerSetup: change => {
        if (change.setup_id !== updateSetupId) return;
        setUpdateStatus(prev => ({
          setup_id: updateSetupId,
          computer_id: change.computer_id ?? prev?.computer_id ?? null,
          state: change.state ?? prev?.state ?? "running",
          step: change.step ?? prev?.step ?? "verify",
          prompt: change.prompt ?? null,
          error: change.error ?? null,
        }));
        if (change.state === "done" || change.state === "failed" || change.state === "canceled") {
          setUpdateSetupId(null);
        }
        if (change.state === "done") {
          void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
        }
      },
    });
  }, [updateSetupId, queryClient]);

  const handleStartUpdate = useCallback(
    async (computer: ComputerFixture) => {
      try {
        const started = await startComputerUpdate(computer.id);
        setUpdateSetupId(started.setup_id);
        setUpdateStatus({
          setup_id: started.setup_id,
          computer_id: computer.id,
          state: "running",
          step: "verify",
          prompt: null,
          error: null,
        });
        const polled = await fetchComputerSetupStatus(started.setup_id).catch(() => null);
        if (polled) {
          setUpdateStatus(current =>
            current?.setup_id === started.setup_id && current.state === "running" ? polled : current
          );
          if (["done", "failed", "canceled"].includes(polled.state)) {
            setUpdateSetupId(id => (id === started.setup_id ? null : id));
            if (polled.state === "done")
              void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
          }
        }
      } catch (err) {
        setUpdateStatus({
          setup_id: "error",
          computer_id: computer.id,
          state: "failed",
          step: "verify",
          prompt: null,
          error: {
            error:
              err instanceof Error
                ? err.message
                : m.computers_failed_to_start_update({}, { locale }),
          },
        });
      }
    },
    [locale, queryClient]
  );

  const clearUpdate = useCallback(() => {
    setUpdateSetupId(null);
    setUpdateStatus(null);
  }, []);
  return { handleStartUpdate, clearUpdate, updateStatus };
}
