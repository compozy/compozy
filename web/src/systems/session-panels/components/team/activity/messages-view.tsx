import { useLocale } from "@compozy/i18n/react";
import { TalkLadder, type TalkParticipant } from "@compozy/ui";

import type { ActivityModel } from "../../../hooks/use-activity-model";
import { talkMessages } from "../../../lib/team-run/activity-talk";
import { authorName } from "../../../lib/team-run/activity-texts";
import { OPERATOR, type ActivityPerson } from "../../../lib/team-run/activity-people";
import type { TeamMark } from "../../../lib/team-run/types";
import { ActivityMark } from "./activity-mark";

export interface MarkLadderProps {
  marks: readonly TeamMark[];
  people: readonly ActivityPerson[];
  selected: number | null;
  onSelect: (number: number) => void;
  /** Leaves out the row of faces that filters the messages. */
  hideFilter?: boolean;
}

/** Each message is a step from its author to its readers, in time order. */
export function MarkLadder({ marks, people, selected, onSelect, hideFilter }: MarkLadderProps) {
  const locale = useLocale();
  const participants: readonly TalkParticipant[] = [
    ...people,
    {
      id: OPERATOR,
      name: authorName(OPERATOR, people, locale),
      color: "var(--color-attn)",
      self: true,
    },
  ];
  return (
    <TalkLadder
      hideFilter={hideFilter}
      messages={talkMessages(marks)}
      onSelect={onSelect}
      participants={participants}
      renderMark={(id, size) => <ActivityMark id={id} people={people} size={size} />}
      selected={selected}
    />
  );
}

export interface MessagesViewProps {
  model: ActivityModel;
  onReadMessage: (number: number) => void;
}

export function MessagesView({ model, onReadMessage }: MessagesViewProps) {
  return (
    <MarkLadder
      marks={model.moment.marks}
      onSelect={onReadMessage}
      people={model.people}
      selected={model.message}
    />
  );
}
