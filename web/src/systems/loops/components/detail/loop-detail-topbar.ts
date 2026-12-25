import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { TopbarSlotValue } from "@compozy/ui";

/** What the window head shows for a Loop's detail: back to the catalog, the Loop as the leaf. */
export function loopDetailTopbarIdentity(
  name: string,
  backToLoops: () => void,
  locale = getLocale()
): Pick<TopbarSlotValue, "crumb" | "crumbs" | "onBack"> {
  return {
    onBack: backToLoops,
    crumbs: [{ id: "loops", label: m.loops_loops({}, { locale }), onSelect: backToLoops }],
    crumb: name,
  };
}
