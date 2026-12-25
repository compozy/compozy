import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { useSelector, useStore } from "@xstate/store-react";
import { toast } from "@compozy/ui";

import {
  useDeleteAutomationJob,
  useDeleteAutomationTrigger,
  useTriggerAutomationJob,
  useUpdateAutomationJob,
  useUpdateAutomationTrigger,
  type AutomationJob,
  type AutomationTrigger,
  type AutomationView,
} from "@/systems/automation";

import { automationPendingLogic } from "./automation-pending-store";

function viewKey(view: Pick<AutomationView, "kind" | "id">): string {
  return `${view.kind}:${view.id}`;
}

function errorMessage(error: unknown, fallback: string): string {
  return error instanceof Error && error.message ? error.message : fallback;
}

interface AutomationRowActionsInput {
  /** Runtime unavailable: switch and Run now requests are refused. */
  unavailable: boolean;
  findEntity: (view: AutomationView) => AutomationJob | AutomationTrigger | undefined;
  openEdit: (entity: AutomationJob | AutomationTrigger) => void;
}

/** Row actions that wait for the daemon (On/Off, Run now) plus Edit, Inspect and Delete. */
export function useAutomationRowActions({
  unavailable,
  findEntity,
  openEdit,
}: AutomationRowActionsInput) {
  const locale = useLocale();
  const pendingStore = useStore(automationPendingLogic);
  const pendingIds = useSelector(pendingStore, snapshot => snapshot.context.pendingIds);
  const [deleteTarget, setDeleteTarget] = useState<AutomationView | null>(null);
  // The sheet keeps its automation while it closes; the entity is read live from the lists.
  const [inspected, setInspected] = useState<{ open: boolean; view: AutomationView | null }>({
    open: false,
    view: null,
  });
  const updateJob = useUpdateAutomationJob();
  const updateTrigger = useUpdateAutomationTrigger();
  const runJob = useTriggerAutomationJob();
  const deleteJob = useDeleteAutomationJob();
  const deleteTrigger = useDeleteAutomationTrigger();

  const requestAction = (id: string, run: () => Promise<void>) =>
    pendingStore.trigger.actionRequested({ id, permitted: !unavailable, run });

  const toggleEnabled = (view: AutomationView, enabled: boolean) => {
    if (view.retiredNote) return;

    requestAction(`toggle:${viewKey(view)}`, async () => {
      try {
        const mutation = view.kind === "job" ? updateJob : updateTrigger;
        await mutation.mutateAsync({ data: { enabled }, id: view.id, profile: view.profileName });
        toast.success(
          enabled
            ? m.shell_apps_turned_on({ name: view.name }, { locale })
            : m.shell_apps_turned_off({ name: view.name }, { locale })
        );
      } catch {
        toast.error(
          enabled
            ? m.shell_apps_couldnt_turn_on_try_again({ name: view.name }, { locale })
            : m.shell_apps_couldnt_turn_off_try_again({ name: view.name }, { locale })
        );
      }
    });
  };

  const runNow = (view: AutomationView) => {
    if (!view.canRunNow) return;
    requestAction(`run:${viewKey(view)}`, async () => {
      try {
        const run = await runJob.mutateAsync({ id: view.id, profile: view.profileName });
        toast.success(m.shell_apps_queued_run({ id: run.id }, { locale }));
      } catch (error) {
        toast.error(
          errorMessage(error, m.shell_apps_couldnt_start_try_again({ name: view.name }, { locale }))
        );
      }
    });
  };

  const edit = (view: AutomationView) => {
    const entity = findEntity(view);
    if (!entity || !view.canEdit) return;
    openEdit(entity);
  };

  const confirmDelete = async () => {
    const view = deleteTarget;
    if (!view) return;
    const mutation = view.kind === "job" ? deleteJob : deleteTrigger;
    await mutation.mutateAsync({ id: view.id, profile: view.profileName });
    toast.success(m.shell_apps_deleted({ name: view.name }, { locale }));
    setDeleteTarget(null);
  };

  return {
    confirmDelete,
    deletePending: deleteJob.isPending || deleteTrigger.isPending,
    deleteTarget,
    edit,
    inspect: (view: AutomationView) => setInspected({ open: true, view }),
    inspectEntity: inspected.view ? findEntity(inspected.view) : undefined,
    inspectOpen: inspected.open,
    setInspectOpen: (open: boolean) => setInspected(current => ({ ...current, open })),
    isRunPending: (view: AutomationView) => pendingIds.has(`run:${viewKey(view)}`),
    isTogglePending: (view: AutomationView) => pendingIds.has(`toggle:${viewKey(view)}`),
    runNow,
    setDeleteTarget,
    toggleEnabled,
  };
}
