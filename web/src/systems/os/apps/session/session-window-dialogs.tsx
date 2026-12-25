import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { Eraser } from "@compozy/ui/icons";

import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Spinner,
} from "@compozy/ui";

export function SessionClearDialog({
  open,
  onOpenChange,
  isClearing,
  onConfirm,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  isClearing: boolean;
  onConfirm: () => void;
}) {
  const locale = useLocale();
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        showCloseButton={!isClearing}
        className="sm:max-w-md"
        data-testid="composer-clear-dialog"
      >
        <DialogHeader>
          <DialogTitle>{m.shell_apps_clear_conversation({}, { locale })}</DialogTitle>
          <DialogDescription>
            {m.shell_apps_this_removes_the_visible_transcript_for_this_session({}, { locale })}
          </DialogDescription>
        </DialogHeader>
        <DialogFooter className="gap-2">
          <Button
            type="button"
            variant="ghost"
            onClick={() => onOpenChange(false)}
            disabled={isClearing}
            data-testid="composer-clear-cancel"
          >
            {m.shell_apps_cancel({}, { locale })}
          </Button>
          <Button
            type="button"
            variant="destructive"
            onClick={onConfirm}
            disabled={isClearing}
            data-testid="composer-clear-confirm"
          >
            {isClearing ? (
              <>
                <Spinner data-icon="inline-start" />
                {m.shell_apps_clearing({}, { locale })}
              </>
            ) : (
              <>
                <Eraser aria-hidden="true" data-icon="inline-start" />
                {m.shell_apps_clear_conversation({}, { locale })}
              </>
            )}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
