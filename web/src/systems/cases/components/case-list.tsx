/** Every case of the operator, most urgent first. The daemon orders, counts and pages them. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useEffect } from "react";

import { Button, useVirtualList, VirtualList, type FilterFieldsConfig } from "@compozy/ui";

import { useListingSearchShortcut } from "@/hooks/use-listing-search-shortcut";

import type { CaseListModel } from "../hooks/use-case-list";
import { useRowKeys } from "../hooks/use-row-keys";
import { plural } from "../lib/format";
import type { CaseSummary, QuietAgent } from "../types";
import { CaseRow } from "./case-row";
import { ListEmpty, ListLoading, ListNotices, PausedNotice } from "./list-states";
import { ListToolbar } from "./list-toolbar";

const GUTTER = "mx-auto w-full max-w-300 px-3 @md/case:px-6";
/** Rows left below the window when the next page starts to load. */
const AHEAD = 20;

function Rows({ model, now }: { model: CaseListModel; now: number }) {
  const locale = useLocale();
  const { rows, loadMore } = model;
  const list = useVirtualList<CaseSummary>({
    items: rows,
    getKey: item => item.id,
    estimateSize: () => 58,
  });
  const { region, stop, onKeyDown, onFocusRow } = useRowKeys(list, rows);
  const last = list.virtualItems.at(-1)?.index ?? 0;
  useEffect(() => {
    if (last >= rows.length - AHEAD) loadMore();
  }, [last, rows.length, loadMore]);
  return (
    <div
      className="flex min-h-0 flex-1 flex-col"
      onFocus={event => {
        const { row } = event.target.dataset;
        if (row !== undefined) onFocusRow(Number(row));
      }}
      onKeyDown={onKeyDown}
      ref={region}
    >
      <VirtualList
        aria-label={m.cases_list_label({}, { locale })}
        className="flex-1 border-t border-line-soft"
        list={list}
        renderItem={(item, index) => (
          <div className={GUTTER}>
            <CaseRow
              data={item}
              now={now}
              owner={model.ownerOf(item)}
              position={index}
              tabStop={index === stop}
              total={model.total ?? rows.length}
            />
          </div>
        )}
        role="list"
      />
      {model.hasMore ? (
        <span className="sr-only" role="status">
          {m.cases_list_more({}, { locale })}
        </span>
      ) : null}
    </div>
  );
}

function NewRows({ model }: { model: CaseListModel }) {
  const locale = useLocale();
  if (model.newCount === 0) return null;
  return (
    <div className="pointer-events-none absolute inset-x-0 top-2 z-10 flex justify-center">
      <Button
        className="pointer-events-auto shadow-overlay"
        onClick={model.showNew}
        size="sm"
        type="button"
        variant="secondary"
      >
        {plural(model.newCount, m.cases_new_items_one, m.cases_new_items_other, locale)}
      </Button>
    </div>
  );
}

/** Signals that no agent worked on: counted, never hidden. Below the list, so it is always in sight. */
function NoWorkRow({ model }: { model: CaseListModel }) {
  const locale = useLocale();
  const total = model.noWorkTotal;
  if (total === 0) return null;
  return (
    <div className="border-t border-line bg-canvas" data-testid="no-work-row">
      <div className={`${GUTTER} flex flex-wrap items-center justify-between gap-x-4 gap-y-1 py-2`}>
        <span className="px-3 text-small-body text-muted-foreground tabular-nums">
          {plural(total, m.cases_no_work_one, m.cases_no_work_other, locale)}
        </span>
        <Button
          aria-pressed={model.showsNoWork}
          onClick={model.toggleNoWork}
          size="sm"
          type="button"
          variant="quiet"
        >
          {model.showsNoWork
            ? m.cases_no_work_hide({}, { locale })
            : m.cases_no_work_show({}, { locale })}
        </Button>
      </div>
    </div>
  );
}

export function CaseList({
  model,
  fields,
  now,
  online,
  pausedAgents,
}: {
  model: CaseListModel;
  fields: FilterFieldsConfig<string>;
  /** The minute that open cases count to. */
  now: number;
  /** The daemon answers. Without it, the rows on screen are the last read. */
  online: boolean;
  /** Always-on agents that are paused now, so they open no new case. */
  pausedAgents: QuietAgent[];
}) {
  const searchRef = useListingSearchShortcut();
  const failedFirst = model.failed && model.total === null;
  return (
    <div className="@container/case flex min-h-0 flex-1 flex-col">
      <div className={`${GUTTER} flex shrink-0 flex-col gap-3 py-4`}>
        <ListToolbar fields={fields} model={model} searchRef={searchRef} />
        {model.loading && !model.failed ? null : <ListNotices model={model} online={online} />}
        <PausedNotice agents={pausedAgents} />
      </div>
      {model.loading && !model.failed ? (
        <div className={GUTTER}>
          <ListLoading />
        </div>
      ) : model.rows.length > 0 ? (
        <div className="relative flex min-h-0 flex-1 flex-col">
          {/* Over the rows, so the offer moves nothing. */}
          <NewRows model={model} />
          <Rows model={model} now={now} />
        </div>
      ) : (
        <div className="min-h-0 flex-1 overflow-y-auto">
          {failedFirst ? null : <ListEmpty model={model} />}
        </div>
      )}
      {model.loading || failedFirst ? null : <NoWorkRow model={model} />}
    </div>
  );
}
