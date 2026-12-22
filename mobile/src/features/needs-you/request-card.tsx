import { QUESTION_INTERACTION_KIND } from "@compozy/client-core";

import { Dock, Surface } from "@/components/ui";

import { CardHeader } from "./card-parts";
import type { NeedsYouEntry, QuestionAnswer } from "./needs-you-store";
import { PermissionCard } from "./permission-card";
import { QuestionCard } from "./question-card";

interface RequestActions {
  onDecide?(decision: string): void;
  onAnswer?(answer: QuestionAnswer): void;
  onDraft?(text: string): void;
}

export interface RequestCardProps extends RequestActions {
  entry: NeedsYouEntry;
  now?: Date;
  onOpenSession?(): void;
}

export function isQuestion(entry: NeedsYouEntry): boolean {
  return entry.item.interaction.kind === QUESTION_INTERACTION_KIND;
}

/** One pending request of the queue: its session, then a permission (M8) or a question (M9). */
export function RequestCard({
  entry,
  now,
  onDecide,
  onAnswer,
  onDraft,
  onOpenSession,
}: RequestCardProps) {
  return (
    <Surface className="gap-3">
      <CardHeader entry={entry} now={now} onOpenSession={onOpenSession} />
      {isQuestion(entry) ? (
        <QuestionCard entry={entry} onAnswer={onAnswer} onDraft={onDraft} />
      ) : (
        <PermissionCard entry={entry} onDecide={onDecide} />
      )}
    </Surface>
  );
}

export interface RequestDockProps extends RequestActions {
  entry: NeedsYouEntry;
  /** "1/2" when more requests wait behind this one. */
  count?: string | null;
  /** Project and computer of the session. */
  place?: string | null;
}

/** The same request at the bottom of its own session. The header of the screen names the session. */
export function RequestDock({
  entry,
  count,
  place,
  onDecide,
  onAnswer,
  onDraft,
}: RequestDockProps) {
  return (
    <Dock>
      {isQuestion(entry) ? (
        <QuestionCard entry={entry} docked count={count} onAnswer={onAnswer} onDraft={onDraft} />
      ) : (
        <PermissionCard entry={entry} docked count={count} place={place} onDecide={onDecide} />
      )}
    </Dock>
  );
}
