import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import { MenuView, type MenuAction } from "@expo/ui/community/menu";
import SlidersHorizontal from "lucide-react-native/icons/sliders-horizontal";
import SquarePen from "lucide-react-native/icons/square-pen";
import { View } from "react-native";

import { Icon, IconButton, Text } from "@/components/ui";
import { haptic } from "@/lib/haptics";
import { pluralForm } from "@/lib/plural";

import {
  filterCount,
  type FilterFacet,
  type FilterGroup,
  type SessionListFilter,
} from "./session-list-filter";

const CLEAR = "clear";

const FACET_SYMBOL = {
  computer: "desktopcomputer",
  project: "folder",
  label: "tag",
  provider: "cpu",
} as const satisfies Record<FilterFacet, string>;

/** The filter as a native menu: one submenu for each facet, then "Clear filters". */
function filterMenu(
  groups: readonly FilterGroup[],
  filter: SessionListFilter,
  locale: Locale
): MenuAction[] {
  const facets = groups.map(({ facet, title, options }): MenuAction => ({
    id: facet,
    title,
    image: FACET_SYMBOL[facet],
    subactions: options.map(({ value, name }) => ({
      id: `${facet}:${value}`,
      title: name,
      state: filter[facet].includes(value) ? "on" : "off",
    })),
  }));
  if (filterCount(filter) === 0) return facets;
  return [
    ...facets,
    { id: CLEAR, title: m.mobile_list_clear_filters({}, { locale }), image: "xmark" },
  ];
}

function filterLabel(count: number, locale: Locale): string {
  if (count === 0) return m.mobile_list_filter({}, { locale });
  return pluralForm(count, locale) === "one"
    ? m.mobile_list_filter_applied_one({ count }, { locale })
    : m.mobile_list_filter_applied_other({ count }, { locale });
}

export interface SessionsHeaderActionsProps {
  groups: readonly FilterGroup[];
  filter: SessionListFilter;
  onToggleFilter(facet: FilterFacet, value: string): void;
  onClearFilter(): void;
  onNewSession(): void;
}

/** Header of the list: the filter and "New session". Without a choice there is no filter. */
export function SessionsHeaderActions({
  groups,
  filter,
  onToggleFilter,
  onClearFilter,
  onNewSession,
}: SessionsHeaderActionsProps) {
  const locale = useLocale();
  const count = filterCount(filter);
  const select = (id: string) => {
    haptic("selection");
    if (id === CLEAR) {
      onClearFilter();
      return;
    }
    // A value can have a colon, and the name of a facet never does.
    const split = id.indexOf(":");
    onToggleFilter(id.slice(0, split) as FilterFacet, id.slice(split + 1));
  };
  return (
    <View className="flex-row items-center gap-0.5">
      {groups.length > 0 && (
        <MenuView
          title={m.mobile_list_filter({}, { locale })}
          actions={filterMenu(groups, filter, locale)}
          onPressAction={({ nativeEvent }) => select(nativeEvent.event)}
        >
          <View
            className="size-11 items-center justify-center"
            accessible
            accessibilityRole="button"
            accessibilityLabel={filterLabel(count, locale)}
          >
            <View className="size-[38px] items-center justify-center rounded-pill bg-surface-2">
              <Icon icon={SlidersHorizontal} size={19} />
            </View>
            {count > 0 && (
              <View className="absolute right-0 top-0 h-[17px] min-w-[17px] items-center justify-center rounded-pill bg-primary px-1">
                <Text variant="count" tone="on-primary" tabular maxFontSizeMultiplier={1}>
                  {count}
                </Text>
              </View>
            )}
          </View>
        </MenuView>
      )}
      <IconButton
        icon={SquarePen}
        label={m.mobile_list_new_session({}, { locale })}
        variant="filled"
        onPress={onNewSession}
      />
    </View>
  );
}
