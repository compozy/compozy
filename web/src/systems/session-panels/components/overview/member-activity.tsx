import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn, Icon, Spinner, Timeline, TimelineEvent } from "@compozy/ui";
import {
  ChevronRight,
  CircleAlert,
  CornerDownRight,
  MessageSquare,
  RefreshCw,
  Terminal,
} from "@compozy/ui/icons";
import { type Ref, useId, useRef, useState } from "react";

import { getToolIcon } from "@/systems/session/lib/tool-labels";
import type { SessionPayload } from "@/systems/session/types";
import { useMemberActivity } from "../../hooks/use-member-activity";
import {
  activityRows,
  failedCall,
  type ActivityFilter,
  type MemberActivityRow,
  type MemberCall,
} from "../../lib/member-activity";
import { PanelClockTime } from "../blocks/panel-clock-time";

const tones = {
  Running: "text-brand-strong",
  Completed: "text-success",
  Failed: "text-destructive",
  Denied: "text-destructive",
  Interrupted: "text-warning",
  Waiting: "text-warning",
};

function ActivityTime({ timestamp }: { timestamp?: string }) {
  return timestamp ? (
    <PanelClockTime
      className="ms-auto shrink-0 text-micro font-normal text-muted-foreground"
      iso={timestamp}
    />
  ) : null;
}

function CallLine({ call }: { call: MemberCall }) {
  const locale = useLocale();
  const stateLabel = {
    Denied: m.panels_denied,
    Interrupted: m.panels_interrupted,
    Completed: m.panels_completed,
    Running: m.panels_running,
    Failed: m.panels_failed_2,
    Waiting: m.panels_waiting,
  }[call.state];
  return (
    <li className="flex min-w-0 items-center gap-2 py-1 text-meta">
      <Icon
        as={getToolIcon(call.name)}
        aria-hidden="true"
        className="size-3.5 text-muted-foreground"
      />
      <span className="min-w-0 flex-1 font-mono text-fg [overflow-wrap:anywhere]">{call.name}</span>
      <span className={cn("flex items-center gap-1.5", tones[call.state])}>
        <span aria-hidden="true" className="size-1.5 rounded-full bg-current" />
        {stateLabel({}, { locale })}
      </span>
      <ActivityTime timestamp={call.timestamp} />
    </li>
  );
}

interface ActivityEventProps {
  ref: Ref<HTMLLIElement>;
  onContext?: () => void;
}

// The shared rail uses physical offsets. Mirror its marker and time with the panel.
const eventClass = cn(
  "min-w-0 scroll-my-6 rounded-sm outline-none focus-visible:shadow-focus-ring rtl:pl-0 rtl:pr-6",
  "rtl:[&_[data-slot=timeline-event-marker]]:left-auto rtl:[&_[data-slot=timeline-event-marker]]:right-2 rtl:[&_[data-slot=timeline-event-marker]]:translate-x-1/2",
  "rtl:[&_[data-slot=timeline-event-time]]:ml-0 rtl:[&_[data-slot=timeline-event-time]]:mr-auto"
);

