import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Ban, TriangleAlert } from "@compozy/ui/icons";
import { use, type ReactNode } from "react";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { useProfileReadScope } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import { SessionListGroupSelectionContext } from "../../contexts/session-list-group-selection-context-value";
import { type ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import { useSessionListGroupMatches } from "../../hooks/use-session-list-group-matches";
import { usePublishSessionListGroupRows } from "../../hooks/use-session-list-group-rows";
import { useSessionListTogetherFlatPages } from "../../hooks/use-session-list-together-flat-pages";
import type { SessionRowSelection } from "../../hooks/use-session-selection";
import {
  SessionListComputerContext,
  sessionComputerReadable,
} from "../../lib/session-list-computer";
import { computerWorkspaceBadgeIdentity } from "../../lib/session-list-computer-filter";
import { matchedSessionListGroups } from "../../lib/session-list-group-matches";
import type { SessionListGroupSpec } from "../../lib/session-list-groups";
import { SessionListBadgeContext } from "../../lib/session-list-row-badge";
import { togetherSourceView } from "../../lib/session-list-together-view";
import { threadVisibleOrder } from "../../lib/session-list-threads";
import { useSessionListContextThreads } from "../../hooks/use-subagent-context-sessions";
import {
  buildTogetherComputerMap,
  buildTogetherProfileGroups,
  buildTogetherProjectGroups,
} from "../../lib/session-list-together";
import { sessionComputerOf } from "../../lib/session-row-ref";
import { shelfLocationSessions } from "../../lib/session-list-shelf-location";
import type { SessionPayload } from "../../types";
import {
  SessionListAlwaysOnReadFallback,
  SessionListAlwaysOnTop,
} from "./session-list-always-on-placement";
import { SessionListComputerNote } from "./session-list-computer-note";
import type { GroupRowProps } from "./session-list-group-body";
import { SessionListGroupSection } from "./session-list-groups";
import { SessionListRemoteFooter } from "./session-list-remote-body";
import { SessionListSkeleton } from "./session-list-skeleton";
import { SessionListShelfLocation } from "./session-list-shelf-location";
import { SessionListThreadList } from "./session-list-thread-list";

function TogetherGroupList({
  groups: listedGroups,
  sources,
  emptyMessage,
  ...props
}: GroupRowProps & {
  groups: readonly SessionListGroupSpec[];
  sources: readonly ComputerSessionsSource[];
  emptyMessage: ReactNode;
}) {
  const locale = useLocale();
  const { view } = props;
  const { matches, settled } = useSessionListGroupMatches(listedGroups, view);
  const groups = matchedSessionListGroups(listedGroups, matches);
  const sourcesById = new Map(sources.map(source => [source.key, source]));
  const connecting = sources.filter(source => source.read === "connecting");
  const failed = sources.flatMap(source =>
    source.read === "denied"
      ? [{ id: source.key, name: source.name, retry: source.retry, denied: true }]
      : source.read === "failed"
        ? [{ id: source.key, name: source.name, retry: source.retry }]
        : []
  );

  return (
    <div className="flex flex-col gap-1" data-testid={`${props.testIdPrefix}-together-groups`}>
      <TogetherAlwaysOnReadFallbacks
        groups={groups}
        sources={sources}
        testIdPrefix={props.testIdPrefix}
        view={view}
      />
      {groups.map((group, index) => {
        const source = sourcesById.get(group.computerId ?? LOCAL_COMPUTER_ID);
        const groupView = source ? togetherSourceView(view, source, locale) : view;
        return (
          <SessionListGroupSection
            key={group.key}
            {...props}
            view={groupView}
            group={group}
            path={[index]}
            readOnly={source ? !source.canOperate : undefined}
          />
        );
      })}
      {groups.length === 0 && settled && connecting.length === 0 && failed.length === 0 ? (
        <TogetherGroupsEmpty message={emptyMessage} />
      ) : null}
      <SessionListRemoteFooter
        failedComputers={failed}
        hasMore={false}
        loadingComputers={connecting.map(source => ({ id: source.key, name: source.name }))}
        loadingMore={false}
        onLoadMore={() => undefined}
        testIdPrefix={props.testIdPrefix}
      />
    </div>
  );
}

function TogetherGroupsEmpty({ message }: { message: ReactNode }) {
  // A search brings its own paragraph; a sentence is centered in the empty list.
  if (typeof message !== "string") return message;
  return <p className="px-3 py-8 text-center text-small-body text-muted-foreground">{message}</p>;
}

/**
 * One list-level always-on read notice per answered computer (#2471), over that computer's own
 * read and groups, so a computer never reports another's state.
 */
function TogetherAlwaysOnReadFallbacks({
  groups,
  sources,
  testIdPrefix,
  view,
}: {
  groups: readonly SessionListGroupSpec[];
  sources: readonly ComputerSessionsSource[];
  testIdPrefix: string;
  view: GroupRowProps["view"];
}) {
  const locale = useLocale();
  return sources.map(source =>
    source.read === "ok" ? (
      <SessionListAlwaysOnReadFallback
        key={source.key}
        view={togetherSourceView(view, source, locale)}
        groups={groups.filter(group => (group.computerId ?? LOCAL_COMPUTER_ID) === source.key)}
        testId={`${testIdPrefix}-${source.key}-always-on-read`}
      />
    ) : null
  );
}

/**
 * Together + Project (`F6`, `N3`): one group per `(computer, project)` built from per-computer
 * facets. Each header carries the computer's mark in the chevron cell at rest and names the
 * computer after the project. Failed and connecting computers sit inline below.
 */
export function SessionListTogetherProjectGroups(
  props: GroupRowProps & {
    sources: readonly ComputerSessionsSource[];
    emptyMessage: ReactNode;
  }
) {
  const locale = useLocale();
  const profile = useProfileReadScope();
  const groups = buildTogetherProjectGroups(props.sources, profile.params, locale);
  return <TogetherGroupList {...props} groups={groups} />;
}

/**
 * Together + Profile (`Opus 3`, `Astra 9`): one group per `(computer, profile)` built from
 * per-computer facets, with computer marks and names in each header.
 */
export function SessionListTogetherProfileGroups(
  props: GroupRowProps & {
    sources: readonly ComputerSessionsSource[];
    scope: DataScope | null;
    emptyMessage: ReactNode;
  }
) {
  const { scope, ...rest } = props;
  const groups = buildTogetherProfileGroups(props.sources, scope ?? { kind: "all" });
  return <TogetherGroupList {...rest} groups={groups} />;
}

function togetherBadgeResolver(answeredSources: readonly ComputerSessionsSource[], locale: Locale) {
  const namesByComputer = new Map<ComputerId, ReadonlyMap<string, string>>(
    answeredSources.map(source => [
      source.key,
      new Map(source.workspaces.map(workspace => [workspace.id, workspace.name])),
    ])
  );
  return (session: SessionPayload) => {
    const computerId = sessionComputerOf(session) ?? LOCAL_COMPUTER_ID;
    const names = namesByComputer.get(computerId) ?? new Map<string, string>();
    return computerWorkspaceBadgeIdentity(session.workspace_id, names, locale, {
      isRemote: isRemoteComputerId(computerId),
    });
  };
}

/**
 * Together + None (`F6`, `O1`, `O2`, `S10`): one merged flat list across answered computers,
 * ordered by the window sort with remote computer labels and per-computer project badges.
 * Continuation pages live in computer-scoped paged TanStack queries so invalidations and
 * 15s polling cover every loaded page (`Opus 7`, `Astra 14`).
 */
export function SessionListTogetherFlatBody({
  sources,
  scope,
  view,
  selection,
  emptyMessage,
  ...rows
}: Omit<GroupRowProps, "onNewSession"> & {
  sources: readonly ComputerSessionsSource[];
  scope: DataScope | null;
  selection?: SessionRowSelection;
  emptyMessage: ReactNode;
}) {
  const locale = useLocale();

  const {
    answeredSources,
    entries,
    rows: merged,
    initialLoading,
    loadingMore,
    nextToLoad,
    handleLoadMore,
    failed,
    denied,
  } = useSessionListTogetherFlatPages({ sources, scope, view });

  const mergedSessions = merged.map(row => row.session);
  const writable = new Set(sources.flatMap(source => (source.canOperate ? [source.key] : [])));
  const selectable = merged.flatMap(row => (writable.has(row.computerId) ? [row.session] : []));
  const contextInput = { search: view.search ?? "", shelf: view.shelf, filtering: view.filtering };
  const { threads: selectionThreads } = useSessionListContextThreads(selectable, contextInput);
  const { threads } = useSessionListContextThreads(mergedSessions, contextInput);
  const groupSelection = use(SessionListGroupSelectionContext);
  usePublishSessionListGroupRows(groupSelection?.rows, "together-flat", {
    rank: "0000",
    sessions: selectable,
    visibleOrder: threadVisibleOrder(selectionThreads, rows.collapsedThreads),
    pair: null,
  });

  const computerMap = buildTogetherComputerMap(entries);
  const badgeOf = view.allProjects ? togetherBadgeResolver(answeredSources, locale) : undefined;

  const connecting = sources.filter(source => source.read === "connecting");
  const uncountedNames = [...failed.map(item => item.name), ...denied.map(item => item.name)];

  if (initialLoading && merged.length === 0)
    return <SessionListSkeleton showLocation={Boolean(badgeOf)} />;

  return (
    <div className="flex flex-col gap-1" data-testid={`${rows.testIdPrefix}-together-flat`}>
      {sources.map(source =>
        source.read === "ok" ? (
          <SessionListAlwaysOnTop
            key={source.key}
            computerName={sources.length > 1 ? source.name : undefined}
            rows={{ ...rows, view: togetherSourceView(view, source, locale) }}
          />
        ) : null
      )}
      <SessionListComputerContext value={computerMap}>
        <SessionListBadgeContext value={badgeOf}>
          <SessionListShelfLocation
            shelf={view.shelf}
            // Every rendered row, context parents included, reads its folder segment.
            sessions={shelfLocationSessions(threads)}
            badgeOf={badgeOf}
            readable={session => sessionComputerReadable(computerMap, session)}
          >
            <SessionListThreadList
              collapsedThreads={rows.collapsedThreads}
              currentSessionId={rows.currentSessionId}
              emptyMessage={
                connecting.length === 0 && failed.length === 0 && denied.length === 0
                  ? emptyMessage
                  : null
              }
              onSelectSession={rows.onSelectSession}
              onThreadBranchChange={rows.onThreadBranchChange}
              ownerOf={view.aggregate ? view.ownerOf : undefined}
              selection={selection}
              sessionActions={rows.sessionActions}
              subagentThreads={rows.subagentThreads}
              testIdPrefix={rows.testIdPrefix}
              threads={threads}
            />
          </SessionListShelfLocation>
        </SessionListBadgeContext>
      </SessionListComputerContext>
      {denied.map(item => (
        <SessionListComputerNote
          key={`denied:${item.specKey}`}
          icon={Ban}
          testId={`${rows.testIdPrefix}-together-flat-denied`}
          tone="warning"
        >
          {m.session_sidebar_access_to_sessions_on({}, { locale })} {item.name}{" "}
          {m.session_sidebar_was_denied_its_rows_are_hidden_from_this({}, { locale })}
        </SessionListComputerNote>
      ))}
      {uncountedNames.length > 0 && merged.length > 0 ? (
        <SessionListComputerNote
          icon={TriangleAlert}
          testId={`${rows.testIdPrefix}-together-flat-uncounted`}
        >
          {m.session_sidebar_partial_results_not_included({}, { locale })}{" "}
          {uncountedNames.join(", ")}
        </SessionListComputerNote>
      ) : null}
      <SessionListRemoteFooter
        failedComputers={failed}
        hasMore={nextToLoad !== null}
        loadingComputers={connecting.map(source => ({ id: source.key, name: source.name }))}
        loadingMore={loadingMore}
        loadMoreLabel={
          nextToLoad
            ? m.session_sidebar_load_more_from_computer_name(
                { computer_name: nextToLoad.computerName },
                { locale }
              )
            : undefined
        }
        onLoadMore={handleLoadMore}
        testIdPrefix={rows.testIdPrefix}
      />
    </div>
  );
}
