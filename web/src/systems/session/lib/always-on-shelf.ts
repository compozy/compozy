import type { AgentInstancePayload } from "@/systems/agent";
import type { ComputerRead } from "@/systems/computers";
import { isArchived, type ProfilePayload } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import { alwaysOnSignal, type AlwaysOnScopeSignal } from "./always-on-scope";

/** The first release whose catalog honors `kind=always_on` (#2237). */
const ALWAYS_ON_KIND_SINCE = [0, 8, 6] as const;

/**
 * Whether a computer's catalog can list the Always-on shelf. An older daemon ignores an unknown
 * `kind` and would return its whole catalog, so it is never read (spec Key Decisions). A remote
 * computer that reports no version is unknown and is not read; a non-release version (a dev build)
 * is read, and so is a local daemon that reports none.
 */
export function computerReadsAlwaysOnShelf(version: string | undefined, remote = true): boolean {
  const trimmed = version?.trim() ?? "";
  if (trimmed === "") return !remote;
  const match = /^v?(\d+)\.(\d+)\.(\d+)/.exec(trimmed);
  if (!match) return true;
  for (let index = 0; index < ALWAYS_ON_KIND_SINCE.length; index += 1) {
    const part = Number(match[index + 1]);
    if (part !== ALWAYS_ON_KIND_SINCE[index]) return part > ALWAYS_ON_KIND_SINCE[index]!;
  }
  return true;
}

/**
 * The computers in view the Always-on shelf never reads (US-002 EC-2): their daemon cannot serve
 * `kind=always_on`. Every other shelf reads every computer.
 */
export function alwaysOnShelfOmittedSources<
  S extends { isLocal: boolean; computer: { version?: string } },
>(shelf: string, shown: readonly S[]): S[] {
  if (shelf !== "always_on") return [];
  return shown.filter(
    source => !computerReadsAlwaysOnShelf(source.computer.version, !source.isLocal)
  );
}

/**
 * The computers the list reads on its shelf and the ones the Always-on shelf leaves out: the
 * scoped computer, or every computer while several are in view. Off the Always-on shelf, or with
 * no older computer in view, the sources stay as they are.
 */
export function alwaysOnShelfSourceView<
  S extends { key: string; name: string; isLocal: boolean; computer: { version?: string } },
  R extends { sources: readonly S[] },
>(
  shelf: string,
  result: R,
  inView: { scoped: S | null; multiComputerVisible: boolean }
): { result: R; omitted: { id: string; name: string }[] } {
  const shown = inView.scoped ? [inView.scoped] : inView.multiComputerVisible ? result.sources : [];
  const omitted = alwaysOnShelfOmittedSources(shelf, shown);
  if (omitted.length === 0) return { result, omitted: [] };
  const left = new Set(omitted);
  return {
    result: { ...result, sources: result.sources.filter(source => !left.has(source)) },
    omitted: omitted.map(source => ({ id: source.key, name: source.name })),
  };
}

/**
 * One computer's instances inside the list's scope: the focused project (on a remote computer,
 * the workspaces matched to it), User scope, or every scope under All projects.
 */
export function alwaysOnShelfInstances(
  instances: readonly AgentInstancePayload[],
  scope: DataScope | null,
  matchedWorkspaceIds: readonly string[] | null = null
): AgentInstancePayload[] {
  if (scope === null) return [];
  if (scope.kind === "user") return instances.filter(instance => instance.workspace_id === "");
  if (scope.kind === "all") return [...instances];
  const ids = new Set(matchedWorkspaceIds ?? [scope.workspaceId]);
  return instances.filter(instance => ids.has(instance.workspace_id));
}

/**
 * BR-9: the toolbar's count and signal over every computer's agents in scope. A computer whose
 * read is loading, failed, or missed some profiles is `null`: its agents are unknown, so the count
 * stays unknown too rather than reading as a complete smaller one (US-007 EC-4).
 */
export function alwaysOnShelfSignal(
  perComputer: readonly (readonly AgentInstancePayload[] | null)[]
): AlwaysOnScopeSignal | undefined {
  const known: (readonly AgentInstancePayload[])[] = [];
  for (const instances of perComputer) {
    if (instances === null) return undefined;
    known.push(instances);
  }
  return alwaysOnSignal(known.flat());
}

/**
 * One computer's instances, or `null` while they are unknown: no answer yet, a failed read with
 * nothing to show, or profiles the read could not reach.
 */
export function alwaysOnKnownInstances(read: {
  instances?: readonly AgentInstancePayload[];
  unreadProfiles?: readonly string[];
}): readonly AgentInstancePayload[] | null {
  if (!read.instances || (read.unreadProfiles?.length ?? 0) > 0) return null;
  return read.instances;
}

/**
 * A computer's profiles its instance read can reach: an archived profile refuses the read
 * (`profile_archived`), so asking for it would leave the count unknown forever.
 */
export function readableProfileNames(
  rows: readonly ProfilePayload[] | undefined
): string[] | undefined {
  return rows?.flatMap(row => (isArchived(row) ? [] : [row.name]));
}

/**
 * One remote computer's agents in the list's scope for the shelf count, or `null` while unknown:
 * still connecting, its profile list unanswered, or its instance read not complete. A computer the
 * shelf notes instead (offline, refused, failed) counts none, and so does one with no readable
 * profile.
 */
export function alwaysOnRemoteShelfInstances(input: {
  read: ComputerRead;
  profiles: readonly ProfilePayload[] | undefined;
  instances: Parameters<typeof alwaysOnKnownInstances>[0] | undefined;
  scope: DataScope | null;
  matchedWorkspaceIds: readonly string[] | null;
}): readonly AgentInstancePayload[] | null {
  if (input.read === "connecting") return null;
  if (input.read !== "ok") return [];
  const names = readableProfileNames(input.profiles);
  if (!names) return null;
  if (names.length === 0) return [];
  const known = alwaysOnKnownInstances(input.instances ?? {});
  return known && alwaysOnShelfInstances(known, input.scope, input.matchedWorkspaceIds);
}
