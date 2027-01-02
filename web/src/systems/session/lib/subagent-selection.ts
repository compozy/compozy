import { canMarkSeen } from "./session-seen";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
/**
 * Subagent rows in the rail's bulk selection. A roster row is not a catalog session, so it joins
 * the selection under its own key: the parent's row key plus the subagent id. These rules are
 * pure; the selection hook counts with them and the bulk verbs skip with them.
 */
import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import { isSubagentLive } from "../components/subagents/subagent-format";
import type { SubagentView } from "../components/subagents/types";
import { sessionOccurrenceKey, sessionRowKey } from "./session-row-ref";

/** The parent row a subagent verb acts on: its own workspace, session, and profile. */
export interface SubagentActionScope {
  workspaceId: string;
  sessionId: string;
  profile: string;
  computerId?: ComputerId;
  /** The parent is archived: its subagents cannot unarchive until the parent does. */
  parentArchived?: boolean;
  occurrenceKey?: string;
}

/** One selected subagent: its key in the selection, its latest roster view, and its parent scope. */
export interface SubagentSelectionEntry {
  key: string;
  subagent: SubagentView;
  scope: SubagentActionScope;
}

const SUBAGENT_KEY_PREFIX = "subagent\u0001";
const SUBAGENT_KEY_SEP = "\u0001";

/** The parent session's row key; a branch's subagent rows follow it in the visible order. */
export function subagentParentRowKey(
  scope: Pick<SubagentActionScope, "sessionId" | "computerId" | "occurrenceKey">
) {
  return sessionOccurrenceKey(
    sessionRowKey({
      computerId: scope.computerId ?? LOCAL_COMPUTER_ID,
      sessionId: scope.sessionId,
    }),
    scope.occurrenceKey
  );
}

/** A subagent's selection key: never equal to a session row key, unique across parents. */
export function subagentSelectionKey(
  scope: Pick<SubagentActionScope, "sessionId" | "computerId" | "occurrenceKey">,
  subagentId: string
): string {
  return `${SUBAGENT_KEY_PREFIX}${subagentParentRowKey(scope)}${SUBAGENT_KEY_SEP}${subagentId}`;
}

/** The same delegated child can appear in more than one label section. */
export function subagentTarget(entry: SubagentSelectionEntry): SubagentSelectionEntry {
  if (!entry.scope.occurrenceKey) return entry;
  const { occurrenceKey: _section, ...scope } = entry.scope;
  return { scope, key: subagentSelectionKey(scope, entry.subagent.id), subagent: entry.subagent };
}

export function isSubagentSelectionKey(key: string): boolean {
  return key.startsWith(SUBAGENT_KEY_PREFIX);
}

/** Only a delegated row has a child session to act on; a provider-native row follows its turn. */
export function isSubagentSelectable(subagent: SubagentView): boolean {
  return subagent.origin === "delegated";
}

export function isSubagentArchived(subagent: SubagentView): boolean {
  return Boolean(subagent.archived_at);
}

/** The verbs a delegated subagent row takes on its own and in a selection. */
export type SubagentVerb = "stop" | "archive" | "unarchive" | "mark-seen" | "delete";

/** The receipt reason when a provider-native row reaches a verb. */
export const getSubagentNativeSkip = m.session_list_follow_their_parent_turn;

/** The receipt reason when an archived subagent's parent is archived too. */
export const getSubagentParentArchivedSkip = m.session_list_under_an_archived_parent;

