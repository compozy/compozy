import { useQuery } from "@tanstack/react-query";
import { browserFeatureUnavailable, browserQueries } from "../lib/query-options";
import { useState } from "react";
import { toast, useTopbarSlot } from "@compozy/ui";
import { History } from "@compozy/ui/icons";
import { useDebouncedValue } from "@/hooks/use-debounced-input";
import type {
  BrowserScope,
  BrowserSessionTarget,
  BrowserJournalFacets,
  BrowserJournalEntry,
} from "../types";
import { useBrowserJournal } from "../hooks/use-browser-journal";
import { useBrowserTabs } from "../hooks/use-browser-tabs";
import { saveBrowserFile } from "../lib/browser-download";
import { BrowserJournalArtifact, BrowserJournalThumbnail } from "./browser-journal-artifact";
import { BrowserJournalPage } from "./browser-journal-page";
import { journalDay, journalTitle, tabLabel, type JournalItem } from "./browser-journal-rows";
import type { ExportFormat, JournalFilters, Choice } from "./browser-journal-toolbar";

export interface BrowserWorkspaceJournalProps extends BrowserScope {
  readOnly?: boolean;
  sessions?: readonly BrowserSessionTarget[];
  tabId?: string;
  journalKind?: string;
  onOpenTab?: (id: string) => void;
  onOpenStart?: () => void;
  onOpenSession?: (id: string) => void;
}
export function BrowserWorkspaceJournal(props: BrowserWorkspaceJournalProps) {
  const start = props.onOpenStart;
  useTopbarSlot({
    glyph: <History />,
    crumb: "Journal",
    crumbs: start ? [{ id: "browser", label: "Browser", onSelect: start }] : undefined,
    onBack: start,
  });
  return <JournalController key={JSON.stringify([props.tabId, props.journalKind])} {...props} />;
}

function actorName(entry: BrowserJournalEntry) {
  if (entry.actor_kind === "human") return "You";
  const name = entry.actor_label?.trim();
  if (name && name !== entry.session_id && !/^(agent:|sess-|brw_)/.test(name)) return name;
  switch (entry.actor_kind) {
    case "agent":
      return "Agent";
    case "app":
      return "App";
    case "extension":
      return "Extension";
    case "system":
      return "System";
    default:
      return "";
  }
}

function JournalController(props: BrowserWorkspaceJournalProps) {
  const [filters, setFilters] = useState<JournalFilters>({
    tab_id: props.tabId,
    kind: props.journalKind,
  });
  const { q, tab_id, session_id, actor_kind, kind, outcome, since, until } = filters;
  const query = useDebouncedValue(q?.trim() ?? "");
  const exportFilters: JournalFilters = {
    tab_id,
    session_id,
    actor_kind,
    kind,
    outcome,
    since,
    until,
    q: q?.trim() || undefined,
  };
  const applied = { ...exportFilters, q: q ? query || undefined : undefined };
  const journal = useBrowserJournal(props, applied, true, exportFilters);
  const facets = useQuery(browserQueries.facets(props, applied));
  const noFacets = browserFeatureUnavailable(facets.error);
  const unsupported = browserFeatureUnavailable(journal.error);
  const catalog: (BrowserJournalFacets & { outcomes?: Choice[] }) | undefined = facets.data;
  const tabs = useBrowserTabs(props);
  const live = new Map(tabs.tabs.map(t => [t.tab_id, t]));
  const tabsKnown = tabs.isSuccess && !tabs.hasNextPage;
  const names = new Map(props.sessions?.map(s => [s.id, s.title]));
  const sessions = (catalog?.sessions ?? []).map(f => ({
    ...f,
    label: names.get(f.value) || (f.label !== f.value && f.label) || "Previous session",
  }));
  const sessionNames = new Map(sessions.map(s => [s.value, s.label]));
  const choices = (catalog?.tabs ?? []).map(f => {
    const tab = live.get(f.value);
    return {
      ...f,
      label: tab
        ? tabLabel(tab.url, tab.title)
        : (f.label !== f.value && f.label) || "Previous tab",
      icon: tab?.favicon_url,
      detail: tab ? "Open" : tabsKnown ? "Closed" : undefined,
    };
  });
  const now = new Date(journal.dataUpdatedAt);
  const items = journal.entries.map((entry): JournalItem => {
    const tab = live.get(entry.tab_id);
    const sessionId = entry.session_id;
    return {
      entry,
      day: journalDay(entry.created_at, now),
      actor: actorName(entry),
      sessionId,
      session: sessionId
        ? names.get(sessionId) || sessionNames.get(sessionId) || "Previous session"
        : undefined,
      title: journalTitle(entry),
      tab: tabLabel(entry.url, entry.tab_title || tab?.title),
      icon: tab?.favicon_url,
      open: tab ? true : tabsKnown ? false : undefined,
      duration: entry.duration_ms,
      outcome: entry.outcome ?? (entry.kind === "error" ? "failed" : undefined),
      errorCode: entry.error_code,
      errorMessage: entry.error_code && entry.summary !== entry.kind ? entry.summary : undefined,
    };
  });
  const total = catalog?.kinds?.reduce((sum, group) => sum + group.count, 0);
  function download(format: ExportFormat) {
    const filename = "browser-journal.zip";
    journal.exportJournal.mutate(format, {
      onSuccess: blob => {
        saveBrowserFile(blob, filename);
        toast.success("Saved " + filename);
      },
      onError: error => toast.error(error.message),
    });
  }
  return (
    <BrowserJournalPage
      filters={filters}
      onChange={setFilters}
      items={items}
      tabs={choices}
      sessions={sessions}
      actors={catalog?.actors ?? []}
      kinds={catalog?.kinds ?? []}
      outcomes={catalog?.outcomes}
      total={journal.hasNextPage && total && total > items.length ? total : undefined}
      loading={journal.isPending}
      failed={journal.isError || (facets.isError && !noFacets)}
      noFacets={noFacets}
      unsupported={unsupported}
      fetching={journal.isFetching}
      more={journal.hasNextPage}
      onMore={() => void journal.fetchNextPage({ cancelRefetch: false })}
      onRetry={() => {
        if (journal.isError) void journal.refetch();
        if (facets.isError && !noFacets) void facets.refetch();
      }}
      onStart={props.onOpenStart}
      onOpenTab={props.onOpenTab}
      onOpenSession={props.onOpenSession}
      exporting={journal.exportJournal.isPending}
      onExport={props.readOnly || unsupported ? undefined : download}
      artifact={(id, full) =>
        full ? (
          <BrowserJournalArtifact scope={props} id={id} />
        ) : (
          <BrowserJournalThumbnail scope={props} id={id} />
        )
      }
    />
  );
}
