import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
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
} from "@compozy/ui";

import type { TerminalInfo } from "../types";
import { terminalFolderName } from "../lib/session-terminals";
import { terminalHeadTitle, terminalProgram } from "../lib/terminal-badge";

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

/** The name that the head of the terminal's own window shows. */
function limitRowName(terminal: TerminalInfo, locale: Locale): string {
  return terminalHeadTitle(terminal, terminalProgram(terminal, undefined), locale);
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
  const locale = useLocale();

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
          <DialogTitle>
            {m.terminal_this_project_is_at_its_terminal_limit({}, { locale })}
          </DialogTitle>
          <DialogDescription>
            {terminals.length} {m.terminal_of({}, { locale })} {limit}{" "}
            {m.terminal_terminals_are_open_close_one_to_open_another({}, { locale })}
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
                  <ItemTitle className="min-w-0 whitespace-normal wrap-anywhere font-normal text-fg">
                    {limitRowName(terminal, locale)}
                  </ItemTitle>
                </ItemContent>
                <ItemActions>
                  <span
                    className="max-w-48 truncate text-small-body text-muted-foreground"
                    title={terminal.cwd}
                  >
                    {terminalFolderName(terminal) ?? terminal.cwd}
                  </span>
                </ItemActions>
              </Item>
            );
          })}
        </div>
        <DialogFooter className="justify-end gap-3" variant="ruled">
          <span className="flex min-w-0 max-w-full flex-wrap items-center justify-end gap-1">
            <Button onClick={() => onOpenChange(false)} type="button" variant="ghost">
              {m.terminal_cancel({}, { locale })}
            </Button>
            {onOpenSettings ? (
              <Button onClick={onOpenSettings} type="button" variant="ghost">
                {m.terminal_open_settings({}, { locale })}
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
              {selected
                ? m.terminal_close_value({ value: limitRowName(selected, locale) }, { locale })
                : m.terminal_close_a_terminal({}, { locale })}
            </Button>
          </span>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
