import { useState, useRef, useEffect, type ReactNode } from "react";
import {
  Button,
  Empty,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Timeline,
  TimelineEvent,
  ResizableDrawer,
  Spinner,
  Switch,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from "@compozy/ui";
import { ArrowRight, Lock, SearchX } from "@compozy/ui/icons";
import { browserJournalKind } from "./browser-journal-kind";
import { journalTitle } from "./browser-journal-rows";
import { useBrowserJournal, useBrowserLogs } from "../hooks/use-browser-journal";
import type { BrowserLog, BrowserScope, BrowserTab } from "../types";

interface BrowserTabDrawerProps {
  open: boolean;
  onClose: () => void;
  onOpenJournal: () => void;
  scope: BrowserScope;
  tab: BrowserTab;
  readOnly?: boolean;
  children: ReactNode;
}
export function BrowserTabDrawer({
  scope,
  tab,
  open,
  onClose,
  onOpenJournal,
  children,
}: BrowserTabDrawerProps) {
  const [width, setWidth] = useState(420);
  return (
    <ResizableDrawer
      open={open}
      width={width}
      onWidthChange={setWidth}
      onOpenChange={next => {
        if (!next) onClose();
      }}
      title="Journal and logs"
      inlineBreakpoint={840}
      breakpointBasis="container"
      modal={false}
      content={
        open && (
          <Tabs
            defaultValue="journal"
            className="flex min-h-0 flex-1 flex-col overflow-auto px-4 pb-5"
          >
            <TabsList>
              <TabsTrigger value="journal">Journal</TabsTrigger>
              <TabsTrigger value="console">Console</TabsTrigger>
              <TabsTrigger value="network">Network</TabsTrigger>
            </TabsList>
            <TabsContent value="journal" className="flex min-h-0 flex-1 flex-col gap-3">
              {tab.browser_profile === "incognito" ? (
                <Empty icon={Lock} title="Incognito tabs are not recorded in the journal" />
              ) : (
                <TabHistory scope={scope} tabId={tab.tab_id} />
              )}
              <Button variant="ghost" size="sm" onClick={onOpenJournal}>
                Open Journal
                <ArrowRight />
              </Button>
            </TabsContent>
            {(["console", "network"] as const).map(kind => (
              <TabsContent key={kind} value={kind} className="min-h-0 overflow-auto">
                <BrowserLogs scope={scope} tabId={tab.tab_id} kind={kind} />
              </TabsContent>
            ))}
          </Tabs>
        )
      }
    >
      {children}
    </ResizableDrawer>
  );
}

function TabHistory({ scope, tabId }: { scope: BrowserScope; tabId: string }) {
  const history = useBrowserJournal(scope, { tab_id: tabId });
  if (history.isPending) return <Spinner />;
  if (history.error)
    return (
      <Empty
        size="compact"
        title="Could not load the Journal"
        action={<Button onClick={() => void history.refetch()}>Retry</Button>}
      />
    );
  if (!history.entries.length)
    return <Empty size="compact" icon={SearchX} title="No activity yet" />;
  return (
    <div className="min-h-0 flex-1 overflow-auto">
      <Timeline>
        {history.entries.map(entry => {
          const kind = browserJournalKind(entry.kind);
          return (
            <TimelineEvent
              key={entry.id}
              icon={kind.icon}
              title={journalTitle(entry)}
              description={entry.url}
              tone={entry.outcome === "failed" ? "destructive" : kind.tone}
              time={new Date(entry.created_at).toLocaleTimeString()}
            />
          );
        })}
      </Timeline>
      {history.hasNextPage && (
        <Button
          size="sm"
          variant="ghost"
          disabled={history.isFetchingNextPage}
          onClick={() => void history.fetchNextPage()}
        >
          Show more
        </Button>
      )}
    </div>
  );
}

const levels = [
  { value: "", label: "All levels" },
  { value: "debug", label: "Debug" },
  { value: "info", label: "Information" },
  { value: "warn", label: "Warnings" },
  { value: "error", label: "Errors" },
];

function BrowserLogs({
  scope,
  tabId,
  kind,
}: {
  scope: BrowserScope;
  tabId: string;
  kind: "console" | "network";
}) {
  const [filters, setFilters] = useState({ level: "", failed_only: false, after_seq: "" });
  const [follow, setFollow] = useState(false);
  const tail = useRef<HTMLDivElement>(null);
  // Follow the entire ring for this log kind. A paged read can miss the newest entry.
  const limit = follow ? 200 : 100;
  const logs = useBrowserLogs(scope, tabId, {
    kind,
    ...filters,
    after_seq: follow ? "" : filters.after_seq,
    limit,
  });
  const entries = logs.data?.entries ?? [];
  const hasMore =
    logs.data && "has_more" in logs.data ? logs.data.has_more === true : entries.length === limit;
  const last = entries.at(-1)?.seq;
  useEffect(() => {
    if (follow) tail.current?.scrollIntoView({ block: "nearest" });
  }, [follow, last]);
  return (
    <div className="space-y-3">
      <div className="sticky top-0 z-10 flex items-center justify-between gap-2 bg-canvas py-1">
        {kind === "console" ? (
          <Select
            items={levels}
            value={filters.level}
            onValueChange={value => {
              setFilters({ ...filters, level: value ?? "", after_seq: "" });
            }}
          >
            <SelectTrigger size="sm" aria-label="Level">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {levels.map(item => (
                <SelectItem value={item.value} key={item.value}>
                  {item.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : (
          <label className="flex items-center gap-2 text-meta">
            <Switch
              aria-label="Failed only"
              checked={filters.failed_only}
              onCheckedChange={next => {
                setFilters({ ...filters, failed_only: next, after_seq: "" });
              }}
            />
            Failed only
          </label>
        )}
        <label className="flex items-center gap-2 text-meta">
          <Switch aria-label="Follow" checked={follow} onCheckedChange={setFollow} />
          Follow
        </label>
      </div>
      <BrowserLogEntries logs={logs} />
      <div ref={tail} />
      {!follow && filters.after_seq && (
        <Button size="sm" variant="ghost" onClick={() => setFilters({ ...filters, after_seq: "" })}>
          Show earliest
        </Button>
      )}
      {!follow && hasMore && Boolean(logs.data?.next_after_seq) && (
        <Button
          variant="ghost"
          size="sm"
          onClick={() => setFilters({ ...filters, after_seq: String(logs.data?.next_after_seq) })}
        >
          Show newer
        </Button>
      )}
    </div>
  );
}

function BrowserLogEntries({ logs }: { logs: ReturnType<typeof useBrowserLogs> }) {
  const entries = logs.data?.entries ?? [];
  return (
    <>
      {Boolean(logs.data?.dropped_before_seq) && (
        <p className="text-meta text-muted-foreground">Earlier entries have expired.</p>
      )}
      {logs.error ? (
        <p role="alert">{logs.error.message}</p>
      ) : logs.isPending ? (
        <Spinner />
      ) : (
        !entries.length && <Empty icon={SearchX} title="No matching logs" />
      )}
      <Timeline>
        {entries.map(item => (
          <BrowserLogEvent key={item.seq} item={item} />
        ))}
      </Timeline>
    </>
  );
}

function BrowserLogEvent({ item }: { item: BrowserLog }) {
  return (
    <TimelineEvent
      tone={
        item.failed || item.level === "error"
          ? "destructive"
          : item.level === "warn"
            ? "warning"
            : "neutral"
      }
      time={new Date(item.timestamp).toLocaleTimeString()}
      title={<span className="wrap-anywhere">{item.text || item.url || item.error_text}</span>}
      description={item.url && item.error_text ? item.error_text : undefined}
      meta={
        <span className="text-meta">
          {item.level || item.method} {item.status}{" "}
          {item.duration_ms !== undefined && " · " + item.duration_ms + " ms"}
        </span>
      }
    />
  );
}
