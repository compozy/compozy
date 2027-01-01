import { useProductUpdate } from "../hooks/use-product-update";
import { useApplySettingsUpdate } from "../hooks/use-settings-update-mutations";
import { useTriggerSettingsRestart } from "../hooks/use-trigger-settings-restart";
import type { RestartDialogTarget } from "../hooks/use-restart-impact-dialog";
import { RESTART_WAIT_CONTROL_ID, restartDialogStore } from "../stores/restart-dialog-store";
import { useRestartDialogState } from "../stores/use-restart-dialog-store";
import { RestartImpactDialog } from "./restart-impact-dialog";

/** The restart dialog of this computer. Settings, the menubar and the notices open this one. */
export function RestartDialogHost() {
  const open = useRestartDialogState(state => state.open);
  const action = useRestartDialogState(state => state.action);
  const { product } = useProductUpdate();
  const restart = useTriggerSettingsRestart();
  const update = useApplySettingsUpdate();

  const targets = product?.targets ?? null;
  const isUpdate = action === "update";
  const target: RestartDialogTarget = isUpdate
    ? {
        request: { action, ...(targets ? { targets } : {}) },
        ...(product?.latestVersion ? { version: product.latestVersion } : {}),
      }
    : { request: { action } };

  return (
    <RestartImpactDialog
      onNow={async () => {
        if (!isUpdate) return restart.mutateAsync();
        // Another window can take the update while this dialog is open.
        return targets ? update.mutateAsync({ targets }) : undefined;
      }}
      onOpenChange={next => {
        if (!next) restartDialogStore.trigger.restartDialogClosed();
      }}
      open={open}
      target={target}
      waitControlId={RESTART_WAIT_CONTROL_ID}
    />
  );
}
