import { cloneElement, useState } from "react";
import type * as React from "react";

import { ContextMenu, ContextMenuContent, cn } from "@compozy/ui";

import { openContextMenuFromKeyboard } from "@/systems/os/lib/context-menu-keyboard";

import { SessionRowMenuItems, type SessionRowMenuProps } from "./session-row-menu-items";

type RenderElementProps = React.HTMLAttributes<HTMLElement> & {
  "data-testid"?: string;
};

export interface SessionRowContextMenuProps extends SessionRowMenuProps {
  /** The row element; it becomes the right-click and Shift+F10 target. */
  render: React.ReactElement<RenderElementProps>;
  /** Content for an empty `render` wrapper (a board card's button and `…`). */
  children?: React.ReactNode;
  /**
   * The menu of the multi-selection this row belongs to (`SessionSelectionContextItems`),
   * which then replaces the row's own verbs. One trigger serves both menus, so the row
   * never remounts as the selection grows.
   */
  selectionMenu?: React.ReactNode;
}

interface VirtualAnchor {
  getBoundingClientRect: () => DOMRect;
}

interface OpenContextMenuState {
  anchor: VirtualAnchor;
  target: HTMLElement;
}

function pointAnchor(x: number, y: number): VirtualAnchor {
  return {
    getBoundingClientRect: () =>
      ({
        x,
        y,
        width: 0,
        height: 0,
        top: y,
        right: x,
        bottom: y,
        left: x,
        toJSON() {
          return this;
        },
      }) as DOMRect,
  };
}

/**
 * Right-click (and Shift+F10) menu for one session row or card: the same tree as its `…`
 * menu (`SessionRowMenuItems`). Inside a multi-selection it offers the selection's verbs instead.
 * The Base UI `ContextMenu` root mounts lazily on first context-menu invocation so large boards
 * and lists do not allocate hundreds of idle menu roots and listeners.
 */
export function SessionRowContextMenu({
  render,
  children,
  selectionMenu,
  ...menu
}: SessionRowContextMenuProps) {
  const [menuState, setMenuState] = useState<OpenContextMenuState | null>(null);

  const existingProps = render.props;

  const triggerElement = cloneElement(
    render,
    {
      className: cn("select-none", existingProps.className),
      "data-testid": existingProps["data-testid"] ?? `session-row-menu-${menu.session.id}`,
      onContextMenu: (event: React.MouseEvent<HTMLElement>) => {
        existingProps.onContextMenu?.(event);
        event.preventDefault();
        event.stopPropagation();
        setMenuState({
          anchor: pointAnchor(event.clientX, event.clientY),
          target: event.currentTarget,
        });
      },
      onKeyDown: (event: React.KeyboardEvent<HTMLElement>) => {
        existingProps.onKeyDown?.(event);
        openContextMenuFromKeyboard(event);
      },
    },
    ...(children === undefined ? [] : [children])
  );

  return (
    <>
      {triggerElement}
      {menuState !== null ? (
        <ContextMenu
          onOpenChange={(next, details) => {
            if (!next) {
              const target = menuState.target;
              setMenuState(null);
              if (details.reason === "escape-key") rowFocusTarget(target)?.focus();
            }
          }}
          open
        >
          <ContextMenuContent
            anchor={menuState.anchor}
            className="min-w-56"
            // Escape hands focus back to the row, so the list's keys (Esc clears the
            // selection) keep working; a pointer dismissal leaves focus where it lands.
            finalFocus={closeType =>
              closeType === "keyboard" ? rowFocusTarget(menuState.target) : false
            }
          >
            {selectionMenu !== undefined ? (
              selectionMenu
            ) : (
              <SessionRowMenuItems {...menu} host="context" />
            )}
          </ContextMenuContent>
        </ContextMenu>
      ) : null}
    </>
  );
}

/** The row's own focus target: the trigger when it takes focus, else its first button. */
function rowFocusTarget(trigger: HTMLElement | null): HTMLElement | null {
  if (!trigger || trigger.tabIndex >= 0) return trigger;
  return trigger.querySelector<HTMLElement>("button");
}