function ToolGroup({ calls, onContext, ref }: ActivityEventProps & { calls: MemberCall[] }) {
  const locale = useLocale();

  const listId = useId();
  const failures = calls.filter(failedCall).length;
  const [choice, setChoice] = useState<boolean>();
  const expanded = choice ?? (Boolean(onContext) || failures > 0);
  const names = [...new Set(calls.map(call => call.name))].join(" · ");
  return (
    <TimelineEvent
      ref={ref}
      tabIndex={-1}
      className={cn(eventClass, "[&_[data-slot=timeline-event-title]]:flex-1")}
      icon={Terminal}
      tone={failures ? "destructive" : "neutral"}
      title={
        <button
          type="button"
          className="flex min-h-7 w-full min-w-0 items-center gap-2 rounded-sm px-1 text-start text-meta tracking-normal text-fg-strong outline-none hover:bg-surface-2 focus-visible:shadow-focus-inset"
          aria-expanded={expanded}
          aria-controls={listId}
          onClick={() => setChoice(!expanded)}
        >
          <span className="shrink-0 font-medium tabular-nums">
            {calls.length}{" "}
            {calls.length === 1
              ? m.panels_tool_call({}, { locale })
              : m.panels_tool_calls({}, { locale })}
          </span>
          <span className="min-w-0 flex-1 truncate text-muted-foreground">
            {!expanded && names}
          </span>
          {failures > 0 && (
            <span className="shrink-0 text-destructive">
              {failures} {m.panels_failed({}, { locale })}
            </span>
          )}
          <ChevronRight
            aria-hidden="true"
            className={cn(
              "size-3.5 shrink-0 text-muted-foreground motion-safe:transition-transform",
              expanded && "rotate-90"
            )}
          />
        </button>
      }
    >
      <ol
        id={listId}
        aria-label={m.panels_tool_calls_2({}, { locale })}
        hidden={!expanded}
        className="divide-y divide-line-soft"
      >
        {calls.map(call => (
          <CallLine key={call.id} call={call} />
        ))}
      </ol>
      {onContext && (
        <ContextLink
          onClick={() => {
            setChoice(true);
            onContext();
          }}
        />
      )}
    </TimelineEvent>
  );
}

function ContextLink({ onClick }: { onClick: () => void }) {
  const locale = useLocale();

  return (
    <Button
      variant="quiet"
      size="xs"
      type="button"
      className="mt-1 self-start text-brand-strong"
      onClick={onClick}
    >
      {m.panels_show_context({}, { locale })}
    </Button>
  );
}

const rowIcons = { input: CornerDownRight, reply: MessageSquare, error: CircleAlert };
const rowTones = { input: "neutral", reply: "info", error: "destructive" } as const;

function ActivityEntry({ row, onContext, ref }: ActivityEventProps & { row: MemberActivityRow }) {
  const locale = useLocale();
  const rowLabels = {
    input: m.panels_input({}, { locale }),
    reply: m.panels_reply({}, { locale }),
    error: m.panels_session_error({}, { locale }),
  };
  if (row.kind === "tools") return <ToolGroup calls={row.calls} onContext={onContext} ref={ref} />;
  return (
    <TimelineEvent
      ref={ref}
      tabIndex={-1}
      className={eventClass}
      icon={rowIcons[row.kind]}
      tone={rowTones[row.kind]}
      title={
        <span
          className={cn("text-meta tracking-normal", row.kind === "error" && "text-destructive")}
        >
          {rowLabels[row.kind]}
        </span>
      }
      time={row.timestamp && <ActivityTime timestamp={row.timestamp} />}
      description={
        row.kind !== "error" && (
          <span className="text-small-body leading-relaxed whitespace-pre-wrap text-fg [overflow-wrap:anywhere]">
            {row.text}
          </span>
        )
      }
    >
      {onContext && <ContextLink onClick={onContext} />}
    </TimelineEvent>
  );
}

function ActivityFilters({
  rows,
  filter,
  onChange,
}: {
  rows: MemberActivityRow[];
  filter: ActivityFilter;
  onChange: (value: ActivityFilter) => void;
}) {
  const locale = useLocale();

  const calls = rows.flatMap(row => (row.kind === "tools" ? row.calls : []));
  const errors = rows.filter(row => row.kind === "error").length + calls.filter(failedCall).length;
  const labels = {
    All: m.panels_all({}, { locale }),
    Tools: m.panels_activity_tools({}, { locale }),
    Errors: m.panels_activity_errors({}, { locale }),
  };
  const counts = { All: undefined, Tools: calls.length, Errors: errors };
  return (
    <div
      role="group"
      aria-label={m.panels_filter_activity({}, { locale })}
      className="flex flex-wrap items-center gap-1"
    >
      {(["All", "Tools", "Errors"] as const).map(value => (
        <Button
          key={value}
          type="button"
          size="xs"
          variant={filter === value ? "secondary" : "quiet"}
          aria-label={labels[value]}
          aria-pressed={filter === value}
          onClick={() => onChange(value)}
        >
          {labels[value]}
          {value !== "All" && (
            <span
              className={cn(
                "tabular-nums text-muted-foreground",
                value === "Errors" && errors > 0 && "text-destructive"
              )}
            >
              {counts[value]}
            </span>
          )}
        </Button>
      ))}
    </div>
  );
}

