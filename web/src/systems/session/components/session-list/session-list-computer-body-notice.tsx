import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";

import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import { SessionListComputerNote } from "./session-list-computer-note";
import { sessionListShelfEmpty } from "./session-list-empty-message";
import { GroupLoadFailure } from "./session-list-group-note";

/**
 * What one computer's body shows instead of its rows. `empty`: the computer has nothing in this
 * population. `failed`: its own catalog read failed on the Pinned or Always-on shelf, where no
 * status band above the list watches it.
 */
export type SessionListComputerBodyNoticeKind = "empty" | "failed";

/**
 * A computer with nothing to list, or whose read failed. The Pinned and Always-on shelves name
 * their own population (a computer can have sessions and no pin), and a failed read offers Retry;
 * every other shelf keeps its "No sessions on … yet." note.
 */
export function SessionListComputerBodyNotice({
  kind,
  source,
  view,
  testIdPrefix,
}: {
  kind: SessionListComputerBodyNoticeKind;
  source: ComputerSessionsSource;
  view: SessionListViewModel;
  testIdPrefix: string;
}) {
  const locale = useLocale();
  const testId = `${testIdPrefix}-computer-${source.key}`;
  if (kind === "failed") {
    return (
      <GroupLoadFailure retryTestId={`${testId}-retry`} onRetry={() => view.catalog?.retry()} />
    );
  }
  if (view.shelf === "pinned" || view.shelf === "always_on") {
    return sessionListShelfEmpty(view, locale, `${testIdPrefix}-${source.key}`, true);
  }
  return (
    <SessionListComputerNote testId={`${testId}-empty`}>
      {m.session_sidebar_no_sessions_on({}, { locale })} {source.name}{" "}
      {m.session_sidebar_yet({}, { locale })}
    </SessionListComputerNote>
  );
}
