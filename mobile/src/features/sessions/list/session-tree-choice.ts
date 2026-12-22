import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";
import { Alert } from "react-native";

import type { SessionRef, SessionsApi, SessionSummary } from "@/data/sessions";
import { pluralForm } from "@/lib/plural";

import { sessionTitle } from "../session-status";
import type { SessionTarget } from "./session-sheet-routes";

/** The verbs that can take the child sessions too. */
export type TreeVerb = "archive" | "delete";

/**
 * The child sessions that the user decides on, as on the desktop. An archive always takes the
 * subagents, and an archived child has nothing left to archive.
 */
async function childrenToAskFor(api: SessionsApi, verb: TreeVerb, ref: SessionRef) {
  const children = await api.descendants(ref);
  if (verb === "delete") return children;
  return children.filter(child => !child.archived_at && child.lineage?.spawn_role !== "subagent");
}

/** Processes that the session started. The computer keeps them running after a delete. */
function processesOf({ process_summary: summary }: SessionSummary): number {
  return summary?.supported ? (summary.trees ?? summary.background + summary.terminals) : 0;
}

interface TreeQuestion {
  title: string;
  text: string;
  /** Acts on the session alone. */
  one: string;
  /** Acts on the child sessions too. */
  all: string;
}

function archiveQuestion(
  session: SessionSummary,
  children: readonly SessionSummary[],
  locale: Locale
): TreeQuestion {
  const title = sessionTitle(session, locale);
  const count = children.length;
  const one = pluralForm(count, locale) === "one";
  const working = session.turn_running;
  const text: string[] = [];
  if (working) text.push(m.mobile_list_archive_working({ title }, { locale }));
  if (count > 0 && working) text.push(itHasChildren(count, locale));
  if (count > 0 && !working) {
    text.push(
      one
        ? m.mobile_list_session_has_children_one({ title, count }, { locale })
        : m.mobile_list_session_has_children_other({ title, count }, { locale })
    );
  }
  if (children.some(child => child.turn_running)) {
    text.push(m.mobile_list_working_children_stop({}, { locale }));
  }
  return {
    title: working
      ? m.mobile_list_stop_and_archive_session({}, { locale })
      : m.mobile_list_archive_session({}, { locale }),
    text: text.join(" "),
    one: archiveLabel(working, count === 0, locale),
    all: one
      ? m.mobile_list_also_archive_one({ count }, { locale })
      : m.mobile_list_also_archive_other({ count }, { locale }),
  };
}

/** The button that archives the session. `alone` is a session without child sessions. */
function archiveLabel(stops: boolean, alone: boolean, locale: Locale): string {
  if (stops) {
    return alone
      ? m.mobile_list_stop_and_archive({}, { locale })
      : m.mobile_list_stop_and_archive_only_this({}, { locale });
  }
  return alone
    ? m.mobile_list_archive({}, { locale })
    : m.mobile_list_archive_only_this({}, { locale });
}

function itHasChildren(count: number, locale: Locale): string {
  return pluralForm(count, locale) === "one"
    ? m.mobile_list_it_has_children_one({ count }, { locale })
    : m.mobile_list_it_has_children_other({ count }, { locale });
}

function deleteQuestion(
  session: SessionSummary,
  children: readonly SessionSummary[],
  locale: Locale
): TreeQuestion {
  const count = children.length;
  const processes = processesOf(session);
  const text = [m.mobile_list_delete_removes({ title: sessionTitle(session, locale) }, { locale })];
  if (processes > 0) {
    text.push(
      pluralForm(processes, locale) === "one"
        ? m.mobile_list_delete_processes_one({ count: processes }, { locale })
        : m.mobile_list_delete_processes_other({ count: processes }, { locale })
    );
  }
  if (count > 0) text.push(itHasChildren(count, locale));
  return {
    title: m.mobile_list_delete_session({}, { locale }),
    text: text.join(" "),
    one:
      count === 0
        ? m.mobile_list_delete({}, { locale })
        : m.mobile_list_delete_only_this({}, { locale }),
    all:
      pluralForm(count, locale) === "one"
        ? m.mobile_list_also_delete_one({ count }, { locale })
        : m.mobile_list_also_delete_other({ count }, { locale }),
  };
}

/**
 * Asks before a delete, and before an archive that stops work or that can take child sessions. The
 * answer is the child sessions to take, or null when the user stops. It throws when the computer
 * does not list them.
 */
export async function askTree(
  api: SessionsApi,
  verb: TreeVerb,
  { ref, session }: SessionTarget
): Promise<SessionSummary[] | null> {
  const children = await childrenToAskFor(api, verb, ref);
  if (verb === "archive" && children.length === 0 && !session.turn_running) return [];
  const locale = getLocale();
  const question = verb === "archive" ? archiveQuestion : deleteQuestion;
  const { title, text, one, all } = question(session, children, locale);
  const style = verb === "delete" ? "destructive" : "default";
  return new Promise(resolve =>
    Alert.alert(
      title,
      text,
      [
        {
          text: m.mobile_list_cancel({}, { locale }),
          style: "cancel",
          onPress: () => resolve(null),
        },
        { text: one, style, onPress: () => resolve([]) },
        ...(children.length > 0
          ? [{ text: all, style, onPress: () => resolve(children) } as const]
          : []),
      ],
      { cancelable: true, onDismiss: () => resolve(null) }
    )
  );
}

/** Asks to stop a session that the phone took for a stopped one. */
export function askToStop(session: SessionSummary): Promise<boolean> {
  const locale = getLocale();
  return new Promise(resolve =>
    Alert.alert(
      m.mobile_list_stop_and_archive_session({}, { locale }),
      m.mobile_list_archive_no_longer_stopped({ title: sessionTitle(session, locale) }, { locale }),
      [
        {
          text: m.mobile_list_cancel({}, { locale }),
          style: "cancel",
          onPress: () => resolve(false),
        },
        { text: m.mobile_list_stop_and_archive({}, { locale }), onPress: () => resolve(true) },
      ],
      { cancelable: true, onDismiss: () => resolve(false) }
    )
  );
}
