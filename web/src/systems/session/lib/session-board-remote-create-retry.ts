import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { type ComputerId } from "@/lib/computer-scope";
import { fetchSessionLabelCatalog, fetchSessionRootLabels } from "../adapters/session-labels-api";
import type {
  SessionLabelCatalogResponse,
  SessionRootLabelsResponse,
} from "./session-labels-types";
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
      error: m.session_list_couldnt_refresh_computer_name_labels_before_retrying_detail(
        {
          computer_name: input.computerName,
          detail,
        },
        { locale: getLocale() }
      ),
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
      error: m.session_list_couldnt_verify_current_revisions_on_computer_name_refresh(
        {
          computer_name: input.computerName,
        },
        { locale: getLocale() }
      ),
    };
  }
  if (freshRootId !== input.sessionId) {
    return {
      ok: false,
      error: m.session_list_this_session_is_no_longer_the_same_label(
        {
          computer_name: input.computerName,
        },
        { locale: getLocale() }
      ),
    };
  }
  if (rootCatRev !== freshCatRev) {
    return {
      ok: false,
      error: m.session_list_labels_changed_on_computer_name_while_refreshing_refresh(
        {
          computer_name: input.computerName,
        },
        { locale: getLocale() }
      ),
    };
  }
  const freshGroups = Array.isArray(freshCatalog?.groups) ? freshCatalog.groups : null;
  const freshLabels = Array.isArray(freshCatalog?.labels) ? freshCatalog.labels : null;
  if (!freshGroups || !freshLabels) {
    return {
      ok: false,
      error: m.session_list_couldnt_verify_the_computer_name_label_catalog_refresh(
        {
          computer_name: input.computerName,
        },
        { locale: getLocale() }
      ),
    };
  }
  const originalGroup = freshGroups.find(group => group.id === input.groupId);
  if (!originalGroup || originalGroup.mode !== "single") {
    return {
      ok: false,
      error: m.session_list_the_original_single_select_group_is_no_longer(
        {
          computer_name: input.computerName,
        },
        { locale: getLocale() }
      ),
    };
  }
  const exactLabel = freshLabels.find(item => item.id === input.createdLabelId);
  if (!exactLabel || exactLabel.archived) {
    return {
      ok: false,
      error: m.session_list_proposed_name_is_no_longer_active_on_computer(
        {
          proposed_name: input.proposedName,
          computer_name: input.computerName,
        },
        { locale: getLocale() }
      ),
    };
  }
  if (exactLabel.group_id !== input.groupId) {
    return {
      ok: false,
      error: m.session_list_proposed_name_moved_out_of_name_on_computer(
        {
          proposed_name: input.proposedName,
          name: originalGroup.name,
          computer_name: input.computerName,
        },
        { locale: getLocale() }
      ),
    };
  }
  return {
    ok: true,
    labelId: exactLabel.id,
    expectedRootRevision: freshRootRev,
    expectedCatalogRevision: freshCatRev,
  };
}
