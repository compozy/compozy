/** What waits for the operator, with the way to answer it. Several sessions share one notice. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useRef, useState } from "react";

import { Alert, AlertActions, AlertDescription, AlertTitle, Button, StateGlyph } from "@compozy/ui";

import { number, plural } from "../lib/format";
import { agentText, attemptTitle, questionText } from "../lib/labels";
import { allRows, type GroupRow } from "../lib/selectors";
import type { Attempt, Case } from "../types";
import { OpenSessionLink } from "./attempt-detail";
import { UntrustedText } from "./untrusted-text";

/** Sessions that show before the reader asks for the others. */
const SHOWN = 3;

const since = ({ attempt }: GroupRow) => attempt.waiting_for?.since ?? "";

type OnShow = (attemptId: string) => void;

function Actions({
  attempt,
  name,
  onShow,
}: {
  attempt: Attempt;
  /** Each action says which session it is about when several sit together. */
  name?: string;
  onShow: OnShow;
}) {
  const locale = useLocale();
  const open = m.cases_open_session({}, { locale });
  const show = m.cases_show_where({}, { locale });
  return (
    <div className="flex flex-wrap gap-2">
      <OpenSessionLink
        attempt={attempt}
        label={name ? `${open}: ${name}` : undefined}
        primary={!name}
      />
      <Button
        aria-label={name ? `${show}: ${name}` : undefined}
        onClick={() => onShow(attempt.id)}
        size="sm"
        type="button"
        variant={name ? "ghost" : "secondary"}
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
    <Alert aria-label={title} className="bg-attn-tint" role="status">
      <StateGlyph state="attention" />
      <AlertTitle className="text-attn">{title}</AlertTitle>
      <AlertDescription className="text-fg">
        <ul
          className="m-0 flex list-none flex-col divide-y divide-line-soft rounded-md p-0 outline-none focus-visible:shadow-focus-ring"
          ref={list}
          tabIndex={-1}
        >
          {rows.slice(0, all ? undefined : SHOWN).map(({ attempt, step }) => {
            const agent = agentText(step, locale);
            return (
              <li
                className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2 py-2"
                key={attempt.id}
              >
                <span className="flex min-w-0 flex-[1_1_min(20rem,100%)] flex-col gap-0.5">
                  <span className="font-medium text-fg-2">{agent}</span>
                  <UntrustedText className="text-fg">{questionText(attempt, locale)}</UntrustedText>
                </span>
                <Actions
                  attempt={attempt}
                  name={`${agent}, ${attemptTitle(attempt, locale)}`}
                  onShow={onShow}
                />
              </li>
            );
          })}
        </ul>
      </AlertDescription>
      {all || rows.length <= SHOWN ? null : (
        <AlertActions className="justify-start">
          <Button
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
        </AlertActions>
      )}
    </Alert>
  );
}

/** Attempts that wait for the operator are always in the first page, so this never depends on paging. */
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
    <Alert aria-label={title} className="bg-attn-tint" role="status">
      <StateGlyph state="attention" />
      <AlertTitle className="text-attn">{title}</AlertTitle>
      <AlertDescription>
        <UntrustedText className="text-fg">{questionText(first.attempt, locale)}</UntrustedText>
      </AlertDescription>
      <AlertActions className="justify-start">
        <Actions attempt={first.attempt} onShow={onShow} />
      </AlertActions>
    </Alert>
  );
}
