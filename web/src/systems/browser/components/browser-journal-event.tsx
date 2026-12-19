import { Button, TimelineEvent, Tooltip, TooltipTrigger, TooltipContent } from "@compozy/ui";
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
function EventTime({ item }: { item: JournalItem }) {
  const date = new Date(item.entry.created_at);
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            size="sm"
            variant="ghost"
            className="h-auto p-0 font-mono text-meta tabular-nums text-subtle"
          >
            <time dateTime={item.entry.created_at}>
              {date.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" })}
            </time>
          </Button>
        }
      />
      <TooltipContent>
        {date.toLocaleString()}
        {item.duration != null && " · " + item.duration + " ms"}
      </TooltipContent>
    </Tooltip>
  );
}
function EventActions({ item, onOpenTab }: JournalActions & { item: JournalItem }) {
  return (
    <span className="absolute end-1 top-1 z-10 hidden gap-1 rounded-md bg-surface-2 group-focus-within/event:flex group-hover/event:flex [@media(hover:none)]:flex">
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
  onSelect,
  onToggle,
  ...actions
}: JournalActions & {
  row: JournalRow;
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
      className={
        "group/event rounded-md hover:bg-surface-2 focus-within:bg-surface-2 [&_[data-slot=timeline-event-body]]:gap-0 [&_[data-slot=timeline-event-body]]:pb-0 [&_[data-slot=timeline-event-title]]:flex-1 [&_[data-slot=timeline-event-title]]:truncate [&_[data-slot=timeline-event-meta]]:absolute [&_[data-slot=timeline-event-meta]]:end-1 [&_[data-slot=timeline-event-meta]]:top-6 [&_[data-slot=timeline-event-meta]]:max-w-1/2 " +
        (shot ? "h-[148px]" : "h-14")
      }
      title={
        <Button
          variant="ghost"
          size="sm"
          className="h-auto max-w-full justify-start truncate p-0 after:absolute after:inset-0 hover:bg-transparent"
          aria-expanded={run ? expanded : undefined}
          onClick={() => (run ? onToggle(entry.id) : onSelect(entry.id))}
        >
          {run && (expanded ? <ChevronDown /> : <ChevronRight />)}
          <span className="truncate">{name}</span>
        </Button>
      }
      description={
        <span className="block max-w-[45%] truncate">
          {[item.actor, item.session].filter(Boolean).join(" · ")}
        </span>
      }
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
      <p>{item.actor}</p>
      {item.session && item.sessionId && actions.onOpenSession && (
        <Button
          size="sm"
          variant="secondary"
          onClick={() => actions.onOpenSession?.(item.sessionId!)}
        >
          {item.session}
        </Button>
      )}
      <p>{item.tab}</p>
      {entry.url && (
        <div className="flex items-start gap-2">
          <span className="min-w-0 flex-1 break-all text-muted-foreground">{entry.url}</span>
          <Button variant="secondary" size="sm" onClick={() => void copyBrowserAddress(entry.url)}>
            <Copy />
            Copy
          </Button>
        </div>
      )}
      <p className="tabular-nums">
        {new Date(entry.created_at).toLocaleString()}
        {item.duration != null && " · " + item.duration + " ms"}
      </p>
      {item.outcome && <p>{resultLabels[item.outcome] ?? "Unknown result"}</p>}
      {item.errorCode && <p className="text-destructive">{item.errorCode}</p>}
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
