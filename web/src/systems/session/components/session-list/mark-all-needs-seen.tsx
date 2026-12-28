import { SessionSeenButton } from "../session-seen-button";
import * as m from "@compozy/i18n/messages/session_list";
import { useLocale } from "@compozy/i18n/react";
import { useMarkSessionsSeen } from "../../hooks/use-mark-sessions-seen";
import type { SessionListNeedsYouRead } from "../../hooks/use-session-list-needs-you-read";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";

/** Marks the sessions of the tab, on every page. A wider scope would also silence rows it hides. */
export function MarkAllNeedsSeen({
  view,
  read,
}: {
  view: SessionListViewModel;
  read: SessionListNeedsYouRead;
}) {
  const mutation = useMarkSessionsSeen();
  const locale = useLocale();
  // Without the filters of the read, only its loaded rows are known.
  const partial = !read.filters && (read.more || view.aggregate);
  return (
    <SessionSeenButton
      label={m.session_list_mark_all_seen({}, { locale })}
      disabled={mutation.isPending || read.catalog?.paging || partial}
      onClick={() =>
        mutation.mutate({
          computerId: view.computerId,
          profile: read.sessions[0]?.profile_name,
          filtered: read.filters,
          scope: { session_ids: read.sessions.map(row => row.id) },
        })
      }
    />
  );
}
