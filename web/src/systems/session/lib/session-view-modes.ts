/** The words and the icon of each view of the Sessions window. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_board";
import { List, Map as MapIcon, SquareKanban, type LucideIcon } from "@compozy/ui/icons";

import type { SessionWindowViewMode } from "./session-sidebar-scope";

export const SESSION_VIEW_ICONS: Readonly<Record<SessionWindowViewMode, LucideIcon>> = {
  list: List,
  kanban: SquareKanban,
  map: MapIcon,
};

export function sessionViewLabel(view: SessionWindowViewMode, locale: Locale): string {
  switch (view) {
    case "list":
      return m.session_board_list({}, { locale });
    case "kanban":
      return m.session_board_kanban({}, { locale });
    case "map":
      return m.session_board_map({}, { locale });
  }
}
