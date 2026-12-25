import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import {
  isRemoteComputerId,
  LOCAL_COMPUTER_ID,
  normalizeComputerId,
  type ComputerId,
} from "@/lib/computer-scope";
import { useComputerWorkspaces } from "@/systems/computers";
import { useProfileReadScope, useProfiles } from "@/systems/profiles";
import {
  destinationCopy,
  USER_SCOPE_SELECTOR,
  useActiveWorkspace,
  type FocusedDataScope,
  type DataScope,
  type WorkspacePayload,
} from "@/systems/workspace";

import {
  prefillSessionProject,
  readLastSessionProject,
  sessionProfileOptions,
  sessionProjectOptions,
  sessionTargetScope,
  type SessionTargetOption,
} from "../lib/session-create-target";
import type { SessionCreateTargetSeed } from "../stores/session-create-store";

/** Where a new session lands: the bounded destination, or the inline picks (ADR-003). */
export interface SessionCreateTarget {
  /** All projects is on: the Project picker is shown. */
  projectAxis: boolean;
  /**
   * Outside All projects, the opening named another project (a project's own menu): that project
   * is the target instead of the menubar destination, without a picker.
   */
  namedProject: boolean;
  /**
   * The opening named a project the catalog does not list (yet, or anymore): the target stays
   * unresolved and creation is blocked rather than falling back to the menubar destination.
   */
  namedProjectUnresolved: boolean;
  /** All profiles is on: the Profile picker is shown. */
  profileAxis: boolean;
  projectOptions: SessionTargetOption[];
  /** Picker value: a workspace id or `@user`; `null` outside All projects. */
  projectValue: string | null;
  profileOptions: SessionTargetOption[];
  profile: string;
  /** The session's scope; `null` while no target is known. */
  scope: FocusedDataScope | null;
  /** The project workspace the session runs in; `undefined` for User. */
  workspace: WorkspacePayload | undefined;
  /** Display name of the target project ("User" outside any project). */
  projectLabel: string;
  selectProject(value: string): void;
  selectProfile(value: string): void;
}

interface Picks {
  seed: SessionCreateTargetSeed;
  open: boolean;
  computerId: ComputerId;
  project: string | null;
  profile: string | null;
}

function buildTargetProjection({
  locale,
  activeProjectWorkspaces,
  activeBreadthMode,
  activePending,
  activeDataScope,
  remoteWorkspaces,
  isRemote,
  profileAggregate,
  profileDestination,
  profilesData,
  current,
  focusedBinding,
}: {
  locale: Locale;
  activeProjectWorkspaces: readonly WorkspacePayload[];
  activeBreadthMode: string;
  activePending: boolean;
  activeDataScope: DataScope | null;
  remoteWorkspaces: readonly WorkspacePayload[] | undefined;
  isRemote: boolean;
  profileAggregate: boolean;
  profileDestination: string;
  profilesData: Parameters<typeof sessionProfileOptions>[0];
  current: Picks;
  focusedBinding: string | null | undefined;
}) {
  const projectWorkspaces = isRemote
    ? (remoteWorkspaces ?? []).filter(workspace => !workspace.archived_at)
    : activeProjectWorkspaces;
  const projectAxis = isRemote ? true : activeBreadthMode === "all" && !activePending;
  const profileAxis = !isRemote && profileAggregate;
  const projectOptions = projectAxis ? sessionProjectOptions(projectWorkspaces, locale) : [];
  const projectValue =
    // A named remote project holds only until that computer's project list arrives.
    (isRemote && remoteWorkspaces === undefined ? current.project : null) ??
    resolveProjectPick(
      projectAxis,
      projectOptions,
      current.project,
      isRemote ? null : focusedBinding
    );
  const profileOptions = profileAxis ? sessionProfileOptions(profilesData) : [];
  const profile = isRemote
    ? (current.profile ?? "")
    : resolveProfilePick(profileOptions, current.profile, profileDestination);
  const named = resolveNamedProject(projectAxis, current.project, projectWorkspaces);
  const scope = named.workspace
    ? sessionTargetScope(named.workspace.id)
    : resolveCreateScope(projectValue, isRemote ? null : activeDataScope);
  const workspace = projectWorkspaceOf(scope, projectWorkspaces);

  return {
    projectAxis,
    namedProject: named.workspace !== undefined,
    namedProjectUnresolved: named.unresolved,
    profileAxis,
    projectOptions,
    projectValue,
    profileOptions,
    profile,
    scope,
    workspace,
    projectLabel: workspace?.name ?? destinationCopy(locale).user,
  };
}

