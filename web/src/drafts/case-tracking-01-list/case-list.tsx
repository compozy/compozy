/** Every case of the operator, most urgent first (S1). */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useRef, type KeyboardEvent } from "react";

import { Button, useVirtualList, VirtualList } from "@compozy/ui";

import { AGENTS, PROJECTS } from "../case-tracking-shared/fixtures/cases";
import { number, plural } from "../case-tracking-shared/format";
import { CaseRow } from "./case-row";
import { ListEmpty, ListLoading, ListNotices } from "./list-states";
import { ListToolbar } from "./list-toolbar";
import type { ListGroup, ListItem } from "./query";
import type { ListScenario } from "./scenarios";
import { useCaseList, type CaseListModel } from "./use-case-list";
import { useRowKeys } from "./use-row-keys";

const GUTTER = "mx-auto w-full max-w-300 px-3 @md/case:px-6";

function GroupHeading({ group }: { group: ListGroup }) {
  const locale = useLocale();
  return (
    <h2 className="m-0 flex items-baseline gap-2 border-b border-line-soft px-3 pt-5 pb-2 text-small-body font-medium text-fg-strong">
      {AGENTS[group.key] ??
        PROJECTS[group.key] ??
        (group.key || m.cases_origin_denied({}, { locale }))}
      <span className="text-xs font-normal text-muted-foreground tabular-nums">
        {number(group.count, locale)}
      </span>
    </h2>
  );
}

function Rows({ model }: { model: CaseListModel }) {
  const locale = useLocale();
  const { loaded, result, hasMore, showUpTo } = model;
  const list = useVirtualList<ListItem>({
    items: loaded,
    getKey: item => item.id,
    estimateSize: () => 58,
  });
  const { region, stop, onKeyDown, onFocusRow } = useRowKeys(list, loaded);
  const last = list.virtualItems.at(-1)?.index ?? 0;
  useEffect(() => {
    showUpTo(last);
  });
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
        renderItem={item => (
          <div className={GUTTER}>
            {item.kind === "group" ? (
              <GroupHeading group={item.group} />
            ) : (
              <CaseRow
                data={item.data}
                position={item.position}
                tabStop={item.position === stop}
                total={result.total}
              />
            )}
          </div>
        )}
        role="list"
      />
      {hasMore ? (
        <span className="sr-only" role="status">
          {m.cases_list_more({}, { locale })}
        </span>
      ) : null}
    </div>
  );
}

/** Signals that no agent worked on: counted, never hidden. Below the list, so it is always in sight. */
function NoWorkRow({ model }: { model: CaseListModel }) {
  const locale = useLocale();
  const total = model.result.noWorkTotal;
  if (total === 0) return null;
  return (
    <div className="border-t border-line bg-canvas">
      <div className={`${GUTTER} flex flex-wrap items-center justify-between gap-x-4 gap-y-1 py-2`}>
        <span className="px-3 text-small-body text-muted-foreground tabular-nums">
          {plural(total, m.cases_no_work_one, m.cases_no_work_other, locale)}
        </span>
        <Button
          aria-expanded={model.noWork}
          onClick={model.toggleNoWork}
          size="sm"
          type="button"
          variant="quiet"
        >
          {model.noWork
            ? m.cases_no_work_hide({}, { locale })
            : m.cases_no_work_show({}, { locale })}
        </Button>
      </div>
    </div>
  );
}

export function CaseList({ scenario }: { scenario: ListScenario }) {
  const model = useCaseList(scenario);
  const search = useRef<HTMLInputElement>(null);
  const { result, notice } = model;
  const failed = notice === "error" && model.empty;
  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (event.key !== "/" || event.target instanceof HTMLInputElement) return;
    event.preventDefault();
    search.current?.focus();
  };
  return (
    <div className="@container/case flex min-h-0 flex-1 flex-col" onKeyDown={onKeyDown}>
      <div className={`${GUTTER} flex shrink-0 flex-col gap-3 py-4`}>
        <ListToolbar
          model={model}
          optionsOpen={scenario.optionsOpen ?? false}
          searchRef={search}
          totalKnown={!scenario.loading && !failed}
        />
        {scenario.loading ? null : <ListNotices model={model} />}
      </div>
      {scenario.loading ? (
        <div className={GUTTER}>
          <ListLoading />
        </div>
      ) : result.total > 0 ? (
        <Rows model={model} />
      ) : (
        <div className="min-h-0 flex-1 overflow-y-auto">
          {failed ? null : <ListEmpty model={model} />}
        </div>
      )}
      {scenario.loading || failed ? null : <NoWorkRow model={model} />}
    </div>
  );
}
