import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import SquarePen from "lucide-react-native/icons/square-pen";
import { View } from "react-native";

import { IconButton } from "@/components/ui";

import { SessionFilterMenu, type SessionFilterMenuProps } from "./session-filter-menu";
import { SessionViewMenu, type SessionViewMenuProps } from "./session-view-menu";

export interface SessionsHeaderActionsProps extends SessionFilterMenuProps, SessionViewMenuProps {
  /** The list has sessions to filter and to order. */
  ready: boolean;
  onNewSession(): void;
}

/** Header of the list: the view options, the filter, and "New session". */
export function SessionsHeaderActions({
  ready,
  groups,
  filter,
  onFilterChange,
  view,
  choices,
  onViewChange,
  shelf,
  onShelfChange,
  onNewSession,
}: SessionsHeaderActionsProps) {
  const locale = useLocale();
  return (
    <View className="flex-row items-center gap-0.5">
      {ready && (
        <>
          <SessionViewMenu
            view={view}
            choices={choices}
            onViewChange={onViewChange}
            shelf={shelf}
            onShelfChange={onShelfChange}
          />
          <SessionFilterMenu groups={groups} filter={filter} onFilterChange={onFilterChange} />
        </>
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
