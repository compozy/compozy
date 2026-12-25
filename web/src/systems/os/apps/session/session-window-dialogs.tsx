import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { Eraser } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Spinner,
} from "@compozy/ui";

/** Confirms a clear, and stays open to show its progress and its refusal. */
export function SessionClearDialog({
  open,
  onOpenChange,
  available,
  error,
  isClearing,
  onConfirm,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** False while the session cannot be cleared, such as when it started a turn. */
  available: boolean;
  /** Why the last attempt failed. */
  error: string | null;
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
        {error ? (
          <Alert variant="destructive" data-testid="composer-clear-error">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        ) : null}
        {available || isClearing ? null : (
          <p
            className="text-small-body text-muted-foreground"
            data-testid="composer-clear-unavailable"
            role="status"
          >
            {m.shell_apps_clear_when_the_session_is_idle({}, { locale })}
          </p>
        )}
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
            disabled={isClearing || !available}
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
