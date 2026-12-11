import { Button, cn, Icon, Spinner } from "@compozy/ui";
import {
  ChevronRight,
  CircleAlert,
  CornerDownRight,
  MessageSquare,
  RefreshCw,
  Terminal,
} from "@compozy/ui/icons";
import { useId, useRef, useState } from "react";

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
  Running: "text-brand-cyan",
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
        {call.state}
      </span>
      <ActivityTime timestamp={call.timestamp} />
    </li>
  );
}

function ToolGroup({ calls, onContext }: { calls: MemberCall[]; onContext?: () => void }) {
  const listId = useId();
  const failures = calls.filter(failedCall).length;
  const [choice, setChoice] = useState<boolean>();
  const expanded = choice ?? (Boolean(onContext) || failures > 0);
  const names = [...new Set(calls.map(call => call.name))].join(" · ");
  return (
    <>
      <button
        type="button"
        className="flex min-h-7 w-full min-w-0 items-center gap-2 rounded-sm text-start text-meta text-fg-strong outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring"
        aria-expanded={expanded}
        aria-controls={listId}
        onClick={() => setChoice(!expanded)}
      >
        <span className="shrink-0 font-medium tabular-nums">
          {calls.length} {calls.length === 1 ? "tool call" : "tool calls"}
        </span>
        <span className="min-w-0 flex-1 truncate text-muted-foreground">{!expanded && names}</span>
        {failures > 0 && <span className="shrink-0 text-destructive">{failures} failed</span>}
        <ChevronRight
          aria-hidden="true"
          className={cn(
            "size-3.5 shrink-0 text-muted-foreground motion-safe:transition-transform",
            expanded && "rotate-90"
          )}
        />
      </button>
      <ol id={listId} hidden={!expanded} className="divide-y divide-line-soft">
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
    </>
  );
}

function ContextLink({ onClick }: { onClick: () => void }) {
  return (
    <Button
      variant="quiet"
      size="xs"
      type="button"
      className="mt-1 text-brand-cyan"
      onClick={onClick}
    >
      Show context
    </Button>
  );
}

const rowLabels = { input: "Input", reply: "Reply", error: "Session error" };

const rowIcons = {
  input: CornerDownRight,
  reply: MessageSquare,
  error: CircleAlert,
  tools: Terminal,
};

function ActivityEntry({ row, onContext }: { row: MemberActivityRow; onContext?: () => void }) {
  if (row.kind === "tools") return <ToolGroup calls={row.calls} onContext={onContext} />;
  return (
    <>
      <div
        className={cn(
          "flex min-h-6 items-center gap-2 text-meta font-medium",
          row.kind === "error" ? "text-destructive" : "text-fg-strong"
        )}
      >
        {rowLabels[row.kind]}
        <ActivityTime timestamp={row.timestamp} />
      </div>
      {row.kind !== "error" && (
        <p className="m-0 text-small-body leading-relaxed whitespace-pre-wrap text-fg [overflow-wrap:anywhere]">
          {row.text}
        </p>
      )}
      {onContext && <ContextLink onClick={onContext} />}
    </>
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
  const calls = rows.flatMap(row => (row.kind === "tools" ? row.calls : []));
  const errors = rows.filter(row => row.kind === "error").length + calls.filter(failedCall).length;
  const counts = { All: undefined, Tools: calls.length, Errors: errors };
  return (
    <div role="group" aria-label="Filter activity" className="flex flex-wrap items-center gap-1">
      {(["All", "Tools", "Errors"] as const).map(value => (
        <Button
          key={value}
          type="button"
          size="xs"
          variant={filter === value ? "secondary" : "quiet"}
          aria-label={value}
          aria-pressed={filter === value}
          onClick={() => onChange(value)}
        >
          {value}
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
  const [filter, setFilter] = useState<ActivityFilter>("All");
  const focusRow = useRef<string | null>(null);
  const visible = activityRows(rows, filter);
  if (!rows.length)
    return (
      <p className="py-3 text-meta text-muted-foreground">No visible activity in recent entries.</p>
    );
  return (
    <>
      <ActivityFilters rows={rows} filter={filter} onChange={setFilter} />
      {partial && (
        <p className="my-2 text-micro text-muted-foreground">
          Earlier entries are available in the full session.
        </p>
      )}
      {!visible.length && (
        <p role="status" className="py-3 text-meta text-muted-foreground">
          No {filter.toLowerCase()} in recent activity.
        </p>
      )}
      <ol className="mt-2">
        {visible.map(row => {
          const Glyph = rowIcons[row.kind];
          return (
            <li
              key={row.id}
              tabIndex={-1}
              ref={node => {
                if (!node || focusRow.current !== row.id || filter !== "All") return;
                focusRow.current = null;
                node.focus({ preventScroll: true });
                node.scrollIntoView?.({ block: "center" });
              }}
              className="relative grid min-w-0 scroll-my-6 grid-cols-[1rem_minmax(0,1fr)] gap-2.5 rounded-sm pb-3 outline-none before:absolute before:bottom-0 before:top-6 before:start-2 before:w-px before:bg-line-soft last:before:hidden focus-visible:shadow-focus-ring"
            >
              <Glyph
                aria-hidden="true"
                className={cn(
                  "mt-1.5 size-4 text-muted-foreground",
                  row.kind === "reply" && "text-brand-cyan",
                  row.kind === "error" && "text-destructive"
                )}
              />
              <div className="min-w-0">
                <ActivityEntry
                  row={row}
                  onContext={
                    filter === "All"
                      ? undefined
                      : () => {
                          focusRow.current = row.id;
                          setFilter("All");
                        }
                  }
                />
              </div>
            </li>
          );
        })}
      </ol>
    </>
  );
}

type ActivityQuery = ReturnType<typeof useMemberActivity>;

function ActivityBody({ activity }: { activity: ActivityQuery }) {
  if (activity.unavailable)
    return (
      <p role="status" className="text-meta text-muted-foreground">
        Activity unavailable
      </p>
    );
  if (activity.error)
    return (
      <div
        role="status"
        className="flex items-center justify-between gap-2 text-meta text-muted-foreground"
      >
        Couldn’t load activity.
        <Button
          type="button"
          variant="secondary"
          size="xs"
          disabled={activity.fetching}
          onClick={activity.refresh}
        >
          Retry
        </Button>
      </div>
    );
  if (!activity.data)
    return (
      <div role="status" className="flex items-center gap-2 py-3 text-meta text-muted-foreground">
        <Spinner />
        Loading activity…
      </div>
    );
  return (
    <ActivityList key={activity.key} rows={activity.data.rows} partial={activity.data.partial} />
  );
}

export function MemberActivity({ session }: { session: SessionPayload }) {
  const activity = useMemberActivity(session);
  return (
    <section aria-label="Recent activity" className="min-w-0">
      <div className="mb-1.5 flex items-center justify-between gap-2">
        <h3 className="text-item-title font-medium text-fg-strong">Recent activity</h3>
        {!activity.unavailable && !activity.error && (
          <Button
            type="button"
            variant="quiet"
            size="icon-xs"
            aria-label="Refresh activity"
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
