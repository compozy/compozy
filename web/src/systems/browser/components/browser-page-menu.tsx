import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";
import { ContextMenuContent, MenuTreeItems } from "@compozy/ui";
import { browserPageMenu, type BrowserPageMenuOptions } from "../lib/browser-menus";

export interface BrowserPageMenuContentProps
  extends
    BrowserPageMenuOptions,
    Omit<ComponentProps<typeof ContextMenuContent>, "children" | keyof BrowserPageMenuOptions> {}

/** The menu of a page. Place it in the `ContextMenu` of the page area. */
export function BrowserPageMenuContent({
  target,
  can,
  history,
  locked,
  shortcuts,
  searchUrl,
  onAction,
  ...props
}: BrowserPageMenuContentProps) {
  const locale = useLocale();

  const nodes = browserPageMenu(
    { target, can, history, locked, shortcuts, searchUrl, onAction },
    locale
  );
  if (!nodes.length) return null;
  return (
    <ContextMenuContent {...props}>
      <MenuTreeItems host="context" nodes={nodes} />
    </ContextMenuContent>
  );
}
