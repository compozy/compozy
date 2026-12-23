/** A collapsed group never hides: it states how many sessions it holds and the worst outcome. */
import { ChevronRight } from "@compozy/ui/icons";
import { useState } from "react";

import {
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  TreeBranch,
  TreeBranchNode,
} from "@compozy/ui";

import { AttemptDetail } from "../case-tracking-shared/attempt-detail";
import { attemptLabel, clock } from "../case-tracking-shared/labels";
import { GroupSummary } from "../case-tracking-shared/group-summary";
import { EvidenceTag, OutcomeMark, StepFace } from "../case-tracking-shared/marks";
import type { Case } from "../case-tracking-shared/model";
import { startEvidence, type GroupRow, type PathStop } from "../case-tracking-shared/selectors";
import type { CaseViewModel } from "../case-tracking-shared/use-case-view";

function Row({ data, row, startOpen }: { data: Case; row: GroupRow; startOpen: boolean }) {
  const [open, setOpen] = useState(startOpen);
  const { attempt, step } = row;
  const evidence = startEvidence(data, attempt.id);
  return (
    <TreeBranchNode className="[--branch-arm:1.375rem]">
      <button
        aria-expanded={open}
        className="flex min-h-11 w-full min-w-0 items-center gap-3 rounded-md px-2 py-1.5 text-left outline-none transition-colors duration-fast hover:bg-surface-2 focus-visible:shadow-focus-ring"
        onClick={() => setOpen(!open)}
        type="button"
      >
        <StepFace size={20} step={step} />
        <span className="flex min-w-0 flex-1 flex-col gap-x-2 @2xl/case:flex-row @2xl/case:items-baseline">
          <span className="shrink-0 text-small-body font-medium text-fg">{step.label}</span>
          <span className="min-w-0 truncate text-small-body text-muted-foreground">
            {attempt.session ? attempt.title : `${attempt.title} (session deleted)`}
          </span>
        </span>
        <span className="inline-flex shrink-0 items-center gap-1.5 text-xs text-fg-2">
          <OutcomeMark className="size-3" status={attempt.status} />
          {attemptLabel(attempt)}
        </span>
        <span className="hidden w-10 shrink-0 text-right text-xs text-subtle tabular-nums @2xl/case:block">
          {attempt.started_at ? clock(attempt.started_at) : null}
        </span>
        <ChevronRight
          aria-hidden="true"
          className={cn(
            "size-3.5 shrink-0 text-subtle transition-transform duration-fast motion-reduce:transition-none",
            open && "rotate-90"
          )}
        />
      </button>
      {evidence !== "recorded" && !open ? (
        <div className="pb-1 pl-10">
          <EvidenceTag evidence={evidence} />
        </div>
      ) : null}
      {open ? (
        <AttemptDetail attempt={attempt} className="pt-2 pr-2 pb-5 pl-10" data={data} />
      ) : null}
    </TreeBranchNode>
  );
}

export function StoryGroup({ model, stop }: { model: CaseViewModel; stop: PathStop }) {
  const { step, group } = stop;
  const open = model.openGroups.has(step.id);
  return (
    <Collapsible className="mt-1" onOpenChange={() => model.toggleGroup(step.id)} open={open}>
      <CollapsibleTrigger className="group/more flex min-h-8 items-center gap-2 rounded-md py-1 pr-2 text-left text-small-body text-fg-2 outline-none transition-colors duration-fast hover:text-fg-strong focus-visible:shadow-focus-ring">
        <ChevronRight
          aria-hidden="true"
          className="size-3.5 shrink-0 text-subtle transition-transform duration-fast group-data-panel-open/more:rotate-90 motion-reduce:transition-none"
        />
        <GroupSummary rows={group} />
      </CollapsibleTrigger>
      <CollapsibleContent className="pt-1 pl-1.75">
        <TreeBranch>
          {group.map(row => (
            <Row
              data={model.data}
              key={`${row.attempt.id}-${model.selectedId === row.attempt.id}`}
              row={row}
              startOpen={model.selectedId === row.attempt.id}
            />
          ))}
        </TreeBranch>
      </CollapsibleContent>
    </Collapsible>
  );
}
