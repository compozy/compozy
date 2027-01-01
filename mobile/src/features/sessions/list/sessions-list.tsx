import * as m from "@compozy/i18n/messages/mobile_list";
import * as sidebar from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { AnimatedLegendList } from "@legendapp/list/reanimated";
import { memo, useMemo } from "react";
import { ActivityIndicator, RefreshControl, ScrollView, View } from "react-native";
import { Easing, LinearTransition } from "react-native-reanimated";

import { Text } from "@/components/ui";
import type { ComputerSnapshot } from "@/data/types";
import { useStableHandler } from "@/lib/use-stable-handler";
import { useThemeColor } from "@/theme/use-theme-color";

import { isEqual } from "../share-equal";
import { listsAgents } from "./session-agent-rows";
import { SessionAgentStrip } from "./session-agent-strip";
import { SessionFilterStrip } from "./session-filter-strip";
import { filterGroups } from "./session-filter-options";
import { SessionGroupHeader } from "./session-group-header";
import {
  NO_FILTER,
  filteredComputers,
  sessionMatcher,
  withoutFacet,
  type SessionListFilter,
} from "./session-list-filter";
import {
  DEFAULT_FOLDS,
  sessionListItems,
  toggleFold,
  toggleMore,
  type SessionFolds,
  type SessionListItem,
} from "./session-list-items";
import type { SessionsListState } from "./session-list-model";
import type { SessionAction } from "./session-menu";
import { MoreChildrenRow, SessionRow, type SessionRowProps } from "./session-row";
import { sessionLayout } from "./session-sections";
import type { ListedSession } from "./session-threads";
import { DEFAULT_VIEW, type SessionView } from "./session-view";
import { SessionsEmpty } from "./sessions-empty";

export interface SessionsListProps {
  state: SessionsListState;
  blockedComputer?: ComputerSnapshot;
  view?: SessionView;
  folds?: SessionFolds;
  filter?: SessionListFilter;
  /** Text of the search field. */
  search?: string;
  /** Shows only the always-on agents. */
  shelf?: boolean;
  /** The computers look for more matches than the phone holds. */
  searching?: boolean;
  /** Reference time for relative times. */
  now: Date;
  refreshing?: boolean;
  /** An older page is on its way. */
  loadingMore?: boolean;
  onRefresh?(): void;
  onEndReached?(): void;
  onOpen?(row: ListedSession): void;
  /** Long press on a row. */
  onMenu?(row: ListedSession): void;
  onAction?(action: SessionAction, row: ListedSession): void;
  onFilterChange?(filter: SessionListFilter): void;
  onShelfChange?(shelf: boolean): void;
  onFoldsChange?(folds: SessionFolds): void;
  onNewSession?(): void;
  onShowComputers?(): void;
}

const LIST_STYLE = { flex: 1 } as const;
const CONTENT_PADDING = { paddingBottom: 32 } as const;
/** Rows move to their new place when a thread folds or a session changes its section. */
const MOVE = LinearTransition.duration(180).easing(Easing.bezier(0.22, 1, 0.36, 1));

type SessionItemData = Extract<SessionListItem, { kind: "session" }>;

interface SessionItemProps extends Pick<SessionRowProps, "now" | "onOpen" | "onMenu" | "onAction"> {
  item: SessionItemData;
  onToggle(item: SessionItemData): void;
}

/** A row draws again only when its session, its thread, or the time changed, not after each read. */
const SessionItem = memo(function SessionItem({ item, onToggle, ...props }: SessionItemProps) {
  return (
    <SessionRow
      {...props}
      row={item.row}
      child={item.child}
      branch={item.branch}
      onToggle={() => onToggle(item)}
    />
  );
}, isEqual);