/**
 * The create target for one opening of a session surface. Each axis gets a
 * picker only while it is aggregated; a bounded axis is its own target. The
 * store supplies a new seed for each opening, even while the dialog is visible.
 */
export function useSessionCreateTarget({
  focusedBinding,
  seed,
  computerId = LOCAL_COMPUTER_ID,
  open,
}: {
  focusedBinding?: string | null;
  /** The destination the opening surface named; each opening starts its picks from it. */
  seed: SessionCreateTargetSeed;
  /** Target computer selected in Run on; remote targets query that computer's workspaces (UT-081). */
  computerId?: ComputerId;
  open: boolean;
}): SessionCreateTarget {
  const locale = useLocale();
  const active = useActiveWorkspace();
  const profileScope = useProfileReadScope();
  const scopedComputerId = normalizeComputerId(computerId);
  const isRemote = isRemoteComputerId(scopedComputerId);
  const remoteWorkspacesQuery = useComputerWorkspaces(scopedComputerId, open && isRemote);
  const profiles = useProfiles(!isRemote && profileScope.aggregate);
  const opening: Picks = {
    seed,
    open,
    computerId: scopedComputerId,
    project: seed.project,
    profile: seed.profile,
  };
  const [picks, setPicks] = useState<Picks>(opening);
  const current =
    picks.seed === seed && picks.open === open && picks.computerId === scopedComputerId
      ? picks
      : opening;
  if (current !== picks) setPicks(current);

  const projected = buildTargetProjection({
    locale,
    activeProjectWorkspaces: active.projectWorkspaces,
    activeBreadthMode: active.breadthMode,
    activePending: active.pending,
    activeDataScope: active.dataScope,
    remoteWorkspaces: remoteWorkspacesQuery.data,
    isRemote,
    profileAggregate: profileScope.aggregate,
    profileDestination: profileScope.destination,
    profilesData: profiles.data ?? [],
    current,
    focusedBinding,
  });

  return {
    ...projected,
    selectProject: value => setPicks({ ...current, project: value }),
    selectProfile: value => setPicks({ ...current, profile: value }),
  };
}

function resolveProfilePick(
  options: SessionTargetOption[],
  selected: string | null,
  fallback: string
): string {
  return options.find(option => option.value === selected)?.value ?? fallback;
}

/**
 * Outside All projects, the project an opening named (a project's own menu): its workspace once
 * the catalog lists it, else unresolved. The User selector and All projects name none.
 */
function resolveNamedProject(
  projectAxis: boolean,
  project: string | null,
  workspaces: readonly WorkspacePayload[]
): { workspace: WorkspacePayload | undefined; unresolved: boolean } {
  if (projectAxis || !project || project === USER_SCOPE_SELECTOR) {
    return { workspace: undefined, unresolved: false };
  }
  const workspace = workspaces.find(item => item.id === project);
  return { workspace, unresolved: workspace === undefined };
}

function projectWorkspaceOf(
  scope: FocusedDataScope | null,
  workspaces: readonly WorkspacePayload[]
): WorkspacePayload | undefined {
  return scope?.kind === "project"
    ? workspaces.find(item => item.id === scope.workspaceId)
    : undefined;
}

function resolveProjectPick(
  enabled: boolean,
  options: SessionTargetOption[],
  selected: string | null,
  focusedBinding: string | null | undefined
): string | null {
  if (!enabled) return null;
  return (
    options.find(option => option.value === selected)?.value ??
    prefillSessionProject(options, { focusedBinding, lastUsed: readLastSessionProject() })
  );
}

function resolveCreateScope(
  project: string | null,
  focus: DataScope | null
): FocusedDataScope | null {
  if (project !== null) return sessionTargetScope(project);
  return focus && focus.kind !== "all" ? focus : null;
}
