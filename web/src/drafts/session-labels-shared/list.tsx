import { useId, useState, type ReactNode } from "react";
import { Button, Empty, Pill, SearchInput, TreeBranch, TreeBranchNode } from "@compozy/ui";
import { Laptop, MessagesSquare, Monitor, Pin } from "@compozy/ui/icons";
import { AgentIdentityCatalogContext } from "@/systems/agent/lib/agent-identity-context";
import { SessionListBranchToggle } from "@/systems/session/components/session-list/session-list-branch-toggle";
import { SessionListSubagentRow } from "@/systems/session/components/session-list/session-list-subagent-row";
import { subagentCounts } from "@/systems/session/components/subagents/subagent-format";
import {
  childSessionSignalState,
  childSessionSummary,
} from "@/systems/session/lib/session-hierarchy";
import { hasRunningDescendant } from "@/systems/session/lib/session-running";
import { sessionThreadSegment } from "@/systems/session/lib/session-thread-branch";
import { agentCatalog } from "@/systems/session/mocks/session-list-declutter-fixtures";
import { SessionListToolbar } from "@/systems/session/components/session-list/session-list-toolbar";
import { SessionListTotals } from "@/systems/session/components/session-list/session-list-totals";
import { SessionListRowView } from "@/systems/session/components/session-list/session-list-row-view";
import { SessionListGroupToggle } from "@/systems/session/components/session-list/session-list-group-toggle";
import { SessionListSkeleton } from "@/systems/session/components/session-list/session-list-skeleton";
import {
  SESSION_BRANCH_FRAME,
  SESSION_BRANCH_NODE_FRAME,
} from "@/systems/session/components/session-list/session-list-row-frame";
import { SessionListLocationContext } from "@/systems/session/lib/session-row-location";
import {
  SESSION_ENTRY_PRELOAD_FIXTURE,
  sessionLifecycleActionsFixture,
} from "@/systems/session/mocks/session-row-fixtures";
import { boardRuntimeFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";
import {
  computerName,
  labelSubagent,
  machines,
} from "@/systems/session/mocks/session-labels.fixtures";
import {
  assigned,
  facetFor,
  facets,
  flatten,
  sections,
  sortThreads,
  toggle,
  type Machine,
  type Tree,
} from "./model";
import { useLabels } from "./workbench";
import { BulkBar, Marks, RowContext, RowMenu } from "./actions";
import { FilterChips, FilterMenu, ViewOptions } from "./controls";

const actions = sessionLifecycleActionsFixture();
const identities = agentCatalog();
const readAgents = () => identities;

function Branch({ node }: { node: Tree }) {
  const { s, patch, branch, open, selection, canEdit } = useLabels();
  const branchId = useId();
  const { row, children, context } = node;
  const disclosure = branch(row.id, context);
  const enabled = canEdit(row.computer) && !context;
  const parent = s.rows.find(r => r.id === row.parent);
  const labels = assigned(row, s.books[row.computer]);
  const sessions = children.filter(child => !child.row.roster);
  const direct = sessions.map(child => child.row.session);
  const agents = children.flatMap(child => (child.row.roster ? [labelSubagent(child.row)] : []));
  const counts = agents.length ? subagentCounts(agents) : null;
  const rosterOpen = s.openRosters.includes(row.id);
  const segment = sessionThreadSegment({
    hasChildren: direct.length > 0,
    hasSubagents: counts !== null,
    collapsed: !disclosure.expanded,
    subagentsOpen: disclosure.expanded && (rosterOpen || (context && !direct.length)),
  });
  return (
    <>
      <SessionListBranchToggle
        session={row.session}
        childCount={direct.length}
        childSignal={segment === "children" ? null : childSessionSignalState(direct)}
        childSummary={childSessionSummary(direct)}
        subagentCounts={counts}
        branchId={branchId}
        testIdPrefix="session-labels"
        segment={segment}
        onChange={next => {
          if (!!next !== disclosure.expanded) disclosure.toggle();
          if ((next === "subagents") !== rosterOpen)
            patch({ openRosters: toggle(s.openRosters, row.id) });
        }}
        render={({ activity, trailing }) => (
          <SessionListRowView
            session={row.session}
            sessionActions={actions}
            runtime={boardRuntimeFixture(row.session)}
            preloadHandlers={SESSION_ENTRY_PRELOAD_FIXTURE}
            testIdPrefix="session-labels"
            current={s.current === row.id}
            onSelect={() => open(row.id)}
            selection={enabled ? selection : undefined}
            contextRow={context}
            showActions={enabled}
            inheritsProject={!!parent && !node.pin}
            archiveShelf={s.shelf === "archive"}
            rowActions={<RowMenu row={row} />}
            wrapRow={element => <RowContext row={row}>{element}</RowContext>}
            descendantsRunning={Boolean(counts?.live) || hasRunningDescendant(row.session, direct)}
            activity={activity}
            trailing={trailing}
            modelAccessory={
              node.pin && parent ? (
                <Button
                  size="xs"
                  variant="quiet"
                  className="relative z-10 ms-auto min-w-0 truncate"
                  onClick={() => open(parent.id)}
                >
                  In {parent.session.name}
                </Button>
              ) : labels.length ? (
                <Marks row={row} editable={!context} layout="inline" />
              ) : null
            }
          />
        )}
      />
      {children.length > 0 && (
        <div id={branchId} hidden={!segment}>
          {segment && (
            <TreeBranch className={SESSION_BRANCH_FRAME}>
              {segment === "subagents"
                ? agents.map(agent => (
                    <SessionListSubagentRow
                      key={agent.id}
                      subagent={agent}
                      current={s.current === agent.child_session_id}
                      onOpen={() => open(agent.child_session_id)}
                    />
                  ))
                : sessions.map(child => (
                    <TreeBranchNode className={SESSION_BRANCH_NODE_FRAME} key={child.row.id}>
                      <Branch node={child} />
                    </TreeBranchNode>
                  ))}
            </TreeBranch>
          )}
        </div>
      )}
    </>
  );
}

function Page({ nodes }: { nodes: Tree[] }) {
  const [limit, setLimit] = useState(8);
  return (
    <>
      {nodes.slice(0, limit).map(node => (
        <Branch key={node.row.id} node={node} />
      ))}
      {nodes.length > limit && (
        <Button
          className="my-2 w-full"
          variant="quiet"
          size="sm"
          onClick={() => setLimit(limit + 8)}
        >
          Load more · {nodes.length - limit} left
        </Button>
      )}
    </>
  );
}

function LabelListSection({
  id,
  title,
  nodes,
  children,
  icon,
}: {
  id: string;
  title: string;
  nodes: Tree[];
  children?: ReactNode;
  icon?: ReactNode;
}) {
  const { s, patch } = useLabels();
  if (!nodes.length) return null;
  const collapsed = s.folded.includes("all") ? !s.folded.includes(id) : s.folded.includes(id);
  const live = nodes.filter(n => !(s.offline && n.row.computer === "omarchy"));
  const count = (status: string) =>
    live.filter(n =>
      flatten([n]).some(child => !child.context && child.row.session.board_column === status)
    ).length;
  return (
    <section className="min-w-0">
      <div className="flex min-w-0 items-center pr-1">
        <SessionListGroupToggle
          identity={
            <span className="truncate text-small-body font-medium text-muted-foreground">
              {title}
            </span>
          }
          title={title}
          collapsed={collapsed}
          sectionIcon={icon}
          leading={{
            needsYou: count("needs_you"),
            working: count("working"),
            slot: "session-group",
          }}
          count={live.length === 0 ? null : live.length}
          onToggle={() => patch({ folded: toggle(s.folded, id) })}
        />
      </div>
      {!collapsed && (children ?? <Page nodes={nodes} />)}
    </section>
  );
}

function Partition({ nodes, host }: { nodes: Tree[]; host?: Machine }) {
  const { s, groups } = useLabels();
  const order = host ? facets(s.books, [host]) : groups;
  const find = (key: string) => {
    const g = facetFor(groups, key);
    return g && host ? facetFor(order, g.groups[host] ?? "absent") : g;
  };
  const sorted = sortThreads(nodes, find(s.sort)?.group.id ?? s.sort, order);
  const group = find(s.groupBy);
  const prefix = host ?? "all";
  if (group)
    return sections(sorted, group).map(section => (
      <LabelListSection
        key={section.id}
        id={prefix + group.group.id + section.id}
        title={section.title}
        nodes={section.nodes}
        icon={section.option ? <Pill.Dot color={section.option.label.color} /> : undefined}
      />
    ));
  if (s.groupBy === "project" || s.groupBy === "profile") {
    const key = (node: Tree) =>
      s.groupBy === "project" ? node.row.session.workspace_id : node.row.session.profile_name;
    return [...new Set(sorted.map(key))].map(title => (
      <LabelListSection
        key={title}
        id={prefix + title}
        title={title}
        nodes={sorted.filter(n => key(n) === title)}
      />
    ));
  }
  return <Page nodes={sorted} />;
}

export function SessionSearch() {
  const { s, patch } = useLabels();
  return (
    <SearchInput
      id="session-search"
      aria-label="Search sessions"
      value={s.query}
      onChange={query => patch({ query, selected: [], hiddenContext: [] })}
      placeholder="Search sessions…"
      containerClassName="w-full min-w-0"
      kbd="/"
    />
  );
}
export function NothingFound() {
  const { s, clear } = useLabels();
  const filtered = !!s.query || s.filters.length > 0 || s.project;
  return (
    <Empty
      icon={MessagesSquare}
      title={filtered ? "No sessions match these filters" : "No sessions here yet"}
      size="compact"
      fill={false}
      className="px-4 py-10"
      action={
        filtered ? (
          <Button size="sm" variant="outline" onClick={clear}>
            Clear filters
          </Button>
        ) : undefined
      }
    />
  );
}

function resolveSessionRailCounts(
  visible: ReturnType<typeof useLabels>["visible"],
  offline: boolean
) {
  const counted = visible.filter(
    n => !n.context && !n.row.roster && !(offline && n.row.computer === "omarchy")
  );
  const needsYou = counted.filter(n => n.row.session.board_column === "needs_you").length;
  const working = counted.filter(n => n.row.session.board_column === "working").length;
  return { needsYou, working, idle: counted.length - needsYou - working };
}

function SessionRailBody({
  separate,
  pinned,
  standard,
  hasVisible,
}: {
  separate: boolean;
  pinned: ReturnType<typeof useLabels>["pinned"];
  standard: ReturnType<typeof useLabels>["standard"];
  hasVisible: boolean;
}) {
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto px-2 pb-4">
      <AgentIdentityCatalogContext value={readAgents}>
        <SessionListLocationContext
          value={session => ({
            project: { kind: "project", name: session.workspace_id ?? "User" },
            sessionFolder: session.id === "login" ? "Authentication" : undefined,
          })}
        >
          <LabelListSection
            id="pinned"
            title="Pinned"
            nodes={pinned}
            icon={<Pin className="size-3.5 text-subtle" />}
          />
          {separate ? (
            machines.map(host => {
              const nodes = standard.filter(n => n.row.computer === host);
              return (
                <LabelListSection
                  key={host}
                  id={host}
                  nodes={nodes}
                  title={computerName(host)}
                  icon={
                    host === "local" ? (
                      <Laptop className="size-3.5 text-subtle" />
                    ) : (
                      <Monitor className="size-3.5 text-subtle" />
                    )
                  }
                >
                  <Partition nodes={nodes} host={host} />
                </LabelListSection>
              );
            })
          ) : (
            <Partition nodes={standard} />
          )}
          {!hasVisible && <NothingFound />}
        </SessionListLocationContext>
      </AgentIdentityCatalogContext>
    </div>
  );
}

