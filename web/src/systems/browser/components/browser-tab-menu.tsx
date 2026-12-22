import { useLocale } from "@compozy/i18n/react";
import { ContextMenuContent, MenuTreeItems } from "@compozy/ui";
import {
  browserGroupMenu,
  browserTabMenu,
  type BrowserGroupMenuOptions,
  type BrowserTabMenuOptions,
} from "../lib/browser-menus";

/** The menu of a tab. A close acts at once, because a closed tab can return. */
export function BrowserTabMenuContent(props: BrowserTabMenuOptions) {
  const locale = useLocale();

  return (
    <ContextMenuContent>
      <MenuTreeItems host="context" nodes={browserTabMenu(props, locale)} />
    </ContextMenuContent>
  );
}

/** The menu of the name of a group. */
export function BrowserGroupMenuContent(props: BrowserGroupMenuOptions) {
  const locale = useLocale();

  return (
    <ContextMenuContent>
      <MenuTreeItems host="context" nodes={browserGroupMenu(props, locale)} />
    </ContextMenuContent>
  );
}
