import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Trash2 } from "@compozy/ui/icons";
import { useSelector, useStore } from "@xstate/store-react";

import { Button, ConfirmDialog, DialogTrigger } from "@compozy/ui";
import { automationDeleteLogic } from "./automation-delete-store";

interface AutomationDeleteActionProps {
  isPending: boolean;
  name: string;
  /** What stops happening, e.g. "Its schedule will stop asking summarizer. Past runs stay in the log." */
  consequence: string;
  onConfirm: () => void | Promise<void>;
  /** Controlled open — use with `hideTrigger` when opened from a menu item. */
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  /** Omit the built-in DialogTrigger (caller owns the open control). */
  hideTrigger?: boolean;
}

export function AutomationDeleteAction({
  isPending,
  name,
  consequence,
  onConfirm,
  open: openProp,
  onOpenChange,
  hideTrigger = false,
}: AutomationDeleteActionProps) {
  const locale = useLocale();

  const store = useStore(automationDeleteLogic);
  const state = useSelector(store, snapshot => snapshot.context);
  const pending = isPending || state.phase === "submitting";
  const controlled = openProp !== undefined;
  const open = controlled ? openProp : state.open;

  const setOpen = (next: boolean) => {
    if (pending && next === false) return;
    if (!controlled) store.trigger.openChanged({ open: next });
    onOpenChange?.(next);
    if (!next && controlled) store.trigger.openChanged({ open: false });
  };

  const handleConfirm = () => {
    store.trigger.submissionRequested({
      execute: onConfirm,
      fallbackError: m.automation_failed_to_delete_the_automation({}, { locale }),
      permitted: !isPending,
      onSucceeded: () => onOpenChange?.(false),
    });
  };

  return (
    <ConfirmDialog
      cancelButtonProps={{
        "data-testid": "cancel-delete-automation-btn",
        disabled: pending,
      }}
      cancelLabel={m.automation_cancel({}, { locale })}
      confirmButtonProps={{ "data-testid": "confirm-delete-automation-btn" }}
      confirmIcon={Trash2}
      confirmInputProps={{ "data-testid": "automation-delete-confirm-typing" }}
      confirmLabel={
        pending
          ? m.automation_deleting({}, { locale })
          : m.automation_delete_automation_2({}, { locale })
      }
      confirmTyping={name}
      contentProps={{ "data-testid": "automation-delete-dialog" }}
      description={
        <>
          {m.automation_this_permanently_deletes({}, { locale })}{" "}
          <span className="font-mono text-fg">{name}</span>. {consequence}
        </>
      }
      error={state.error}
      errorProps={{ "data-testid": "automation-delete-error" }}
      isPending={pending}
      onConfirm={handleConfirm}
      onOpenChange={next => {
        setOpen(next);
      }}
      open={open}
      title={m.automation_delete_automation_3({}, { locale })}
      tone="destructive"
    >
      {hideTrigger ? null : (
        <DialogTrigger
          render={
            <Button
              data-testid="automation-delete-btn"
              disabled={pending}
              size="sm"
              type="button"
              variant="destructive"
            />
          }
        >
          <Trash2 />
          {m.automation_delete_automation_2({}, { locale })}
        </DialogTrigger>
      )}
    </ConfirmDialog>
  );
}