export function SessionRail() {
  const { s, rows, patch, pinned, standard, visible, canEdit } = useLabels();
  const separate = s.scope === "all" && !s.together;
  const totals = resolveSessionRailCounts(visible, s.offline);
  const foldAll = s.folded.includes("all")
    ? "collapsed"
    : s.expanded.length
      ? "expanded"
      : "groups";
  const pinnedCount = s.shelf === "active" || s.shelf === "pinned" ? pinned.length : undefined;
  const canCreate = canEdit(s.scope === "omarchy" ? "omarchy" : "local");
  return (
    <aside
      aria-label="Sessions"
      className="@container/sessions flex h-full min-h-0 w-full min-w-0 flex-col overflow-hidden bg-canvas"
    >
      {s.selected.length ? (
        <BulkBar />
      ) : (
        <SessionListToolbar
          shelf={s.shelf}
          onShelfChange={shelf => patch({ shelf, selected: [], hiddenContext: [] })}
          laterCount={rows.filter(r => r.shelf === "later").length}
          pinnedCount={pinnedCount}
          testIdPrefix="labels"
          sort="created"
          onSortChange={sort => patch({ sort })}
          groupBy="none"
          groupByOptions={["none", "project", "profile"]}
          onGroupByChange={groupBy => patch({ groupBy })}
          showEmptyProjects={false}
          onShowEmptyProjectsChange={() => undefined}
          filter={<FilterMenu />}
          viewOptions={<ViewOptions />}
          foldAll={foldAll}
          onFoldAllChange={mode =>
            patch({
              folded: mode === "collapsed" ? ["all"] : [],
              hiddenContext: mode === "collapsed" ? rows.map(r => r.id) : [],
              expanded: mode === "expanded" ? rows.map(r => r.id) : [],
              openRosters: [],
            })
          }
          onNewSession={() => patch({ request: { kind: "new", id: "" } })}
          createMenu={canCreate ? undefined : <span className="w-6" />}
        />
      )}
      <div className="px-3 pb-2">
        <SessionSearch />
      </div>
      <FilterChips />
      {s.loading ? (
        <SessionListSkeleton showLocation />
      ) : (
        <SessionRailBody
          separate={separate}
          pinned={pinned}
          standard={standard}
          hasVisible={visible.length > 0}
        />
      )}
      {!s.loading && (
        <SessionListTotals
          totals={totals}
          testIdPrefix="labels"
          uncountedNames={s.offline && s.scope !== "local" ? ["omarchy"] : undefined}
        />
      )}
    </aside>
  );
}
