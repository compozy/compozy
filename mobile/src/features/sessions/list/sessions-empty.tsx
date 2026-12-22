import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import CloudOff from "lucide-react-native/icons/cloud-off";
import MessagesSquare from "lucide-react-native/icons/messages-square";
import Monitor from "lucide-react-native/icons/monitor";
import SearchX from "lucide-react-native/icons/search-x";
import { View } from "react-native";

import { Button, EmptyState, Skeleton } from "@/components/ui";

import { filterCount, filteredComputers, type SessionListFilter } from "./session-list-filter";
import { staleLabelOf, type SessionsListState } from "./session-list-model";
import { SessionRowSkeleton } from "./session-row";

export interface SessionsEmptyProps {
  state: SessionsListState;
  filter: SessionListFilter;
  search: string;
  searching: boolean;
  now: Date;
  refreshing: boolean;
  onRefresh?(): void;
  onClearFilter?(): void;
  onNewSession?(): void;
  onShowComputers?(): void;
}

/** What the list shows without a row: loading, a failure, no match, or no session yet. */
export function SessionsEmpty({
  state,
  filter,
  search,
  searching,
  now,
  refreshing,
  onRefresh,
  onClearFilter,
  onNewSession,
  onShowComputers,
}: SessionsEmptyProps) {
  const locale = useLocale();
  if (state.status === "loading" || searching) {
    return (
      <SessionsSkeleton
        label={
          searching
            ? m.mobile_list_searching_sessions({}, { locale })
            : m.mobile_list_loading_sessions({}, { locale })
        }
      />
    );
  }
  if (state.status === "error") {
    return (
      <EmptyState
        icon={CloudOff}
        title={m.mobile_list_cant_load_sessions({}, { locale })}
        description={m.mobile_list_cant_reach_compozyos({}, { locale })}
        className="flex-1"
        actions={
          <Button
            label={m.mobile_list_try_again({}, { locale })}
            variant="secondary"
            loading={refreshing}
            onPress={onRefresh}
          />
        }
      />
    );
  }
  if (!state.computers.some(entry => entry.live)) {
    return (
      <EmptyState
        icon={Monitor}
        title={m.mobile_list_no_computer_online({}, { locale })}
        description={m.mobile_list_sessions_show_when({}, { locale })}
        className="flex-1"
        actions={
          <Button
            label={m.mobile_list_see_computers({}, { locale })}
            variant="secondary"
            onPress={onShowComputers}
          />
        }
      />
    );
  }
  const onlyComputer = filterCount(filter) === 1 && filter.computer.length > 0;
  const filtered = filterCount(filter) > 0;
  if (search.trim() !== "" || (filtered && !onlyComputer)) {
    return (
      <EmptyState
        icon={SearchX}
        title={
          filtered
            ? m.mobile_list_no_sessions_match_filters({}, { locale })
            : m.mobile_list_no_sessions_match({}, { locale })
        }
        description={filtered ? m.mobile_list_remove_a_filter({}, { locale }) : undefined}
        className="flex-1"
        actions={
          filtered ? (
            <Button
              label={m.mobile_list_clear_filters({}, { locale })}
              variant="secondary"
              onPress={onClearFilter}
            />
          ) : undefined
        }
      />
    );
  }
  const [chosen] = onlyComputer ? filteredComputers(state.computers, filter) : [];
  const staleLabel = chosen && staleLabelOf(chosen, now, locale);
  if (chosen && staleLabel) {
    return (
      <EmptyState
        icon={Monitor}
        title={chosen.computer.computer.name}
        description={staleLabel}
        className="flex-1"
        actions={
          <Button
            label={m.mobile_list_see_computers({}, { locale })}
            variant="secondary"
            onPress={onShowComputers}
          />
        }
      />
    );
  }
  return (
    <EmptyState
      icon={MessagesSquare}
      title={m.mobile_list_no_sessions_yet({}, { locale })}
      description={
        onlyComputer
          ? m.mobile_list_start_on_this_computer({}, { locale })
          : m.mobile_list_start_on_a_computer({}, { locale })
      }
      className="flex-1"
      actions={<Button label={m.mobile_list_new_session({}, { locale })} onPress={onNewSession} />}
    />
  );
}

function SessionsSkeleton({ label }: { label: string }) {
  return (
    <View accessible accessibilityLabel={label} accessibilityState={{ busy: true }}>
      <SkeletonHeader />
      <SessionRowSkeleton wide chips />
      <SessionRowSkeleton />
      <SkeletonHeader />
      <SessionRowSkeleton />
      <SessionRowSkeleton wide />
      <SessionRowSkeleton chips />
      <SkeletonHeader />
      <SessionRowSkeleton wide />
      <SessionRowSkeleton />
    </View>
  );
}

function SkeletonHeader() {
  return (
    <View className="flex-row px-4 pb-2 pt-5">
      <Skeleton className="h-3 w-20 rounded-xs" />
    </View>
  );
}
