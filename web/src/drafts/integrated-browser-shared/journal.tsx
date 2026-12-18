import { useState, type ReactNode } from "react";
import {
  Alert,
  AlertDescription,
  Button,
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  Empty,
  Eyebrow,
  Input,
  NativeSelect,
  Pill,
  PillGroup,
  ResizableDrawer,
  Switch,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  Timeline,
  TimelineEvent,
  VirtualList,
  useVirtualList,
} from "@compozy/ui";
import { ArrowRight, Check, Download, History, Lock, SearchX } from "@compozy/ui/icons";
import { checkout, origin, session } from "@/systems/browser/mocks/browser-fixtures";
import { closedUrl, entries, logs } from "@/systems/browser/mocks/journal-fixtures";
import { OsWindowSurface } from "@/systems/os/components/os-window-surface";
import { Desk } from "./desk";
import { PageImage, StorePage } from "./checkout";
import { visit, type Scene } from "./navigation";

function EventList({ rows, volume }: { rows: typeof entries; volume: boolean }) {
  const [preview, setPreview] = useState(false);
  const all = Array.from({ length: volume ? 120 : 1 }, (_, i) =>
    rows.map(row => ({
      ...row,
      key: i + "-" + row.at,
      day: volume ? "Run " + (i + 1) + " · " : "",
    }))
  ).flat();
  const list = useVirtualList({ items: all, getKey: row => row.key, estimateSize: () => 90 });
  if (!all.length)
    return (
      <Empty
        icon={SearchX}
        title="No matching entries"
        description="Change a filter or choose another tab."
      />
    );
  const render = (row: (typeof all)[number]) => (
    <TimelineEvent
      key={row.key}
      tone={row.kind === "error" ? "destructive" : "neutral"}
      title={row.summary}
      time={row.at}
      description={
        <>
          {row.day}
          {row.who} · {row.session}
          <span className="block truncate text-meta">{row.url}</span>
        </>
      }
      className="pb-2"
    >
      {row.kind === "snapshot" && (
        <Button
          aria-label="Inspect screenshot"
          variant="ghost"
          className="h-auto! w-40 rounded-md p-0"
          onClick={() => setPreview(true)}
        >
          <PageImage />
        </Button>
      )}
    </TimelineEvent>
  );
  return (
    <>
      {volume ? (
        <VirtualList
          className="flex-1"
          list={list}
          renderItem={row => <Timeline>{render(row)}</Timeline>}
        />
      ) : (
        <Timeline className="mt-3">{all.map(render)}</Timeline>
      )}
      <Dialog open={preview} onOpenChange={setPreview}>
        <DialogContent className="max-w-4xl">
          <DialogHeader>
            <DialogTitle>Checkout screenshot</DialogTitle>
          </DialogHeader>
          <div inert className="max-h-[65dvh] overflow-auto">
            <StorePage disabled />
          </div>
        </DialogContent>
      </Dialog>
    </>
  );
}

function ExportBundle({ disabled, completed = false }: { disabled: boolean; completed?: boolean }) {
  const [format, setFormat] = useState("Markdown");
  const [ready, setReady] = useState(completed);
  return (
    <div className="flex flex-wrap items-center gap-2">
      <NativeSelect
        size="sm"
        aria-label="Bundle format"
        value={format}
        onChange={e => {
          setFormat(e.target.value);
          setReady(false);
        }}
      >
        <option>Markdown</option>
        <option>JSON</option>
      </NativeSelect>
      <Button variant="secondary" size="sm" disabled={disabled} onClick={() => setReady(true)}>
        <Download />
        Export portable bundle (.zip)
      </Button>
      {ready && !disabled && (
        <Pill tone="success" role="status">
          <Check className="size-3" />
          journal.{format === "JSON" ? "json" : "md"} + assets
        </Pill>
      )}
    </div>
  );
}

