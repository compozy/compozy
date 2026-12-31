import type { Locale } from "@compozy/i18n";
import { foldSearchText, searchTextIncludes } from "@compozy/ui";
import { computerCanOperateSessions } from "@/systems/computers/lib/computer-read";
import type { ComputerDiagnosisPayload, ComputerPayload } from "@/systems/computers/types";
import type { WorkspacePayload } from "@/systems/workspace/types";
import {
  unknownProjectIdentity,
  workspaceBadgeIdentity,
  type WorkspaceBadgeIdentity,
} from "@/systems/workspace/lib/workspace-badge-identity";
import { ownerDataScope } from "@/systems/workspace/lib/destination";

import {
  sessionListSearchPopulation,
  sessionListShelfFilters,
  sessionListShelfPredicate,
  sessionListWorktree,
  type SessionListShelf,
} from "./session-list-shelf";
import { sessionListSubagentsParam } from "./session-list-preferences";
import { isComputerLinkDeniedError } from "./session-unlabeled-catalog-denial";
import type { SessionListFilters, SessionPayload } from "../types";

/** Population filters shared across every computer's facets and list pages (`F5`, `R5`, `R6`). */
export function buildComputerPopulationFilters(options: {
  shelf: SessionListShelf;
  showAutomation: boolean;
  /** The Filter's value facets as query parameters (`sessionListFacetParams`). */
  filterParams?: SessionListFilters;
  search?: string;
  worktreeId?: string;
  excludePinned?: boolean;
}): SessionListFilters {
  const search = options.search?.trim() ?? "";
  const worktree = sessionListWorktree(options.worktreeId, search);
  return sessionListShelfPredicate(options.shelf, {
    subagents: sessionListSubagentsParam(search, options.shelf),
    ...(search ? { q: search, search_fields: "title_agent" as const } : {}),
    ...sessionListShelfFilters(options.shelf, options.showAutomation),
    ...sessionListSearchPopulation(options.shelf, search),
    ...(options.excludePinned && options.shelf === "active" ? { pinned: "exclude" as const } : {}),
    ...(worktree ? { worktree } : {}),
    ...options.filterParams,
  });
}

/** Matches a focused local project onto a remote computer's workspaces via `repository_key` (`Q5`). */
export function matchRemoteWorkspaceIds(
  focusedRepositoryKey: string | null | undefined,
  remoteWorkspaces: readonly WorkspacePayload[]
): readonly string[] {
  const key = focusedRepositoryKey?.trim();
  if (!key) return [];
  const matches: string[] = [];
  for (const workspace of remoteWorkspaces) {
    if (workspace.repository_key?.trim() === key) matches.push(workspace.id);
  }
  return matches;
}

/** In-memory search filter used for cached rows of an offline computer (`R11`). */
export function matchesOfflineSessionQuery(session: SessionPayload, query: string): boolean {
  const normalized = foldSearchText(query.trim());
  if (normalized === "") return true;
  const haystacks = [session.name, session.branch, session.agent_name];
  return haystacks.some(value => value && searchTextIncludes(value, normalized));
}

/**
 * Resolves a project badge for one computer's workspace catalog (`P1`):
 * - User scope stays "User".
 * - Known workspace id shows its project name.
 * - Unresolved remote id falls back to the session's path tail, else "Unknown project".
 * Never renders a raw `ws_…` id for remote rows.
 */
export function computerWorkspaceBadgeIdentity(
  workspaceId: string | null | undefined,
  names: ReadonlyMap<string, string>,
  locale: Locale,
  options: { isRemote?: boolean; workspacePath?: string | null } = {}
): WorkspaceBadgeIdentity {
  const scope = ownerDataScope(workspaceId);
  if (scope.kind === "user") {
    return workspaceBadgeIdentity(workspaceId, names, locale);
  }
  const mapped = names.get(scope.workspaceId)?.trim();
  if (mapped) return { kind: "project", name: mapped };
  if (!options.isRemote) {
    return workspaceBadgeIdentity(workspaceId, names, locale);
  }
  const tail = options.workspacePath?.split("/").filter(Boolean).at(-1)?.trim();
  if (tail) return { kind: "project", name: tail };
  return unknownProjectIdentity(locale);
}

/**
 * True when a remote computer has lost session authorization (revoked device, connected without
 * `sessions:operate`, or HTTP 403). Denied sources discard cached rows, labels, and counts (`_uiux.md:80`).
 */
export function isRemoteSessionScopeDenied(
  computer: {
    status: ComputerPayload["status"];
    scopes?: readonly string[];
    diagnosis?: Pick<ComputerDiagnosisPayload, "code"> | null;
  },
  facetsError?: unknown
): boolean {
  if (computer.diagnosis?.code === "device_revoked") return true;
  if (
    computer.status === "connected" &&
    (computer.scopes?.length ?? 0) > 0 &&
    !computerCanOperateSessions(computer.scopes, false)
  ) {
    return true;
  }
  return Boolean(
    facetsError &&
    typeof facetsError === "object" &&
    (Reflect.get(facetsError, "status") === 403 || isComputerLinkDeniedError(facetsError))
  );
}
