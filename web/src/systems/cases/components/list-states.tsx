/** The list without rows, and the notices that keep the rows under them. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { CircleAlert, Inbox, Search, WifiOff } from "@compozy/ui/icons";

import {
  Alert,
  AlertAction,
  AlertTitle,
  Button,
  buttonVariants,
  Empty,
  Skeleton,
} from "@compozy/ui";

import type { CaseListModel } from "../hooks/use-case-list";
import { hasQuery } from "../lib/case-search";
import { clock } from "../lib/format";
import type { QuietAgent } from "../types";

const SKELETON_ROWS = ["a", "b", "c", "d", "e", "f", "g", "h", "i"] as const;

export function ListLoading() {
  const locale = useLocale();
  return (
    <div
      aria-busy="true"
      aria-label={m.cases_list_loading({}, { locale })}
      className="flex flex-col"
      role="status"
    >
      {SKELETON_ROWS.map(row => (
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

/** A failed read, or a lost connection. Rows read before either stay under the notice. */
export function ListNotices({ model, online }: { model: CaseListModel; online: boolean }) {
  const locale = useLocale();
  const kept = model.readAt > 0;
  const time = kept ? clock(new Date(model.readAt).toISOString(), locale) : "";
  const retry = (
    <AlertAction>
      <Button
        disabled={model.retrying}
        onClick={model.retry}
        size="sm"
        type="button"
        variant="secondary"
      >
        {m.cases_try_again({}, { locale })}
      </Button>
    </AlertAction>
  );
  if (model.failed) {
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
  if (!online && kept) {
    return (
      <Alert role="status" variant="warning">
        <WifiOff aria-hidden="true" />
        <AlertTitle>{m.cases_list_stale_read({ time }, { locale })}</AlertTitle>
      </Alert>
    );
  }
  return null;
}

export function PausedNotice({ agents }: { agents: QuietAgent[] }) {
  const locale = useLocale();
  return (
    <>
      {agents.map(agent => (
        <Alert key={agent.agent_instance_id} role="status" variant="warning">
          <CircleAlert aria-hidden="true" />
          <AlertTitle>{m.cases_agent_paused({ agent: agent.agent_name }, { locale })}</AlertTitle>
        </Alert>
      ))}
    </>
  );
}

export function ListEmpty({ model }: { model: CaseListModel }) {
  const locale = useLocale();
  if (hasQuery(model.search)) {
    return (
      <Empty
        action={
          <Button onClick={model.clear} type="button" variant="secondary">
            {m.cases_clear_filters({}, { locale })}
          </Button>
        }
        icon={Search}
        title={
          model.search.q
            ? m.cases_empty_match_query({ query: model.search.q }, { locale })
            : m.cases_empty_match({}, { locale })
        }
      />
    );
  }
  // Signals came, and no agent started work on any of them: the row below the list counts them.
  if (model.noWorkTotal > 0) {
    return (
      <Empty
        description={m.cases_empty_no_work_help({}, { locale })}
        icon={Inbox}
        title={m.cases_empty_no_work({}, { locale })}
      />
    );
  }
  return (
    <Empty
      action={
        <Link className={buttonVariants({ variant: "secondary" })} to="/agents">
          {m.cases_heartbeat_sources({}, { locale })}
        </Link>
      }
      description={m.cases_empty_first_help({}, { locale })}
      icon={Inbox}
      title={m.cases_empty_first({}, { locale })}
    />
  );
}
