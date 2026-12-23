/** The selected attempt, under the lanes so they keep their full width. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { X } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import { agentText, attemptLabel, attemptTitle } from "../case-tracking-shared/labels";
import { OutcomeMark, StepFace } from "../case-tracking-shared/marks";
import type { Case } from "../case-tracking-shared/model";
import { rankOf, type GroupRow } from "../case-tracking-shared/selectors";
import { AttemptDetail } from "./attempt-detail";

export function RunPanel({
  data,
  row,
  onClose,
}: {
  data: Case;
  row: GroupRow;
  onClose: () => void;
}) {
  const locale = useLocale();
  const { attempt, step } = row;
  return (
    <section
      aria-label={m.cases_detail_label({}, { locale })}
      className="flex flex-col gap-4 rounded-lg bg-sunken p-4 @md/case:p-5"
      data-nav-owner={attempt.id}
    >
      <header className="flex items-start gap-3">
        <StepFace denied={attempt.session?.accessible === false} size={24} step={step} />
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-0.5">
          <h2 className="m-0 text-item-title font-medium text-fg-strong">
            {agentText(step, locale)}
          </h2>
          <span className="min-w-0 text-small-body wrap-anywhere text-muted-foreground">
            {attemptTitle(attempt, locale)}
          </span>
          <span className="inline-flex items-center gap-1.5 text-xs text-fg-2">
            <OutcomeMark
              className="size-3"
              status={attempt.waiting_on === "operator" ? "needs_you" : rankOf(attempt)}
            />
            {attemptLabel(attempt, locale)}
          </span>
        </div>
        <Button
          aria-label={m.cases_close_detail({}, { locale })}
          onClick={onClose}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" />
        </Button>
      </header>
      <AttemptDetail attempt={attempt} className="max-w-180" data={data} owner={attempt.id} />
    </section>
  );
}
