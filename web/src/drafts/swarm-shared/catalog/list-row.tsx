/**
 * Single row inside `ListBlock`: supports plain items, nested `TreeBranch` children,
 * inline expandable detail surface, row actions, and host-resolved session bindings
 * (live, deleted, or restricted — US-031).
 */
import { ChevronDown, ChevronRight, GitBranch, Lock } from "@compozy/ui/icons";

import {
  Button,
  Pill,
  StateGlyph,
  TreeBranch,
  TreeBranchNode,
  cn,
  type StateGlyphState,
} from "@compozy/ui";

import { SUBAGENT_ROSTER_ROW_FRAME } from "@/systems/session/components/subagents/subagent-roster-frame";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import { ActionButton, MenuBlock } from "./action-block";
import { CatalogClockTime, CatalogRelativeTime } from "./catalog-time";
import type { CatalogAction, CatalogListRow } from "./catalog-types";

export interface ListRowProps {
  row: CatalogListRow;
  detailOpen: boolean;
  onToggleDetail: (rowId: string) => void;
  onRunAction?: (action: CatalogAction) => void;
}

function RestrictedSessionRow({ row }: { row: CatalogListRow }) {
  return (
    <div
      className="flex min-h-11 items-center gap-2.5 rounded-md px-2.5 py-2 text-muted-foreground"
      data-row-id={row.id}
      data-session-access="restricted"
    >
      <span className="inline-flex size-6 shrink-0 items-center justify-center rounded-md bg-surface-2 text-subtle">
        <Lock aria-hidden="true" className="size-3.5" />
      </span>
      <div className="flex min-w-0 flex-1 flex-col">
        <span className="truncate text-small-body font-medium text-muted-foreground">
          Session unavailable
        </span>
        <span className="text-micro text-subtle">You do not have access to this session.</span>
      </div>
    </div>
  );
}

function renderCommitMono(text: string) {
  const parts = text.split(/(\b[0-9a-f]{7,40}\b)/g);
  return parts.map((part, idx) =>
    /^[0-9a-f]{7,40}$/.test(part) ? (
      <code
        className="rounded-xxs bg-surface-2 px-1 font-mono text-mono-id text-fg-2"
        key={`${part}-${idx}`}
      >
        {part}
      </code>
    ) : (
      <span key={`${part}-${idx}`}>{part}</span>
    )
  );
}

function liveDotClass(glyph: StateGlyphState) {
  if (glyph === "attention") return "bg-attn";
  if (glyph === "failed") return "bg-destructive";
  if (glyph === "running") return "bg-success";
  return null;
}

function DeletedSessionRow({ row }: { row: CatalogListRow }) {
  return (
    <div
      className="flex min-h-10 items-center gap-2.5 rounded-md px-2.5 py-1.5 text-muted-foreground"
      data-row-id={row.id}
      data-session-access="deleted"
    >
      <StateGlyph size="sm" state="stopped" still />
      <div className="flex min-w-0 flex-1 flex-col">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-small-body font-medium text-fg-2" title={row.title}>
            {row.title}
          </span>
          <Pill size="xs" tone="neutral">
            No longer exists
          </Pill>
        </div>
        {row.subtitle ? (
          <span className="truncate text-micro text-subtle">{renderCommitMono(row.subtitle)}</span>
        ) : null}
      </div>
    </div>
  );
}

function RowDetailSurface({
  row,
  onRunAction,
}: {
  row: CatalogListRow;
  onRunAction?: (action: CatalogAction) => void;
}) {
  if (!row.detail) return null;
  return (
    <div
      className="mt-1 mb-1 ml-2 flex flex-col gap-1.5 rounded-lg border border-line bg-canvas-soft p-2.5"
      data-testid={`list-row-detail-${row.id}`}
    >
      <p className="m-0 text-meta leading-snug text-fg">{row.detail.summary}</p>
      {row.detail.fields.length > 0 ? (
        <dl className="m-0 grid grid-cols-2 gap-x-4 gap-y-1">
          {row.detail.fields.map(field => (
            <div className="flex min-w-0 flex-col" key={field.label}>
              <dt className="text-micro text-subtle">{field.label}</dt>
              <dd
                className={cn(
                  "m-0 truncate text-meta text-fg",
                  field.mono && "font-mono text-mono-id"
                )}
                title={field.value}
              >
                {field.value}
              </dd>
            </div>
          ))}
        </dl>
      ) : null}
      {row.detail.actions && row.detail.actions.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2 border-t border-line-soft pt-1.5">
          {row.detail.actions.map(action => (
            <ActionButton action={action} key={action.id} onRun={onRunAction} size="xs" />
          ))}
        </div>
      ) : null}
    </div>
  );
}

