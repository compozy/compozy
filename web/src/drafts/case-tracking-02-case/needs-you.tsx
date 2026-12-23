/** The question of a session that waits for the operator, with the way to answer it. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";

import { Button, toast } from "@compozy/ui";

import { agentText } from "../case-tracking-shared/labels";
import type { Case } from "../case-tracking-shared/model";
import { allRows } from "../case-tracking-shared/selectors";

export function NeedsYou({ data, onShow }: { data: Case; onShow: (attemptId: string) => void }) {
  const locale = useLocale();
  const waiting = allRows(data).filter(row => row.attempt.waiting_on === "operator");
  return waiting.map(({ attempt, step }) => (
    <section
      aria-label={m.cases_needs_you_title({ agent: agentText(step, locale) }, { locale })}
      className="flex flex-wrap items-center justify-between gap-3 rounded-lg bg-attn-tint px-4 py-3"
      key={attempt.id}
    >
      <div className="flex min-w-0 flex-[1_1_min(20rem,100%)] flex-col gap-0.5 text-small-body">
        <span className="font-medium text-attn">
          {m.cases_needs_you_title({ agent: agentText(step, locale) }, { locale })}
        </span>
        <span className="wrap-anywhere text-fg">{attempt.returned}</span>
      </div>
      <div className="flex flex-wrap gap-2">
        <Button
          onClick={() => toast.message(m.cases_opens_session({ title: attempt.title }, { locale }))}
          size="sm"
          type="button"
        >
          {m.cases_open_session({}, { locale })}
        </Button>
        <Button onClick={() => onShow(attempt.id)} size="sm" type="button" variant="secondary">
          {m.cases_show_where({}, { locale })}
        </Button>
      </div>
    </section>
  ));
}
