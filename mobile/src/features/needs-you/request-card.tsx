import { View } from "react-native";

import { Dock, Surface, Text } from "@/components/ui";

import { HeldActionCard } from "./held-action-card";
import { AskCount, CardHeader } from "./card-parts";
import type { NeedsYouEntry, QuestionAnswer } from "./needs-you-store";
import { PermissionCard } from "./permission-card";
import { QuestionCard } from "./question-card";
import { isQuestion } from "./request-entry";

interface RequestActions {
  onDecide?(decision: string): void;
  onAnswer?(answer: QuestionAnswer): void;
  onDraft?(text: NeedsYouEntry["draft"]): void;
}

export interface RequestCardProps extends RequestActions {
  entry: NeedsYouEntry;
  now?: Date;
  onEdit?(): void;
  onOpenSession?(): void;
}

/** One pending request of the queue: its session, then a permission (M8) or a question (M9). */
export function RequestCard({
  entry,
  now,
  onEdit,
  onDecide,
  onAnswer,
  onDraft,
  onOpenSession,
}: RequestCardProps) {
  return (
    <Surface className="gap-3">
      <CardHeader entry={entry} now={now} onOpenSession={onOpenSession} />
      {entry.held ? (
        <HeldActionCard
          key={entry.item.key}
          entry={entry}
          action={entry.held}
          now={now}
          onEdit={onEdit}
        />
      ) : isQuestion(entry) ? (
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
      {entry.held ? (
        <>
          {(place || count) && (
            <View className="flex-row items-center gap-3">
              {!!place && (
                <Text variant="meta" tone="muted" className="min-w-0 flex-1">
                  {place}
                </Text>
              )}
              {!!count && <AskCount label={count} />}
            </View>
          )}
          <HeldActionCard key={entry.item.key} entry={entry} action={entry.held} docked />
        </>
      ) : isQuestion(entry) ? (
        <QuestionCard entry={entry} docked count={count} onAnswer={onAnswer} onDraft={onDraft} />
      ) : (
        <PermissionCard entry={entry} docked count={count} place={place} onDecide={onDecide} />
      )}
    </Dock>
  );
}
