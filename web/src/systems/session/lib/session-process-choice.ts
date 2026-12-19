import * as m from "@compozy/i18n/messages/session_management";
import { processCountLabel } from "./session-processes";

/** The lifecycle verbs that ask what happens to a session's running processes. */
export type SessionProcessChoiceAction = "stop" | "archive" | "delete";

export interface SessionProcessChoiceCopy {
  title: string;
  description: string;
  confirmLabel: string;
  keepLabel: string;
  note: string;
}

const getKeepLabel = m.session_management_keep_processes_running;
const getKeepNote = m.session_management_kept_processes_stay_listed_on_the_sessions_composer;

function titleFor(action: SessionProcessChoiceAction, sessions: number): string {
  const verb =
    action === "stop"
      ? m.session_management_stop()
      : action === "archive"
        ? m.session_management_archive()
        : m.session_management_delete();
  return sessions === 1
    ? m.session_management_verb_this_session({ verb })
    : m.session_management_verb_sessions_sessions({ verb, sessions });
}

function confirmFor(action: SessionProcessChoiceAction, sessions: number, processes: string) {
  if (action === "stop") {
    return sessions === 1
      ? m.session_management_stop_session_and_processes({ processes })
      : m.session_management_stop_sessions_and_processes({ processes });
  }
  return m.session_management_value_and_stop_processes({
    value: action === "archive" ? m.session_management_archive() : m.session_management_delete(),
    processes,
  });
}

/**
 * COPY.md: the three-way choice a stop, archive, or delete offers while the
 * session still has processes running. Keeping them is the daemon default, so
 * it is never the destructive button.
 */
export function sessionProcessChoiceCopy(
  action: SessionProcessChoiceAction,
  sessions: number,
  processes: number
): SessionProcessChoiceCopy {
  const count = processCountLabel(processes);
  const running =
    processes === 1
      ? m.session_management_is_still_running()
      : m.session_management_are_still_running();
  return {
    title: titleFor(action, sessions),
    description:
      sessions === 1
        ? m.session_management_this_session_started_count_that_running({ count, running })
        : m.session_management_these_sessions_started_count_that_running({ count, running }),
    confirmLabel: confirmFor(action, sessions, count),
    keepLabel: getKeepLabel(),
    note:
      action === "delete"
        ? m.session_management_kept_processes_stay_listed_under_processes_left_running()
        : getKeepNote(),
  };
}

/** "Listening on localhost:5173 and localhost:3000"; empty when nothing listens. */
export function processPortsSentence(ports: readonly number[]): string {
  const unique = [...new Set(ports)];
  if (unique.length === 0) return "";
  const names = unique.map(port => `localhost:${port}`);
  const last = names.pop() ?? "";
  return names.length === 0
    ? m.session_management_listening_on_last({ last })
    : m.session_management_listening_on_value_and_last({ value: names.join(", "), last });
}
