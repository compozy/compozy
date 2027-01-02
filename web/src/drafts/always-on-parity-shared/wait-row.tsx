/** One expected answer: what closes it, who owes it, and what arrived that did not close it. */
import { CheckCircle2, Ellipsis, MessageSquare, Paperclip } from "@compozy/ui/icons";
import { useState, type ComponentType } from "react";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  MetaLine,
  Pill,
} from "@compozy/ui";

import { ProposalSnoozeMenu } from "@/systems/session/components/always-on/proposal-snooze-menu";

import { COMPANION_COPY } from "./companion-copy";
import { useDraftCopy } from "./hooks/use-draft-copy";
import type { Expects, Wait } from "./waits";

const ICON: Record<Expects, ComponentType<{ className?: string }>> = {
  approval: CheckCircle2,
  reply: MessageSquare,
  file: Paperclip,
};

type Closed = "approved" | "done" | "dismissed";

export function WaitRow({ wait, onChange }: { wait: Wait; onChange: () => void }) {
  const t = useDraftCopy(COMPANION_COPY);
  const [closed, setClosed] = useState<Closed>();
  const Icon = ICON[wait.expects];

  if (closed) {
    const line = {
      approved: t.closedApproved,
      done: t.closedDone,
      dismissed: t.closedDismissed,
    }[closed](wait.title);
    return (
      <div className="flex items-center justify-between gap-2 text-small-body" role="status">
        <span className="min-w-0 truncate text-muted-foreground">{line}</span>
        <Button onClick={() => setClosed(undefined)} size="xs" type="button" variant="link">
          {t.undo}
        </Button>
      </div>
    );
  }

  const approval = wait.expects === "approval";
  return (
    <article aria-label={wait.title} className="flex gap-2.5 text-small-body">
      <span className="flex h-lh w-4 shrink-0 items-center justify-center">
        <Icon aria-hidden="true" className="size-3.5 text-subtle" />
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <div className="flex items-start justify-between gap-2">
          <h4 className="min-w-0 font-medium text-pretty text-fg">{wait.title}</h4>
          <DropdownMenu>
            <DropdownMenuTrigger
              render={
                <Button
                  aria-label={t.more(wait.title)}
                  size="icon-xs"
                  type="button"
                  variant="quiet"
                />
              }
            >
              <Ellipsis aria-hidden="true" className="size-3.5" />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onClick={onChange}>{t.change}</DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
        <MetaLine className="text-meta text-muted-foreground">
          <MetaLine.Item>{t.from(t.expects[wait.expects], wait.person)}</MetaLine.Item>
          <MetaLine.Item>
            {t.due} {wait.due}
          </MetaLine.Item>
        </MetaLine>
        {wait.answer ? (
          <div className="mt-1 flex flex-col gap-1 rounded-md bg-sunken px-3 py-2">
            <p className="text-pretty text-fg-2">{wait.answer.line}</p>
            <span className="flex items-center gap-2 text-meta text-subtle tabular-nums">
              {wait.answer.at}
              {wait.answer.refused ? (
                <Pill size="xs" tone="neutral">
                  {t.refused}
                </Pill>
              ) : null}
            </span>
          </div>
        ) : (
          <p className="text-meta text-subtle">{t.nothingYet}</p>
        )}
        <div className="mt-1 flex flex-wrap items-center gap-1">
          <Button
            onClick={() => setClosed(approval ? "approved" : "done")}
            size="xs"
            type="button"
            variant="secondary"
          >
            {approval ? t.approve : t.markDone}
          </Button>
          <ProposalSnoozeMenu followUp onSnooze={() => undefined} proposalTitle={wait.title} />
          <Button onClick={() => setClosed("dismissed")} size="xs" type="button" variant="quiet">
            {t.dismiss}
          </Button>
        </div>
      </div>
    </article>
  );
}
