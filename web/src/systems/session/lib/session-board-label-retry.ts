import { type ComputerId } from "@/lib/computer-scope";

import { fetchSessionLabelCatalog, fetchSessionRootLabels } from "../adapters/session-labels-api";
import type {
  SessionLabelCatalogResponse,
  SessionRootLabelsResponse,
} from "./session-labels-types";

export function isBoardForbiddenError(error: unknown): boolean {
  if (!error || typeof error !== "object") return false;
  const status = Reflect.get(error, "status");
  if (status === 403) return true;
  const code = Reflect.get(error, "code");
  return code === "session_label_forbidden" || code === "forbidden";
}

export function pruneMultiBoardCursors(
  prev: { resetKey: string; cursors: Record<string, string[]> },
  resetKey: string,
  keysToPrune: Iterable<string>
): { resetKey: string; cursors: Record<string, string[]> } {
  if (prev.resetKey !== resetKey) return prev;
  const next = { ...prev.cursors };
  let changed = false;
  for (const key of keysToPrune) {
    if (key in next) {
      delete next[key];
      changed = true;
    }
  }
  return changed ? { resetKey, cursors: next } : prev;
}

/**
 * Refreshes current root & catalog snapshots before retrying a partially failed `Create and move`
 * assignment. Requires both reads to succeed with matching revisions and verifies that the exact
 * created label ID is still active in its original compatible Single group for the same root.
 * Never falls back to stale revisions or matches a recreated label by name.
 */
export async function reconcileRemoteCreateRetry(input: {
  workspaceId: string;
  sessionId: string;
  computerId: ComputerId;
  computerName: string;
  profileId: string;
  groupId: string;
  proposedName: string;
  createdLabelId: string;
}): Promise<
  | {
      ok: true;
      labelId: string;
      expectedRootRevision: string;
      expectedCatalogRevision: string;
    }
  | { ok: false; error: string }
> {
  const rootScope = {
    workspaceId: input.workspaceId,
    sessionId: input.sessionId,
    profile: input.profileId,
  };
  let freshRoot: SessionRootLabelsResponse;
  let freshCatalog: SessionLabelCatalogResponse;
  try {
    [freshRoot, freshCatalog] = await Promise.all([
      fetchSessionRootLabels(rootScope, undefined, input.computerId),
      fetchSessionLabelCatalog(
        { profile: input.profileId, archived: false },
        undefined,
        input.computerId
      ),
    ]);
  } catch (err) {
    const detail = err instanceof Error && err.message.trim() ? ` (${err.message.trim()})` : "";
    return {
      ok: false,
      error: `Couldn't refresh ${input.computerName} labels before retrying${detail}. Refresh and try again.`,
    };
  }

  const freshRootId = typeof freshRoot?.root_id === "string" ? freshRoot.root_id.trim() : "";
  const freshRootRev = typeof freshRoot?.revision === "string" ? freshRoot.revision.trim() : "";
  const rootCatRev =
    typeof freshRoot?.catalog_revision === "string" ? freshRoot.catalog_revision.trim() : "";
  const freshCatRev =
    typeof freshCatalog?.revision === "string" ? freshCatalog.revision.trim() : "";

  if (!freshRootRev || !freshCatRev || !rootCatRev) {
    return {
      ok: false,
      error: `Couldn't verify current revisions on ${input.computerName}. Refresh and try again.`,
    };
  }
  if (freshRootId !== input.sessionId) {
    return {
      ok: false,
      error: `This session is no longer the same label root on ${input.computerName}. Refresh and try again.`,
    };
  }
  if (rootCatRev !== freshCatRev) {
    return {
      ok: false,
      error: `Labels changed on ${input.computerName} while refreshing. Refresh and try again.`,
    };
  }
  const freshGroups = Array.isArray(freshCatalog?.groups) ? freshCatalog.groups : null;
  const freshLabels = Array.isArray(freshCatalog?.labels) ? freshCatalog.labels : null;
  if (!freshGroups || !freshLabels) {
    return {
      ok: false,
      error: `Couldn't verify the ${input.computerName} label catalog. Refresh and try again.`,
    };
  }
  const originalGroup = freshGroups.find(group => group.id === input.groupId);
  if (!originalGroup || originalGroup.mode !== "single") {
    return {
      ok: false,
      error: `The original single-select group is no longer available on ${input.computerName}. Refresh and try again.`,
    };
  }
  const exactLabel = freshLabels.find(item => item.id === input.createdLabelId);
  if (!exactLabel || exactLabel.archived) {
    return {
      ok: false,
      error: `${input.proposedName} is no longer active on ${input.computerName}. Refresh and try again.`,
    };
  }
  if (exactLabel.group_id !== input.groupId) {
    return {
      ok: false,
      error: `${input.proposedName} moved out of ${originalGroup.name} on ${input.computerName}. Refresh and try again.`,
    };
  }
  return {
    ok: true,
    labelId: exactLabel.id,
    expectedRootRevision: freshRootRev,
    expectedCatalogRevision: freshCatRev,
  };
}
