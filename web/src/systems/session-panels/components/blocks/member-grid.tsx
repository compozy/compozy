import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn, Eyebrow, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { ArrowUpRight, Lock, Pin } from "@compozy/ui/icons";
import { useState, type KeyboardEvent, type MouseEventHandler } from "react";

import { usePanelBoundSession } from "../../hooks/use-panel-bound-session";
import { panelSessionFacts, type PanelBoundSession } from "../../lib/panel-bound-session";
import {
  memberGroupKey,
  PREVIOUS_MEMBERS,
  verticalMemberCell,
  type PanelMemberCell,
} from "../../lib/panel-member-roster";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { PanelMemberAvatar } from "./panel-member-avatar";
import { MemberSessionState, PanelSessionRowText } from "./panel-session-row";

interface MemberGridProps {
  cells: readonly PanelMemberCell[];
  filter: string | null;
  onInspect: (cell: PanelMemberCell) => void;
}

function focusMemberCell(event: KeyboardEvent<HTMLButtonElement>) {
  const button = event.currentTarget;
  const cells = Array.from(
    button
      .closest("[data-panel-member-grid]")
      ?.querySelectorAll<HTMLButtonElement>("[data-member-cell]") ?? []
  );
  const index = cells.indexOf(button);
  let next: HTMLButtonElement | undefined;
  switch (event.key) {
    case "ArrowLeft":
      next = cells[index - 1];
      break;
    case "ArrowRight":
      next = cells[index + 1];
      break;
    case "ArrowDown":
    case "ArrowUp":
      next = verticalMemberCell(cells, button, event.key === "ArrowDown" ? 1 : -1);
      break;
    case "Home":
      next = cells[0];
      break;
    case "End":
      next = cells.at(-1);
      break;
    default:
      return;
  }
  event.preventDefault();
  next?.focus();
}

export function MemberGrid({ cells, filter, onInspect }: MemberGridProps) {
  const locale = useLocale();

  const { inspectMember } = usePanelBlockHost();
  const visible = cells.filter(cell => !filter || memberGroupKey(cell.group) === filter);
  const live = visible.filter(cell => cell.group !== "Lead" && cell.group !== PREVIOUS_MEMBERS);
  const previous = visible.filter(cell => cell.group === PREVIOUS_MEMBERS);
  const [pinnedId, setPinnedId] = useState<string | null>(null);
  const [focusedId, setFocusedId] = useState<string | null>(null);
  const [hoveredId, setHoveredId] = useState<string | null>(null);
  const candidates = [...live, ...previous];
  const pinned = candidates.find(cell => cell.row.id === pinnedId);
  const focused = candidates.find(cell => cell.row.id === focusedId);
  const hovered = candidates.find(cell => cell.row.id === hoveredId);
  // A pointer crossing other cells on its way to Inspect must not change the target.
  const preview = pinned ?? hovered ?? focused ?? candidates[0];
  const tabStop = (focused ?? pinned ?? candidates[0])?.row.id;

  const cellProps = ({ row }: PanelMemberCell): MemberCellControls => ({
    "aria-pressed": inspectMember && row.session_id ? undefined : row.id === pinnedId,
    tabIndex: row.id === tabStop ? 0 : -1,
    className: cn(
      "outline-none transition-colors duration-fast focus-visible:shadow-focus-ring motion-reduce:transition-none",
      preview?.row.id === row.id && "bg-selected",
      row.id === pinnedId && "border-line-strong"
    ),
    onClick: event => {
      if (inspectMember && row.session_id) {
        inspectMember(row.session_id, event.currentTarget);
        return;
      }
      setPinnedId(id => (id === row.id ? null : row.id));
    },
    onFocus: () => {
      setFocusedId(row.id);
      setHoveredId(null);
    },
    onMouseEnter: () => setHoveredId(row.id),
    onKeyDown: (event: KeyboardEvent<HTMLButtonElement>) => {
      if (event.key === "Escape") {
        if (!pinned && (!hovered || hovered === focused)) return;
        event.stopPropagation();
        setPinnedId(null);
        setHoveredId(null);
        return;
      }
      focusMemberCell(event);
    },
  });

  return (
    <div
      className="flex flex-col gap-3 px-4 py-3"
      data-panel-member-grid=""
      onMouseLeave={() => setHoveredId(null)}
    >
      {live.length > 0 ? (
        <section aria-label={m.panels_live_members({}, { locale })} className="flex flex-col gap-2">
          <div className="flex items-center justify-between">
            <Eyebrow className="text-muted-foreground">{m.panels_live({}, { locale })}</Eyebrow>
            <span className="text-micro text-subtle tabular-nums">{live.length}</span>
          </div>
          <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,9rem),1fr))] gap-1.5">
            {live.map(cell => (
              <LiveMemberCell key={cell.row.id} cell={cell} controls={cellProps(cell)} />
            ))}
          </div>
        </section>
      ) : null}
      {previous.length > 0 ? (
        <section
          aria-label={m.panels_previous_members({}, { locale })}
          className="flex flex-col gap-2 border-t border-line pt-3"
        >
          <Eyebrow className="text-muted-foreground">
            {m.panels_previous_members({}, { locale })} ({previous.length})
          </Eyebrow>
          <div className="grid grid-cols-[repeat(auto-fill,1.5rem)] gap-1">
            {previous.map((cell, index) => {
              const { className, ...controls } = cellProps(cell);
              return (
                <button
                  {...controls}
                  aria-label={
                    cell.row.session_id
                      ? m.panels_previous_member_value({ value: index + 1 }, { locale })
                      : cell.row.title
                  }
                  className={cn(
                    "grid size-6 place-items-center rounded-sm border border-transparent after:size-3 after:rounded-xxs after:bg-viz-other hover:bg-surface-2",
                    className
                  )}
                  data-member-cell=""
                  key={cell.row.id}
                  type="button"
                />
              );
            })}
          </div>
        </section>
      ) : null}
      {preview ? (
        <MemberPreview cell={preview} onInspect={onInspect} pinned={preview.row.id === pinnedId} />
      ) : null}
    </div>
  );
}

