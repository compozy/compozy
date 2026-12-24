import * as m from "@compozy/i18n/messages/swarm_overview";
import { locales, type Locale } from "@compozy/i18n";
import type { LaneTabsItem } from "@compozy/ui";
import {
  Activity,
  LayoutDashboard,
  MessagesSquare,
  Users,
  type LucideIcon,
} from "@compozy/ui/icons";

import type { TeamTabInfo } from "../../lib/team-run/tab-types";
import type { TeamTabId } from "../../lib/team-run/types";

const TAB_ICON: Record<TeamTabId, LucideIcon> = {
  overview: LayoutDashboard,
  activity: Activity,
  messages: MessagesSquare,
  members: Users,
};

const TAB_NAME: Record<TeamTabId, typeof m.swarm_overview_tab_overview> = {
  overview: m.swarm_overview_tab_overview,
  activity: m.swarm_overview_tab_activity,
  messages: m.swarm_overview_tab_messages,
  members: m.swarm_overview_tab_members,
};

/**
 * The program names its tabs in the language that the panel opened with. A name of Swarm follows the
 * active language, and a name that another program chose stays.
 */
export function teamTabTitle({ id, title }: Pick<TeamTabInfo, "id" | "title">, locale: Locale) {
  const nameIn = TAB_NAME[id];
  return locales.some(known => nameIn({}, { locale: known }) === title)
    ? nameIn({}, { locale })
    : title;
}

/** The tab row of the frame. The icons show when the panel has room for them. */
export const TEAM_FRAME_CLASS = [
  "@container/team-frame",
  "[&_[data-slot=session-panel-tabs]_[data-slot=tabs-trigger]]:px-2",
  "[&_[data-slot=session-panel-tabs]_[data-slot=tabs-trigger]]:data-active:[&_svg]:text-brand-strong",
  "[&_[data-slot=session-panel-tabs]_[data-slot=tabs-trigger-count]]:rounded-sm",
  "[&_[data-slot=session-panel-tabs]_[data-slot=tabs-trigger-count]]:bg-attn-tint",
  "[&_[data-slot=session-panel-tabs]_[data-slot=tabs-trigger-count]]:px-1",
  "[&_[data-slot=session-panel-tabs]_[data-slot=tabs-trigger-count]]:text-attn",
].join(" ");

/** The tabs that count what the operator must read or answer. */
const COUNTED: readonly TeamTabId[] = ["overview", "messages"];

/** The number is only for the operator. New messages between members are a dot, never a number. */
export function teamTabItem(tab: TeamTabInfo, locale: Locale): LaneTabsItem<string> {
  const Icon = TAB_ICON[tab.id];
  const count = COUNTED.includes(tab.id) && tab.badge ? tab.badge : undefined;
  return {
    value: tab.id,
    count,
    label: (
      <span className="inline-flex items-center gap-1.5">
        <Icon aria-hidden="true" className="hidden size-3.5 @min-[27rem]/team-frame:block" />
        {teamTabTitle(tab, locale)}
        {tab.unread && count === undefined ? (
          <span
            className="size-1.5 rounded-pill bg-brand"
            title={m.swarm_overview_new_messages({}, { locale })}
          >
            <span className="sr-only">{m.swarm_overview_new_messages({}, { locale })}</span>
          </span>
        ) : null}
      </span>
    ),
  };
}
