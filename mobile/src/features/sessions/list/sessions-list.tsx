import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import { AnimatedLegendList } from "@legendapp/list/reanimated";
import { useMemo, useState } from "react";
import { ActivityIndicator, RefreshControl, ScrollView, View } from "react-native";
import { Easing, LinearTransition } from "react-native-reanimated";

import { SectionHeader } from "@/components/ui";
import { useThemeColor } from "@/theme/use-theme-color";

import { SessionFilterStrip } from "./session-filter-strip";
import {
  NO_FILTER,
  filterGroups,
  filteredComputers,
  sessionMatcher,
  type FilterFacet,
  type SessionListFilter,
} from "./session-list-filter";
import {
  NO_FOLDS,
  sessionListItems,
  toggleMore,
  toggleThread,
  type SessionFolds,
  type SessionListItem,
} from "./session-list-items";
import type { SessionsListState } from "./session-list-model";
import type { SessionAction } from "./session-menu";
import { MoreChildrenRow, SessionRow } from "./session-row";
import { listedSessions, sessionSections, type ListedSession } from "./session-threads";
import { SessionsEmpty } from "./sessions-empty";

export interface SessionsListProps {
  state: SessionsListState;
  filter?: SessionListFilter;
  /** Text of the search field. */
  search?: string;
  /** The computers look for more matches than the phone holds. */
  searching?: boolean;
  /** Reference time for relative times. */
  now: Date;
  refreshing?: boolean;
  /** An older page is on its way. */
  loadingMore?: boolean;
  initialFolds?: SessionFolds;
  onRefresh?(): void;
  onEndReached?(): void;
  onOpen?(row: ListedSession): void;
  /** Long press on a row. */
  onMenu?(row: ListedSession): void;
  onAction?(action: SessionAction, row: ListedSession): void;
  onToggleFilter?(facet: FilterFacet, value: string): void;
  onClearFilter?(): void;
  onNewSession?(): void;
  onShowComputers?(): void;
}

const LIST_STYLE = { flex: 1 } as const;
const CONTENT_PADDING = { paddingBottom: 32 } as const;
/** Rows move to their new place when a thread folds or a session changes its section. */
const MOVE = LinearTransition.duration(180).easing(Easing.bezier(0.22, 1, 0.36, 1));

/** The sessions of every computer, in threads, with what needs the user first. */
export function SessionsList(props: SessionsListProps) {
  const { state, filter = NO_FILTER, search = "", now, refreshing = false } = props;
  const { loadingMore = false, searching = false, initialFolds = NO_FOLDS } = props;
  const { onRefresh, onEndReached } = props;
  const locale = useLocale();
  const [folds, setFolds] = useState(initialFolds);
  const background = useThemeColor("background");
  const spinner = useThemeColor("muted-foreground");
  const items = useMemo(() => {
    if (state.status !== "ready") return [];
    const listed = listedSessions(filteredComputers(state.computers, filter), now, locale);
    const matches = sessionMatcher(filter, search, locale);
    return sessionListItems(sessionSections(listed, matches, locale), folds);
  }, [state, filter, search, now, folds, locale]);
  const groups = useMemo(
    () => (state.status === "ready" ? filterGroups(state.computers, filter, locale) : []),
    [state, filter, locale]
  );
  const refreshControl = onRefresh ? (
    <RefreshControl
      refreshing={refreshing}
      onRefresh={onRefresh}
      tintColor={spinner}
      colors={[spinner]}
    />
  ) : undefined;
  const strip = (
    <SessionFilterStrip
      groups={groups}
      filter={filter}
      onToggleFilter={props.onToggleFilter}
      onClearFilter={props.onClearFilter}
    />
  );

  if (items.length === 0) {
    return (
      <ScrollView
        className="flex-1 bg-background"
        contentInsetAdjustmentBehavior="automatic"
        keyboardShouldPersistTaps="handled"
        keyboardDismissMode="on-drag"
        contentContainerClassName="grow pb-8"
        refreshControl={refreshControl}
      >
        {strip}
        <SessionsEmpty
          state={state}
          filter={filter}
          search={search}
          searching={searching}
          now={now}
          refreshing={refreshing}
          onRefresh={onRefresh}
          onClearFilter={props.onClearFilter}
          onNewSession={props.onNewSession}
          onShowComputers={props.onShowComputers}
        />
      </ScrollView>
    );
  }

  const renderItem = ({ item }: { item: SessionListItem }) => {
    if (item.kind === "header") return <SectionHeader title={item.title} count={item.count} />;
    if (item.kind === "more") {
      return (
        <MoreChildrenRow
          hidden={item.hidden}
          onPress={() => setFolds(current => toggleMore(current, item.threadKey))}
        />
      );
    }
    return (
      <SessionRow
        row={item.row}
        now={now}
        child={item.child}
        branch={item.branch}
        onOpen={props.onOpen}
        onMenu={props.onMenu}
        onAction={props.onAction}
        onToggle={() => setFolds(current => toggleThread(current, item.threadKey))}
      />
    );
  };

  return (
    <AnimatedLegendList
      style={[LIST_STYLE, { backgroundColor: background }]}
      contentContainerStyle={CONTENT_PADDING}
      contentInsetAdjustmentBehavior="automatic"
      keyboardShouldPersistTaps="handled"
      keyboardDismissMode="on-drag"
      data={items}
      extraData={now}
      keyExtractor={item => item.key}
      getItemType={item => item.kind}
      estimatedItemSize={66}
      itemLayoutAnimation={MOVE}
      renderItem={renderItem}
      refreshControl={refreshControl}
      onEndReached={onEndReached}
      onEndReachedThreshold={0.5}
      ListHeaderComponent={strip}
      ListFooterComponent={
        loadingMore || searching ? (
          <View
            className="py-5"
            accessible
            accessibilityLabel={
              loadingMore
                ? m.mobile_list_loading_more_sessions({}, { locale })
                : m.mobile_list_searching_sessions({}, { locale })
            }
          >
            <ActivityIndicator color={spinner} />
          </View>
        ) : null
      }
    />
  );
}
