import { cn, Pill, Skeleton, StateGlyph, Time } from "@compozy/ui";
import { GitBranch, Lock } from "@compozy/ui/icons";

// Deep import: the session barrel reaches this system through the window, so a barrel edge here
// would close a cycle.
import { SessionBadgeMark } from "@/systems/session/components/session-badge-mark";

import { panelSessionFacts, type PanelBoundSession } from "../../lib/panel-bound-session";
import type { PanelRow } from "../../types";
import { PanelClockTime } from "./panel-clock-time";

/** Program tags, as quiet pills. */
export function PanelRowTags({ tags }: { tags: readonly string[] | undefined }) {
  return (
    <>
      {(tags ?? []).map(tag => (
        <Pill className="shrink-0" key={tag} size="xs" tone="neutral">
          {tag}
        </Pill>
      ))}
    </>
  );
}

/** A bound session that the operator cannot see: no title, no state, no session data. */
export function UnavailableSessionRow({ rowId }: { rowId: string }) {
  return (
    <div
      className="flex min-h-11 items-center gap-2.5 rounded-md px-2.5 py-2 text-muted-foreground"
      data-row-id={rowId}
      data-session-access="unavailable"
      data-testid={`panel-list-row-${rowId}`}
    >
      <span className="inline-flex size-6 shrink-0 items-center justify-center rounded-md bg-surface-2 text-subtle">
        <Lock aria-hidden="true" className="size-3.5" />
      </span>
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate text-small-body font-medium text-muted-foreground">
          Session unavailable
        </span>
        <span className="text-micro text-subtle">You do not have access to this session.</span>
      </span>
    </div>
  );
}

/** A bound session that was deleted: the program's label stays, the Open control does not. */
export function DeletedSessionRow({ row }: { row: PanelRow }) {
  return (
    <div
      className="flex min-h-10 items-center gap-2.5 rounded-md px-2.5 py-1.5 text-muted-foreground"
      data-row-id={row.id}
      data-session-access="deleted"
      data-testid={`panel-list-row-${row.id}`}
    >
      <StateGlyph size="sm" state="stopped" still />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-small-body font-medium text-fg-2" title={row.title}>
            {row.title}
          </span>
          <Pill className="shrink-0" size="xs" tone="neutral">
            No longer exists
          </Pill>
        </span>
        {row.subtitle ? (
          <span className="truncate text-micro text-subtle">{row.subtitle}</span>
        ) : null}
      </span>
    </div>
  );
}

/**
 * The text of a session-bound row (US-031): the program's title and subtitle with the live
 * state glyph and word, runtime, working copy and last activity that the host fills. The
 * program's own state word reads as secondary text, never in place of the live state.
 */
export function PanelSessionRowText({
  row,
  bound,
}: {
  row: PanelRow;
  bound: Extract<PanelBoundSession, { kind: "live" | "loading" }>;
}) {
  const facts = bound.kind === "live" ? panelSessionFacts(bound.session) : null;
  return (
    <span className="flex min-w-0 flex-1 flex-col gap-0.5">
      <span className="flex min-w-0 flex-nowrap items-center gap-1.5">
        <span
          className="min-w-0 truncate text-small-body font-medium text-fg-strong"
          title={row.title}
        >
          {row.title}
        </span>
        {facts ? (
          <>
            <SessionBadgeMark badge={facts.badge} waitingOn={facts.waitingOn} />
            <span
              className={cn(
                "shrink-0 text-micro whitespace-nowrap",
                facts.failed ? "text-destructive" : "text-muted-foreground"
              )}
              data-testid={`panel-list-row-${row.id}-state`}
            >
              {facts.word}
            </span>
          </>
        ) : (
          <Skeleton className="h-2.5 w-14" />
        )}
        {row.secondary_state ? (
          <span
            className="min-w-0 truncate text-micro text-subtle"
            data-testid={`panel-list-row-${row.id}-secondary`}
          >
            · {row.secondary_state}
          </span>
        ) : null}
      </span>
      {row.subtitle ? (
        <span className="truncate text-meta text-muted-foreground" title={row.subtitle}>
          {row.subtitle}
        </span>
      ) : null}
      {facts ? (
        <span className="flex min-w-0 flex-nowrap items-center gap-x-2 overflow-hidden text-micro text-subtle">
          {facts.runtime ? <span className="shrink-0 truncate">{facts.runtime}</span> : null}
          {facts.branch ? (
            <span className="inline-flex min-w-0 items-center gap-1 font-mono text-mono-id">
              <GitBranch aria-hidden="true" className="size-3 shrink-0" />
              <span className="truncate">{facts.branch}</span>
            </span>
          ) : null}
          {facts.needsYou ? (
            <Time className="shrink-0" iso={facts.lastActivity} />
          ) : (
            <PanelClockTime className="shrink-0" iso={facts.lastActivity} />
          )}
          <PanelRowTags tags={row.tags} />
        </span>
      ) : null}
    </span>
  );
}
