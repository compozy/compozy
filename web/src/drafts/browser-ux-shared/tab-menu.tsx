/** The menus of a tab and of a group chip. Close actions act at once: there is no confirm step. */
import {
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuShortcut,
} from "@compozy/ui";

import type { Browser } from "./hooks/use-browser";
import type { Page, PageGroup } from "./model";

export function TabMenuContent({
  page,
  browser,
  readOnly,
}: {
  page: Page;
  browser: Browser;
  readOnly?: boolean;
}) {
  const siblings = browser.order.filter(item => item.groupId === page.groupId && !item.pinned);
  const others = siblings.flatMap(item => (item.id === page.id ? [] : [item.id]));
  const muted = page.sound === "muted";
  return (
    <ContextMenuContent>
      <ContextMenuItem disabled={readOnly} onClick={() => browser.select(page.id)}>
        Reload
        <ContextMenuShortcut>⌘R</ContextMenuShortcut>
      </ContextMenuItem>
      <ContextMenuItem
        disabled={readOnly}
        onClick={() => browser.open({ ...page, groupId: undefined, acting: false })}
      >
        Duplicate
      </ContextMenuItem>
      <ContextMenuItem>Copy address</ContextMenuItem>
      <ContextMenuItem>Open in split</ContextMenuItem>
      {page.groupId && !page.sound ? null : <ContextMenuSeparator />}
      {page.groupId ? null : (
        <ContextMenuItem
          disabled={readOnly}
          onClick={() => browser.patch(page.id, { pinned: !page.pinned })}
        >
          {page.pinned ? "Unpin" : "Pin"}
        </ContextMenuItem>
      )}
      {page.sound ? (
        <ContextMenuItem
          onClick={() => browser.patch(page.id, { sound: muted ? "playing" : "muted" })}
        >
          {muted ? "Unmute" : "Mute"}
        </ContextMenuItem>
      ) : null}
      <ContextMenuSeparator />
      <ContextMenuItem disabled={readOnly} onClick={() => browser.close([page.id])}>
        Close
        <ContextMenuShortcut>⌘W</ContextMenuShortcut>
      </ContextMenuItem>
      <ContextMenuItem
        disabled={readOnly || others.length === 0}
        onClick={() => browser.close(others)}
      >
        Close others
      </ContextMenuItem>
      {page.groupId ? (
        <ContextMenuItem disabled={readOnly} onClick={() => browser.close([page.id, ...others])}>
          Close group
        </ContextMenuItem>
      ) : null}
      <ContextMenuItem
        disabled={readOnly || browser.closed.length === 0}
        onClick={() => browser.reopen()}
      >
        Reopen closed tab
        <ContextMenuShortcut>⌘⇧T</ContextMenuShortcut>
      </ContextMenuItem>
    </ContextMenuContent>
  );
}

export function GroupMenuContent({
  group,
  browser,
  readOnly,
}: {
  group: PageGroup;
  browser: Browser;
  readOnly?: boolean;
}) {
  const ids = browser.pages.flatMap(page => (page.groupId === group.id ? [page.id] : []));
  return (
    <ContextMenuContent>
      <ContextMenuItem>Open session</ContextMenuItem>
      <ContextMenuSeparator />
      <ContextMenuItem onClick={() => browser.toggleGroup(group.id)}>
        {group.collapsed ? "Expand group" : "Collapse group"}
      </ContextMenuItem>
      <ContextMenuSeparator />
      <ContextMenuItem disabled={readOnly} onClick={() => browser.close(ids)}>
        Close group
      </ContextMenuItem>
    </ContextMenuContent>
  );
}
