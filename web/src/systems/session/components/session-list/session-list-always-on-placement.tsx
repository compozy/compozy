import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";
import { useId, type ReactNode } from "react";

import { Eyebrow } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useAgentInstancesState, type AgentInstancePayload } from "@/systems/agent";
import { ComputerTag } from "@/systems/computers";
import { useProfileReadScope, type ProfileScopeParams } from "@/systems/profiles";
import { workspaceSelectorOrAll, type DataScope } from "@/systems/workspace";

import { useSessionCatalog } from "../../hooks/use-session-catalog";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import { useSessionListContextThreads } from "../../hooks/use-subagent-context-sessions";
import { alwaysOnOwnerOf } from "../../lib/always-on-owner";
import { alwaysOnSignal, instancesInScope } from "../../lib/always-on-scope";
import { sessionScopedDetailOptions } from "../../lib/query-options";
import {
  sessionListGroupFilters,
  sessionListGroupTarget,
  type SessionListGroupSpec,
} from "../../lib/session-list-groups";
import { SessionListBadgeContext } from "../../lib/session-list-row-badge";
import type { SessionListTarget } from "../../types";
import { SessionListAlwaysOnDrawerToggle } from "./session-list-always-on-drawer-toggle";
import type { GroupRowProps } from "./session-list-group-body";
import { GroupLoadFailure } from "./session-list-group-note";
import { SessionGroupRowsSkeleton } from "./session-list-skeleton";
import { SessionListThreadList } from "./session-list-thread-list";

/** What a drawer's rows need from their list; a drawer block creates nothing. */
export type DrawerRowProps = Omit<GroupRowProps, "onNewSession">;

/** What one drawer covers: its fold key and the catalog read its open block makes. */
export interface AlwaysOnDrawerTarget {
  key: string;
  scope: DataScope;
  lens: ProfileScopeParams;
  computerId?: ComputerId;
  matchedWorkspaceIds?: readonly string[] | null;
  /** The instances this drawer stands for, from the computer's instance list. */
  select: (instances: readonly AgentInstancePayload[]) => readonly AgentInstancePayload[];
}

export interface AlwaysOnDrawer {
  /** The header toggle; place it after the group toggle and before the `+`. */
  toggle: ReactNode;
  /** The open block of always-on rows, `null` while closed. */
  block: (rows: DrawerRowProps) => ReactNode;
}

/** A project or profile group's drawer target (US-003, US-006 AC-2). */
export function groupAlwaysOnDrawerTarget(group: SessionListGroupSpec): AlwaysOnDrawerTarget {
  const computerId = group.pair?.computerId ?? group.computerId;
  const target = sessionListGroupTarget(group);
  const ownerId = group.owner?.id;
  return {
    key: group.key,
    scope: group.scope,
    lens: group.lens,
    computerId,
    matchedWorkspaceIds: group.matchedWorkspaceIds,
    select: instances =>
      group.kind === "profile"
        ? instances.filter(instance => instance.profile_id === ownerId)
        : target.workspaceId === null
          ? []
          : instancesInScope(instances, target.workspaceId),
  };
}

/**
 * One always-on drawer (US-003, US-004): `null` unless the list renders Drawer and the instance read
 * has answered with at least one non-archived agent here, so no toggle and no `0` show early (EC-1,
 * EC-2). Its open flag follows the group fold key; only its own toggle moves it (BR-6, BR-7).
 */
export function useSessionListAlwaysOnDrawer(
  view: SessionListViewModel,
  target: AlwaysOnDrawerTarget,
  options: { currentSessionId?: string; testId: string }
): AlwaysOnDrawer | null {
  const controlsId = useId();
  const remote = isRemoteComputerId(target.computerId);
  const enabled = view.alwaysOnPlacement === "drawer";
  const read = useAgentInstancesState(remote ? target.computerId : undefined, enabled);
  const instances = target.select(read.instances);
  const agents = alwaysOnSignal(instances);
  const open = view.alwaysOnDrawers?.isOpen(target.key) === true;
  const current = useAlwaysOnCurrent(instances, {
    sessionId: options.currentSessionId,
    computerId: target.computerId,
    enabled: enabled && !open && agents.count > 0,
  });
  if (!enabled || !read.settled || agents.count === 0) return null;
  return {
    toggle: (
      <SessionListAlwaysOnDrawerToggle
        agents={agents}
        open={open}
        current={current}
        onToggle={() => view.alwaysOnDrawers?.toggle(target.key)}
        controlsId={controlsId}
        testId={`${options.testId}-always-on-drawer`}
      />
    ),
    block: rows =>
      open ? (
        <SessionListAlwaysOnDrawerBlock
          {...rows}
          id={controlsId}
          target={target}
          testId={`${options.testId}-always-on-drawer-block`}
        />
      ) : null,
  };
}