type LiveBinding = Extract<NonNullable<CatalogListRow["sessionBinding"]>, { kind: "live" }>;

/** Neutral pills for the secondary state and each tag, in that order. */
function RowPills({ secondaryState, tags }: { secondaryState?: string; tags: readonly string[] }) {
  return (
    <>
      {secondaryState ? (
        <Pill className="shrink-0" size="xs" tone="neutral">
          {secondaryState}
        </Pill>
      ) : null}
      {tags.map(tag => (
        <Pill className="shrink-0" key={tag} size="xs" tone="neutral">
          {tag}
        </Pill>
      ))}
    </>
  );
}

function LiveSessionAvatar({ title, glyph }: { title: string; glyph: StateGlyphState }) {
  const dotClass = liveDotClass(glyph);
  return (
    <span className="relative inline-flex shrink-0">
      <AgentAvatar
        appearance={{ avatar: "generated", seed: title }}
        label={title}
        quietIdle
        size={24}
        state="idle"
        still
      />
      {dotClass ? (
        <span
          aria-hidden="true"
          className={cn(
            "absolute -right-0.5 -bottom-0.5 size-2 rounded-pill ring-2 ring-canvas",
            dotClass
          )}
        />
      ) : null}
    </span>
  );
}

/** Lead mark: session avatar for live rows, a disclosure chevron for detail rows, else a dot. */
function RowLead({
  row,
  live,
  detailOpen,
}: {
  row: CatalogListRow;
  live: LiveBinding | null;
  detailOpen: boolean;
}) {
  if (live) return <LiveSessionAvatar glyph={live.glyph} title={row.title} />;
  if (!row.detail) {
    return <span aria-hidden="true" className="size-1.5 shrink-0 rounded-pill bg-indicator" />;
  }
  return detailOpen ? (
    <ChevronDown aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
  ) : (
    <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
  );
}

function LiveRowBody({ row, live }: { row: CatalogListRow; live: LiveBinding }) {
  const hasPills = Boolean(row.secondaryState) || row.tags.length > 0;
  return (
    <span className="flex min-w-0 flex-1 flex-col gap-0.5">
      <span className="flex min-w-0 flex-nowrap items-center gap-1.5">
        <span
          className="min-w-0 truncate text-small-body font-medium text-fg-strong"
          title={row.title}
        >
          {row.title}
        </span>
        <span
          className={cn(
            "shrink-0 text-micro whitespace-nowrap",
            live.glyph === "failed" ? "text-destructive" : "text-muted-foreground"
          )}
        >
          {live.stateWord}
        </span>
      </span>
      {hasPills ? (
        <span className="flex min-w-0 flex-nowrap items-center gap-1 overflow-hidden">
          <RowPills secondaryState={row.secondaryState} tags={row.tags} />
        </span>
      ) : null}
      <span className="flex min-w-0 flex-nowrap items-center gap-x-2 overflow-hidden text-micro text-subtle">
        <span className="shrink-0 truncate">{live.runtime}</span>
        {live.branch ? (
          <span className="inline-flex min-w-0 items-center gap-1 font-mono text-mono-id">
            <GitBranch aria-hidden="true" className="size-3 shrink-0" />
            <span className="truncate">{live.branch}</span>
          </span>
        ) : null}
        {live.glyph === "attention" ? (
          <CatalogRelativeTime
            className="shrink-0 text-micro text-subtle"
            focusable={false}
            iso={live.updatedAt}
          />
        ) : (
          <CatalogClockTime
            className="shrink-0 text-micro text-subtle"
            focusable={false}
            iso={live.updatedAt}
          />
        )}
      </span>
    </span>
  );
}

