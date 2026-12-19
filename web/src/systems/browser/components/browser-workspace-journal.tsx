import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import {
  Button,
  Empty,
  Input,
  NativeSelect,
  SearchInput,
  Spinner,
  Timeline,
  TimelineEvent,
  VirtualList,
  useVirtualList,
  useTopbarSlot,
  toast,
} from "@compozy/ui";
import { Download, History, SearchX } from "@compozy/ui/icons";
import type {
  BrowserJournalFilters,
  BrowserJournalEntry,
  BrowserScope,
  BrowserSessionTarget,
} from "../types";
import { useBrowserJournal } from "../hooks/use-browser-journal";
import { useBrowserTabs } from "../hooks/use-browser-tabs";
import { saveBrowserFile } from "../lib/browser-download";
import { BrowserJournalArtifact } from "./browser-journal-artifact";

export interface BrowserWorkspaceJournalProps extends BrowserScope {
  readOnly?: boolean;
  sessions?: readonly BrowserSessionTarget[];
  tabId?: string;
  onOpenTab?: (id: string) => void;
}
function journalKindLabel(kind: string, locale = getLocale()) {
  switch (kind) {
    case "navigate":
      return m.browser_navigation({}, { locale });
    case "act":
      return m.browser_action({}, { locale });
    case "control":
      return m.browser_control_change({}, { locale });
    case "save_screenshot":
      return m.browser_screenshot({}, { locale });
    case "request-login":
      return m.browser_login_request({}, { locale });
    case "error":
      return m.browser_errors({}, { locale });
    default:
      return kind;
  }
}
function JournalKind({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  const locale = useLocale();

  return (
    <NativeSelect
      size="sm"
      aria-label={m.browser_event_kind({}, { locale })}
      value={value}
      onChange={event => onChange(event.target.value)}
    >
      <option value="">{m.browser_all_events({}, { locale })}</option>
      <option value="navigate">{m.browser_navigation({}, { locale })}</option>
      <option value="act">{m.browser_action({}, { locale })}</option>
      <option value="control">{m.browser_control_change({}, { locale })}</option>
      <option value="save_screenshot">{m.browser_screenshot({}, { locale })}</option>
      <option value="request-login">{m.browser_login_request({}, { locale })}</option>
      <option value="error">{m.browser_errors({}, { locale })}</option>
    </NativeSelect>
  );
}
function JournalTabFilter({
  scope,
  value,
  onChange,
}: {
  scope: BrowserScope;
  value: string;
  onChange: (next: string) => void;
}) {
  const locale = useLocale();

  const tabs = useBrowserTabs(scope);
  const journal = useBrowserJournal(scope, { limit: 200 });
  const choices = new Map<string, string>();
  for (const tab of tabs.tabs)
    choices.set(tab.tab_id, (tab.title || tab.url || tab.tab_id) + m.browser_live({}, { locale }));
  for (const row of journal.entries) {
    if (!row.tab_id || choices.has(row.tab_id)) continue;
    const suffix = tabs.isSuccess && !tabs.hasNextPage ? m.browser_closed({}, { locale }) : "";
    choices.set(row.tab_id, (row.url || row.tab_id) + suffix);
  }
  if (value && !choices.has(value)) choices.set(value, value);
  return (
    <NativeSelect
      size="sm"
      className="max-w-52"
      aria-label={m.browser_tab({}, { locale })}
      value={value}
      onChange={e => onChange(e.target.value)}
    >
      <option value="">{m.browser_all_tabs({}, { locale })}</option>
      {Array.from(choices, ([id, label]) => (
        <option key={id} value={id}>
          {label}
        </option>
      ))}
    </NativeSelect>
  );
}
function iso(raw: string) {
  const date = new Date(raw);
  return Number.isFinite(date.valueOf()) ? date.toISOString() : undefined;
}
export function BrowserWorkspaceJournal(props: BrowserWorkspaceJournalProps) {
  const locale = useLocale();

  const [filter, setFilter] = useState({
    tab_id: props.tabId ?? "",
    session_id: "",
    kind: "",
    since: "",
    until: "",
  });
  const update = (field: keyof typeof filter, value: string) =>
    setFilter(prev => ({ ...prev, [field]: value }));
  const invalid = Boolean(filter.since && filter.until && filter.since > filter.until);
  useTopbarSlot({
    glyph: <History />,
    crumb: m.browser_browser_journal({}, { locale }),
    toolbar: (
      <div className="flex w-full items-center gap-2 overflow-x-auto">
        <JournalTabFilter
          scope={props}
          value={filter.tab_id}
          onChange={next => update("tab_id", next)}
        />
        <NativeSelect
          aria-label={m.browser_session({}, { locale })}
          size="sm"
          value={filter.session_id}
          onChange={e => update("session_id", e.target.value)}
        >
          <option value="">{m.browser_all_sessions({}, { locale })}</option>
          {props.sessions?.map(session => (
            <option key={session.id} value={session.id}>
              {session.title}
            </option>
          ))}
        </NativeSelect>
        <JournalKind value={filter.kind} onChange={value => update("kind", value)} />
        <Input
          aria-label={m.browser_since({}, { locale })}
          type="datetime-local"
          className="w-48"
          value={filter.since}
          onChange={e => update("since", e.target.value)}
        />
        <Input
          aria-label={m.browser_until({}, { locale })}
          type="datetime-local"
          className="w-48"
          value={filter.until}
          onChange={e => update("until", e.target.value)}
        />
        <Button
          size="sm"
          variant="ghost"
          onClick={() => setFilter({ tab_id: "", session_id: "", kind: "", since: "", until: "" })}
        >
          {m.browser_reset({}, { locale })}
        </Button>
      </div>
    ),
  });
  if (invalid)
    return (
      <p className="p-4 text-small-body text-destructive" role="alert">
        {m.browser_the_end_must_follow_the_start({}, { locale })}
      </p>
    );
  return (
    <div className="mx-auto flex min-h-0 w-full max-w-5xl flex-1 flex-col gap-4 p-5">
      <BrowserJournalResults
        scope={props}
        readOnly={props.readOnly}
        onFilterTab={tab => update("tab_id", tab)}
        filters={{ ...filter, since: iso(filter.since), until: iso(filter.until) }}
      />
    </div>
  );
}

export function BrowserJournalResults({
  scope,
  filters,
  readOnly,
  onFilterTab,
}: {
  scope: BrowserScope;
  filters: BrowserJournalFilters;
  readOnly?: boolean;
  onFilterTab?: (id: string) => void;
}) {
  const locale = useLocale();

  const journal = useBrowserJournal(scope, filters);
  const [search, setSearch] = useState("");
  const [format, setFormat] = useState<"markdown-zip" | "json-zip">("markdown-zip");
  const query = search.trim().toLowerCase();
  const entries = query
    ? journal.entries.filter(entry =>
        [
          entry.summary,
          entry.url,
          entry.tab_id,
          entry.kind,
          journalKindLabel(entry.kind, locale),
        ].some(text => text?.toLowerCase().includes(query))
      )
    : journal.entries;
  const download = () =>
    journal.exportJournal.mutate(format, {
      onSuccess: blob => saveBrowserFile(blob, "browser-journal.zip"),
      onError: error => toast.error(error.message),
    });
  return (
    <>
      <div className="flex shrink-0 flex-wrap items-center gap-2">
        <SearchInput
          aria-label={m.browser_search_loaded_entries({}, { locale })}
          placeholder={m.browser_search_loaded_entries({}, { locale })}
          value={search}
          onChange={setSearch}
        />
        <Button
          size="sm"
          variant="ghost"
          onClick={() => void journal.refetch()}
          disabled={journal.isFetching}
        >
          {m.browser_refresh({}, { locale })}
        </Button>
        {!readOnly && (
          <>
            <NativeSelect
              size="sm"
              aria-label={m.browser_export_format({}, { locale })}
              value={format}
              onChange={event =>
                setFormat(event.target.value === "json-zip" ? "json-zip" : "markdown-zip")
              }
            >
              <option value="markdown-zip">{m.browser_markdown_zip({}, { locale })}</option>
              <option value="json-zip">{m.browser_json_zip({}, { locale })}</option>
            </NativeSelect>
            <Button
              size="sm"
              variant="secondary"
              disabled={
                !journal.entries.length || journal.exportJournal.isPending || Boolean(query)
              }
              onClick={download}
            >
              <Download />
              {m.browser_export_zip({}, { locale })}
            </Button>
          </>
        )}
      </div>
      {query && (
        <p className="text-meta text-muted-foreground">
          {m.browser_search_covers_loaded_entries_clear_the_search_to({}, { locale })}
        </p>
      )}
      {journal.error && (
        <p role="alert" className="text-small-body text-destructive">
          {journal.error.message}
        </p>
      )}
      {journal.isPending ? (
        <Spinner />
      ) : (
        <JournalTimeline entries={entries} scope={scope} onFilterTab={onFilterTab} />
      )}
      {journal.hasNextPage && (
        <Button
          size="sm"
          variant="ghost"
          disabled={journal.isFetching}
          onClick={() => void journal.fetchNextPage()}
        >
          {m.browser_load_older_entries({}, { locale })}
        </Button>
      )}
    </>
  );
}

function JournalTimeline({
  entries,
  scope,
  onFilterTab,
}: {
  entries: BrowserJournalEntry[];
  scope: BrowserScope;
  onFilterTab?: (id: string) => void;
}) {
  const locale = useLocale();

  const list = useVirtualList({
    items: entries,
    getKey: entry => entry.id,
    estimateSize: () => 102,
  });
  if (!entries.length)
    return (
      <Empty
        icon={SearchX}
        title={m.browser_no_matching_entries({}, { locale })}
        description={m.browser_change_a_filter_or_choose_another_tab({}, { locale })}
      />
    );
  const render = (entry: BrowserJournalEntry) => (
    <TimelineEvent
      key={entry.id}
      tone={entry.kind === "error" ? "destructive" : "neutral"}
      title={entry.summary || (locale === "en" ? entry.kind : journalKindLabel(entry.kind, locale))}
      time={new Date(entry.created_at).toLocaleString(locale)}
      description={
        <span className="block truncate text-meta">
          {locale === "en" ? entry.kind : journalKindLabel(entry.kind, locale)} · {entry.url}
        </span>
      }
      className="pb-2"
    >
      {onFilterTab && entry.tab_id && (
        <Button variant="ghost" size="sm" onClick={() => onFilterTab(entry.tab_id)}>
          {m.browser_filter_by_tab({}, { locale })}
        </Button>
      )}
      {entry.artifact_id && <BrowserJournalArtifact scope={scope} id={entry.artifact_id} />}
    </TimelineEvent>
  );
  if (entries.length > 60)
    return (
      <VirtualList
        className="min-h-0 flex-1"
        list={list}
        renderItem={entry => <Timeline>{render(entry)}</Timeline>}
      />
    );
  return (
    <div className="min-h-0 flex-1 overflow-y-auto">
      <Timeline>{entries.map(render)}</Timeline>
    </div>
  );
}
