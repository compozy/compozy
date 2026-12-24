import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { useAgentInstancesState } from "@/systems/agent";
import type { ReactNode } from "react";

import { Eyebrow } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { ComputerTag } from "@/systems/computers";

import { useSessionCatalog } from "../../hooks/use-session-catalog";
import { useSessionListAlwaysOnDrawer } from "../../hooks/use-session-list-always-on-drawer";
import { useSessionListContextThreads } from "../../hooks/use-subagent-context-sessions";
import {
  alwaysOnReadUnreported,
  topAlwaysOnDrawerTarget,
  type AlwaysOnDrawerTarget,
} from "../../lib/always-on-drawer-target";
import type { SessionListViewModel } from "../../hooks/session-list-view-types";
import type { SessionListGroupSpec } from "../../lib/session-list-groups";
import { sessionListGroupFilters } from "../../lib/session-list-groups";
import { SESSION_LIST_MIN_THREADS } from "../../lib/session-list-view-helpers";
import { SessionListBadgeContext } from "../../lib/session-list-row-badge";
import type { SessionListTarget } from "../../types";
import { AlwaysOnScopeRow } from "../always-on/always-on-signals";
import { SessionListAlwaysOnDrawerToggle } from "./session-list-always-on-drawer-toggle";
import type { GroupRowProps } from "./session-list-group-body";
import { AlwaysOnReadStatus, GroupLoadFailure, GroupPager } from "./session-list-group-note";
import { SessionGroupRowsSkeleton } from "./session-list-skeleton";
import { SessionListThreadList } from "./session-list-thread-list";

/** What a drawer's rows need from their list; a drawer block creates nothing. */
export type DrawerRowProps = Omit<GroupRowProps, "onNewSession">;

/**
 * The open drawer's rows: the always-on threads of its scope (`instance_threads=only`), mains with
 * their descendants nested by the list's hierarchy, in the list's order, paged like a group body. A
 * failed read shows the group's read-error notice; the header count stays from the instance read
 * (EC-4).
 */
export function SessionListAlwaysOnDrawerBlock({
  id,
  target,
  testId,
  view,
  ...rows
}: DrawerRowProps & { id: string; target: AlwaysOnDrawerTarget; testId: string }) {
  const catalog = useSessionCatalog(
    target.scope,
    {
      ...sessionListGroupFilters(view, { pair: null }),
      instance_threads: "only",
    },
    true,
    {
      facets: false,
      lens: target.lens,
      computerId: target.computerId,
      matchedWorkspaceIds: target.matchedWorkspaceIds,
      minThreads: SESSION_LIST_MIN_THREADS,
    }
  );
  const { threads } = useSessionListContextThreads(catalog.sessions, {
    search: view.search ?? "",
    shelf: view.shelf,
    filtering: view.filtering,
  });
  const remote = isRemoteComputerId(target.computerId);
  const select = (session: SessionListTarget) =>
    rows.onSelectSession(remote ? { ...session, computerId: target.computerId } : session);
  let body: ReactNode;
  if (catalog.failed && catalog.sessions.length === 0) {
    body = <GroupLoadFailure retryTestId={`${testId}-retry`} onRetry={catalog.retry} />;
  } else if (catalog.loading) {
    body = <SessionGroupRowsSkeleton />;
  } else {
    body = (
      <>
        <SessionListThreadList
          {...rows}
          threads={threads}
          ownerOf={view.aggregate ? view.ownerOf : undefined}
          onSelectSession={select}
          readOnly={view.readOnly === true}
          emptyMessage={null}
        />
        <GroupPager catalog={catalog} />
      </>
    );
  }
  return (
    <div className="pl-2.5" data-testid={testId} id={id}>
      {body}
    </div>
  );
}

interface AlwaysOnReadFallbackProps {
  /** One computer's view: its placement, computer and folds. */
  view: Pick<SessionListViewModel, "alwaysOnPlacement" | "computerId" | "collapsedGroupKeys">;
  /** That computer's groups, never another computer's. */
  groups: readonly SessionListGroupSpec[];
  loading?: boolean;
  testId: string;
}

