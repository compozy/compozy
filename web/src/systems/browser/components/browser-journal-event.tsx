import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { getLocale, type Locale } from "@compozy/i18n";
import {
  Button,
  Pill,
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
  onOpenSession?: (id: string, owner?: string) => void;
  onSelectTab?: (id: string) => void;
  artifact?: (id: string, full: boolean) => React.ReactNode;
}
function duration(ms: number, locale: Locale = getLocale()) {
  return ms < 1000 ? ms.toLocaleString(locale) + " ms" : formatDuration(ms, { locale });
}
function timestamp(value: string, locale: Locale = getLocale()) {
  return new Date(value).toLocaleString(locale, {
    dateStyle: "medium",
    timeStyle: "medium",
    hourCycle: "h23",
  });
}
function EventTime({ item }: { item: JournalItem }) {
  const locale = useLocale();

  const date = new Date(item.entry.created_at);
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <time className="tabular-nums" dateTime={item.entry.created_at}>
            {date.toLocaleTimeString(locale, {
              hour: "2-digit",
              hourCycle: "h23",
              minute: "2-digit",
            })}
          </time>
        }
      />
      <TooltipContent>
        {timestamp(item.entry.created_at, locale)}
        {item.duration != null && " · " + duration(item.duration, locale)}
      </TooltipContent>
    </Tooltip>
  );
}
function EventActions({ item, onOpenTab }: JournalActions & { item: JournalItem }) {
  const locale = useLocale();

  return (
    <span className="absolute end-16 top-0 z-10 hidden gap-1 rounded-md bg-surface-2 group-focus-within/event:flex group-hover/event:flex [@media(hover:none)]:flex">
      {item.open && onOpenTab && (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={m.browser_open_tab({}, { locale })}
                onClick={() => onOpenTab(item.entry.tab_id)}
              >
                <ArrowUpRight />
              </Button>
            }
          />
          <TooltipContent>{m.browser_open_tab({}, { locale })}</TooltipContent>
        </Tooltip>
      )}
      {item.entry.url && (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={m.browser_copy_address({}, { locale })}
                onClick={() => void copyBrowserAddress(item.entry.url)}
              >
                <Copy />
              </Button>
            }
          />
          <TooltipContent>{m.browser_copy_address({}, { locale })}</TooltipContent>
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
  const locale = useLocale();

  const { item, run, expanded } = row;
  const { entry } = item;
  const kind = browserJournalKind(item.outcome === "failed" ? "error" : entry.kind, locale);
  const name = run
    ? m.browser_count_actions_on_page(
        { count: run.length, page: browserLocation(entry.url).path || item.tab },
        { locale }
      )
    : item.title;
  const shot = Boolean(entry.artifact_id);
  return (
    <TimelineEvent
      icon={kind.icon}
      tone={kind.tone}
      render={<div />}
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
          {item.project && <Pill size="xs">{item.project}</Pill>}
        </Button>
      }
      description={[item.actor, item.session].filter(Boolean).join(" · ")}
      time={<EventTime item={item} />}
      meta={
        item.tab ? (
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
        ) : null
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
  const locale = useLocale();

  const { entry } = item;
  return (
    <div ref={ref} className="min-h-0 space-y-4 overflow-auto px-4 pb-5 text-small-body">
      <h3 className="text-body font-medium">{item.title}</h3>
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-4 gap-y-3 [&>dt]:text-muted-foreground">
        {item.actor && (
          <>
            <dt>{m.browser_actor({}, { locale })}</dt>
            <dd>{item.actor}</dd>
          </>
        )}
        {item.session && (
          <>
            <dt>{m.browser_session({}, { locale })}</dt>
            <dd>
              {item.sessionId && actions.onOpenSession ? (
                <Button
                  size="sm"
                  variant="link"
                  className="max-w-full px-0"
                  onClick={() => actions.onOpenSession?.(item.sessionId!, item.entry.workspace_id)}
                >
                  <span className="truncate">{item.session}</span>
                </Button>
              ) : (
                item.session
              )}
            </dd>
          </>
        )}
        {item.tab && (
          <>
            <dt>{m.browser_tab({}, { locale })}</dt>
            <dd className="break-words">{item.tab}</dd>
          </>
        )}
        {entry.url && (
          <>
            <dt>{m.browser_address({}, { locale })}</dt>
            <dd className="flex items-start gap-2">
              <span className="min-w-0 flex-1 break-all">{entry.url}</span>
              <Button
                variant="secondary"
                size="sm"
                onClick={() => void copyBrowserAddress(entry.url)}
              >
                <Copy />
                {m.browser_copy({}, { locale })}
              </Button>
            </dd>
          </>
        )}
        <dt>{m.browser_time({}, { locale })}</dt>
        <dd>
          <time dateTime={entry.created_at}>{timestamp(entry.created_at, locale)}</time>
        </dd>
        {item.duration != null && (
          <>
            <dt>{m.browser_duration({}, { locale })}</dt>
            <dd>{duration(item.duration, locale)}</dd>
          </>
        )}
        {item.outcome && (
          <>
            <dt>{m.browser_result({}, { locale })}</dt>
            <dd>
              {resultLabels(locale)[item.outcome] ?? m.browser_unknown_result({}, { locale })}
            </dd>
          </>
        )}
        {item.errorCode && (
          <>
            <dt>{m.browser_error({}, { locale })}</dt>
            <dd className="break-words text-destructive">
              {item.errorMessage ||
                m.browser_the_browser_could_not_complete_this_action({}, { locale })}{" "}
              <code>{item.errorCode}</code>
            </dd>
          </>
        )}
      </dl>
      {entry.artifact_id && actions.artifact?.(entry.artifact_id, true)}
    </div>
  );
}
const resultLabels = (locale: Locale): Record<string, string> => ({
  ok: m.browser_completed({}, { locale }),
  failed: m.browser_failed({}, { locale }),
  interrupted: m.browser_interrupted({}, { locale }),
  applied_unrecorded: m.browser_applied_without_a_record({}, { locale }),
});
