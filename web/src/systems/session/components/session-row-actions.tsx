import { Menu } from "@base-ui/react/menu";
import { createContext, isValidElement, use, useState, type ReactNode } from "react";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  Spinner,
  TopbarOverflowIcon,
} from "@compozy/ui";

import { sessionRowKeyFor } from "../lib/session-row-ref";
import { useSessionDisplayTitle } from "../hooks/use-session-display-title";
import { SessionRowMenuItems, type SessionRowMenuProps } from "./session-row-menu-items";

export type SessionRowActionsProps = SessionRowMenuProps;

function createRowMenu() {
  const handle = Menu.createHandle();
  let owner: Element | undefined;
  return {
    handle,
    onOpenChange(open: boolean, details: Menu.Root.ChangeEventDetails) {
      owner = open ? details.trigger : undefined;
    },
    // A refresh can remove a row while its menu is open. Close only that
    // trigger's menu, before another row can inherit its commands.
    register(node: HTMLElement | null) {
      if (!node) return;
      return () => {
        if (node === owner) handle.close();
      };
    },
  };
}

const RowMenuContext = createContext<ReturnType<typeof createRowMenu> | null>(null);

/**
 * Keep one menu root per catalog surface. Each native trigger still owns its
 * label and keyboard handling and supplies the latest actions for its row.
 */
export function SessionRowMenus({ children }: { children: ReactNode }) {
  const [menu] = useState(createRowMenu);
  return (
    <RowMenuContext value={menu}>
      {children}
      <DropdownMenu handle={menu.handle} onOpenChange={menu.onOpenChange}>
        {({ payload }) => (
          <DropdownMenuContent align="end" className="w-auto min-w-56">
            {isValidElement(payload) ? payload : null}
          </DropdownMenuContent>
        )}
      </DropdownMenu>
    </RowMenuContext>
  );
}

/** The `…` menu of a session row or card: the same tree as its right-click menu. */
export function SessionRowActions(props: SessionRowActionsProps) {
  const { session, actions } = props;
  const pending = actions.pendingSessionIds.includes(sessionRowKeyFor(session))
    ? actions.pendingAction
    : null;
  const disabled = actions.pendingAction !== null;
  const title = useSessionDisplayTitle(session);

  const menu = use(RowMenuContext);
  const items = <SessionRowMenuItems key={sessionRowKeyFor(session)} {...props} host="dropdown" />;
  const trigger = (
    <DropdownMenuTrigger
      handle={menu?.handle}
      ref={menu?.register}
      payload={items}
      aria-label={`More actions for ${title}`}
      data-testid={`session-row-actions-${session.id}`}
      render={<Button type="button" variant="ghost" size="icon-sm" disabled={disabled} />}
    >
      {pending ? <Spinner className="size-3" /> : <TopbarOverflowIcon aria-hidden="true" />}
    </DropdownMenuTrigger>
  );

  if (menu) return trigger;
  return (
    <DropdownMenu>
      {trigger}
      <DropdownMenuContent align="end" className="w-auto min-w-56">
        {items}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