function Logs() {
  const [filter, setFilter] = useState("All");
  const [failed, setFailed] = useState(false);
  const [follow, setFollow] = useState(true);
  const selected = logs.filter(
    row =>
      (filter === "All" || filter === row.level || filter === row.kind) &&
      (!failed || row.level === "503" || row.level === "Error")
  );
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3 text-meta">
        <NativeSelect
          size="sm"
          aria-label="Log level or source"
          value={filter}
          onChange={event => setFilter(event.target.value)}
        >
          {["All", "Console", "Info", "Warning", "Error", "Network", "200", "503"].map(level => (
            <option key={level}>{level}</option>
          ))}
        </NativeSelect>
        <label className="flex items-center gap-2">
          <Switch checked={failed} onCheckedChange={setFailed} />
          Failed only
        </label>
        <label className="flex items-center gap-2">
          <Switch checked={follow} onCheckedChange={setFollow} />
          Follow
        </label>
      </div>
      <p className="text-meta text-muted-foreground">Dropped older entries · 200 per source</p>
      {selected.length ? (
        <Timeline>
          {selected.map(row => (
            <TimelineEvent
              key={row.kind + row.time}
              title={row.kind + " · " + row.level}
              time={row.time}
              description={row.text}
              tone={row.level === "503" || row.level === "Error" ? "destructive" : "neutral"}
            />
          ))}
        </Timeline>
      ) : (
        <Empty icon={SearchX} title="No matching logs" />
      )}
    </div>
  );
}

export function TabDrawer({
  state,
  viewer,
  open,
  close,
  children,
}: Scene & { open: boolean; close: () => void; children: ReactNode }) {
  const [width, setWidth] = useState(420);
  const [filter, setFilter] = useState("All");
  const rows = entries.filter(row => row.url === checkout && matches(filter, row));
  return (
    <ResizableDrawer
      open={open}
      width={width}
      onWidthChange={setWidth}
      onOpenChange={next => !next && close()}
      title="Tab activity"
      inlineBreakpoint={840}
      breakpointBasis="container"
      modal={false}
      content={
        <Tabs
          defaultValue={state === "logs" ? "logs" : "journal"}
          className="min-h-0 overflow-auto px-4 pb-5"
        >
          <TabsList>
            <TabsTrigger value="journal">Journal</TabsTrigger>
            <TabsTrigger value="logs">Logs</TabsTrigger>
          </TabsList>
          <TabsContent value="journal" className="space-y-4">
            {state === "incognito" ? (
              <Empty icon={Lock} title="Incognito tabs are not recorded in the journal" />
            ) : (
              <>
                <ActorFilter value={filter} onChange={setFilter} />
                <EventList rows={rows} volume={false} />
                <ExportBundle disabled={viewer || !rows.length} />
              </>
            )}
            <Button variant="ghost" size="sm" onClick={() => visit("journal")}>
              Workspace Journal
              <ArrowRight />
            </Button>
          </TabsContent>
          <TabsContent value="logs">
            <Logs />
          </TabsContent>
        </Tabs>
      }
    >
      {children}
    </ResizableDrawer>
  );
}

function matches(filter: string, row: (typeof entries)[number]) {
  return (
    filter === "All" ||
    (filter === "Errors"
      ? row.kind === "error"
      : row.who === (filter === "Agent" ? "Atlas" : "You"))
  );
}

function ActorFilter({ value, onChange }: { value: string; onChange: (next: string) => void }) {
  return (
    <PillGroup
      aria-label="Filter entries"
      value={value}
      onChange={onChange}
      items={["All", "Errors", "Agent", "Human"].map(label => ({ value: label, label }))}
    />
  );
}

