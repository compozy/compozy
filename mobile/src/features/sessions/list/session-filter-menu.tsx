import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import { MenuView, type MenuAction } from "@expo/ui/community/menu";
import ListFilter from "lucide-react-native/icons/list-filter";

import { haptic } from "@/lib/haptics";
import { pluralForm } from "@/lib/plural";

import type { FilterGroup, FilterOption } from "./session-filter-options";
import {
  NO_FILTER,
  anyModel,
  facetChoice,
  filterCount,
  isLabelFacet,
  matchFilter,
  providerName,
  toggleAutomation,
  toggleFilter,
  toggleUnlabeled,
  type FilterFacet,
  type LabelFacet,
  type SessionListFilter,
} from "./session-list-filter";
import { SessionMenuTrigger } from "./session-menu-trigger";

const FACET_SYMBOL = {
  computer: "desktopcomputer",
  type: "square.stack.3d.up",
  agent: "person.crop.circle",
  model: "cpu",
  project: "folder",
} as const satisfies Record<Exclude<FilterFacet, LabelFacet>, string>;

interface FilterMenu {
  actions: MenuAction[];
  /** The filter after each action. */
  next: ReadonlyMap<string, SessionListFilter>;
}

/**
 * The filter as a native menu: one submenu for each facet, the automation runs, then "Clear
 * filters". A submenu starts with "is" and "is not".
 */
function filterMenu(
  groups: readonly FilterGroup[],
  filter: SessionListFilter,
  locale: Locale
): FilterMenu {
  const next = new Map<string, SessionListFilter>();
  const choice = (id: string, title: string, on: boolean, after: SessionListFilter): MenuAction => {
    next.set(id, after);
    return { id, title, state: on ? "on" : "off" };
  };

  const matchSection = ({ facet, title, match, negatable }: FilterGroup): MenuAction[] =>
    negatable
      ? [
          {
            id: `${facet}/match`,
            title,
            displayInline: true,
            subactions: [
              choice(
                `${facet}/is`,
                m.mobile_list_is({}, { locale }),
                match === "is",
                matchFilter(filter, facet, "is")
              ),
              choice(
                `${facet}/is_not`,
                m.mobile_list_is_not({}, { locale }),
                match === "is_not",
                matchFilter(filter, facet, "is_not")
              ),
            ],
          },
        ]
      : [];

  const valueAction = (facet: FilterFacet, { value, name }: FilterOption): MenuAction =>
    choice(
      `${facet}/value/${value}`,
      name,
      facetChoice(filter, facet).values.includes(value),
      toggleFilter(filter, facet, value)
    );

  /** One submenu for each provider. Its first choice takes every model. */
  const modelActions = ({ facet, options }: FilterGroup): MenuAction[] => {
    const providers = [...new Set(options.flatMap(({ provider }) => provider ?? []))];
    return providers.map(provider => ({
      id: `${facet}/provider/${provider}`,
      title: providerName(provider),
      subactions: options
        .filter(option => option.provider === provider)
        .map(option =>
          valueAction(
            facet,
            option.value === anyModel(provider)
              ? { ...option, name: m.mobile_list_all_models({}, { locale }) }
              : option
          )
        ),
    }));
  };

  const values = (group: FilterGroup): MenuAction[] => [
    ...matchSection(group),
    ...(group.facet === "model"
      ? modelActions(group)
      : group.options.map(option => valueAction(group.facet, option))),
  ];

  const labelGroups = groups.filter(({ facet }) => isLabelFacet(facet));
  const labels = (): MenuAction[] => {
    if (labelGroups.length === 0) return [];
    const noLabels = choice(
      "unlabeled",
      m.mobile_list_no_labels({}, { locale }),
      filter.unlabeled,
      toggleUnlabeled(filter)
    );
    const submenus = labelGroups.map((group): MenuAction => ({
      id: group.facet,
      title: group.title,
      subactions: values(group),
    }));
    return [
      {
        id: "labels",
        title: m.mobile_list_labels({}, { locale }),
        image: "tag",
        subactions: [
          noLabels,
          // Without a second group, its labels need no submenu.
          ...(labelGroups.length > 1 ? submenus : labelGroups.flatMap(values)),
        ],
      },
    ];
  };
  const facetActions = (keep: (facet: FilterFacet) => boolean): MenuAction[] =>
    groups.flatMap((group): MenuAction[] => {
      const { facet, title } = group;
      if (isLabelFacet(facet) || !keep(facet)) return [];
      return [{ id: facet, title, image: FACET_SYMBOL[facet], subactions: values(group) }];
    });

  const actions = [
    ...facetActions(facet => facet === "computer"),
    ...labels(),
    ...facetActions(facet => facet !== "computer"),
    choice(
      "automation",
      m.mobile_list_automation_runs({}, { locale }),
      filter.automation,
      toggleAutomation(filter)
    ),
  ];
  if (filterCount(filter) > 0) {
    next.set("clear", NO_FILTER);
    actions.push({
      id: "clear",
      title: m.mobile_list_clear_filters({}, { locale }),
      image: "xmark",
    });
  }
  return { actions, next };
}

function filterLabel(count: number, locale: Locale): string {
  if (count === 0) return m.mobile_list_filter({}, { locale });
  return pluralForm(count, locale) === "one"
    ? m.mobile_list_filter_applied_one({ count }, { locale })
    : m.mobile_list_filter_applied_other({ count }, { locale });
}

export interface SessionFilterMenuProps {
  groups: readonly FilterGroup[];
  filter: SessionListFilter;
  onFilterChange(filter: SessionListFilter): void;
}

export function SessionFilterMenu({ groups, filter, onFilterChange }: SessionFilterMenuProps) {
  const locale = useLocale();
  const count = filterCount(filter);
  const { actions, next } = filterMenu(groups, filter, locale);
  return (
    <MenuView
      title={m.mobile_list_filter({}, { locale })}
      actions={actions}
      onPressAction={({ nativeEvent }) => {
        const after = next.get(nativeEvent.event);
        if (!after) return;
        haptic("selection");
        onFilterChange(after);
      }}
    >
      <SessionMenuTrigger icon={ListFilter} label={filterLabel(count, locale)} count={count} />
    </MenuView>
  );
}
