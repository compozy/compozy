import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import Bot from "lucide-react-native/icons/bot";
import CloudOff from "lucide-react-native/icons/cloud-off";
import MessagesSquare from "lucide-react-native/icons/messages-square";
import Monitor from "lucide-react-native/icons/monitor";
import SearchX from "lucide-react-native/icons/search-x";
import { View } from "react-native";

import { Button, EmptyState, Skeleton } from "@/components/ui";
import type { ComputerSnapshot } from "@/data/types";

import { presentComputerStatus } from "../../computers/computer-status";
import {
  ALL_PROFILES,
  chosenProfile,
  facetChoice,
  filterCount,
  filteredComputers,
  toggleFilter,
  type SessionListFilter,
} from "./session-list-filter";
import { staleLabelOf, type ComputerSessions, type SessionsListState } from "./session-list-model";
import { DEFAULT_PROFILE } from "./session-profiles";
import { SessionRowSkeleton } from "./session-row";

export interface SessionsEmptyProps {
  state: SessionsListState;
  blockedComputer?: ComputerSnapshot;
  filter: SessionListFilter;
  search: string;
  searching: boolean;
  /** The list shows only the always-on agents. */
  shelf?: boolean;
  now: Date;
  refreshing: boolean;
  onRefresh?(): void;
  onClearFilter?(): void;
  onFilterChange?(filter: SessionListFilter): void;
  onShelfChange?(shelf: boolean): void;
  onNewSession?(): void;
  onShowComputers?(): void;
}

/** What the list shows without a row: loading, a failure, no match, or no session yet. */
export function SessionsEmpty({
  blockedComputer,
  refreshing,
  onRefresh,
  ...props
}: SessionsEmptyProps) {
  const locale = useLocale();
  const { state, searching, now, onShowComputers } = props;
  if (blockedComputer) {
    return (
      <ComputersEmpty
        title={blockedComputer.computer.name}
        description={presentComputerStatus(blockedComputer, now, locale).line}
        onShowComputers={onShowComputers}
      />
    );
  }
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
  return <NoRow {...props} computers={state.computers} />;
}

/** The computers answered, or none of them is online, and no row matches. */
function NoRow({
  computers,
  filter,
  search,
  shelf = false,
  now,
  onClearFilter,
  onFilterChange,
  onShelfChange,
  onNewSession,
  onShowComputers,
}: Omit<
  SessionsEmptyProps,
  "state" | "blockedComputer" | "searching" | "refreshing" | "onRefresh"
> & { computers: readonly ComputerSessions[] }) {
  const locale = useLocale();
  const profile = chosenProfile(filter);
  // Automation runs and "All profiles" only add sessions.
  const count = filterCount(filter) - Number(filter.automation) - Number(profile === null);
  if (!computers.some(entry => entry.live)) {
    return (
      <OfflineSessions
        computers={filteredComputers(computers, filter)}
        filtered={count > 0}
        onClearFilter={onClearFilter}
        onShowComputers={onShowComputers}
      />
    );
  }
  const onlyComputer = count === 1 && facetChoice(filter, "computer").values.length > 0;
  if (search.trim() !== "" || (count > 0 && !onlyComputer)) {
    return <NoMatch filtered={count > 0} onClearFilter={onClearFilter} />;
  }
  if (shelf) return <NoAgent onShowAll={() => onShelfChange?.(false)} />;
  if (profile === DEFAULT_PROFILE && hasOtherProfiles(computers, filter)) {
    const showAll = () => onFilterChange?.(toggleFilter(filter, "profile", ALL_PROFILES));
    return <OtherProfiles onShowAll={showAll} />;
  }
  const stale = onlyComputer ? staleComputer(computers, filter, now, locale) : null;
  if (stale) return <ComputersEmpty {...stale} onShowComputers={onShowComputers} />;
  return <NoSessionYet onlyComputer={onlyComputer} onNewSession={onNewSession} />;
}

