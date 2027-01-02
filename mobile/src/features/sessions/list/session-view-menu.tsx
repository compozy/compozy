import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import * as sidebar from "@compozy/i18n/messages/session_sidebar";
import { MenuView, type MenuAction } from "@expo/ui/community/menu";
import Settings2 from "lucide-react-native/icons/settings-2";

import { SESSION_SORTS, type SessionSort } from "@/data/sessions";
import { haptic } from "@/lib/haptics";

import { SessionMenuTrigger } from "./session-menu-trigger";
import { appliedView, type SessionViewChoices } from "./session-sections";
import {
  ALWAYS_ON_PLACEMENTS,
  COMPUTER_LAYOUTS,
  DEFAULT_VIEW,
  FOLD_DEPTHS,
  SESSION_GROUPINGS,
  type AlwaysOnPlacement,
  type ComputerLayout,
  type FoldDepth,
  type SessionGrouping,
  type SessionView,
} from "./session-view";

function sortName(sort: SessionSort, locale: Locale): string {
  switch (sort) {
    case "created":
      return m.mobile_list_created({}, { locale });
    case "name":
      return m.mobile_list_name({}, { locale });
    case "last_activity":
      return m.mobile_list_last_activity({}, { locale });
    case "attention":
      return m.mobile_list_attention_first({}, { locale });
  }
}

function groupingName(grouping: SessionGrouping, locale: Locale): string {
  switch (grouping) {
    case "none":
      return m.mobile_list_none({}, { locale });
    case "project":
      return m.mobile_list_project({}, { locale });
    case "profile":
      return m.mobile_list_profile({}, { locale });
    case "status":
      return m.mobile_list_status({}, { locale });
  }
}

const layoutName = (layout: ComputerLayout, locale: Locale) =>
  layout === "together"
    ? m.mobile_list_together({}, { locale })
    : m.mobile_list_separate({}, { locale });

function depthName(depth: FoldDepth, locale: Locale): string {
  switch (depth) {
    case "groups":
      return m.mobile_list_expand_groups({}, { locale });
    case "expanded":
      return m.mobile_list_expand_all({}, { locale });
    case "collapsed":
      return m.mobile_list_collapse_all({}, { locale });
  }
}

/** The words of the desktop menu. */
function placementName(placement: AlwaysOnPlacement, locale: Locale): string {
  switch (placement) {
    case "inline":
      return sidebar.session_sidebar_always_on_inline({}, { locale });
    case "strip":
      return sidebar.session_sidebar_always_on_strip({}, { locale });
    case "drawer":
      return sidebar.session_sidebar_always_on_drawer({}, { locale });
  }
}

/** The menu item that shows only the always-on agents. The phone does not save this choice. */
const SHELF_ACTION = "always-on/shelf";

interface ViewMenu {
  actions: MenuAction[];
  /** What each action changes. */
  changes: ReadonlyMap<string, Partial<SessionView>>;
}

/**
 * The view options as a native menu, in the order of the desktop. `view` is the one that the list
 * draws. A choice without an effect on the loaded sessions is absent.
 */
