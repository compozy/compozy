import {
  Button,
  formatDuration,
  TimelineEvent,
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from "@compozy/ui";
import { ArrowUpRight, ChevronDown, ChevronRight, Copy } from "@compozy/ui/icons";
import { browserLocation, copyBrowserAddress } from "../lib/browser-address";
import { browserJournalKind } from "./browser-journal-kind";
import type { JournalItem, JournalRow } from "./browser-journal-rows";
import { BrowserSiteIcon } from "./browser-site-icon";

export interface JournalActions {
  onOpenTab?: (id: string) => void;
  onOpenSession?: (id: string) => void;
  onSelectTab?: (id: string) => void;
  artifact?: (id: string, full: boolean) => React.ReactNode;
}
function duration(ms: number) {
  return ms < 1000 ? ms.toLocaleString() + " ms" : formatDuration(ms);
}
function timestamp(value: string) {
  return new Date(value).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "medium" });
}
function EventTime({ item }: { item: JournalItem }) {
  const date = new Date(item.entry.created_at);
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <time className="tabular-nums" dateTime={item.entry.created_at}>
            {date.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" })}
          </time>
        }
      />
      <TooltipContent>
        {timestamp(item.entry.created_at)}
        {item.duration != null && " · " + duration(item.duration)}
      </TooltipContent>
    </Tooltip>
  );
}
function EventActions({ item, onOpenTab }: JournalActions & { item: JournalItem }) {
  return (
    <span className="absolute end-16 top-0 z-10 hidden gap-1 rounded-md bg-surface-2 group-focus-within/event:flex group-hover/event:flex [@media(hover:none)]:flex">
      {item.open && onOpenTab && (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label="Open tab"
                onClick={() => onOpenTab(item.entry.tab_id)}
              >
                <ArrowUpRight />
              </Button>
            }
          />
          <TooltipContent>Open tab</TooltipContent>
        </Tooltip>
      )}
      {item.entry.url && (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label="Copy address"
                onClick={() => void copyBrowserAddress(item.entry.url)}
              >
                <Copy />
              </Button>
            }
          />
          <TooltipContent>Copy address</TooltipContent>
        </Tooltip>
      )}
    </span>
  );
}
export function JournalEvent({
  row,
  current,
  onSelect,
  onToggle,
  ...actions
}: JournalActions & {
  row: JournalRow;
  current: boolean;
  onSelect: (id: string) => void;
  onToggle: (id: string) => void;
}) {
  const { item, run, expanded } = row;
  const { entry } = item;
  const kind = browserJournalKind(item.outcome === "failed" ? "error" : entry.kind);
  const name = run
    ? run.length + " actions on " + (browserLocation(entry.url).path || item.tab)
    : item.title;
  const shot = Boolean(entry.artifact_id);
  return (
    <TimelineEvent
      icon={kind.icon}
      tone={kind.tone}
      render={<div role="listitem" />}
      variant="compact"
      aria-current={current || undefined}
      className="group/event h-full rounded-md hover:bg-surface-2 focus-within:bg-surface-2 aria-current:bg-selected"
      title={
        <Button
          variant="ghost"
          size="sm"
          className="h-auto max-w-full justify-start truncate p-0 after:absolute after:inset-0 hover:bg-transparent"
          aria-expanded={run ? expanded : undefined}
          onClick={() => (run ? onToggle(row.id) : onSelect(entry.id))}
        >
          {run && (expanded ? <ChevronDown /> : <ChevronRight />)}
          <span className="truncate">{name}</span>
        </Button>
      }
      description={[item.actor, item.session].filter(Boolean).join(" · ")}
      time={<EventTime item={item} />}
      meta={
        <>
          <Button
            size="sm"
            variant="ghost"
            className={
              "h-5 max-w-full gap-1 px-1 text-meta " +
              (item.open === false ? "text-subtle" : "text-muted-foreground")
            }
            disabled={!actions.onSelectTab || !entry.tab_id}
            onClick={() => actions.onSelectTab?.(entry.tab_id)}
          >
            <BrowserSiteIcon src={item.icon} />
            <span className="truncate">{item.tab}</span>
          </Button>
        </>
      }
    >
      {!run && <EventActions item={item} {...actions} />}
      {shot && (
        <div className="mt-1 h-22 w-40 overflow-hidden rounded-md">
          {actions.artifact?.(entry.artifact_id, false)}
        </div>
      )}
    </TimelineEvent>
  );
}

export function JournalDetails({
  item,
  actions,
  ref,
}: {
  item: JournalItem;
  actions: JournalActions;
  ref: React.Ref<HTMLDivElement>;
}) {
  const { entry } = item;
  return (
    <div ref={ref} className="min-h-0 space-y-4 overflow-auto px-4 pb-5 text-small-body">
      <h3 className="text-body font-medium">{item.title}</h3>
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-4 gap-y-3 [&>dt]:text-muted-foreground">
        {item.actor && (
          <>
            <dt>Actor</dt>
            <dd>{item.actor}</dd>
          </>
        )}
        {item.session && (
          <>
            <dt>Session</dt>
            <dd>
              {item.sessionId && actions.onOpenSession ? (
                <Button
                  size="sm"
                  variant="link"
                  className="max-w-full px-0"
                  onClick={() => actions.onOpenSession?.(item.sessionId!)}
                >
                  <span className="truncate">{item.session}</span>
                </Button>
              ) : (
                item.session
              )}
            </dd>
          </>
        )}
        <dt>Tab</dt>
        <dd className="break-words">{item.tab}</dd>
        {entry.url && (
          <>
            <dt>Address</dt>
            <dd className="flex items-start gap-2">
              <span className="min-w-0 flex-1 break-all">{entry.url}</span>
              <Button
                variant="secondary"
                size="sm"
                onClick={() => void copyBrowserAddress(entry.url)}
              >
                <Copy />
                Copy
              </Button>
            </dd>
          </>
        )}
        <dt>Time</dt>
        <dd>
          <time dateTime={entry.created_at}>{timestamp(entry.created_at)}</time>
        </dd>
        {item.duration != null && (
          <>
            <dt>Duration</dt>
            <dd>{duration(item.duration)}</dd>
          </>
        )}
        {item.outcome && (
          <>
            <dt>Result</dt>
            <dd>{resultLabels[item.outcome] ?? "Unknown result"}</dd>
          </>
        )}
        {item.errorCode && (
          <>
            <dt>Error</dt>
            <dd className="break-words text-destructive">
              {item.errorMessage || "The browser could not complete this action."}{" "}
              <code>{item.errorCode}</code>
            </dd>
          </>
        )}
      </dl>
      {entry.artifact_id && actions.artifact?.(entry.artifact_id, true)}
    </div>
  );
}
const resultLabels: Record<string, string> = {
  ok: "Completed",
  failed: "Failed",
  interrupted: "Interrupted",
  applied_unrecorded: "Applied without a record",
};
