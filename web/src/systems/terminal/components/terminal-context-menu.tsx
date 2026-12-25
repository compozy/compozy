import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuTrigger,
  type TerminalLink,
  type TerminalSelectionRange,
  type TerminalViewHandle,
} from "@compozy/ui";
import {
  Circle,
  CircleStop,
  ClipboardPaste,
  Copy,
  Eraser,
  Link2,
  MessageSquare,
  RotateCcw,
  Search,
  TerminalSquare,
  TextCursorInput,
} from "@compozy/ui/icons";
import { useRef, useState, type ReactNode, type RefObject } from "react";

import type { TerminalPaneSelectionActions } from "./terminal-pane";

interface MenuSnapshot {
  selection: TerminalSelectionRange | null;
  link: TerminalLink | null;
}

export interface TerminalMenuActions {
  newShell?: () => void;
  startRecording?: () => void;
  stopRecording?: () => void;
}

export function TerminalContextMenu({
  children,
  handleRef,
  readOnly,
  selectionActions,
  actions,
  onFind,
  onCopy,
  onPaste,
}: {
  children: ReactNode;
  handleRef: RefObject<TerminalViewHandle | null>;
  readOnly: boolean;
  selectionActions?: TerminalPaneSelectionActions;
  actions?: TerminalMenuActions;
  onFind: () => void;
  onCopy: (text: string) => void;
  onPaste: () => void;
}) {
  const locale = useLocale();
  const [snapshot, setSnapshot] = useState<MenuSnapshot | null>(null);
  const trigger = useRef<HTMLDivElement>(null);
  const returnToGrid = useRef(true);
  const selection = snapshot?.selection;
  const link = snapshot?.link;
  function leaveGrid(action: () => void) {
    returnToGrid.current = false;
    action();
  }

  return (
    <ContextMenu
      onOpenChange={open => {
        if (!open) return;
        returnToGrid.current = true;
        setSnapshot({
          selection: handleRef.current?.getSelectionRange() ?? null,
          link: handleRef.current?.getHoveredLink() ?? null,
        });
      }}
    >
      <ContextMenuTrigger
        ref={trigger}
        tabIndex={readOnly ? -1 : undefined}
        className="flex min-h-0 min-w-0 flex-1 flex-col"
        onContextMenu={event => {
          if (event.shiftKey || !handleRef.current?.isMouseTracking()) return;
          event.preventBaseUIHandler();
          event.preventDefault();
        }}
      >
        {children}
      </ContextMenuTrigger>
      <ContextMenuContent
        finalFocus={() => {
          if (!returnToGrid.current) return false;
          // A viewer has no stdin. Its context target still receives navigation shortcuts.
          if (readOnly) return trigger.current ?? true;
          handleRef.current?.focus();
          return false;
        }}
      >
        {link ? (
          <ContextMenuItem onClick={() => leaveGrid(link.open)}>
            <Link2 aria-hidden="true" />
            {link.actionLabel}
          </ContextMenuItem>
        ) : null}
        <ContextMenuItem disabled={!selection} onClick={() => selection && onCopy(selection.text)}>
          <Copy aria-hidden="true" />
          {m.terminal_copy({}, { locale })}
        </ContextMenuItem>
        <ContextMenuItem disabled={readOnly} onClick={() => leaveGrid(onPaste)}>
          <ClipboardPaste aria-hidden="true" />
          {m.terminal_paste({}, { locale })}
        </ContextMenuItem>
        <ContextMenuItem onClick={() => handleRef.current?.selectAll()}>
          <TextCursorInput aria-hidden="true" />
          {m.terminal_select_all({}, { locale })}
        </ContextMenuItem>
        {selection && selectionActions ? (
          <ContextMenuItem
            onClick={() =>
              leaveGrid(() => {
                if (selectionActions.hasActiveSession)
                  selectionActions.onSendToConversation(selection);
                else selectionActions.onChooseSession(selection);
              })
            }
          >
            <MessageSquare aria-hidden="true" />
            {m.terminal_quote_selection({}, { locale })}
          </ContextMenuItem>
        ) : null}
        <ContextMenuSeparator />
        <ContextMenuItem onClick={() => leaveGrid(onFind)}>
          <Search aria-hidden="true" />
          {m.terminal_find_in_terminal({}, { locale })}
        </ContextMenuItem>
        <ContextMenuItem onClick={() => handleRef.current?.resetZoom()}>
          <RotateCcw aria-hidden="true" />
          {m.terminal_zoom_reset({}, { locale })}
        </ContextMenuItem>
        <ContextMenuItem onClick={() => handleRef.current?.clear()}>
          <Eraser aria-hidden="true" />
          {m.terminal_clear_buffer({}, { locale })}
        </ContextMenuItem>
        {actions?.newShell || actions?.stopRecording || actions?.startRecording ? (
          <ContextMenuSeparator />
        ) : null}
        {actions?.newShell ? (
          <ContextMenuItem onClick={() => leaveGrid(() => actions.newShell?.())}>
            <TerminalSquare aria-hidden="true" />
            {m.terminal_new_shell({}, { locale })}
          </ContextMenuItem>
        ) : null}
        {actions?.stopRecording ? (
          <ContextMenuItem onClick={actions.stopRecording}>
            <CircleStop aria-hidden="true" />
            {m.terminal_stop_recording({}, { locale })}
          </ContextMenuItem>
        ) : actions?.startRecording ? (
          <ContextMenuItem onClick={actions.startRecording}>
            <Circle aria-hidden="true" />
            {m.terminal_start_recording({}, { locale })}
          </ContextMenuItem>
        ) : null}
      </ContextMenuContent>
    </ContextMenu>
  );
}
