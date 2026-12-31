import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import * as actions from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import type { ComputerId } from "@/lib/computer-scope";
import { isSingular } from "@/lib/plural";
import { markSessionsSeen, type MarkSeenScope } from "../adapters/session-mark-seen-api";
import { fetchSessionCatalogPage } from "../adapters/session-catalog-api";
import { invalidateSessionAttention } from "../lib/session-seen-invalidation";
import { settleSessionsSeen } from "../lib/session-seen-settle";
import { pendingAnswerCount } from "../lib/session-seen";
import type { SessionListFilters } from "../types";

interface Target {
  computerId?: ComputerId;
  profile?: string;
  scope: MarkSeenScope;
  filtered?: SessionListFilters;
}

// The bulk endpoint accepts one profile or one explicit set of IDs. Collect every page
// before the first write so removal cannot move the cursor over an unseen session.
async function selectedScopes({ scope, profile, filtered, computerId }: Target, locale: Locale) {
  if (!filtered) return [{ scope, profile }];
  const ids = new Map<string, Set<string>>();
  const cursors = new Set<string>();
  let cursor: string | undefined;
  do {
    const page = await fetchSessionCatalogPage(
      { ...filtered, cursor, skip_total: true },
      undefined,
      computerId
    );
    for (const row of page.sessions) {
      const group = ids.get(row.profile_name) ?? new Set<string>();
      group.add(row.id);
      ids.set(row.profile_name, group);
    }
    if (!page.page.has_more) break;
    cursor = page.page.next_cursor ?? undefined;
    if (!cursor || cursors.has(cursor))
      throw new Error(actions.session_actions_couldnt_mark_the_session_as_seen({}, { locale }));
    cursors.add(cursor);
  } while (cursor);
  const scopes: { scope: MarkSeenScope; profile: string }[] = [];
  for (const [owner, group] of ids) {
    const all = [...group];
    for (let i = 0; i < all.length; i += 500)
      scopes.push({ scope: { session_ids: all.slice(i, i + 500) }, profile: owner });
  }
  return scopes;
}

async function markScope(target: Target, locale: Locale) {
  const result = {
    marked: 0,
    acknowledged: 0,
    skipped: 0,
    errors: [] as string[],
    /** The sessions that the daemon confirmed, and the ones that it refused. */
    sessionIds: [] as string[],
    familyOf: undefined as string | undefined,
    failedIds: new Set<string>(),
  };
  for (const { scope, profile } of await selectedScopes(target, locale)) {
    try {
      // react-doctor-disable-next-line react-doctor/async-await-in-loop -- Each batch can change 500 sessions in one write transaction. One at a time keeps the daemon responsive.
      const batch = await markSessionsSeen(scope, profile, target.computerId);
      result.marked += batch.marked;
      result.acknowledged += batch.acknowledged;
      result.skipped += batch.skipped;
      result.errors.push(...batch.failures.map(f => f.error));
      // The answer names only some of the skipped sessions. Without all names, the reread decides.
      if (batch.skipped > batch.failures.length) continue;
      result.sessionIds.push(...(scope.session_ids ?? []));
      result.familyOf = scope.root_session_id;
      for (const failure of batch.failures) result.failedIds.add(failure.session_id);
    } catch (error) {
      result.errors.push(
        error instanceof Error
          ? error.message
          : actions.session_actions_couldnt_mark_the_session_as_seen({}, { locale })
      );
    }
  }
  return result;
}

export function useMarkSessionsSeen() {
  const client = useQueryClient();
  const locale = useLocale();
  return useMutation({
    mutationFn: (target: Target) => markScope(target, locale),
    onError: (error, { scope, computerId }) => {
      void invalidateSessionAttention(client, { computerId, workspaceId: scope.workspace_id });
      toast.error(error.message);
    },
    onSuccess: async (result, { scope, computerId }) => {
      const { marked, acknowledged, skipped, errors, sessionIds, familyOf, failedIds } = result;
      await settleSessionsSeen(client, {
        computerId,
        workspaceId: scope.workspace_id,
        sessionIds,
        familyOf,
        failedIds,
      });
      const title = (
        isSingular(marked, locale) ? m.session_list_seen_one : m.session_list_seen_other
      )({ count: marked.toLocaleString(locale) }, { locale });
      const note = skipped
        ? (isSingular(skipped, locale)
            ? m.session_list_seen_skipped_one
            : m.session_list_seen_skipped_other)(
            { count: skipped.toLocaleString(locale) },
            { locale }
          )
        : null;
      const pending = pendingAnswerCount(acknowledged, locale);
      const description = [pending, note, ...errors].filter(Boolean).join(" ");
      if (errors.length) toast.error(title, { description });
      else toast.success(title, { description });
    },
  });
}
