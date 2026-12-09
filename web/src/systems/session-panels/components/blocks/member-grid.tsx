import {
  AgentAvatar,
  Button,
  cn,
  Eyebrow,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { ArrowUpRight, Lock } from "@compozy/ui/icons";
import { useState, type KeyboardEvent } from "react";

// Deep import: the session barrel reaches the panel host through the session window.
import { SessionBadgeMark } from "@/systems/session/components/session-badge-mark";

import { usePanelBoundSession } from "../../hooks/use-panel-bound-session";
import { panelSessionFacts, type PanelBoundSession } from "../../lib/panel-bound-session";
import {
  memberGroupKey,
  PREVIOUS_MEMBERS,
  verticalMemberCell,
  type PanelMemberCell,
} from "../../lib/panel-member-roster";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { PanelSessionRowText } from "./panel-session-row";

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
  const live = cells.filter(cell => cell.group !== "Lead" && cell.group !== PREVIOUS_MEMBERS);
  const previous = cells.filter(cell => cell.group === PREVIOUS_MEMBERS);
  const [pinnedId, setPinnedId] = useState<string | null>(
    () => live[0]?.row.id ?? previous[0]?.row.id ?? null
  );
  const [focusedId, setFocusedId] = useState<string | null>(null);
  const [hoveredId, setHoveredId] = useState<string | null>(null);
  const preview = cells.find(cell => cell.row.id === (hoveredId ?? pinnedId ?? focusedId));
  const tabStop =
    cells.find(cell => cell.row.id === (focusedId ?? pinnedId))?.row.id ??
    live[0]?.row.id ??
    previous[0]?.row.id;

  const cellProps = ({ row, group }: PanelMemberCell) => ({
    "aria-pressed": row.id === pinnedId,
    tabIndex: row.id === tabStop ? 0 : -1,
    className: cn(
      "outline-none transition-[opacity,transform,background-color] duration-fast focus-visible:shadow-focus-ring motion-reduce:transition-none",
      filter && memberGroupKey(group) !== filter && "opacity-25",
      preview?.row.id === row.id && "border-line-strong",
      row.id === pinnedId && "border-fg-strong ring-1 ring-fg-strong"
    ),
    onClick: () => setPinnedId(id => (id === row.id ? null : row.id)),
    onFocus: () => {
      setFocusedId(row.id);
      setHoveredId(null);
    },
    onMouseEnter: () => setHoveredId(row.id),
    onKeyDown: (event: KeyboardEvent<HTMLButtonElement>) => {
      if (event.key === "Escape") {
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
        <section aria-label="Live members" className="flex flex-col gap-2">
          <div className="flex items-center justify-between">
            <Eyebrow className="text-muted-foreground">Live</Eyebrow>
            <span className="text-micro text-subtle tabular-nums">{live.length}</span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {live.map(cell => (
              <LiveMemberCell key={cell.row.id} cell={cell} controls={cellProps(cell)} />
            ))}
          </div>
        </section>
      ) : null}
      {previous.length > 0 ? (
        <section
          aria-label={PREVIOUS_MEMBERS}
          className="flex flex-col gap-2 border-t border-line pt-3"
        >
          <Eyebrow className="text-muted-foreground">
            {PREVIOUS_MEMBERS} ({previous.length})
          </Eyebrow>
          <div className="grid grid-cols-[repeat(auto-fill,10px)] gap-1">
            {previous.map((cell, index) => {
              const { className, ...controls } = cellProps(cell);
              return (
                <button
                  {...controls}
                  aria-label={cell.row.session_id ? `Previous member ${index + 1}` : cell.row.title}
                  className={cn(
                    "size-2.5 rounded-xxs border border-transparent bg-viz-other hover:scale-125 focus-visible:scale-125",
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
  "aria-pressed": boolean;
  tabIndex: number;
  className: string;
  onClick: () => void;
  onFocus: () => void;
  onMouseEnter: () => void;
  onKeyDown: (event: KeyboardEvent<HTMLButtonElement>) => void;
}

function LiveMemberCell({
  cell,
  controls,
}: {
  cell: PanelMemberCell;
  controls: MemberCellControls;
}) {
  const { workspaceId } = usePanelBlockHost();
  const bound = usePanelBoundSession(cell.row.session_id ?? "", workspaceId);
  const facts = bound.kind === "live" ? panelSessionFacts(bound.session) : null;
  const name = bound.kind === "unavailable" ? "Session unavailable" : cell.row.title;
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            {...controls}
            aria-label={facts ? `${name}: ${facts.word}` : name}
            className={cn(
              "relative grid size-9 shrink-0 place-items-center rounded-md border border-transparent hover:bg-surface-2",
              controls.className
            )}
            data-member-cell=""
            type="button"
          />
        }
      >
        {bound.kind === "unavailable" ? (
          <Lock aria-hidden="true" className="size-4 text-subtle" />
        ) : (
          <MemberAvatar name={name} />
        )}
        {facts ? (
          <span className="pointer-events-none absolute right-0 bottom-0 grid size-3.5 place-items-center rounded-full bg-canvas ring-2 ring-canvas">
            <SessionBadgeMark badge={facts.badge} waitingOn={facts.waitingOn} />
          </span>
        ) : null}
      </TooltipTrigger>
      <TooltipContent>{facts ? `${name} · ${facts.word}` : name}</TooltipContent>
    </Tooltip>
  );
}

function MemberAvatar({ name }: { name: string }) {
  return (
    <AgentAvatar
      appearance={{ avatar: "generated", seed: name }}
      label={name}
      quietIdle
      size={28}
      state="idle"
      still
    />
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
  const { workspaceId } = usePanelBlockHost();
  const bound = usePanelBoundSession(cell.row.session_id ?? "", workspaceId);
  const hidden = bound.kind === "unavailable" || bound.kind === "loading";
  if (hidden) {
    return (
      <p className="m-0 border-t border-line pt-3 text-meta text-subtle">
        {bound.kind === "loading" ? "Loading member…" : "Session unavailable"}
      </p>
    );
  }
  return (
    <div className="flex items-start gap-2.5 border-t border-line pt-3">
      <MemberAvatar name={cell.row.title} />
      <PreviewText bound={bound} cell={cell} />
      {pinned ? <span className="shrink-0 text-micro text-subtle">Pinned</span> : null}
      <Button
        className="shrink-0"
        onClick={() => onInspect(cell)}
        size="xs"
        type="button"
        variant="secondary"
      >
        Inspect
        <ArrowUpRight aria-hidden="true" className="size-3" />
      </Button>
    </div>
  );
}

function PreviewText({ bound, cell }: { bound: PanelBoundSession; cell: PanelMemberCell }) {
  if (bound.kind === "live" && cell.group !== PREVIOUS_MEMBERS) {
    return <PanelSessionRowText bound={bound} row={cell.row} />;
  }
  return (
    <div className="flex min-w-0 flex-1 flex-col">
      <span className="truncate text-small-body font-medium" title={cell.row.title}>
        {cell.row.title}
      </span>
      <span className="truncate text-meta text-subtle">Retired</span>
    </div>
  );
}
