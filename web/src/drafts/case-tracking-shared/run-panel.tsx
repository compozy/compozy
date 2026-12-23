/** The selected run, under the picture so the picture keeps its full width. */
import { X } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import { AttemptDetail } from "./attempt-detail";
import { attemptLabel } from "./labels";
import { OutcomeMark, StepFace } from "./marks";
import type { Case } from "./model";
import type { GroupRow } from "./selectors";

export function RunPanel({
  data,
  row,
  onClose,
}: {
  data: Case;
  row: GroupRow;
  onClose: () => void;
}) {
  const { attempt, step } = row;
  return (
    <section
      aria-label={`${step.label}: ${attempt.title}`}
      className="flex flex-col gap-4 rounded-lg bg-sunken p-5"
    >
      <header className="flex items-center gap-3">
        <StepFace size={24} step={step} />
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3">
          <h2 className="m-0 text-item-title font-medium text-fg-strong">{step.label}</h2>
          <span className="min-w-0 wrap-anywhere text-small-body text-muted-foreground">
            {attempt.title}
          </span>
          <span className="inline-flex items-center gap-1.5 text-xs text-fg-2">
            <OutcomeMark className="size-3" status={attempt.status} />
            {attemptLabel(attempt)}
          </span>
        </div>
        <Button aria-label="Close" onClick={onClose} size="icon-xs" type="button" variant="quiet">
          <X aria-hidden="true" />
        </Button>
      </header>
      <AttemptDetail attempt={attempt} className="max-w-180" data={data} />
    </section>
  );
}
