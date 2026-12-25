import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useNavigate } from "@tanstack/react-router";
import { toast } from "@compozy/ui";

import { useLoopBindings } from "@/hooks/routes/use-loop-bindings";
import { useCurrentWindowLiveDataEnabled } from "../../hooks/use-window-live-data-enabled";
import {
  LoopsApiError,
  readLoopGraph,
  type LoopAutomateStart,
  useCreateLoop,
  useDeleteLoop,
  useLoop,
  useLoopConfig,
  useLoopRuns,
  useLoops,
} from "@/systems/loops";
import { useLoopWindowScope } from "./hooks/use-loop-window-scope";

const RECENT_RUNS_LIMIT = 5;

/** View-model for the Loop detail route: definition, 30d aggregate, recent runs, bindings, nav. */
export function useLoopDetail(name: string) {
  const locale = useLocale();
  const { scope, workspaceId, search } = useLoopWindowScope();
  const navigate = useNavigate();
  const liveDataEnabled = useCurrentWindowLiveDataEnabled();
  const active = workspaceId !== "" && liveDataEnabled;

  const loopQuery = useLoop(workspaceId, name, active);
  const configQuery = useLoopConfig(workspaceId, name, active);
  const catalogQuery = useLoops(workspaceId, { limit: 50, q: name, sort: "name" }, active);
  const runsQuery = useLoopRuns(workspaceId, { loop: name, limit: RECENT_RUNS_LIMIT }, active);
  const createLoop = useCreateLoop();
  const deleteLoop = useDeleteLoop();
  const bindings = useLoopBindings(active ? workspaceId : "", active ? name : "");

  const catalogEntry = catalogQuery.loops.find(entry => entry.name === name) ?? null;

  const handlers = {
    onRun: () => void navigate({ to: "/loops/$name/run", params: { name }, search }),
    onConfigure: () => void navigate({ to: "/loops/$name/configure", params: { name }, search }),
    onOpenEditor: async () => {
      if (workspaceId === "" || createLoop.isPending) return;
      if (loopQuery.data?.source !== "workspace") {
        try {
          await createLoop.mutateAsync({ workspaceId, data: { fork_from_name: name } });
        } catch (error) {
          if (!(error instanceof LoopsApiError && error.status === 409)) {
            toast.error(
              error instanceof Error
                ? error.message
                : m.shell_apps_failed_to_fork_loop({}, { locale })
            );
            return;
          }
        }
      }
      void navigate({ to: "/loops/$name/editor", params: { name }, search });
    },
    onDelete: async () => {
      if (workspaceId === "" || loopQuery.data?.source !== "workspace" || deleteLoop.isPending) {
        return;
      }
      try {
        await deleteLoop.mutateAsync({ workspaceId, name });
        toast.success(m.shell_apps_deleted_loop({ name }, { locale }));
        void navigate({ to: "/loops", replace: true });
      } catch {
        // The mutation retains the primary error for the confirmation dialog.
      }
    },
    onDeleteReset: deleteLoop.reset,
    onAutomate: (start: LoopAutomateStart) =>
      void navigate({ to: "/automations", search: { create: "loop", start, loop: name } }),
  };

  return {
    scope,
    workspaceId,
    loopQuery,
    configQuery,
    catalogEntry,
    runsQuery,
    bindings,
    deleteLoop,
    readGraph: readLoopGraph,
    handlers,
  };
}
