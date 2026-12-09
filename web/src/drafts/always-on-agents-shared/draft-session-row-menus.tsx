/**
 * Pure draft stand-ins for `SessionRowActions` and `SessionRowContextMenu`: same button, same
 * `@compozy/ui` menus, and the same `sessionMenuTree` items, without the live query hooks that
 * `SessionRowMenuItems` pulls in.
 */
import { cloneElement, useState } from "react";
import type * as React from "react";

import {
  Button,
  ContextMenu,
  ContextMenuContent,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  MenuTreeItems,
  Spinner,
  TopbarOverflowIcon,
  cn,
} from "@compozy/ui";

import { openContextMenuFromKeyboard } from "@/systems/os/lib/context-menu-keyboard";
import type { SessionLifecycleActionHandlers } from "@/systems/session/hooks/use-session-lifecycle-actions";
import {
  useSessionAgentLabelOf,
  useSessionDisplayTitle,
} from "@/systems/session/hooks/use-session-display-title";
import { sessionMenuTree } from "@/systems/session/lib/session-menu-tree";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import type { SessionPayload } from "@/systems/session/types";

interface DraftSessionRowMenuProps {
  session: SessionPayload;
  actions: SessionLifecycleActionHandlers;
}

function useDraftMenuNodes(
  session: SessionPayload,
  actions: SessionLifecycleActionHandlers,
  testIdPrefix: string
) {
  const agentLabelOf = useSessionAgentLabelOf({
    workspace: session.workspace_id,
    profile: session.profile_name,
  });
  return sessionMenuTree({
    session,
    actions,
    agentLabelOf,
    testIdPrefix,
    onCopy: () => undefined,
  });
}

/** The `…` menu of a draft session row, built from the pure menu tree. */
export function DraftSessionRowActions({ session, actions }: DraftSessionRowMenuProps) {
  const pending = actions.pendingSessionIds.includes(sessionRowKeyFor(session))
    ? actions.pendingAction
    : null;
  const disabled = actions.pendingAction !== null;
  const title = useSessionDisplayTitle(session);
  const nodes = useDraftMenuNodes(session, actions, "session-row");

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={`More actions for ${title}`}
        data-testid={`session-row-actions-${session.id}`}
        render={<Button type="button" variant="ghost" size="icon-sm" disabled={disabled} />}
      >
        {pending ? <Spinner className="size-3" /> : <TopbarOverflowIcon aria-hidden="true" />}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-auto min-w-56">
        <MenuTreeItems host="dropdown" nodes={nodes} />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

type RenderElementProps = React.HTMLAttributes<HTMLElement> & {
  "data-testid"?: string;
};

interface DraftSessionRowContextMenuProps extends DraftSessionRowMenuProps {
  render: React.ReactElement<RenderElementProps>;
  children?: React.ReactNode;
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

function rowFocusTarget(trigger: HTMLElement | null): HTMLElement | null {
  if (!trigger || trigger.tabIndex >= 0) return trigger;
  return trigger.querySelector<HTMLElement>("button");
}

function DraftContextMenuItems({ session, actions }: DraftSessionRowMenuProps) {
  const nodes = useDraftMenuNodes(session, actions, "session-row-menu");
  return <MenuTreeItems host="context" nodes={nodes} />;
}

/** Lazy right-click menu for a draft session row, matching `SessionRowContextMenu`. */
export function DraftSessionRowContextMenu({
  render,
  children,
  session,
  actions,
}: DraftSessionRowContextMenuProps) {
  const [menuState, setMenuState] = useState<OpenContextMenuState | null>(null);
  const existingProps = render.props;

  const triggerElement = cloneElement(
    render,
    {
      className: cn("select-none", existingProps.className),
      "data-testid": existingProps["data-testid"] ?? `session-row-menu-${session.id}`,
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
            finalFocus={closeType =>
              closeType === "keyboard" ? rowFocusTarget(menuState.target) : false
            }
          >
            <DraftContextMenuItems actions={actions} session={session} />
          </ContextMenuContent>
        </ContextMenu>
      ) : null}
    </>
  );
}