function viewMenu(
  view: SessionView,
  choices: SessionViewChoices,
  shelf: boolean,
  locale: Locale
): ViewMenu {
  const changes = new Map<string, Partial<SessionView>>();
  const choice = (
    id: string,
    title: string,
    on: boolean,
    change: Partial<SessionView>
  ): MenuAction => {
    changes.set(id, change);
    return { id, title, state: on ? "on" : "off" };
  };
  const { labelGroups } = choices;

  const sorts = SESSION_SORTS.map(sort =>
    choice(`sort/${sort}`, sortName(sort, locale), !view.labelSort && view.sort === sort, {
      sort,
      labelSort: null,
    })
  );
  if (labelGroups.length > 0) {
    sorts.push({
      id: "sort/labels",
      title: m.mobile_list_labels({}, { locale }),
      subactions: labelGroups.map(({ key, title }) =>
        // Without its group, the list goes back to the default order.
        choice(`sort/label/${key}`, title, view.labelSort === key, {
          sort: DEFAULT_VIEW.sort,
          labelSort: key,
        })
      ),
    });
  }

  const groupings = SESSION_GROUPINGS.filter(
    grouping => grouping !== "profile" || choices.profiles
  ).map(grouping =>
    choice(
      `group/${grouping}`,
      groupingName(grouping, locale),
      !view.labelGroup && view.groupBy === grouping,
      { groupBy: grouping, labelGroup: null }
    )
  );
  for (const { key, title } of labelGroups) {
    groupings.push(
      choice(`group/label/${key}`, title, view.labelGroup === key, {
        groupBy: DEFAULT_VIEW.groupBy,
        labelGroup: key,
      })
    );
  }

  const actions: MenuAction[] = [
    {
      id: "sort",
      title: m.mobile_list_sort_by({}, { locale }),
      image: "arrow.up.arrow.down",
      subactions: sorts,
    },
    {
      id: "group",
      title: m.mobile_list_group_by({}, { locale }),
      image: "rectangle.3.group",
      subactions: groupings,
    },
  ];
  if (choices.computers) {
    actions.push({
      id: "computers",
      title: m.mobile_list_computers({}, { locale }),
      image: "desktopcomputer",
      subactions: COMPUTER_LAYOUTS.map(computers =>
        choice(
          `computers/${computers}`,
          layoutName(computers, locale),
          view.computers === computers,
          {
            computers,
          }
        )
      ),
    });
  }
  actions.push({
    id: "always-on",
    title: m.mobile_list_always_on_agents({}, { locale }),
    image: "person.2.circle",
    subactions: [
      {
        id: "always-on/placement",
        title: "",
        displayInline: true,
        subactions: ALWAYS_ON_PLACEMENTS.map(alwaysOn =>
          choice(
            `always-on/${alwaysOn}`,
            placementName(alwaysOn, locale),
            view.alwaysOn === alwaysOn,
            { alwaysOn }
          )
        ),
      },
      {
        id: SHELF_ACTION,
        title: m.mobile_list_only_always_on_agents({}, { locale }),
        state: shelf ? "on" : "off",
      },
    ],
  });
  actions.push({
    id: "folds",
    title: m.mobile_list_expand_or_collapse({}, { locale }),
    image: "chevron.up.chevron.down",
    subactions: FOLD_DEPTHS.map(folds =>
      choice(`folds/${folds}`, depthName(folds, locale), view.folds === folds, { folds })
    ),
  });
  return { actions, changes };
}

const VIEW_FIELDS = Object.keys(DEFAULT_VIEW) as (keyof SessionView)[];

export interface SessionViewMenuProps {
  view: SessionView;
  choices: SessionViewChoices;
  onViewChange(change: Partial<SessionView>): void;
  /** The list shows only the always-on agents. */
  shelf: boolean;
  onShelfChange(shelf: boolean): void;
}

export function SessionViewMenu({
  view: chosen,
  choices,
  onViewChange,
  shelf,
  onShelfChange,
}: SessionViewMenuProps) {
  const locale = useLocale();
  const view = appliedView(chosen, choices);
  const changed = VIEW_FIELDS.some(field => view[field] !== DEFAULT_VIEW[field]);
  const { actions, changes } = viewMenu(view, choices, shelf, locale);
  return (
    <MenuView
      title={m.mobile_list_view_options({}, { locale })}
      actions={actions}
      onPressAction={({ nativeEvent }) => {
        if (nativeEvent.event === SHELF_ACTION) {
          haptic("selection");
          onShelfChange(!shelf);
          return;
        }
        const change = changes.get(nativeEvent.event);
        if (!change) return;
        haptic("selection");
        onViewChange(change);
      }}
    >
      <SessionMenuTrigger
        icon={Settings2}
        color={changed ? "brand" : "foreground"}
        label={
          changed
            ? m.mobile_list_view_options_changed({}, { locale })
            : m.mobile_list_view_options({}, { locale })
        }
      />
    </MenuView>
  );
}
