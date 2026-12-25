import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Trash2 } from "@compozy/ui/icons";

import { Button, ConfirmDialog, DialogTrigger } from "@compozy/ui";

interface LoopDeleteActionProps {
  loopName: string;
  isPending: boolean;
  error: string | null;
  onConfirm: () => Promise<void>;
  onReset: () => void;
  defaultOpen?: boolean;
  /** Controlled open — use with `hideTrigger` when opened from a menu item. */
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  /** Omit the built-in DialogTrigger (caller owns the open control). */
  hideTrigger?: boolean;
}

/** Workspace-shadow deletion with an exact-name confirmation boundary. */
export function LoopDeleteAction({
  loopName,
  isPending,
  error,
  onConfirm,
  onReset,
  defaultOpen = false,
  open,
  onOpenChange,
  hideTrigger = false,
}: LoopDeleteActionProps) {
  const locale = useLocale();

  return (
    <ConfirmDialog
      defaultOpen={defaultOpen}
      open={open}
      title={m.loops_delete_loopname({ loopName }, { locale })}
      description={m.loops_delete_this_loop_from_the_project_if_a({}, { locale })}
      confirmLabel={m.loops_delete_loop({}, { locale })}
      cancelLabel={m.loops_cancel_2({}, { locale })}
      tone="destructive"
      confirmTyping={loopName}
      confirmIcon={Trash2}
      isPending={isPending}
      error={error}
      onConfirm={onConfirm}
      onOpenChange={next => {
        onOpenChange?.(next);
        onReset();
      }}
      cancelButtonProps={{ disabled: isPending }}
      contentProps={{ "data-testid": "loop-delete-dialog" }}
    >
      {hideTrigger ? null : (
        <DialogTrigger
          render={
            <Button type="button" variant="destructive" size="sm" data-testid="loop-delete-action">
              <Trash2 aria-hidden="true" className="size-3.5" />
              {m.loops_delete_loop({}, { locale })}
            </Button>
          }
        />
      )}
    </ConfirmDialog>
  );
}
