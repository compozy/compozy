import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { cn, Pill, Skeleton, StateGlyph, Time } from "@compozy/ui";
import { Cpu, GitBranch, Lock } from "@compozy/ui/icons";

// Deep import: the session barrel reaches this system through the window, so a barrel edge here
// would close a cycle.
import { SessionBadgeMark } from "@/systems/session/components/session-badge-mark";

import {
  panelSessionFacts,
  type PanelBoundSession,
  type PanelSessionFacts,
} from "../../lib/panel-bound-session";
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
  const locale = useLocale();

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
          {m.panels_session_unavailable({}, { locale })}
        </span>
        <span className="text-micro text-subtle">
          {m.panels_you_do_not_have_access_to_this_session({}, { locale })}
        </span>
      </span>
    </div>
  );
}

/** A bound session that was deleted: the program's label stays, the Open control does not. */
export function DeletedSessionRow({ row }: { row: PanelRow }) {
  const locale = useLocale();

  return (
    <span className="flex min-w-0 items-center gap-2.5 text-muted-foreground">
      <StateGlyph size="sm" state="stopped" still />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-small-body font-medium text-fg-2" title={row.title}>
            {row.title}
          </span>
          <Pill className="shrink-0" size="xs" tone="neutral">
            {m.panels_no_longer_exists({}, { locale })}
          </Pill>
        </span>
        {row.subtitle ? (
          <span className="truncate text-micro text-subtle">{row.subtitle}</span>
        ) : null}
      </span>
    </span>
  );
}

/** The badge word and glyph come from the same workspace-bound session. */
export function MemberSessionState({ facts, rowId }: { facts: PanelSessionFacts; rowId?: string }) {
  return (
    <span
      className={cn(
        "inline-flex min-w-0 items-center gap-1.5 text-meta font-medium text-muted-foreground",
        {
          "text-destructive": facts.failed,
          "text-attn": facts.needsYou,
          "text-brand-strong": facts.badge === "running",
          "text-success": facts.badge === "done",
        }
      )}
    >
      <SessionBadgeMark badge={facts.badge} waitingOn={facts.waitingOn} />
      <span
        className="min-w-0 [overflow-wrap:anywhere]"
        data-testid={rowId ? `panel-list-row-${rowId}-state` : undefined}
      >
        {facts.word}
      </span>
    </span>
  );
}

function SessionRowActivity({ facts }: { facts: PanelSessionFacts }) {
  return facts.needsYou ? (
    <Time className="ms-auto text-micro text-muted-foreground" iso={facts.lastActivity} />
  ) : (
    <PanelClockTime className="ms-auto text-micro text-subtle" iso={facts.lastActivity} />
  );
}

function SessionRowMetadata({ facts, tags }: { facts: PanelSessionFacts; tags: PanelRow["tags"] }) {
  if (!facts.runtime && !facts.branch && !tags?.length) return null;
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-micro text-muted-foreground">
      {facts.runtime ? (
        <span className="inline-flex min-w-0 items-center gap-1" title={facts.runtime}>
          <Cpu aria-hidden="true" className="size-3 shrink-0" />
          <span className="truncate">{facts.runtime}</span>
        </span>
      ) : null}
      {facts.branch ? (
        <span
          className="inline-flex min-w-0 items-center gap-1 font-mono text-mono-id"
          title={facts.branch}
        >
          <GitBranch aria-hidden="true" className="size-3 shrink-0" />
          <span className="truncate">{facts.branch}</span>
        </span>
      ) : null}
      <PanelRowTags tags={tags} />
    </span>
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
  compact = false,
}: {
  row: PanelRow;
  compact?: boolean;
  bound: Extract<PanelBoundSession, { kind: "live" | "loading" }>;
}) {
  const locale = useLocale();

  const facts = bound.kind === "live" ? panelSessionFacts(bound.session, locale) : null;
  return (
    <span className="flex min-w-0 flex-1 flex-col gap-1">
      <span className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1">
        <span
          className="min-w-0 max-w-full truncate text-item-title font-semibold text-fg-strong"
          title={row.title}
        >
          {row.title}
        </span>
        {facts ? (
          <MemberSessionState facts={facts} rowId={row.id} />
        ) : (
          <Skeleton className="h-2.5 w-14" />
        )}
        {row.secondary_state ? (
          <span
            className="inline-flex min-w-0 items-center gap-2 text-meta text-muted-foreground [overflow-wrap:anywhere]"
            data-testid={`panel-list-row-${row.id}-secondary`}
          >
            <span aria-hidden="true" className="h-3 w-px shrink-0 bg-line-strong" />
            {row.secondary_state}
          </span>
        ) : null}
        {facts ? <SessionRowActivity facts={facts} /> : null}
      </span>
      {row.subtitle ? (
        <span
          className={cn(
            "text-small-body text-fg [overflow-wrap:anywhere]",
            compact ? "truncate text-muted-foreground" : "line-clamp-2 leading-relaxed"
          )}
          title={row.subtitle}
        >
          {row.subtitle}
        </span>
      ) : null}
      {!compact && facts ? <SessionRowMetadata facts={facts} tags={row.tags} /> : null}
    </span>
  );
}
