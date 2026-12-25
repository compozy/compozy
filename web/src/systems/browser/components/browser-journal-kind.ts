import * as m from "@compozy/i18n/messages/browser";
import { getLocale, type Locale } from "@compozy/i18n";
import type { TimelineEventProps } from "@compozy/ui";
import {
  AlertCircle,
  Code,
  Eye,
  FileText,
  ImageIcon,
  MessageSquare,
  Monitor,
  ScrollText,
  Timer,
  Globe,
  Hand,
  History,
  KeyRound,
  X,
} from "@compozy/ui/icons";

interface JournalKind {
  label: typeof m.browser_opened_the_tab;
  icon: NonNullable<TimelineEventProps["icon"]>;
  tone: NonNullable<TimelineEventProps["tone"]>;
  family: string;
}

/** The daemon writes this tab for a login import. It covers a browser profile, so it has no tab. */
export const JOURNAL_LOGINS_TAB = "browser_logins";

const kinds = new Map<string, JournalKind>([
  ["open", { label: m.browser_opened_the_tab, icon: Globe, tone: "neutral", family: "navigation" }],
  ["close", { label: m.browser_closed_the_tab, icon: X, tone: "neutral", family: "tab" }],
  [
    "navigate",
    { label: m.browser_visited_a_page, icon: Globe, tone: "neutral", family: "navigation" },
  ],
  ["act", { label: m.browser_used_the_page, icon: Hand, tone: "neutral", family: "action" }],
  ["evaluate", { label: m.browser_ran_a_script, icon: Code, tone: "neutral", family: "action" }],
  ["get", { label: m.browser_read_the_tab_state, icon: Eye, tone: "neutral", family: "read" }],
  ["snapshot", { label: m.browser_read_the_page, icon: FileText, tone: "neutral", family: "read" }],
  [
    "logs",
    { label: m.browser_read_the_page_logs, icon: ScrollText, tone: "neutral", family: "read" },
  ],
  ["wait", { label: m.browser_waited_for_the_page, icon: Timer, tone: "neutral", family: "wait" }],
  ["control", { label: m.browser_changed_control, icon: Hand, tone: "info", family: "control" }],
  [
    "runtime",
    { label: m.browser_changed_the_runtime, icon: Monitor, tone: "info", family: "runtime" },
  ],
  [
    "save_screenshot",
    { label: m.browser_saved_a_screenshot, icon: ImageIcon, tone: "neutral", family: "screenshot" },
  ],
  [
    "annotation-commit",
    {
      label: m.browser_sent_an_annotation,
      icon: MessageSquare,
      tone: "neutral",
      family: "annotation",
    },
  ],
  [
    "request-login",
    { label: m.browser_requested_sign_in, icon: KeyRound, tone: "attn", family: "sign-in" },
  ],
  [
    "login-ack",
    { label: m.browser_acknowledged_sign_in, icon: KeyRound, tone: "attn", family: "sign-in" },
  ],
  [
    "login-resolve",
    {
      label: m.browser_answered_the_sign_in_request,
      icon: KeyRound,
      tone: "attn",
      family: "sign-in",
    },
  ],
  [
    "login-import",
    {
      label: m.browser_imported_chrome_logins,
      icon: KeyRound,
      tone: "neutral",
      family: "login-import",
    },
  ],
  [
    "login-remove",
    {
      label: m.browser_removed_imported_logins,
      icon: KeyRound,
      tone: "neutral",
      family: "login-import",
    },
  ],
  [
    "error",
    { label: m.browser_an_action_failed, icon: AlertCircle, tone: "destructive", family: "error" },
  ],
]);

export function journalFamily(kind: string) {
  return kinds.get(kind)?.family ?? kind;
}

export function browserJournalKind(kind: string, locale: Locale = getLocale()) {
  const item: JournalKind = kinds.get(kind) ?? {
    label: m.browser_other_activity,
    icon: History,
    tone: "neutral",
    family: kind,
  };
  return { ...item, label: item.label({}, { locale }) };
}
