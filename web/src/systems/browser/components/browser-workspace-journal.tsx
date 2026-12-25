import { browserOwnerName } from "../lib/browser-owner";
import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useTopbarSlot } from "@compozy/ui";
import { History } from "@compozy/ui/icons";
import type { BrowserScope, BrowserSessionTarget, BrowserJournalEntry } from "../types";
import { useJournalFilters } from "../hooks/use-journal-filters";
import { useBrowserTabs } from "../hooks/use-browser-tabs";
import { BrowserJournalArtifact, BrowserJournalThumbnail } from "./browser-journal-artifact";
import { JOURNAL_LOGINS_TAB } from "./browser-journal-kind";
import { BrowserJournalPage } from "./browser-journal-page";
import { journalDay, journalTitle, tabLabel, type JournalItem } from "./browser-journal-rows";

export interface BrowserWorkspaceJournalProps extends BrowserScope {
  readOnly?: boolean;
  sessions?: readonly BrowserSessionTarget[];
  tabId?: string;
  journalKind?: string;
  projectNames?: Record<string, string>;
  onOpenTab?: (id: string, owner?: string) => void;
  onOpenStart?: () => void;
  onOpenSession?: (id: string, owner?: string) => void;
}
export function BrowserWorkspaceJournal(props: BrowserWorkspaceJournalProps) {
  const locale = useLocale();

  const start = props.onOpenStart;
  useTopbarSlot({
    glyph: <History />,
    crumb: m.browser_journal({}, { locale }),
    crumbs: start
      ? [{ id: "browser", label: m.browser_browser({}, { locale }), onSelect: start }]
      : undefined,
    onBack: start,
  });
  return <JournalController key={JSON.stringify([props.tabId, props.journalKind])} {...props} />;
}

function actorName(entry: BrowserJournalEntry, locale: Locale) {
  if (entry.actor_kind === "human") return m.browser_you({}, { locale });
  const name = entry.actor_label?.trim();
  if (name && name !== entry.session_id && !/^(agent:|sess-|brw_)/.test(name)) return name;
  switch (entry.actor_kind) {
    case "agent":
      return m.browser_agent({}, { locale });
    case "app":
      return m.browser_app({}, { locale });
    case "extension":
      return m.browser_extension({}, { locale });
    case "system":
      return m.browser_system({}, { locale });
    default:
      return "";
  }
}

function JournalController(props: BrowserWorkspaceJournalProps) {
  const locale = useLocale();

  const { journal, catalog, controls } = useJournalFilters(props, {
    tab_id: props.tabId,
    kind: props.journalKind,
  });
  const tabs = useBrowserTabs(props);
  const live = new Map(tabs.tabs.map(t => [t.tab_id, t]));
  const tabsKnown = tabs.isSuccess && !tabs.hasNextPage;
  const names = new Map(props.sessions?.map(s => [s.id, s.title]));
  const sessions = (catalog?.sessions ?? []).map(f => ({
    ...f,
    label:
      names.get(f.value) ||
      (f.label !== f.value && f.label) ||
      m.browser_previous_session({}, { locale }),
  }));
  const sessionNames = new Map(sessions.map(s => [s.value, s.label]));
  const pages = (catalog?.tabs ?? []).filter(f => f.value !== JOURNAL_LOGINS_TAB);
  const choices = pages.map(f => {
    const tab = live.get(f.value);
    return {
      ...f,
      label: tab
        ? tabLabel(tab.url, tab.title, locale)
        : (f.label !== f.value && f.label) || m.browser_previous_tab({}, { locale }),
      icon: tab?.favicon_url,
      detail: tab
        ? m.browser_open({}, { locale })
        : tabsKnown
          ? m.browser_closed_label({}, { locale })
          : undefined,
    };
  });
  function artifactScope(id: string) {
    return props.workspaceId === "global"
      ? {
          ...props,
          workspaceId: journal.entries.find(entry => entry.artifact_id === id)?.workspace_id ?? "",
        }
      : props;
  }
  const now = new Date(journal.dataUpdatedAt);
  const items = journal.entries.map((entry): JournalItem => {
    const tab = live.get(entry.tab_id);
    const sessionId = entry.session_id;
    return {
      entry,
      project:
        props.workspaceId === "global" && entry.workspace_id
          ? browserOwnerName(entry.workspace_id, props.projectNames, locale)
          : undefined,
      day: journalDay(entry.created_at, now, locale),
      actor: actorName(entry, locale),
      sessionId,
      session: sessionId
        ? names.get(sessionId) ||
          sessionNames.get(sessionId) ||
          m.browser_previous_session({}, { locale })
        : undefined,
      title: journalTitle(entry, locale),
      tab:
        entry.tab_id === JOURNAL_LOGINS_TAB
          ? ""
          : tabLabel(entry.url, entry.tab_title || tab?.title, locale),
      icon: tab?.favicon_url,
      open: tab ? true : tabsKnown ? false : undefined,
      duration: entry.duration_ms,
      outcome: entry.outcome ?? (entry.kind === "error" ? "failed" : undefined),
      errorCode: entry.error_code,
      errorMessage: entry.error_code && entry.summary !== entry.kind ? entry.summary : undefined,
    };
  });
  const total = catalog?.kinds?.reduce((sum, group) => sum + group.count, 0);
  return (
    <BrowserJournalPage
      {...controls}
      items={items}
      tabs={choices}
      sessions={sessions}
      actors={catalog?.actors ?? []}
      kinds={catalog?.kinds ?? []}
      outcomes={catalog?.outcomes}
      total={journal.hasNextPage && total && total > items.length ? total : undefined}
      onStart={props.onOpenStart}
      onOpenTab={
        props.onOpenTab
          ? id =>
              props.onOpenTab?.(
                id,
                live.get(id)?.workspace_id ??
                  journal.entries.find(entry => entry.tab_id === id)?.workspace_id
              )
          : undefined
      }
      onOpenSession={props.onOpenSession}
      artifact={(id, full) =>
        full ? (
          <BrowserJournalArtifact scope={artifactScope(id)} id={id} />
        ) : (
          <BrowserJournalThumbnail scope={artifactScope(id)} id={id} />
        )
      }
    />
  );
}
