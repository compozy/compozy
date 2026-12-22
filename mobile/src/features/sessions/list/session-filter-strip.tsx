import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import X from "lucide-react-native/icons/x";
import { ScrollView, View } from "react-native";

import { Button, Chip, Icon } from "@/components/ui";

import type { FilterFacet, FilterGroup, SessionListFilter } from "./session-list-filter";

export interface SessionFilterStripProps {
  groups: readonly FilterGroup[];
  filter: SessionListFilter;
  onToggleFilter?(facet: FilterFacet, value: string): void;
  onClearFilter?(): void;
}

/** The filter in use, one chip for each value. A tap on a chip removes it. */
export function SessionFilterStrip({
  groups,
  filter,
  onToggleFilter,
  onClearFilter,
}: SessionFilterStripProps) {
  const locale = useLocale();
  const chosen = groups.flatMap(({ facet, options }) => {
    const active = new Set(filter[facet]);
    return options.filter(({ value }) => active.has(value)).map(option => ({ facet, ...option }));
  });
  if (chosen.length === 0) return null;
  return (
    <ScrollView
      horizontal
      showsHorizontalScrollIndicator={false}
      contentContainerClassName="items-center gap-2 px-4 pb-1 pt-2"
    >
      {/* react-doctor-disable-next-line react-doctor/rn-no-scrollview-mapped-list -- One chip for each filter value that the user chose. */}
      {chosen.map(({ facet, value, name, color }) => (
        <Chip
          key={`${facet}:${value}`}
          label={name}
          selected
          accessibilityLabel={m.mobile_list_remove_filter({ name }, { locale })}
          leading={
            color ? (
              <View className="size-[7px] rounded-pill" style={{ backgroundColor: color }} />
            ) : undefined
          }
          trailing={<Icon icon={X} size={14} color="background" />}
          onPress={() => onToggleFilter?.(facet, value)}
        />
      ))}
      <Button
        label={m.mobile_list_clear_filters({}, { locale })}
        variant="ghost"
        size="sm"
        onPress={onClearFilter}
      />
    </ScrollView>
  );
}
