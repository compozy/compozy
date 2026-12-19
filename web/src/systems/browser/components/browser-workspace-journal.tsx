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
import { browserApi } from "../adapters/browser-api";

export interface BrowserWorkspaceJournalProps extends BrowserScope {
  readOnly?: boolean;
  sessions?: readonly BrowserSessionTarget[];
  tabId?: string;
  onOpenTab?: (id: string) => void;
}
function JournalKind({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  return (
    <NativeSelect
      size="sm"
      aria-label="Event kind"
      value={value}
      onChange={event => onChange(event.target.value)}
    >
      <option value="">All events</option>
      <option value="navigate">Navigation</option>
      <option value="act">Action</option>
      <option value="control_change">Control change</option>
      <option value="snapshot">Screenshot</option>
      <option value="login_request">Login request</option>
      <option value="error">Errors</option>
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
  const tabs = useBrowserTabs(scope);
  const journal = useBrowserJournal(scope, { limit: 200 });
  const choices = new Map<string, string>();
  for (const tab of tabs.tabs)
    choices.set(tab.tab_id, (tab.title || tab.url || tab.tab_id) + " · Live");
  for (const row of journal.entries) {
    if (!row.tab_id || choices.has(row.tab_id)) continue;
    const suffix = tabs.isSuccess && !tabs.hasNextPage ? " · Closed" : "";
    choices.set(row.tab_id, (row.url || row.tab_id) + suffix);
  }
  if (value && !choices.has(value)) choices.set(value, value);
  return (
    <NativeSelect
      size="sm"
      className="max-w-52"
      aria-label="Tab"
      value={value}
      onChange={e => onChange(e.target.value)}
    >
      <option value="">All tabs</option>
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
    crumb: "Browser Journal",
    toolbar: (
      <div className="flex w-full items-center gap-2 overflow-x-auto">
        <JournalTabFilter
          scope={props}
          value={filter.tab_id}
          onChange={next => update("tab_id", next)}
        />
        <NativeSelect
          aria-label="Session"
          size="sm"
          value={filter.session_id}
          onChange={e => update("session_id", e.target.value)}
        >
          <option value="">All sessions</option>
          {props.sessions?.map(session => (
            <option key={session.id} value={session.id}>
              {session.title}
            </option>
          ))}
        </NativeSelect>
        <JournalKind value={filter.kind} onChange={value => update("kind", value)} />
        <Input
          aria-label="Since"
          type="datetime-local"
          className="w-48"
          value={filter.since}
          onChange={e => update("since", e.target.value)}
        />
        <Input
          aria-label="Until"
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
          Reset
        </Button>
      </div>
    ),
  });
  if (invalid)
    return (
      <p className="p-4 text-small-body text-destructive" role="alert">
        The end must follow the start.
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
  const journal = useBrowserJournal(scope, filters);
  const [search, setSearch] = useState("");
  const [format, setFormat] = useState<"markdown-zip" | "json-zip">("markdown-zip");
  const query = search.trim().toLowerCase();
  const entries = query
    ? journal.entries.filter(entry =>
        [entry.summary, entry.url, entry.tab_id, entry.kind].some(text =>
          text?.toLowerCase().includes(query)
        )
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
          aria-label="Search loaded entries"
          placeholder="Search loaded entries"
          value={search}
          onChange={setSearch}
        />
        <Button
          size="sm"
          variant="ghost"
          onClick={() => void journal.refetch()}
          disabled={journal.isFetching}
        >
          Refresh
        </Button>
        {!readOnly && (
          <>
            <NativeSelect
              size="sm"
              aria-label="Export format"
              value={format}
              onChange={event =>
                setFormat(event.target.value === "json-zip" ? "json-zip" : "markdown-zip")
              }
            >
              <option value="markdown-zip">Markdown ZIP</option>
              <option value="json-zip">JSON ZIP</option>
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
              Export ZIP
            </Button>
          </>
        )}
      </div>
      {query && (
        <p className="text-meta text-muted-foreground">
          Search covers loaded entries. Clear the search to export all filtered entries.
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
          Load older entries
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
  const list = useVirtualList({
    items: entries,
    getKey: entry => entry.id,
    estimateSize: () => 102,
  });
  if (!entries.length)
    return (
      <Empty
        icon={SearchX}
        title="No matching entries"
        description="Change a filter or choose another tab."
      />
    );
  const render = (entry: BrowserJournalEntry) => (
    <TimelineEvent
      key={entry.id}
      tone={entry.kind === "error" ? "destructive" : "neutral"}
      title={entry.summary || entry.kind}
      time={new Date(entry.created_at).toLocaleString()}
      description={
        <span className="block truncate text-meta">
          {entry.kind} · {entry.url}
        </span>
      }
      className="pb-2"
    >
      {onFilterTab && entry.tab_id && (
        <Button variant="ghost" size="sm" onClick={() => onFilterTab(entry.tab_id)}>
          Filter by tab
        </Button>
      )}
      {entry.artifact_id && (
        <Button
          variant="ghost"
          size="sm"
          onClick={() =>
            void browserApi
              .artifact(scope, entry.artifact_id)
              .then(blob => saveBrowserFile(blob, entry.artifact_id))
              .catch(() => toast.error("This artifact is unavailable."))
          }
        >
          Save artifact
        </Button>
      )}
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