interface MemberCellControls {
  "aria-pressed": boolean | undefined;
  tabIndex: number;
  className: string;
  onClick: MouseEventHandler<HTMLButtonElement>;
  onFocus: () => void;
  onMouseEnter: () => void;
  onKeyDown: (event: KeyboardEvent<HTMLButtonElement>) => void;
}

/** The grid label, tooltip and controls share the same disclosure rules. */
function memberCellDisplay(
  cell: PanelMemberCell,
  bound: PanelBoundSession,
  locale: Locale = getLocale()
) {
  if (cell.row.session_id && bound.kind === "unavailable") {
    return {
      name: m.panels_session_unavailable({}, { locale }),
      mark: "lock",
      facts: null,
      disabled: true,
    };
  }
  if (cell.row.session_id && bound.kind === "loading") {
    return {
      name: m.panels_loading_member({}, { locale }),
      mark: "loading",
      facts: null,
      disabled: true,
    };
  }
  return {
    name: cell.row.title,
    mark: "avatar",
    facts: bound.kind === "live" ? panelSessionFacts(bound.session, locale) : null,
    disabled: false,
  };
}

function LiveMemberCell({
  cell,
  controls,
}: {
  cell: PanelMemberCell;
  controls: MemberCellControls;
}) {
  const locale = useLocale();

  const { workspaceId } = usePanelBlockHost();
  const bound = usePanelBoundSession(cell.row.session_id ?? "", workspaceId);
  const { name, mark, facts, disabled } = memberCellDisplay(cell, bound, locale);
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            {...controls}
            aria-disabled={disabled || undefined}
            onClick={disabled ? undefined : controls.onClick}
            aria-label={facts ? `${name}: ${facts.word}` : name}
            className={cn(
              "relative flex min-w-0 items-center gap-2 rounded-md border border-transparent px-2 py-3 text-start hover:bg-surface-2",
              controls.className
            )}
            data-member-cell=""
            type="button"
          />
        }
      >
        {mark === "lock" ? (
          <Lock aria-hidden="true" className="size-4 shrink-0 text-subtle" />
        ) : null}
        {mark === "avatar" ? <PanelMemberAvatar name={name} size={26} /> : null}
        <span className="flex min-w-0 flex-1 flex-col gap-1">
          <span className="truncate text-small-body font-medium text-fg-strong">{name}</span>
          {facts ? <MemberSessionState facts={facts} /> : null}
        </span>
      </TooltipTrigger>
      <TooltipContent>{facts ? `${name} · ${facts.word}` : name}</TooltipContent>
    </Tooltip>
  );
}

function MemberPreview({
  cell,
  pinned,
  onInspect,
}: {
  cell: PanelMemberCell;
  pinned: boolean;
  onInspect: MemberGridProps["onInspect"];
}) {
  const locale = useLocale();

  const { workspaceId } = usePanelBlockHost();
  const bound = usePanelBoundSession(cell.row.session_id ?? "", workspaceId);
  const hidden = cell.row.session_id && (bound.kind === "unavailable" || bound.kind === "loading");
  if (hidden) {
    return (
      <p className="m-0 border-t border-line pt-3 text-meta text-subtle">
        {bound.kind === "loading"
          ? m.panels_loading_member({}, { locale })
          : m.panels_session_unavailable({}, { locale })}
      </p>
    );
  }
  return (
    <div
      role="region"
      aria-label={m.panels_member_preview({}, { locale })}
      className="flex min-w-0 flex-col gap-3 border-t border-line pt-3"
    >
      <div className="flex items-start gap-3">
        <PanelMemberAvatar name={cell.row.title} size={32} />
        <PreviewText bound={bound} cell={cell} />
      </div>
      <div className="flex items-center justify-end gap-2">
        {pinned ? (
          <span className="inline-flex items-center gap-1 text-micro text-subtle">
            <Pin aria-hidden="true" className="size-3" />
            {m.panels_pinned({}, { locale })}
          </span>
        ) : null}
        <Button
          className="shrink-0"
          onClick={() => onInspect(cell)}
          size="xs"
          type="button"
          variant="secondary"
        >
          {m.panels_inspect({}, { locale })}
          <ArrowUpRight aria-hidden="true" className="size-3" />
        </Button>
      </div>
    </div>
  );
}

function PreviewText({ bound, cell }: { bound: PanelBoundSession; cell: PanelMemberCell }) {
  const locale = useLocale();

  if (bound.kind === "live" && cell.group !== PREVIOUS_MEMBERS) {
    return <PanelSessionRowText bound={bound} row={cell.row} />;
  }
  return (
    <div className="flex min-w-0 flex-1 flex-col">
      <span className="truncate text-small-body font-medium" title={cell.row.title}>
        {cell.row.title}
      </span>
      {cell.group === PREVIOUS_MEMBERS ? (
        <span className="truncate text-meta text-subtle">{m.panels_retired({}, { locale })}</span>
      ) : cell.row.session_id && bound.kind === "deleted" ? (
        <span className="truncate text-meta text-subtle">
          {m.panels_no_longer_exists({}, { locale })}
        </span>
      ) : (
        <span className="text-meta text-muted-foreground [overflow-wrap:anywhere]">
          {cell.row.subtitle}
        </span>
      )}
    </div>
  );
}