/** The open session is one of these agents' main, side chat, child or subagent (US-004 AC-4). */
function useAlwaysOnCurrent(
  instances: readonly AgentInstancePayload[],
  input: { sessionId?: string; computerId?: ComputerId; enabled: boolean }
): boolean {
  const { params } = useProfileReadScope();
  const remote = isRemoteComputerId(input.computerId);
  const id = input.sessionId?.trim() ?? "";
  const isMain = id !== "" && instances.some(instance => instance.main_session_id === id);
  const detail = useQuery(
    sessionScopedDetailOptions(id, remote ? { all_profiles: true } : params, {
      computerId: input.computerId,
      enabled: input.enabled && id !== "" && !isMain,
    })
  ).data;
  if (!input.enabled || id === "") return false;
  return isMain || (detail !== undefined && alwaysOnOwnerOf(instances, detail) !== undefined);
}

/**
 * The open drawer's rows: the always-on threads of its scope (`instance_threads=only`), mains with
 * their descendants nested by the list's hierarchy, in the list's order. A failed read shows the
 * group's read-error notice; the header count stays from the instance read (EC-4).
 */
function SessionListAlwaysOnDrawerBlock({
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
      <SessionListThreadList
        {...rows}
        threads={threads}
        ownerOf={view.aggregate ? view.ownerOf : undefined}
        onSelectSession={select}
        readOnly={view.readOnly === true}
        emptyMessage={null}
      />
    );
  }
  return (
    <div className="pl-2.5" data-testid={testId} id={id}>
      {body}
    </div>
  );
}

/**
 * A headerless list's one drawer (US-006 AC-1): flat lists and Together flat, at the top of the
 * list, holding the agents in view. Its open flag is remembered per list scope, closed by default.
 */
export function SessionListAlwaysOnTopDrawer({
  rows,
  computerName,
}: {
  rows: DrawerRowProps;
  /** Names the computer in Together, where several drawers stack. */
  computerName?: string;
}) {
  const locale = useLocale();
  const { computerId, matchedWorkspaceIds, scope = null } = rows.view;
  const lens: ProfileScopeParams = rows.view.lens ?? { all_profiles: true };
  const remote = isRemoteComputerId(computerId);
  const place = scope ? workspaceSelectorOrAll(scope) : null;
  const drawer = useSessionListAlwaysOnDrawer(
    rows.view,
    {
      // Remote keys carry the computer so sign-out and removal evict them like group folds.
      key: remote ? `project:${computerId}:always-on` : "always-on",
      scope: scope ?? { kind: "all" },
      lens,
      computerId,
      matchedWorkspaceIds,
      select: instances =>
        matchedWorkspaceIds
          ? instances.filter(instance => matchedWorkspaceIds.includes(instance.workspace_id))
          : place === null
            ? instances
            : instancesInScope(instances, place),
    },
    {
      currentSessionId: rows.currentSessionId,
      testId: `${rows.testIdPrefix}-top${remote ? `-${computerId}` : ""}`,
    }
  );
  if (!drawer || scope === null) return null;
  return (
    <section data-slot="always-on-top-drawer">
      <div className="flex min-h-7 items-center gap-1.5 ps-2">
        <Eyebrow className="min-w-0 flex-1 truncate text-subtle">
          {m.session_sidebar_always_on_agents({}, { locale })}
        </Eyebrow>
        {computerName ? <ComputerTag bare name={computerName} /> : null}
        {drawer.toggle}
      </div>
      <SessionListBadgeContext value={rows.view.badgeOf}>
        {drawer.block(rows)}
      </SessionListBadgeContext>
    </section>
  );
}

/** A headerless list's props with its top drawer after the Pinned section (US-006 AC-1). */
export function withAlwaysOnTopDrawer<P extends GroupRowProps & { pinnedSection: ReactNode }>(
  props: P
): P {
  return {
    ...props,
    pinnedSection: (
      <>
        {props.pinnedSection}
        <SessionListAlwaysOnTopDrawer rows={props} />
      </>
    ),
  };
}
