import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import Bot from "lucide-react-native/icons/bot";
import X from "lucide-react-native/icons/x";
import { ScrollView, View } from "react-native";

import { Button, Chip, Icon } from "@/components/ui";

import { filterChips, type FilterGroup } from "./session-filter-options";
import { NO_FILTER, type SessionListFilter } from "./session-list-filter";

export interface SessionFilterStripProps {
  groups: readonly FilterGroup[];
  filter: SessionListFilter;
  onFilterChange?(filter: SessionListFilter): void;
  /** The list shows only the always-on agents. */
  shelf?: boolean;
  onShelfChange?(shelf: boolean): void;
}

/** The shelf and the filter in use, one chip for each value. A tap on a chip removes it. */
export function SessionFilterStrip({
  groups,
  filter,
  onFilterChange,
  shelf = false,
  onShelfChange,
}: SessionFilterStripProps) {
  const locale = useLocale();
  const chips = filterChips(groups, filter, locale);
  if (chips.length === 0 && !shelf) return null;
  const agents = m.mobile_list_always_on_agents({}, { locale });
  return (
    <ScrollView
      horizontal
      showsHorizontalScrollIndicator={false}
      contentContainerClassName="items-center gap-2 px-4 pb-1 pt-2"
    >
      {shelf && (
        <Chip
          label={agents}
          selected
          accessibilityLabel={m.mobile_list_show_all_sessions({}, { locale })}
          leading={<Icon icon={Bot} size={15} color="background" />}
          trailing={<Icon icon={X} size={14} color="background" />}
          onPress={() => onShelfChange?.(false)}
        />
      )}
      {/* react-doctor-disable-next-line react-doctor/rn-no-scrollview-mapped-list -- One chip for each filter value that the user chose. */}
      {chips.map(({ key, label, color, without }) => (
        <Chip
          key={key}
          label={label}
          selected
          accessibilityLabel={m.mobile_list_remove_filter({ name: label }, { locale })}
          leading={
            color ? (
              <View className="size-[7px] rounded-pill" style={{ backgroundColor: color }} />
            ) : undefined
          }
          trailing={<Icon icon={X} size={14} color="background" />}
          onPress={() => onFilterChange?.(without)}
        />
      ))}
      {chips.length > 0 && (
        <Button
          label={m.mobile_list_clear_filters({}, { locale })}
          variant="ghost"
          size="sm"
          onPress={() => onFilterChange?.(NO_FILTER)}
        />
      )}
    </ScrollView>
  );
}
