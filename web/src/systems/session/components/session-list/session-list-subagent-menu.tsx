import * as m from "@compozy/i18n/messages/session_sidebar";
import { MoreHorizontal } from "@compozy/ui/icons";
import { useLocale } from "@compozy/i18n/react";
import { useRef, type HTMLAttributes, type ReactElement, type ReactNode } from "react";

import {
  Button,
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  Tooltip,
  TooltipTrigger,
  TooltipContent,
  ContextMenu,
  ContextMenuContent,
  ContextMenuTrigger,
  MenuTreeItems,
} from "@compozy/ui";

import { openContextMenuFromKeyboard } from "@/systems/os/lib/context-menu-keyboard";

import { copySessionText } from "../../lib/session-copy";
import { subagentMenuTree, type SubagentMenuHandlers } from "../../lib/subagent-menu-tree";
import type { SubagentView } from "../subagents/types";

/** The row verbs a branch hands its subagent rows; an absent verb is hidden. */
export type SubagentRowVerbs = Omit<SubagentMenuHandlers, "onCopy">;

export interface SessionListSubagentMenuProps {
  subagent: SubagentView;
  /** The trigger's test id; items append their verb, e.g. `${menuTestId}-copy-id`. */
  menuTestId: string;
  /** The row element; it becomes the right-click and Shift+F10 target. */
  render: ReactElement<HTMLAttributes<HTMLElement>>;
  verbs?: SubagentRowVerbs;
  /** A row inside a multi-selection offers the selection's verbs instead of its own. */
  selectionMenu?: ReactNode;
}

/**
 * Right-click (and Shift+F10) menu for one subagent row on the rail, in the session menu's order
 * (`subagentMenuTree`). A provider-native row follows its parent turn, so it offers Copy only.
 */
export function SessionListSubagentMenu({
  subagent,
  menuTestId,
  render,
  verbs = {},
  selectionMenu,
}: SessionListSubagentMenuProps) {
  const locale = useLocale();

  const trigger = useRef<HTMLDivElement>(null);
  const nodes = subagentMenuTree(
    subagent,
    menuTestId,
    {
      ...verbs,
      onCopy: (text, kind) => void copySessionText(text, kind),
    },
    locale
  );

  const label = m.session_sidebar_more_actions({}, { locale });
  return (
    <div className="flex min-w-0 items-center">
      <ContextMenu>
        <ContextMenuTrigger
          ref={trigger}
          data-testid={menuTestId}
          render={render}
          onKeyDown={openContextMenuFromKeyboard}
        />
        <ContextMenuContent
          className="min-w-56"
          // Escape hands focus back to the row, so the rail's keys keep working.
          finalFocus={closeType =>
            closeType === "keyboard" ? subagentRowFocusTarget(trigger.current) : false
          }
        >
          {selectionMenu ?? <MenuTreeItems host="context" nodes={nodes} />}
        </ContextMenuContent>
      </ContextMenu>
      {!selectionMenu && (
        <DropdownMenu>
          <Tooltip>
            <TooltipTrigger
              render={
                <DropdownMenuTrigger
                  aria-label={label}
                  data-testid={`${menuTestId}-more`}
                  render={
                    <Button variant="ghost" size="icon-xs" className="shrink-0 text-subtle" />
                  }
                >
                  <MoreHorizontal aria-hidden />
                </DropdownMenuTrigger>
              }
            />
            <TooltipContent>{label}</TooltipContent>
          </Tooltip>
          <DropdownMenuContent align="end" className="min-w-56">
            <MenuTreeItems host="dropdown" nodes={nodes} />
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </div>
  );
}

/** The row's own focus target: the trigger when it takes focus, else its first button. */
function subagentRowFocusTarget(trigger: HTMLElement | null): HTMLElement | null {
  if (!trigger || trigger.tabIndex >= 0) return trigger;
  return trigger.querySelector<HTMLElement>("button");
}
