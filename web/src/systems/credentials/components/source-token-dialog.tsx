import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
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
import { useId } from "react";

import { useTokenForm } from "../hooks/use-token-form";
import type { SourceChange } from "../lib/source-change";

import { SourceTokenField } from "./source-token-field";

export interface SourceTokenDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description: string;
  /** What the change removes. It makes the action destructive. */
  warning?: string;
  confirmLabel: string;
  send: (token: string) => Promise<SourceChange>;
}

/** A change of the connection that needs a token: a replacement, or a new start. */
export function SourceTokenDialog({
  open,
  onOpenChange,
  title,
  description,
  warning,
  confirmLabel,
  send,
}: SourceTokenDialogProps) {
  const locale = useLocale();
  const id = useId();
  const form = useTokenForm(send, () => onOpenChange(false));
  const changeOpen = (next: boolean) => {
    // The answer decides what shows next, so the dialog waits for it.
    if (form.sending) return;
    form.clear();
    onOpenChange(next);
  };
  return (
    <Dialog onOpenChange={changeOpen} open={open}>
      <DialogContent
        data-testid="credential-token-dialog"
        initialFocus={() => document.getElementById(id)}
        showCloseButton={false}
      >
        <form
          className="flex flex-col gap-4"
          onSubmit={event => {
            event.preventDefault();
            form.submit();
          }}
        >
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription>{description}</DialogDescription>
          </DialogHeader>
          {warning ? (
            <Alert role="note" variant="warning">
              <AlertDescription>{warning}</AlertDescription>
            </Alert>
          ) : null}
          <SourceTokenField form={form} id={id} />
          <DialogFooter>
            <Button
              disabled={form.sending}
              onClick={() => changeOpen(false)}
              type="button"
              variant="ghost"
            >
              {m.credentials_cancel({}, { locale })}
            </Button>
            <Button
              aria-busy={form.sending || undefined}
              disabled={!form.canSubmit}
              type="submit"
              variant={warning ? "destructive" : "primary"}
            >
              {form.sending ? <Spinner className="size-3.5" /> : null}
              {confirmLabel}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
