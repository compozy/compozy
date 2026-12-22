import { ContextMenu } from "@compozy/ui";
import type { RefObject } from "react";
import type { BrowserWindowState } from "../hooks/use-browser-window";
import { browserClientPoint, pageFrame } from "../lib/browser-input";
import { fixedBrowserShortcuts } from "../lib/browser-shortcut-labels";
import type { BrowserTab } from "../types";
import { BrowserPageMenuContent } from "./browser-page-menu";

interface BrowserPageMenuHostProps {
  tab: BrowserTab;
  view: BrowserWindowState;
  page: RefObject<HTMLDivElement | null>;
  searchUrl?: string;
}

/** Shows the menu that the page asked for, at the point of the right-click. */
export function BrowserPageMenuHost({ tab, view, page, searchUrl }: BrowserPageMenuHostProps) {
  const { open, close } = view.menu;
  if (!open) return null;
  const { id, point, ...menu } = open;
  return (
    <ContextMenu
      key={id}
      open
      onOpenChange={next => {
        if (!next) close();
      }}
    >
      <BrowserPageMenuContent
        {...menu}
        anchor={{
          getBoundingClientRect: () => {
            const { x, y } = browserClientPoint(
              page.current?.getBoundingClientRect() ?? new DOMRect(),
              point,
              pageFrame(tab)
            );
            return new DOMRect(x, y, 0, 0);
          },
        }}
        className="min-w-56"
        locked={view.locked}
        shortcuts={fixedBrowserShortcuts}
        searchUrl={searchUrl}
        // The keyboard goes back to the page, and not to the toolbar.
        finalFocus={() => page.current?.querySelector("canvas") ?? false}
      />
    </ContextMenu>
  );
}
