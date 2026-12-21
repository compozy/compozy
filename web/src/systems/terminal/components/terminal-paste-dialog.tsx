import * as m from "@compozy/i18n/messages/terminal";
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
import { useRef } from "react";
import { pastePreview } from "../lib/terminal-paste";

export function TerminalPasteDialog({
  text,
  onCancel,
  onConfirm,
  restoreFocus,
}: {
  text: string;
  onCancel: () => void;
  onConfirm: () => void;
  restoreFocus: () => void;
}) {
  const locale = useLocale();
  const cancelRef = useRef<HTMLButtonElement>(null);
  const { lines, preview, truncated } = pastePreview(text);
  return (
    <Dialog
      open
      onOpenChange={open => {
        if (!open) onCancel();
      }}
    >
      <DialogContent
        initialFocus={cancelRef}
        finalFocus={() => {
          restoreFocus();
          return false;
        }}
        showCloseButton={false}
      >
        <DialogHeader>
          <DialogTitle>{m.terminal_confirm_paste({}, { locale })}</DialogTitle>
          <DialogDescription>
            {lines > 1
              ? m.terminal_paste_lines({ count: lines.toLocaleString(locale) }, { locale })
              : m.terminal_paste_large_line(
                  { count: text.length.toLocaleString(locale) },
                  { locale }
                )}
          </DialogDescription>
        </DialogHeader>
        <pre className="max-h-[30dvh] overflow-auto rounded-md border border-line bg-terminal-bg p-3 font-mono text-terminal wrap-anywhere whitespace-pre-wrap text-terminal-fg">
          <bdi>{preview}</bdi>
          {truncated ? "…" : null}
        </pre>
        <DialogFooter>
          <Button ref={cancelRef} type="button" variant="secondary" onClick={onCancel}>
            {m.terminal_cancel({}, { locale })}
          </Button>
          <Button type="button" variant="primary" onClick={onConfirm}>
            {m.terminal_paste({}, { locale })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
