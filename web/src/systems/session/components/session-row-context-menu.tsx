import { cloneElement, useRef, useState } from "react";
import type * as React from "react";

import { ContextMenu, ContextMenuContent, cn } from "@compozy/ui";

import { openContextMenuFromKeyboard } from "@/systems/os/lib/context-menu-keyboard";

import { SessionRowMenuItems, type SessionRowMenuProps } from "./session-row-menu-items";

type RenderElementProps = React.HTMLAttributes<HTMLElement> & {
  ref?: React.Ref<HTMLElement>;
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

function assignRef(ref: React.Ref<HTMLElement> | undefined, node: HTMLElement | null) {
  if (typeof ref === "function") ref(node);
  else if (ref && "current" in ref) (ref as React.RefObject<HTMLElement | null>).current = node;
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
  const trigger = useRef<HTMLElement | null>(null);
  const [anchor, setAnchor] = useState<VirtualAnchor | null>(null);

  const existingProps = render.props;
  const existingRef = existingProps.ref;

  const triggerElement = cloneElement(
    render,
    {
      ref: (node: HTMLElement | null) => {
        trigger.current = node;
        assignRef(existingRef, node);
      },
      className: cn("select-none", existingProps.className),
      "data-testid": existingProps["data-testid"] ?? `session-row-menu-${menu.session.id}`,
      onContextMenu: (event: React.MouseEvent<HTMLElement>) => {
        existingProps.onContextMenu?.(event);
        event.preventDefault();
        event.stopPropagation();
        setAnchor(pointAnchor(event.clientX, event.clientY));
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
      {anchor !== null ? (
        <ContextMenu
          onOpenChange={(next, details) => {
            if (!next) {
              setAnchor(null);
              if (details.reason === "escape-key") rowFocusTarget(trigger.current)?.focus();
            }
          }}
          open
        >
          <ContextMenuContent
            anchor={anchor}
            className="min-w-56"
            // Escape hands focus back to the row, so the list's keys (Esc clears the
            // selection) keep working; a pointer dismissal leaves focus where it lands.
            finalFocus={closeType =>
              closeType === "keyboard" ? rowFocusTarget(trigger.current) : false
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
