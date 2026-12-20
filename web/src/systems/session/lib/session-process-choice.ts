import { type Locale, getLocale } from "@compozy/i18n";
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

function titleFor(
  action: SessionProcessChoiceAction,
  sessions: number,
  locale: Locale = getLocale()
): string {
  const verb =
    action === "stop"
      ? m.session_management_stop({}, { locale })
      : action === "archive"
        ? m.session_management_archive({}, { locale })
        : m.session_management_delete({}, { locale });
  return sessions === 1
    ? m.session_management_verb_this_session({ verb }, { locale })
    : m.session_management_verb_sessions_sessions({ verb, sessions }, { locale });
}

function confirmFor(
  action: SessionProcessChoiceAction,
  sessions: number,
  processes: string,
  locale: Locale = getLocale()
) {
  if (action === "stop") {
    return sessions === 1
      ? m.session_management_stop_session_and_processes({ processes }, { locale })
      : m.session_management_stop_sessions_and_processes({ processes }, { locale });
  }
  return m.session_management_value_and_stop_processes(
    {
      value:
        action === "archive"
          ? m.session_management_archive({}, { locale })
          : m.session_management_delete({}, { locale }),
      processes,
    },
    { locale }
  );
}

/**
 * COPY.md: the three-way choice a stop, archive, or delete offers while the
 * session still has processes running. Keeping them is the daemon default, so
 * it is never the destructive button.
 */
export function sessionProcessChoiceCopy(
  action: SessionProcessChoiceAction,
  sessions: number,
  processes: number,
  locale: Locale = getLocale()
): SessionProcessChoiceCopy {
  const count = processCountLabel(processes, locale);
  const running =
    processes === 1
      ? m.session_management_is_still_running({}, { locale })
      : m.session_management_are_still_running({}, { locale });
  return {
    title: titleFor(action, sessions, locale),
    description:
      sessions === 1
        ? m.session_management_this_session_started_count_that_running(
            { count, running },
            { locale }
          )
        : m.session_management_these_sessions_started_count_that_running(
            { count, running },
            { locale }
          ),
    confirmLabel: confirmFor(action, sessions, count, locale),
    keepLabel: getKeepLabel(),
    note:
      action === "delete"
        ? m.session_management_kept_processes_stay_listed_under_processes_left_running(
            {},
            { locale }
          )
        : getKeepNote(),
  };
}

/** "Listening on localhost:5173 and localhost:3000"; empty when nothing listens. */
export function processPortsSentence(
  ports: readonly number[],
  locale: Locale = getLocale()
): string {
  const unique = [...new Set(ports)];
  if (unique.length === 0) return "";
  const names = unique.map(port => `localhost:${port}`);
  const last = names.pop() ?? "";
  return names.length === 0
    ? m.session_management_listening_on_last({ last }, { locale })
    : m.session_management_listening_on_value_and_last(
        { value: names.join(", "), last },
        { locale }
      );
}
