import * as sideMessages from "@compozy/i18n/messages/composer_states";
import * as m from "@compozy/i18n/messages/session_side";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@compozy/ui";

/** "Close side chat" while it is answering asks first (US-008.AC-2). */
export function SessionSideCloseDialog({
  open,
  closing,
  onOpenChange,
  onConfirm,
}: {
  open: boolean;
  closing: boolean;
  onOpenChange: (open: boolean) => void;
  onConfirm: () => void;
}) {
  const locale = useLocale();

  return (
    <Dialog open={open} onOpenChange={next => onOpenChange(next)}>
      <DialogContent className="max-w-sm" data-testid="side-chat-close-dialog">
        <DialogHeader>
          <DialogTitle>
            {sideMessages.composer_states_side_close_confirm_title({}, { locale })}
          </DialogTitle>
          <DialogDescription>
            {sideMessages.composer_states_side_close_confirm_body({}, { locale })}
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button onClick={() => onOpenChange(false)} type="button" variant="ghost">
            {m.session_side_cancel({}, { locale })}
          </Button>
          <Button
            data-testid="side-chat-close-confirm"
            disabled={closing}
            onClick={onConfirm}
            type="button"
            variant="destructive"
          >
            {sideMessages.composer_states_side_close_confirm({}, { locale })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