/**
 * A grouped list's read notice for a read state no shown group reports (#2471): a failed read
 * with no group shown, or a profile whose project group is hidden (no rows, no read resident), so
 * no drawer or strip says that agents whose threads the list leaves out could not be read.
 * Mounted only under Drawer or Strip, the placements that leave those threads out; Retry rereads
 * every profile. Each computer reads and reports only its own.
 */
export function SessionListAlwaysOnReadFallback(props: AlwaysOnReadFallbackProps) {
  const placement = props.view.alwaysOnPlacement;
  if (placement !== "drawer" && placement !== "strip") return null;
  return <SessionListAlwaysOnReadFallbackNotice {...props} />;
}

function SessionListAlwaysOnReadFallbackNotice({
  view,
  groups,
  loading = false,
  testId,
}: AlwaysOnReadFallbackProps) {
  const remote = isRemoteComputerId(view.computerId);
  const read = useAgentInstancesState(remote ? view.computerId : undefined);
  const unreported =
    read.settled && !loading && alwaysOnReadUnreported(groups, view.collapsedGroupKeys, read);
  return <AlwaysOnReadStatus failure={unreported ? { retry: read.retry } : null} testId={testId} />;
}

/**
 * A headerless list's one drawer or strip (US-006 AC-1): flat lists and Together flat, at the top
 * of the list, holding the agents in view. A drawer's open flag is remembered per list scope,
 * closed by default.
 */
export function SessionListAlwaysOnTop({
  rows,
  computerName,
}: {
  rows: DrawerRowProps;
  /** Names the computer in Together, where several drawers or strips stack. */
  computerName?: string;
}) {
  const { view } = rows;
  if (view.scope == null) return null;
  if (view.alwaysOnPlacement === "strip") {
    return (
      <AlwaysOnScopeRow
        view={view}
        target={topAlwaysOnDrawerTarget(view)}
        onOpenSession={rows.onSelectSession}
        currentSessionId={rows.currentSessionId}
        label={computerName ? <ComputerTag bare name={computerName} /> : undefined}
        className="px-3 pb-2"
      />
    );
  }
  // Inline (and a suspended placement, which renders Inline) mounts no always-on read (US-002).
  if (view.alwaysOnPlacement !== "drawer") return null;
  return <SessionListAlwaysOnTopDrawer rows={rows} computerName={computerName} />;
}

function SessionListAlwaysOnTopDrawer({
  rows,
  computerName,
}: {
  rows: DrawerRowProps;
  computerName?: string;
}) {
  const locale = useLocale();
  const { view } = rows;
  const target = topAlwaysOnDrawerTarget(view);
  const remote = isRemoteComputerId(view.computerId);
  const testId = `${rows.testIdPrefix}-top${remote ? `-${view.computerId}` : ""}`;
  const drawer = useSessionListAlwaysOnDrawer(view, target, rows.currentSessionId);
  // Mounted with the drawer placement, so a read failure only fills its status text.
  const status = (
    <AlwaysOnReadStatus
      failure={drawer?.failure ?? drawer?.unread}
      testId={`${testId}-always-on-drawer-read`}
    />
  );
  if (!drawer || drawer.failure) return status;
  return (
    <>
      {status}
      <section data-slot="always-on-top-drawer">
        <div className="flex min-h-7 items-center gap-1.5 ps-2">
          <Eyebrow className="min-w-0 flex-1 truncate text-subtle">
            {m.session_sidebar_always_on_agents({}, { locale })}
          </Eyebrow>
          {computerName ? <ComputerTag bare name={computerName} /> : null}
          <SessionListAlwaysOnDrawerToggle {...drawer} testId={`${testId}-always-on-drawer`} />
        </div>
        {drawer.open ? (
          <SessionListBadgeContext value={view.badgeOf}>
            <SessionListAlwaysOnDrawerBlock
              {...rows}
              id={drawer.controlsId}
              target={target}
              testId={`${testId}-always-on-drawer-block`}
            />
          </SessionListBadgeContext>
        ) : null}
      </section>
    </>
  );
}
