import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_work";

import type { BrowserPageNeed } from "@/systems/browser";

/** What the session header says about the pages of one session Browser. */
export interface SessionBrowserSummary {
  /** Open pages, awake or asleep. `null` while the number is not known. */
  count: number | null;
  /** Names of the agents that wait for a sign-in. */
  waiting: readonly string[];
  /** What else the pages that agents used need from the operator. */
  needs: readonly Exclude<BrowserPageNeed, "sign_in">[];
  /** Names of the agents that use a page now. */
  acting: readonly string[];
  /** A page that is not on screen plays sound. */
  audible: boolean;
  /** The last read failed. The button then shows a dash and never an old number. */
  unavailable: boolean;
}

export type SessionBrowserMark = "attention" | "running" | "sound";

const MAX_COUNT = 99;

/** One mark at a time: the operator's turn, then an agent's work, then sound. */
export function sessionBrowserMark(summary: SessionBrowserSummary): SessionBrowserMark | null {
  if (summary.waiting.length > 0) return "attention";
  if (summary.unavailable) return null;
  if (summary.needs.length > 0) return "attention";
  if (summary.acting.length > 0) return "running";
  return summary.audible ? "sound" : null;
}

/** The number on the button. No pages and an unknown number show nothing. */
export function sessionBrowserCount(summary: SessionBrowserSummary, locale: Locale): string | null {
  if (summary.unavailable || !summary.count) return null;
  return summary.count > MAX_COUNT ? `${MAX_COUNT}+` : summary.count.toLocaleString(locale);
}

/** "2 tabs". The words keep the exact number when the button shows "99+". */
export function sessionBrowserTabs(summary: SessionBrowserSummary, locale: Locale): string | null {
  if (summary.unavailable || !summary.count) return null;
  const count = summary.count.toLocaleString(locale);
  return summary.count === 1
    ? m.session_work_browser_tabs_one({ count }, { locale })
    : m.session_work_browser_tabs_many({ count }, { locale });
}

function nameList(names: readonly string[], locale: Locale): string {
  return new Intl.ListFormat(locale, { type: "conjunction" }).format(names);
}

/** The states in words, in the order of the marks, for the tooltip and the accessible name. */
export function sessionBrowserLines(summary: SessionBrowserSummary, locale: Locale): string[] {
  const { waiting, acting } = summary;
  const lines: string[] = [];
  if (waiting.length > 0) {
    const names = nameList(waiting, locale);
    lines.push(
      waiting.length === 1
        ? m.session_work_browser_waiting_one({ names }, { locale })
        : m.session_work_browser_waiting_many({ names }, { locale })
    );
  }
  if (summary.unavailable) {
    lines.push(m.session_work_browser_unavailable({}, { locale }));
    return lines;
  }
  for (const need of summary.needs) {
    lines.push(
      need === "dialog"
        ? m.session_work_browser_needs_dialog({}, { locale })
        : m.session_work_browser_needs_file({}, { locale })
    );
  }
  if (acting.length > 0) {
    const names = nameList(acting, locale);
    lines.push(
      acting.length === 1
        ? m.session_work_browser_acting_one({ names }, { locale })
        : m.session_work_browser_acting_many({ names }, { locale })
    );
  }
  if (summary.audible) lines.push(m.session_work_browser_sound({}, { locale }));
  return lines;
}