function PlainRowBody({ row }: { row: CatalogListRow }) {
  return (
    <span className="flex min-w-0 flex-1 flex-col gap-0.5">
      <span className="flex min-w-0 flex-nowrap items-center gap-1.5 overflow-hidden">
        <span
          className="min-w-0 truncate text-small-body font-medium text-fg-strong"
          title={row.title}
        >
          {row.title}
        </span>
        <RowPills secondaryState={row.secondaryState} tags={row.tags} />
      </span>
      {row.subtitle ? (
        <span className="truncate text-micro text-muted-foreground" title={row.subtitle}>
          {row.subtitle}
        </span>
      ) : null}
    </span>
  );
}

/** First action stays visible; the rest move to an overflow menu. Detail rows fall back to a toggle. */
function RowTrailing({
  row,
  detailOpen,
  onToggleDetail,
  onRunAction,
}: Omit<ListRowProps, "row"> & { row: CatalogListRow }) {
  const [primaryAction, ...overflowActions] = row.actions;
  if (primaryAction) {
    return (
      <div className="flex shrink-0 items-center gap-1">
        <ActionButton action={primaryAction} onRun={onRunAction} size="xs" />
        {overflowActions.length > 0 ? (
          <MenuBlock
            iconOnly
            items={overflowActions}
            label={`More actions for ${row.title}`}
            onRun={onRunAction}
          />
        ) : null}
      </div>
    );
  }
  if (!row.detail) return null;
  return (
    <Button
      aria-label={detailOpen ? `Hide details for ${row.title}` : `Show details for ${row.title}`}
      onClick={() => onToggleDetail(row.id)}
      size="xs"
      type="button"
      variant="quiet"
    >
      {detailOpen ? "Hide" : "Details"}
    </Button>
  );
}

function RowChildren({ items }: { items?: CatalogListRow["children"] }) {
  if (!items || items.length === 0) return null;
  return (
    <div className="pl-3">
      <TreeBranch>
        {items.map(child => (
          <TreeBranchNode key={child.id}>
            <div className="flex min-h-7 min-w-0 items-center gap-2 rounded-md px-2 py-0.5">
              <span
                className="max-w-[65%] shrink-0 truncate text-meta font-medium text-fg"
                title={child.title}
              >
                {child.title}
              </span>
              {child.subtitle ? (
                <span
                  className="min-w-0 flex-1 truncate text-right text-micro text-subtle"
                  title={child.subtitle}
                >
                  {child.subtitle}
                </span>
              ) : null}
              {child.tags.map(tag => (
                <Pill className="shrink-0" key={tag} size="xs" tone="neutral">
                  {tag}
                </Pill>
              ))}
            </div>
          </TreeBranchNode>
        ))}
      </TreeBranch>
    </div>
  );
}

export function ListRow({ row, detailOpen, onToggleDetail, onRunAction }: ListRowProps) {
  const binding = row.sessionBinding;
  if (binding?.kind === "restricted") return <RestrictedSessionRow row={row} />;
  if (binding?.kind === "deleted") return <DeletedSessionRow row={row} />;

  const live = binding?.kind === "live" ? binding : null;
  const hasDetail = Boolean(row.detail);

  return (
    <div className="flex min-w-0 flex-col" data-row-id={row.id}>
      <div className={cn(SUBAGENT_ROSTER_ROW_FRAME, "min-h-10 items-center pl-2")}>
        <button
          aria-expanded={hasDetail ? detailOpen : undefined}
          className="flex min-h-10 min-w-0 flex-1 items-center gap-2.5 rounded-lg py-1 text-left outline-none focus-visible:shadow-focus-inset"
          disabled={!hasDetail}
          onClick={() => {
            if (hasDetail) onToggleDetail(row.id);
          }}
          type="button"
        >
          <RowLead detailOpen={detailOpen} live={live} row={row} />
          {live ? <LiveRowBody live={live} row={row} /> : <PlainRowBody row={row} />}
        </button>
        <RowTrailing
          detailOpen={detailOpen}
          onRunAction={onRunAction}
          onToggleDetail={onToggleDetail}
          row={row}
        />
      </div>

      {detailOpen ? <RowDetailSurface onRunAction={onRunAction} row={row} /> : null}

      <RowChildren items={row.children} />
    </div>
  );
}
