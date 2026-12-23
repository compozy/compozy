/** What waits for the operator, with the way to answer it. Several sessions share one notice (S2). */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useRef, useState } from "react";

import { Button, toast } from "@compozy/ui";

import { number, plural } from "../case-tracking-shared/format";
import { agentText, questionText } from "../case-tracking-shared/labels";
import type { Attempt, Case } from "../case-tracking-shared/model";
import { allRows, type GroupRow } from "../case-tracking-shared/selectors";

/** Sessions that show before the reader asks for the others. */
const SHOWN = 3;

const since = ({ attempt }: GroupRow) => attempt.waiting_for?.since ?? "";

type OnShow = (attemptId: string) => void;

function Actions({
  attempt,
  named,
  onShow,
}: {
  attempt: Attempt;
  /** Each action says which session it is about. */
  named?: boolean;
  onShow: OnShow;
}) {
  const locale = useLocale();
  const open = m.cases_open_session({}, { locale });
  const show = m.cases_show_where({}, { locale });
  const nameOf = (action: string) => (named ? `${action}: ${attempt.title}` : undefined);
  return (
    <div className="flex flex-wrap gap-2">
      <Button
        aria-label={nameOf(open)}
        onClick={() => toast.message(m.cases_opens_session({ title: attempt.title }, { locale }))}
        size="sm"
        type="button"
        variant={named ? "secondary" : "default"}
      >
        {open}
      </Button>
      <Button
        aria-label={nameOf(show)}
        onClick={() => onShow(attempt.id)}
        size="sm"
        type="button"
        variant={named ? "ghost" : "secondary"}
      >
        {show}
      </Button>
    </div>
  );
}

function SeveralNeedYou({ rows, onShow }: { rows: readonly GroupRow[]; onShow: OnShow }) {
  const locale = useLocale();
  const list = useRef<HTMLUListElement>(null);
  const [all, setAll] = useState(false);
  const title = plural(
    rows.length,
    m.cases_needs_you_sessions_one,
    m.cases_needs_you_sessions_other,
    locale
  );
  return (
    <section
      aria-label={title}
      className="flex flex-col gap-1 rounded-lg bg-attn-tint px-4 py-3 text-small-body"
    >
      <span className="font-medium text-attn">{title}</span>
      <ul
        className="m-0 flex list-none flex-col divide-y divide-line-soft rounded-md p-0 outline-none focus-visible:shadow-focus-ring"
        ref={list}
        tabIndex={-1}
      >
        {rows.slice(0, all ? undefined : SHOWN).map(({ attempt, step }) => (
          <li
            className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2 py-2"
            key={attempt.id}
          >
            <span className="flex min-w-0 flex-[1_1_min(20rem,100%)] flex-col gap-0.5">
              <span className="font-medium text-fg-2">{agentText(step, locale)}</span>
              <span className="wrap-anywhere text-fg">{questionText(attempt, locale)}</span>
            </span>
            <Actions attempt={attempt} named onShow={onShow} />
          </li>
        ))}
      </ul>
      {all || rows.length <= SHOWN ? null : (
        <Button
          className="self-start"
          onClick={() => {
            setAll(true);
            // The button leaves, and the focus must not leave with it.
            list.current?.focus();
          }}
          size="sm"
          type="button"
          variant="secondary"
        >
          {m.cases_graph_show_all({ count: number(rows.length, locale) }, { locale })}
        </Button>
      )}
    </section>
  );
}

export function NeedsYou({ data, onShow }: { data: Case; onShow: OnShow }) {
  const locale = useLocale();
  const waiting = allRows(data)
    .filter(row => row.attempt.waiting_on === "operator")
    .sort((a, b) => since(a).localeCompare(since(b)));
  const [first] = waiting;
  if (!first) return null;
  if (waiting.length > 1) return <SeveralNeedYou onShow={onShow} rows={waiting} />;
  const title = m.cases_needs_you_title({ agent: agentText(first.step, locale) }, { locale });
  return (
    <section
      aria-label={title}
      className="flex flex-wrap items-center justify-between gap-3 rounded-lg bg-attn-tint px-4 py-3"
    >
      <div className="flex min-w-0 flex-[1_1_min(20rem,100%)] flex-col gap-0.5 text-small-body">
        <span className="font-medium text-attn">{title}</span>
        <span className="wrap-anywhere text-fg">{questionText(first.attempt, locale)}</span>
      </div>
      <Actions attempt={first.attempt} onShow={onShow} />
    </section>
  );
}
