import { useSelector } from "@xstate/store-react";

import {
  browserGroupCollapseKey,
  browserGroupCollapseStore,
} from "../stores/browser-group-collapse-store";
import { browserViewKey } from "../stores/browser-tab-view-store";
import type { BrowserHomeId, BrowserScope } from "../types";

/** The folded groups of one Browser. The choice stays on this client. */
export function useBrowserGroupCollapse(scope: BrowserScope, home: BrowserHomeId) {
  const all = useSelector(browserGroupCollapseStore, state => state.context.collapsed);
  const prefix = browserGroupCollapseKey(browserViewKey(scope, home), "");
  return {
    collapsed: new Set(
      all.flatMap(key => (key.startsWith(prefix) ? [key.slice(prefix.length)] : []))
    ),
    toggle: (group: string) =>
      browserGroupCollapseStore.trigger.groupToggled({ key: prefix + group }),
  };
}