export function WorkspaceJournal({ state, viewer }: Scene) {
  const [tab, setTab] = useState(["closed", "exported"].includes(state) ? closedUrl : "");
  const [who, setWho] = useState(state === "errors" ? "Errors" : "All");
  const [target, setTarget] = useState("");
  const [kind, setKind] = useState("");
  const [{ since, until }, setRange] = useState(
    state === "range" ? { since: "16:00", until: "16:30" } : { since: "", until: "" }
  );
  return (
    <Desk>
      <OsWindowSurface
        title="Browser Journal"
        glyph={<History className="size-4" />}
        onClose={() => visit("start")}
      >
        <div className="@container flex min-h-0 flex-1 flex-col">
          <div className="flex flex-wrap items-center gap-3 border-b border-line p-3">
            <ActorFilter value={who} onChange={setWho} />
            <NativeSelect
              aria-label="Browser tab"
              size="sm"
              className="max-w-full"
              value={tab}
              onChange={e => setTab(e.target.value)}
            >
              <option value="">All tabs</option>
              <option value={checkout}>Checkout · Live</option>
              <option value={closedUrl}>Checkout · Closed</option>
              <option value={origin + "/login"}>Team sign-in · Live</option>
            </NativeSelect>
            <NativeSelect
              aria-label="Session"
              size="sm"
              value={target}
              onChange={e => setTarget(e.target.value)}
            >
              <option value="">All sessions</option>
              <option>{session}</option>
              <option>Verify access</option>
            </NativeSelect>
            <NativeSelect
              aria-label="Event kind"
              size="sm"
              value={kind}
              onChange={e => setKind(e.target.value)}
            >
              <option value="">All events</option>
              {Object.entries({
                navigate: "Navigation",
                act: "Action",
                control_change: "Control change",
                snapshot: "Screenshot",
                login_request: "Login request",
                error: "Error",
              }).map(([key, label]) => (
                <option key={key} value={key}>
                  {label}
                </option>
              ))}
            </NativeSelect>
            <Input
              aria-label="Since"
              type="time"
              className="w-32"
              value={since}
              onChange={e => setRange({ since: e.target.value, until })}
            />
            <Input
              aria-label="Until"
              type="time"
              className="w-32"
              value={until}
              onChange={e => setRange({ since, until: e.target.value })}
            />
            <Button
              size="sm"
              variant="ghost"
              onClick={() => {
                setTab("");
                setKind("");
                setTarget("");
                setWho("All");
                setRange({ since: "", until: "" });
              }}
            >
              Clear filters
            </Button>
          </div>
          {state === "empty" ? (
            <Empty
              icon={History}
              title="No journal entries yet"
              description="This journal records activity in persistent browser tabs."
            />
          ) : (
            <JournalResults
              state={state}
              viewer={viewer}
              filters={{ tab, who, target, kind, since, until }}
            />
          )}
        </div>
      </OsWindowSurface>
    </Desk>
  );
}

type JournalFilters = {
  tab: string;
  who: string;
  target: string;
  kind: string;
  since: string;
  until: string;
};

function filteredEntries({ tab, who, target, kind, since, until }: JournalFilters) {
  return entries.filter(
    row =>
      (!tab || row.url === tab) &&
      (!target || row.session === target) &&
      (!kind || row.kind === kind) &&
      (!since || row.at >= since) &&
      (!until || row.at <= until) &&
      matches(who, row)
  );
}

function journalHeading(tab: string) {
  if (!tab) return "All browser tabs";
  return (tab === closedUrl ? "Closed tab · " : "Live tab · ") + tab;
}

function JournalResults({ state, viewer, filters }: Scene & { filters: JournalFilters }) {
  const { tab, who, target, kind, since, until } = filters;
  const rows = filteredEntries(filters);
  const volume = state === "volume";
  return (
    <div className="mx-auto flex min-h-0 w-full max-w-5xl flex-1 flex-col gap-4 overflow-y-auto p-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <Eyebrow>
            Today · {(rows.length * (volume ? 120 : 1)).toLocaleString("en-US")} entries
          </Eyebrow>
          <h2 className="mt-1 text-heading font-medium break-all">{journalHeading(tab)}</h2>
        </div>
        <ExportBundle
          key={[tab, who, target, kind, since, until].join()}
          completed={state === "exported" && tab === closedUrl}
          disabled={viewer || !rows.length}
        />
      </div>
      {since && until && since > until ? (
        <Alert>
          <AlertDescription>Choose an end time after the start time.</AlertDescription>
        </Alert>
      ) : (
        <EventList rows={rows} volume={volume} />
      )}
    </div>
  );
}
