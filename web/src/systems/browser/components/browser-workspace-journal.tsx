import { useState } from "react";
import { toast, useTopbarSlot } from "@compozy/ui";
import { History } from "@compozy/ui/icons";
import { useDebouncedValue } from "@/hooks/use-debounced-input";
import type { BrowserScope, BrowserSessionTarget, BrowserJournalFilters } from "../types";
import { useBrowserJournal } from "../hooks/use-browser-journal";
import { useBrowserTabs } from "../hooks/use-browser-tabs";
import { saveBrowserFile } from "../lib/browser-download";
import { BrowserJournalArtifact } from "./browser-journal-artifact";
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

export function BrowserJournalResults({
  scope,
  filters,
  readOnly,
}: {
  scope: BrowserScope;
  filters: BrowserJournalFilters;
  readOnly?: boolean;
}) {
  return <JournalController {...scope} tabId={filters.tab_id} readOnly={readOnly} lockedTab />;
}

function JournalController(props: BrowserWorkspaceJournalProps & { lockedTab?: boolean }) {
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
  const tabs = useBrowserTabs(props);
  const live = new Map(tabs.tabs.map(t => [t.tab_id, t]));
  const tabsKnown = tabs.isSuccess && !tabs.hasNextPage;
  const now = new Date(journal.dataUpdatedAt);
  const items = journal.entries.map((entry): JournalItem => {
    const tab = live.get(entry.tab_id);
    return {
      entry,
      day: journalDay(entry.created_at, now),
      actor: "",
      title: journalTitle(entry),
      tab: tabLabel(entry.url, tab?.title),
      open: tab ? true : tabsKnown ? false : undefined,
    };
  });
  const choices = new Map<string, Choice>();
  const kinds = new Map<string, Choice>();
  for (const item of items) {
    const { tab_id, kind } = item.entry;
    choices.set(tab_id, {
      value: tab_id,
      label: item.tab,
      count: (choices.get(tab_id)?.count ?? 0) + 1,
      detail: item.open ? "Open" : "Closed",
    });
    kinds.set(kind, { value: kind, label: kind, count: (kinds.get(kind)?.count ?? 0) + 1 });
  }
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
      lockedTab={props.lockedTab}
      items={items}
      tabs={[...choices.values()]}
      sessions={props.sessions?.map(s => ({ value: s.id, label: s.title, count: 0 })) ?? []}
      actors={[]}
      kinds={[...kinds.values()]}
      loading={journal.isPending}
      failed={journal.isError}
      fetching={journal.isFetching}
      more={journal.hasNextPage}
      onMore={() => void journal.fetchNextPage({ cancelRefetch: false })}
      onRetry={() => void journal.refetch()}
      onStart={props.onOpenStart}
      onOpenTab={props.onOpenTab}
      onOpenSession={props.onOpenSession}
      exporting={journal.exportJournal.isPending}
      onExport={props.readOnly ? undefined : download}
      artifact={(id, full) => (full ? <BrowserJournalArtifact scope={props} id={id} /> : null)}
    />
  );
}
