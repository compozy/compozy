import { SessionSeenButton } from "../session-seen-button";
import * as m from "@compozy/i18n/messages/session_list";
import { useLocale } from "@compozy/i18n/react";
import { useMarkSessionsSeen } from "../../hooks/use-mark-sessions-seen";
import type { SessionListNeedsYouRead } from "../../hooks/use-session-list-needs-you-read";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";

export function MarkAllNeedsSeen({
  view,
  read,
  filtering,
}: {
  view: SessionListViewModel;
  read: SessionListNeedsYouRead;
  filtering: boolean;
}) {
  const mutation = useMarkSessionsSeen();
  const locale = useLocale();
  const label = m.session_list_mark_all_seen({}, { locale });
  const filters = read.filters;
  const narrow =
    filtering ||
    view.filtering ||
    view.worktreeId ||
    filters?.all_profiles ||
    filters?.workspace_ids?.length ||
    filters?.q ||
    view.aggregate;
  const workspace = filters?.workspace_id ?? view.focusedWorkspaceId;
  const profile = filters?.profile ?? read.sessions[0]?.profile_name;
  const mark = () =>
    mutation.mutate({
      computerId: view.computerId,
      profile,
      filtered: narrow ? filters : undefined,
      scope: workspace
        ? { workspace_id: workspace }
        : filters?.all_workspaces || view.allProjects
          ? { all_workspaces: true }
          : { session_ids: read.sessions.map(row => row.id) },
    });
  return (
    <SessionSeenButton
      label={label}
      disabled={mutation.isPending || read.catalog?.paging || Boolean(narrow && !filters)}
      onClick={mark}
    />
  );
}