/** The sessions of every computer, in threads, in the order and the groups of the view. */
export function SessionsList(props: SessionsListProps) {
  const { state, filter = NO_FILTER, search = "", now, refreshing = false } = props;
  const { loadingMore = false, searching = false, shelf = false } = props;
  const { view = DEFAULT_VIEW, folds = DEFAULT_FOLDS } = props;
  const { blockedComputer } = props;
  const { onRefresh, onEndReached, onFoldsChange } = props;
  const locale = useLocale();
  const background = useThemeColor("background");
  const spinner = useThemeColor("muted-foreground");
  const typed = search.trim() !== "";
  const computers = useMemo(
    () =>
      state.status === "ready" && !blockedComputer
        ? filteredComputers(state.computers, filter)
        : [],
    [state, filter, blockedComputer]
  );
  const sections = useMemo(() => {
    // The shelf already is one type, so the type of the filter does not apply to it.
    const match = sessionMatcher(shelf ? withoutFacet(filter, "type") : filter, search, locale);
    return sessionLayout({ computers, match, view, shelf, searching: typed, now, locale });
  }, [computers, filter, search, typed, view, shelf, now, locale]);
  const items = useMemo(() => sessionListItems(sections, folds, typed), [sections, folds, typed]);
  const groups = useMemo(() => {
    if (state.status !== "ready" && !blockedComputer) return [];
    const computers = state.status === "ready" ? state.computers : [];
    return filterGroups(computers, filter, locale, blockedComputer);
  }, [state, filter, locale, blockedComputer]);
  const openRow = useStableHandler((row: ListedSession) => props.onOpen?.(row));
  const showMenu = useStableHandler((row: ListedSession) => props.onMenu?.(row));
  const act = useStableHandler((action: SessionAction, row: ListedSession) =>
    props.onAction?.(action, row)
  );
  const toggleThread = useStableHandler(({ threadKey, branch }: SessionItemData) =>
    onFoldsChange?.(toggleFold(folds, threadKey, branch?.open === true))
  );
  const refreshControl = onRefresh ? (
    <RefreshControl
      refreshing={refreshing}
      onRefresh={onRefresh}
      tintColor={spinner}
      colors={[spinner]}
    />
  ) : undefined;
  const older = shelf ? computers.filter(entry => entry.live && !listsAgents(entry)) : [];
  const strip = (
    <>
      <SessionFilterStrip
        groups={groups}
        filter={filter}
        onFilterChange={props.onFilterChange}
        shelf={shelf}
        onShelfChange={props.onShelfChange}
      />
      {older.map(({ computer: { computer } }) => (
        <Text key={computer.id} variant="meta" tone="muted" className="px-4 py-2">
          {`${computer.name} ${sidebar.session_sidebar_always_on_shelf_older_computer({}, { locale })}`}
        </Text>
      ))}
    </>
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
          blockedComputer={blockedComputer}
          filter={filter}
          search={search}
          searching={searching}
          shelf={shelf}
          onShelfChange={props.onShelfChange}
          onFilterChange={props.onFilterChange}
          now={now}
          refreshing={refreshing}
          onRefresh={onRefresh}
          onClearFilter={() => props.onFilterChange?.(NO_FILTER)}
          onNewSession={props.onNewSession}
          onShowComputers={props.onShowComputers}
        />
      </ScrollView>
    );
  }

  const renderItem = ({ item }: { item: SessionListItem }) => {
    if (item.kind === "header") {
      const { section, open } = item;
      return (
        <SessionGroupHeader
          item={item}
          onToggle={() => onFoldsChange?.(toggleFold(folds, section.key, open === true))}
        />
      );
    }
    if (item.kind === "agents") {
      return (
        <SessionAgentStrip
          rows={item.rows}
          now={now}
          onOpen={openRow}
          onMenu={props.onMenu && showMenu}
        />
      );
    }
    if (item.kind === "more") {
      return (
        <MoreChildrenRow
          hidden={item.hidden}
          onPress={() => onFoldsChange?.(toggleMore(folds, item.threadKey))}
        />
      );
    }
    return (
      <SessionItem
        item={item}
        now={now}
        onOpen={openRow}
        onMenu={props.onMenu && showMenu}
        onAction={act}
        onToggle={toggleThread}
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