function hasOtherProfiles(computers: readonly ComputerSessions[], filter: SessionListFilter) {
  return filteredComputers(computers, filter).some(
    ({ profiles = [], moreProfiles = false }) =>
      moreProfiles || profiles.some(name => name !== DEFAULT_PROFILE)
  );
}

/** Only cached rows on the selected computers can explain a filter mismatch while offline. */
function OfflineSessions({
  computers,
  filtered,
  onClearFilter,
  onShowComputers,
}: Pick<SessionsEmptyProps, "onClearFilter" | "onShowComputers"> & {
  computers: readonly ComputerSessions[];
  filtered: boolean;
}) {
  const locale = useLocale();
  if (filtered && computers.some(entry => entry.sessions.length > 0)) {
    return <NoMatch filtered onClearFilter={onClearFilter} />;
  }
  return (
    <ComputersEmpty
      title={m.mobile_list_no_computer_online({}, { locale })}
      description={m.mobile_list_sessions_show_when({}, { locale })}
      onShowComputers={onShowComputers}
    />
  );
}

/** The one chosen computer, when it does not answer now. */
function staleComputer(
  computers: readonly ComputerSessions[],
  filter: SessionListFilter,
  now: Date,
  locale: Locale
) {
  const [chosen] = filteredComputers(computers, filter);
  const description = chosen && staleLabelOf(chosen, now, locale);
  return chosen && description ? { title: chosen.computer.computer.name, description } : null;
}

/** No computer that the list shows answers now. */
function ComputersEmpty({
  title,
  description,
  onShowComputers,
}: Pick<SessionsEmptyProps, "onShowComputers"> & { title: string; description: string }) {
  const locale = useLocale();
  return (
    <EmptyState
      icon={Monitor}
      title={title}
      description={description}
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

function NoMatch({
  filtered,
  onClearFilter,
}: Pick<SessionsEmptyProps, "onClearFilter"> & { filtered: boolean }) {
  const locale = useLocale();
  if (!filtered) {
    return (
      <EmptyState
        icon={SearchX}
        title={m.mobile_list_no_sessions_match({}, { locale })}
        className="flex-1"
      />
    );
  }
  return (
    <EmptyState
      icon={SearchX}
      title={m.mobile_list_no_sessions_match_filters({}, { locale })}
      description={m.mobile_list_remove_a_filter({}, { locale })}
      className="flex-1"
      actions={
        <Button
          label={m.mobile_list_clear_filters({}, { locale })}
          variant="secondary"
          onPress={onClearFilter}
        />
      }
    />
  );
}

/** The shelf has no agent on the computers and the profile in view. */
function NoAgent({ onShowAll }: { onShowAll(): void }) {
  const locale = useLocale();
  return (
    <EmptyState
      icon={Bot}
      title={m.mobile_list_no_always_on_agents({}, { locale })}
      className="flex-1"
      actions={
        <Button
          label={m.mobile_list_show_all_sessions({}, { locale })}
          variant="secondary"
          onPress={onShowAll}
        />
      }
    />
  );
}

/** Every session belongs to a profile that the list leaves out. */
function OtherProfiles({ onShowAll }: { onShowAll(): void }) {
  const locale = useLocale();
  return (
    <EmptyState
      icon={MessagesSquare}
      title={m.mobile_list_no_default_profile_sessions({}, { locale })}
      description={m.mobile_list_sessions_in_other_profiles({}, { locale })}
      className="flex-1"
      actions={
        <Button
          label={m.mobile_list_show_all_profiles({}, { locale })}
          variant="secondary"
          onPress={onShowAll}
        />
      }
    />
  );
}

function NoSessionYet({
  onlyComputer,
  onNewSession,
}: Pick<SessionsEmptyProps, "onNewSession"> & { onlyComputer: boolean }) {
  const locale = useLocale();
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
