import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";
import { ClipboardPaste, Copy, CopyPlus, Pencil, Trash2 } from "@compozy/ui/icons";

import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuGroup,
  ContextMenuItem,
  ContextMenuLabel,
  ContextMenuSeparator,
  ContextMenuShortcut,
  ContextMenuTrigger,
  Kbd,
} from "@compozy/ui";

import { openContextMenuFromKeyboard } from "@/systems/os";

export interface LoopEditorNodeMenuProps {
  nodeId: string;
  readOnly?: boolean;
  canPaste?: boolean;
  children: ReactNode;
  onDuplicate: (nodeId: string) => void;
  onCopy: (nodeId: string) => void;
  onPaste: () => void;
  onRename: (nodeId: string) => void;
  onDelete: (nodeId: string) => void;
}

export function LoopEditorNodeMenu({
  nodeId,
  readOnly = false,
  canPaste = false,
  children,
  onDuplicate,
  onCopy,
  onPaste,
  onRename,
  onDelete,
}: LoopEditorNodeMenuProps) {
  const locale = useLocale();

  return (
    <ContextMenu>
      <ContextMenuTrigger
        data-testid={`loop-editor-node-menu-${nodeId}`}
        render={
          <div role="presentation" onKeyDown={openContextMenuFromKeyboard}>
            {children}
          </div>
        }
      />
      <ContextMenuContent className="min-w-44">
        {readOnly ? (
          <ContextMenuGroup>
            <ContextMenuLabel>{m.loops_read_only_definition({}, { locale })}</ContextMenuLabel>
          </ContextMenuGroup>
        ) : (
          <>
            <ContextMenuItem
              data-testid="loop-node-menu-duplicate"
              onClick={() => onDuplicate(nodeId)}
            >
              <CopyPlus aria-hidden="true" />
              {m.loops_duplicate({}, { locale })}
            </ContextMenuItem>
            <ContextMenuItem data-testid="loop-node-menu-copy" onClick={() => onCopy(nodeId)}>
              <Copy aria-hidden="true" />
              {m.loops_copy({}, { locale })}
            </ContextMenuItem>
            <ContextMenuItem
              data-testid="loop-node-menu-paste"
              disabled={!canPaste}
              onClick={onPaste}
            >
              <ClipboardPaste aria-hidden="true" />
              {canPaste
                ? m.loops_paste({}, { locale })
                : m.loops_paste_nothing_copied({}, { locale })}
            </ContextMenuItem>
            <ContextMenuItem data-testid="loop-node-menu-rename" onClick={() => onRename(nodeId)}>
              <Pencil aria-hidden="true" />
              {m.loops_rename({}, { locale })}
            </ContextMenuItem>
            <ContextMenuSeparator />
            <ContextMenuItem
              data-testid="loop-node-menu-delete"
              onClick={() => onDelete(nodeId)}
              variant="destructive"
            >
              <Trash2 aria-hidden="true" />
              {m.loops_delete({}, { locale })}
              <ContextMenuShortcut>
                <Kbd>⌫</Kbd>
              </ContextMenuShortcut>
            </ContextMenuItem>
          </>
        )}
      </ContextMenuContent>
    </ContextMenu>
  );
}
