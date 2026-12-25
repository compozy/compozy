import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { ChevronRight } from "@compozy/ui/icons";

import {
  Button,
  CatalogCard,
  Empty,
  ListingToolbar,
  type ListingViewMode,
  StateGlyph,
  PillGroup,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@compozy/ui";

import { isSingular } from "@/lib/plural";

import {
  buildInventoryRow,
  LOOP_NODE_INVENTORY_LABELS,
  LOOP_NODE_INVENTORY_STATES,
  LOOP_NODE_INVENTORY_GLYPHS,
  inventoryEmptyCopy,
  type LoopNodeInventoryRowView,
} from "../../lib/loop-node-inventory";
import type { LoopNodeInventoryItem, LoopNodeInventoryState } from "../../types";
import { useWindowBindingSearch } from "@/systems/workspace";
import { LoopNodeInventorySection } from "./loop-node-inventory-section";
import { LoopNodeInventorySkeleton } from "./loop-node-inventory-skeleton";
import {
  INVENTORY_CARDS_CLASS,
  INVENTORY_FOOT_CLASS,
  INVENTORY_ROW_CLASS,
  INVENTORY_ROWS_CLASS,
} from "./loop-node-inventory-classes";
import { InventoryHeadRow } from "./loop-node-inventory-parts";

export interface LoopNodeInventoryViewProps {
  state: LoopNodeInventoryState;
  items: readonly LoopNodeInventoryItem[];
  /** Rows currently loaded. Never a population total — the route publishes none. */
  loadedCount: number;
  hasMore: boolean;
  /** The first read has not answered: the results show the inventory's skeleton, not "Nothing is waiting". */
  isLoading: boolean;
  isFetchingNextPage: boolean;
  loopFilter: string;
  runFilter: string;
  view: ListingViewMode;
  /** Loop names offered by the filter, from the workspace catalog. */
  loopOptions: readonly string[];
  /** Run ids offered by the filter, from the loaded runs page. */
  runOptions: readonly string[];
  /** Clock used for age derivation, so fixtures and stories stay deterministic. */
  nowMs: number;
  onStateChange: (state: LoopNodeInventoryState) => void;
  onLoopFilterChange: (loop: string) => void;
  onRunFilterChange: (runId: string) => void;
  onViewChange: (view: ListingViewMode) => void;
  onClearFilters: () => void;
  onLoadMore: () => void;
}

const ALL_LOOPS = "__all__";
const ALL_RUNS = "__all_runs__";

/**
 * The workspace node inventory (VC-R5): one list, four state filters, the same
 * route with a different `?state=`.
 *
 * Truthfulness note — the route returns `{items, next_cursor}` and publishes no
 * totals, so the state tabs carry no count badges and the foot says how many
 * rows are *loaded*, never how many exist. Presenting a loaded page as a
 * population is the completeness lie the catalog contract forbids (SD-007).
 */
export function LoopNodeInventoryView({
  state,
  items,
  loadedCount,
  hasMore,
  isLoading,
  isFetchingNextPage,
  loopFilter,
  runFilter,
  view,
  loopOptions,
  runOptions,
  nowMs,
  onStateChange,
  onLoopFilterChange,
  onRunFilterChange,
  onViewChange,
  onClearFilters,
  onLoadMore,
}: LoopNodeInventoryViewProps) {
  const locale = useLocale();

  const rows = items.map(item => buildInventoryRow(item, nowMs, locale));
  const filtered = loopFilter !== "" || runFilter !== "";
  return (
    <LoopNodeInventorySection>
      <ListingToolbar>
        <ListingToolbar.Leading>
          {/* No count badges: the route publishes `{items, next_cursor}` and no
              totals, so a per-state number here would be invented (SD-007). */}
          <PillGroup
            aria-label={m.loops_step_inventory_state({}, { locale })}
            items={LOOP_NODE_INVENTORY_STATES.map(value => ({
              value,
              label: LOOP_NODE_INVENTORY_LABELS(locale)[value],
              testId: `loop-node-inventory-state-${value}`,
            }))}
            onChange={onStateChange}
            value={state}
          />
          <InventoryLoopFilter
            loopFilter={loopFilter}
            loopOptions={loopOptions}
            onLoopFilterChange={onLoopFilterChange}
          />
          <InventoryRunFilter
            onRunFilterChange={onRunFilterChange}
            runFilter={runFilter}
            runOptions={runOptions}
          />
          {filtered ? (
            <Button
              data-testid="loop-node-inventory-clear-filters"
              onClick={onClearFilters}
              size="sm"
              type="button"
              variant="ghost"
            >
              {m.loops_clear_filters({}, { locale })}
            </Button>
          ) : null}
        </ListingToolbar.Leading>
        <ListingToolbar.Trailing>
          <ListingToolbar.ViewToggle onChange={onViewChange} value={view} />
        </ListingToolbar.Trailing>
      </ListingToolbar>
      <InventoryResults
        filtered={filtered}
        hasMore={hasMore}
        isFetchingNextPage={isFetchingNextPage}
        isLoading={isLoading}
        loadedCount={loadedCount}
        onClearFilters={onClearFilters}
        onLoadMore={onLoadMore}
        rows={rows}
        state={state}
        view={view}
      />
    </LoopNodeInventorySection>
  );
}

function InventoryLoopFilter({
  loopFilter,
  loopOptions,
  onLoopFilterChange,
}: Pick<LoopNodeInventoryViewProps, "loopFilter" | "loopOptions" | "onLoopFilterChange">) {
  const locale = useLocale();

  return (
    <Select
      onValueChange={value => onLoopFilterChange(value === ALL_LOOPS ? "" : (value ?? ""))}
      value={loopFilter === "" ? ALL_LOOPS : loopFilter}
    >
      <SelectTrigger
        aria-label={m.loops_filter_by_loop({}, { locale })}
        className="w-48"
        data-testid="loop-node-inventory-loop-filter"
        size="sm"
      >
        <SelectValue>
          {loopFilter === "" ? m.loops_all_loops({}, { locale }) : loopFilter}
        </SelectValue>
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={ALL_LOOPS}>{m.loops_all_loops({}, { locale })}</SelectItem>
        {loopOptions.map(name => (
          <SelectItem key={name} value={name}>
            {name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

function InventoryRunFilter({
  runFilter,
  runOptions,
  onRunFilterChange,
}: Pick<LoopNodeInventoryViewProps, "runFilter" | "runOptions" | "onRunFilterChange">) {
  const locale = useLocale();

  return (
    <Select
      onValueChange={value => onRunFilterChange(value === ALL_RUNS ? "" : (value ?? ""))}
      value={runFilter === "" ? ALL_RUNS : runFilter}
    >
      <SelectTrigger
        aria-label={m.loops_filter_by_run({}, { locale })}
        className="w-48"
        data-testid="loop-node-inventory-run-filter"
        size="sm"
      >
        <SelectValue>{runFilter === "" ? m.loops_all_runs({}, { locale }) : runFilter}</SelectValue>
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={ALL_RUNS}>{m.loops_all_runs({}, { locale })}</SelectItem>
        {runOptions.map(id => (
          <SelectItem key={id} value={id}>
            {id}
          </SelectItem>
        ))}
        {runFilter !== "" && !runOptions.includes(runFilter) ? (
          <SelectItem value={runFilter}>{runFilter}</SelectItem>
        ) : null}
      </SelectContent>
    </Select>
  );
}

function InventoryResults({
  state,
  rows,
  view,
  filtered,
  isLoading,
  onClearFilters,
  ...page
}: {
  state: LoopNodeInventoryState;
  rows: readonly LoopNodeInventoryRowView[];
  view: ListingViewMode;
  filtered: boolean;
  isLoading: boolean;
  hasMore: boolean;
  isFetchingNextPage: boolean;
  loadedCount: number;
  onClearFilters: () => void;
  onLoadMore: () => void;
}) {
  const locale = useLocale();

  if (isLoading) return <LoopNodeInventorySkeleton state={state} view={view} />;
  if (rows.length === 0) {
    const empty = inventoryEmptyCopy(state, filtered, locale);
    return (
      <Empty
        action={
          filtered ? (
            <Button onClick={onClearFilters} size="sm" type="button" variant="secondary">
              {m.loops_clear_filters({}, { locale })}
            </Button>
          ) : undefined
        }
        className="mx-auto my-8 max-w-md"
        data-testid="loop-node-inventory-empty"
        description={empty.description}
        icon={empty.icon}
        title={empty.title}
      />
    );
  }
  if (view === "cards") return <InventoryCards rows={rows} {...page} />;
  return <InventoryRows rows={rows} {...page} />;
}

function inventoryCountLabel(count: number, hasMore: boolean, locale: Locale): string {
  const singular = isSingular(count, locale);
  if (hasMore) {
    return singular
      ? m.loops_showing_loaded_steps_one({ count }, { locale })
      : m.loops_showing_loaded_steps_other({ count }, { locale });
  }
  return singular
    ? m.loops_showing_all_steps_one({ count }, { locale })
    : m.loops_showing_all_steps_other({ count }, { locale });
}

function InventoryFoot({
  hasMore,
  isFetchingNextPage = false,
  loadedCount,
  onLoadMore,
}: {
  hasMore: boolean;
  isFetchingNextPage?: boolean;
  loadedCount: number;
  onLoadMore: () => void;
}) {
  const locale = useLocale();

  return (
    <div className={INVENTORY_FOOT_CLASS}>
      <span
        className="font-mono text-pill-group-badge text-faint"
        data-testid="loop-node-inventory-foot"
      >
        {inventoryCountLabel(loadedCount, hasMore, locale)}
      </span>
      {hasMore ? (
        <Button
          data-testid="loop-node-inventory-load-more"
          disabled={isFetchingNextPage}
          onClick={onLoadMore}
          size="sm"
          type="button"
          variant="secondary"
        >
          {isFetchingNextPage ? m.loops_loading({}, { locale }) : m.loops_load_more({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

function InventoryRows({
  rows,
  hasMore,
  isFetchingNextPage,
  loadedCount,
  onLoadMore,
}: {
  rows: readonly LoopNodeInventoryRowView[];
  hasMore: boolean;
  isFetchingNextPage: boolean;
  loadedCount: number;
  onLoadMore: () => void;
}) {
  const bindingSearch = useWindowBindingSearch();
  return (
    <div className={INVENTORY_ROWS_CLASS}>
      <InventoryHeadRow />
      {rows.map((row, index) => (
        <Link
          className={`${INVENTORY_ROW_CLASS} hover:bg-surface-2 focus-visible:bg-surface-2 focus-visible:shadow-focus-inset focus-visible:outline-none ${
            index > 0 ? "border-t border-line-soft" : ""
          }`}
          data-testid={`loop-node-inventory-row-${row.key}`}
          key={row.key}
          params={{ runId: row.runId }}
          search={bindingSearch}
          to="/loop-runs/$runId"
        >
          <span className="flex min-w-0 flex-1 items-start gap-2">
            <StateGlyph className="mt-0.5" state={LOOP_NODE_INVENTORY_GLYPHS[row.state]} />
            <span className="min-w-0">
              <span
                className="block wrap-anywhere text-ws-name font-medium text-fg-strong"
                title={row.nodeId}
              >
                {row.label}
              </span>
              <span className="mt-0.5 block wrap-anywhere text-small-body text-subtle">
                {row.micro}
              </span>
            </span>
          </span>
          <span
            className="hidden min-w-0 flex-1 truncate text-small-body text-muted-foreground @4xl/inventory:block"
            title={row.runId}
          >
            {row.loopName}
          </span>
          <span className="hidden min-w-0 flex-1 wrap-anywhere text-small-body text-muted-foreground @2xl/inventory:block">
            {row.reason}
          </span>
          <span className="w-24 shrink-0 text-right">
            <span className="block font-mono text-mono-id tabular-nums text-subtle">{row.age}</span>
          </span>
          <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-faint" />
        </Link>
      ))}
      <InventoryFoot
        hasMore={hasMore}
        isFetchingNextPage={isFetchingNextPage}
        loadedCount={loadedCount}
        onLoadMore={onLoadMore}
      />
    </div>
  );
}

function InventoryCards({
  rows,
  hasMore,
  isFetchingNextPage,
  loadedCount,
  onLoadMore,
}: {
  rows: readonly LoopNodeInventoryRowView[];
  hasMore: boolean;
  isFetchingNextPage: boolean;
  loadedCount: number;
  onLoadMore: () => void;
}) {
  const locale = useLocale();

  const bindingSearch = useWindowBindingSearch();
  return (
    <div>
      <div className={INVENTORY_CARDS_CLASS} data-testid="loop-node-inventory-card-grid">
        {rows.map(row => (
          <CatalogCard actionable data-testid={`loop-node-inventory-card-${row.key}`} key={row.key}>
            <Link
              className="flex min-w-0 flex-col gap-3"
              params={{ runId: row.runId }}
              search={bindingSearch}
              to="/loop-runs/$runId"
            >
              <span className="flex items-center gap-2">
                <StateGlyph className="mt-0.5" state={LOOP_NODE_INVENTORY_GLYPHS[row.state]} />
                <span className="min-w-0 flex-1 truncate text-ws-name font-medium text-fg-strong">
                  {row.label}
                </span>
                <span className="shrink-0 text-eyebrow text-fg-2">
                  {LOOP_NODE_INVENTORY_LABELS(locale)[row.state]}
                </span>
              </span>
              <CatalogCard.Description className="line-clamp-2">
                {row.reason}
              </CatalogCard.Description>
              <span className="text-small-body text-faint">
                {row.micro} · <span className="font-mono text-mono-id tabular-nums">{row.age}</span>
              </span>
            </Link>
          </CatalogCard>
        ))}
      </div>
      <InventoryFoot
        hasMore={hasMore}
        isFetchingNextPage={isFetchingNextPage}
        loadedCount={loadedCount}
        onLoadMore={onLoadMore}
      />
    </div>
  );
}