function ActivityList({ rows, partial }: { rows: MemberActivityRow[]; partial: boolean }) {
  const locale = useLocale();

  const [filter, setFilter] = useState<ActivityFilter>("All");
  const focusRow = useRef<string | null>(null);
  const visible = activityRows(rows, filter);
  if (!rows.length)
    return (
      <p className="py-3 text-meta text-muted-foreground">
        {m.panels_no_visible_activity_in_recent_entries({}, { locale })}
      </p>
    );
  return (
    <>
      <ActivityFilters rows={rows} filter={filter} onChange={setFilter} />
      {partial && (
        <p className="my-2 text-micro text-muted-foreground">
          {m.panels_earlier_entries_are_available_in_the_full_session({}, { locale })}
        </p>
      )}
      {!visible.length && (
        <p role="status" className="py-3 text-meta text-muted-foreground">
          {filter === "Tools"
            ? m.panels_no_tools({}, { locale })
            : m.panels_no_errors({}, { locale })}
        </p>
      )}
      {visible.length > 0 && (
        <Timeline
          ariaLabel={m.panels_activity_history({}, { locale })}
          className="mt-2 min-w-0 before:bg-line-soft rtl:before:left-auto rtl:before:right-2"
        >
          {visible.map(row => (
            <ActivityEntry
              key={row.id}
              row={row}
              ref={node => {
                if (!node || focusRow.current !== row.id || filter !== "All") return;
                focusRow.current = null;
                node.focus({ preventScroll: true });
                node.scrollIntoView?.({ block: "center" });
              }}
              onContext={
                filter === "All"
                  ? undefined
                  : () => {
                      focusRow.current = row.id;
                      setFilter("All");
                    }
              }
            />
          ))}
        </Timeline>
      )}
    </>
  );
}

type ActivityQuery = ReturnType<typeof useMemberActivity>;

function ActivityBody({ activity }: { activity: ActivityQuery }) {
  const locale = useLocale();

  if (activity.unavailable)
    return (
      <p role="status" className="text-meta text-muted-foreground">
        {m.panels_activity_unavailable({}, { locale })}
      </p>
    );
  if (activity.error)
    return (
      <div
        role="status"
        className="flex items-center justify-between gap-2 text-meta text-muted-foreground"
      >
        {m.panels_couldnt_load_activity({}, { locale })}
        <Button
          type="button"
          variant="secondary"
          size="xs"
          disabled={activity.fetching}
          onClick={activity.refresh}
        >
          {m.panels_retry({}, { locale })}
        </Button>
      </div>
    );
  if (!activity.data)
    return (
      <div role="status" className="flex items-center gap-2 py-3 text-meta text-muted-foreground">
        <Spinner />
        {m.panels_loading_activity({}, { locale })}
      </div>
    );
  return (
    <ActivityList key={activity.key} rows={activity.data.rows} partial={activity.data.partial} />
  );
}

export function MemberActivity({ session }: { session: SessionPayload }) {
  const locale = useLocale();

  const activity = useMemberActivity(session);
  return (
    <section aria-label={m.panels_recent_activity({}, { locale })} className="min-w-0">
      <div className="mb-1.5 flex items-center justify-between gap-2">
        <h3 className="text-item-title font-medium text-fg-strong">
          {m.panels_recent_activity({}, { locale })}
        </h3>
        {!activity.unavailable && !activity.error && (
          <Button
            type="button"
            variant="quiet"
            size="icon-xs"
            aria-label={m.panels_refresh_activity({}, { locale })}
            disabled={activity.fetching}
            onClick={activity.refresh}
          >
            <RefreshCw
              aria-hidden="true"
              className={cn("size-3.5", activity.fetching && "motion-safe:animate-spin")}
            />
          </Button>
        )}
      </div>
      <ActivityBody activity={activity} />
    </section>
  );
}