/** Why a selected subagent sits a verb out; `null` when the verb applies to it. */
export function subagentSkipReason(
  verb: SubagentVerb,
  subagent: SubagentView,
  parentArchived = false,
  locale: Locale
): string | null {
  if (!isSubagentSelectable(subagent)) return getSubagentNativeSkip({}, { locale });
  const archived = isSubagentArchived(subagent);
  const live = isSubagentLive(subagent.status);
  switch (verb) {
    case "stop":
      if (live && subagent.computer?.stop_requested) {
        return m.session_list_stop_already_requested({}, { locale });
      }
      return live && !archived ? null : m.session_list_not_running({}, { locale });
    case "archive":
      // The daemon archives a settled subagent whose child runs no turn; it stops an idle child
      // first, never a working one.
      if (archived) return m.session_list_already_archived({}, { locale });
      return live || subagent.child_activity === "working"
        ? m.session_list_still_running({}, { locale })
        : null;
    case "unarchive":
      // The daemon refuses it while the parent stays archived.
      if (!archived) return m.session_list_not_archived({}, { locale });
      return parentArchived ? getSubagentParentArchivedSkip({}, { locale }) : null;
    case "mark-seen":
      return subagent.child_session_id && canMarkSeen(subagent)
        ? null
        : m.session_list_nothing_to_mark_as_seen({}, { locale });
    case "delete":
      return null;
  }
}

/** The menu's view of one subagent: which verbs its row offers. */
export function subagentVerbAllowed(
  verb: SubagentVerb,
  subagent: SubagentView,
  parentArchived = false,
  locale: Locale
): boolean {
  return subagentSkipReason(verb, subagent, parentArchived, locale) === null;
}

/** How many selected subagents each verb applies to, for the selection menu's counts. */
export function subagentSelectionCounts(
  entries: readonly SubagentSelectionEntry[],
  locale: Locale
) {
  const count = (verb: SubagentVerb) =>
    entries.filter(entry =>
      subagentVerbAllowed(verb, entry.subagent, entry.scope.parentArchived, locale)
    ).length;
  return {
    stoppable: count("stop"),
    archivable: count("archive"),
    unarchivable: count("unarchive"),
    markSeenable: count("mark-seen"),
    branches: entries.filter(entry => subagentBranchName(entry.subagent) !== null).length,
  };
}

/** The isolated subagent's branch, or `null` for a shared one. */
export function subagentBranchName(subagent: SubagentView): string | null {
  return subagent.worktree?.branch?.trim() || null;
}

/** The isolated subagent's pull request link, once the settle snapshot found one. */
export function subagentPullRequestUrl(subagent: SubagentView): string | null {
  return subagent.worktree?.pull_request?.url ?? null;
}

/**
 * The visible order with each loaded subagent branch after its parent row, so ranges and
 * Select all cross from sessions into subagents the way the rail shows them.
 */
export function withSubagentOrder(
  visibleOrder: readonly string[],
  branches: Readonly<Record<string, readonly string[]>>
): readonly string[] {
  if (Object.keys(branches).length === 0) return visibleOrder;
  return visibleOrder.flatMap(id => [id, ...(branches[id] ?? [])]);
}

/** Groups skip reasons for one receipt: "2 skipped: 1 still running, 1 not archived". */
export function subagentSkips(
  verb: SubagentVerb,
  entries: readonly SubagentSelectionEntry[],
  locale: Locale
): { eligible: SubagentSelectionEntry[]; skipped: Map<string, number> } {
  const eligible: SubagentSelectionEntry[] = [];
  const skipped = new Map<string, number>();
  for (const entry of entries) {
    const reason = subagentSkipReason(verb, entry.subagent, entry.scope.parentArchived, locale);
    if (reason === null) eligible.push(entry);
    else skipped.set(reason, (skipped.get(reason) ?? 0) + 1);
  }
  return { eligible, skipped };
}

/** Error copy for the daemon's subagent lifecycle refusals; other errors keep their message. */
export function subagentActionErrorMessage(
  error: unknown,
  fallback: string,
  locale: Locale
): string {
  const code =
    error && typeof error === "object" && "code" in error
      ? (error as { code: unknown }).code
      : null;
  switch (code) {
    case "subagent_archive_requires_settled":
      return m.session_list_stop_the_subagent_before_you_archive_it({}, { locale });
    case "subagent_unarchive_parent_archived":
      return m.session_list_unarchive_the_parent_session_first_2({}, { locale });
    case "subagent_not_archivable":
    case "subagent_not_renamable":
    case "subagent_not_deletable":
    case "subagent_not_cancelable":
      return m.session_list_this_subagent_follows_its_parent_turn({}, { locale });
  }
  return error instanceof Error && error.message ? error.message : fallback;
}
