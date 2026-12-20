import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { useRef } from "react";
import { useAtom } from "@xstate/store-react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  ScrollArea,
} from "@compozy/ui";
import type { TerminalWindowClose } from "../lib/terminal-window-close";

/** Confirms process termination for the captured close scope, with Cancel focused first. */
export function TerminalCloseDialog({ controller }: { controller: TerminalWindowClose }) {
  const locale = useLocale();
  const cancelRef = useRef<HTMLButtonElement>(null);
  const confirmation = useAtom(controller.confirmation);
  const terminalCount = confirmation?.terminals.length ?? 0;
  return (
    <Dialog
      open={confirmation !== null}
      onOpenChange={open => {
        if (!open) controller.cancel();
      }}
    >
      <DialogContent
        initialFocus={cancelRef}
        showCloseButton={false}
        data-testid="terminal-close-dialog"
      >
        <DialogHeader>
          <DialogTitle>
            {terminalCount > 1
              ? m.shell_close_running_terminals({ terminalCount }, { locale })
              : m.shell_close_running_terminal({}, { locale })}
          </DialogTitle>
          <DialogDescription>
            {m.shell_closing_terminates_these_terminals_and_their_running_work({}, { locale })}
          </DialogDescription>
        </DialogHeader>
        <ScrollArea
          className="min-w-0 rounded-md border border-line"
          viewportClassName="h-auto max-h-[35dvh] focus-visible:shadow-focus-inset"
        >
          <ul
            aria-label={m.shell_running_terminals({}, { locale })}
            className="divide-y divide-line-soft px-3"
          >
            {confirmation?.terminals.map(terminal => (
              <li
                key={terminal.id}
                className="flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-1 py-2"
              >
                <span className="min-w-0 wrap-anywhere text-small-body font-medium text-fg">
                  {terminal.title}
                </span>
                <span className="ms-auto min-w-0 wrap-anywhere font-mono text-eyebrow text-subtle">
                  {terminal.profile_name}
                </span>
              </li>
            ))}
          </ul>
        </ScrollArea>
        <DialogFooter>
          <Button ref={cancelRef} variant="secondary" onClick={() => controller.cancel()}>
            {m.shell_cancel({}, { locale })}
          </Button>
          <Button variant="destructive" onClick={() => confirmation?.answer(true)}>
            {m.shell_terminate_and_close({}, { locale })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
