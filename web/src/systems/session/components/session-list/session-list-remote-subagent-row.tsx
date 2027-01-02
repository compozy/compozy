import * as m from "@compozy/i18n/messages/session_list";
import * as subagents from "@compozy/i18n/messages/session_subagents";
import { useLocale } from "@compozy/i18n/react";

import { sessionStartedBy, type SessionStartedByView } from "../../lib/session-started-by";
import { useSessionLabel } from "../session-messages/use-session-label";
import type { AnnotatedGroupSummary } from "../../lib/session-annotated-fold";
import { SessionListRow, type SessionListRowProps } from "./session-list-row";

type RowProps = SessionListRowProps & { group?: AnnotatedGroupSummary | null };

type KnownParent = Extract<SessionStartedByView, { hidden: false }>;

/** The present title of the parent, read from its own computer. The recorded title stands in. */
function NamedParentRow({ parent, ...row }: RowProps & { parent: KnownParent }) {
  const locale = useLocale();
  const party = useSessionLabel({
    sessionId: parent.sessionId,
    workspaceId: parent.workspaceId,
    currentWorkspaceId: parent.workspaceId,
    agentName: null,
    titleAtSend: parent.title,
    address: parent.address,
  });
  const title = party.title || parent.title;
  const computer = party.computer?.name || parent.address.computerName;
  const note = !title
    ? m.session_list_subagent_of_another_session({}, { locale })
    : computer
      ? m.session_list_subagent_of_title_on_computer({ title, computer }, { locale })
      : subagents.session_subagents_subagent_of_title({ title }, { locale });
  return <SessionListRow {...row} remoteSubagentNote={note} />;
}

/**
 * The row of a subagent whose parent runs on another computer, in a list that does not show that
 * parent. It says which session the work belongs to, also while the parent's computer is offline.
 */
export function SessionListRemoteSubagentRow(props: RowProps) {
  const locale = useLocale();
  const parent = sessionStartedBy(props.session.started_by);
  if (parent && !parent.hidden) return <NamedParentRow {...props} parent={parent} />;
  return (
    <SessionListRow
      {...props}
      remoteSubagentNote={m.session_list_subagent_of_another_session({}, { locale })}
    />
  );
}
