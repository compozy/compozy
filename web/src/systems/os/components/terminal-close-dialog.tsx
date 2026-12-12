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
              ? `Close ${terminalCount} running terminals?`
              : "Close running terminal?"}
          </DialogTitle>
          <DialogDescription>
            Closing terminates these terminals and their running work, including work visible in
            other views. Saved history is kept.
          </DialogDescription>
        </DialogHeader>
        <ScrollArea
          className="min-w-0 rounded-md border border-line"
          viewportClassName="h-auto max-h-[35dvh] focus-visible:shadow-focus-inset"
        >
          <ul aria-label="Running terminals" className="divide-y divide-line-soft px-3">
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
            Cancel
          </Button>
          <Button variant="destructive" onClick={() => confirmation?.answer(true)}>
            Terminate and close
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
