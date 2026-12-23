/** The list without rows, and the notices that keep the rows under them. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { CircleAlert, Inbox, Pause, Search, WifiOff } from "@compozy/ui/icons";

import { Alert, AlertAction, AlertTitle, Button, Empty, Skeleton, toast } from "@compozy/ui";

import { LIST_NOW } from "../case-tracking-shared/fixtures/cases";
import { clock, plural } from "../case-tracking-shared/format";
import type { ListNotice } from "./scenarios";
import type { CaseListModel } from "./use-case-list";

const NEW_ITEMS = 3;

export function ListLoading() {
  const locale = useLocale();
  return (
    <div
      aria-busy="true"
      aria-label={m.cases_list_loading({}, { locale })}
      className="flex flex-col"
      role="status"
    >
      {Array.from({ length: 9 }, (_, row) => (
        <div className="flex items-center gap-3 border-b border-line-soft px-3 py-3.5" key={row}>
          <Skeleton className="size-3.5 rounded-full" />
          <div className="flex min-w-0 flex-1 flex-col gap-2">
            <Skeleton className="h-3.5 w-3/5" />
            <Skeleton className="h-3 w-2/5" />
          </div>
          <Skeleton className="h-3.5 w-24 @max-md/case:hidden" />
        </div>
      ))}
    </div>
  );
}

function Banner({
  notice,
  model,
  kept,
}: {
  notice: ListNotice;
  model: CaseListModel;
  kept: boolean;
}) {
  const locale = useLocale();
  const retry = (
    <AlertAction>
      <Button onClick={model.dismiss} size="sm" type="button" variant="secondary">
        {m.cases_try_again({}, { locale })}
      </Button>
    </AlertAction>
  );
  const time = clock(LIST_NOW, locale);
  if (notice === "error") {
    return (
      <Alert variant="destructive">
        <CircleAlert aria-hidden="true" />
        <AlertTitle>
          {m.cases_error_list({}, { locale })}
          {kept ? ` ${m.cases_last_read({ time }, { locale })}` : null}
        </AlertTitle>
        {retry}
      </Alert>
    );
  }
  if (notice === "stale") {
    return (
      <Alert variant="warning">
        <WifiOff aria-hidden="true" />
        <AlertTitle>{m.cases_list_stale_read({ time }, { locale })}</AlertTitle>
        {retry}
      </Alert>
    );
  }
  return (
    <Alert>
      <Pause aria-hidden="true" />
      <AlertTitle>{m.cases_agent_paused({ agent: "Triage" }, { locale })}</AlertTitle>
    </Alert>
  );
}

export function ListNotices({ model }: { model: CaseListModel }) {
  const locale = useLocale();
  const { notice } = model;
  if (!notice) return null;
  // New rows are offered, not inserted: the row under the pointer must not move.
  if (notice === "new_items") {
    return (
      <Button
        className="self-center"
        onClick={model.dismiss}
        size="sm"
        type="button"
        variant="secondary"
      >
        {plural(NEW_ITEMS, m.cases_new_items_one, m.cases_new_items_other, locale)}
      </Button>
    );
  }
  return <Banner kept={!model.empty} model={model} notice={notice} />;
}

export function ListEmpty({ model }: { model: CaseListModel }) {
  const locale = useLocale();
  if (model.empty) {
    return (
      <Empty
        action={
          <Button
            onClick={() => toast.message(m.cases_empty_first_action({}, { locale }))}
            type="button"
            variant="secondary"
          >
            {m.cases_empty_first_action({}, { locale })}
          </Button>
        }
        description={m.cases_empty_first_help({}, { locale })}
        icon={Inbox}
        title={m.cases_empty_first({}, { locale })}
      />
    );
  }
  if (model.text || model.filters.length > 0) {
    return (
      <Empty
        action={
          <Button onClick={model.clear} type="button" variant="secondary">
            {m.cases_clear_filters({}, { locale })}
          </Button>
        }
        icon={Search}
        title={m.cases_empty_match({}, { locale })}
      />
    );
  }
  return (
    <Empty
      description={m.cases_empty_no_work_help({}, { locale })}
      icon={Inbox}
      title={m.cases_empty_no_work({}, { locale })}
    />
  );
}
