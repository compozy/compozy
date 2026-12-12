import { useState } from "react";

import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  dialogShellClass,
  DialogTitle,
  Item,
  ItemActions,
  ItemContent,
  ItemTitle,
  MonoId,
} from "@compozy/ui";

import type { TerminalInfo } from "../types";
import { terminalDisplayTitle } from "../lib/terminal-copy";

export interface TerminalLimitDialogProps {
  open: boolean;
  /** The running terminals that occupy this project's slots under this profile. */
  terminals: readonly TerminalInfo[];
  /** The cap, from `[terminal].max_per_workspace`. */
  limit: number;
  onCloseTerminal: (terminalId: string) => void;
  onOpenSettings?: () => void;
  onOpenChange: (open: boolean) => void;
}

/**
 * The project is at its terminal cap.
 *
 * The daemon refuses the create, so the honest answer is the way out rather
 * than a greyed-out plus: the running terminals you could close are the body
 * of the dialog. Raising the cap is one step away in Settings.
 */
export function TerminalLimitDialog({
  open,
  terminals,
  limit,
  onCloseTerminal,
  onOpenSettings,
  onOpenChange,
}: TerminalLimitDialogProps) {
  const [picked, setPicked] = useState<string | null>(null);
  // A choice only counts while the terminal it named is still there. Closing
  // one and hitting the cap again would otherwise reopen this dialog pointing
  // at something that no longer exists, with its only real action disabled.
  const stillListed = terminals.some(terminal => terminal.id === picked);
  const selected = (stillListed ? terminals.find(t => t.id === picked) : terminals[0]) ?? null;
  const selectedId = selected?.id ?? null;
  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
        data-testid="terminal-limit-dialog"
        showCloseButton={false}
        unframed
      >
        <DialogHeader className="gap-1 px-5 pt-5 pb-3">
          <DialogTitle>This project is at its terminal limit</DialogTitle>
          <DialogDescription>
            {terminals.length} of {limit} terminals are open. Close one to open another, or raise
            the limit in Settings.
          </DialogDescription>
        </DialogHeader>
        <div
          className="flex min-h-0 flex-col overflow-y-auto border-line border-y"
          data-testid="terminal-limit-list"
        >
          {terminals.map(terminal => {
            const isSelected = terminal.id === selectedId;
            return (
              <Item
                aria-pressed={isSelected}
                as="button"
                className="shrink-0 rounded-none px-5"
                data-testid={`terminal-limit-row-${terminal.id}`}
                key={terminal.id}
                onClick={() => setPicked(terminal.id)}
                selectable
                selected={isSelected}
                size="sm"
              >
                <ItemContent>
                  <ItemTitle className="min-w-0 whitespace-normal wrap-anywhere font-normal text-muted-foreground">
                    {terminalDisplayTitle(terminal)}
                  </ItemTitle>
                </ItemContent>
                <ItemActions>
                  <MonoId size="sm" value={terminal.id} />
                </ItemActions>
              </Item>
            );
          })}
        </div>
        <DialogFooter className="justify-end gap-3" variant="ruled">
          <span className="flex min-w-0 max-w-full flex-wrap items-center justify-end gap-1">
            {onOpenSettings ? (
              <Button onClick={onOpenSettings} type="button" variant="ghost">
                Open Settings
              </Button>
            ) : null}
            <Button
              className="h-auto min-h-button-default min-w-0 max-w-full py-1 whitespace-normal wrap-anywhere"
              data-testid="terminal-limit-close"
              disabled={selected === null}
              onClick={() => {
                if (selected === null) return;
                onCloseTerminal(selected.id);
                onOpenChange(false);
              }}
              type="button"
              variant="secondary"
            >
              {selected ? `Close "${terminalDisplayTitle(selected)}"` : "Close a terminal"}
            </Button>
          </span>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
