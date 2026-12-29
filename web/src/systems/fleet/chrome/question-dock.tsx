/** The question above the composer, with the same two answers as the card on the map. */
import { MessageCircleQuestion } from "@compozy/ui/icons";

import { Button, Dock, KindIcon } from "@compozy/ui";

import type { FleetSession } from "../contract";
import { answersOf } from "../stage/answers";
import { questionSubject } from "./session-story";

export interface QuestionDockProps {
  session: FleetSession;
  onAnswer: (first: boolean) => void;
}

export function QuestionDock({ session, onAnswer }: QuestionDockProps) {
  const question = session.question ?? "";
  const subject = questionSubject(question);
  const [first, second] = answersOf(session);
  return (
    <Dock
      aria-label={question}
      className="min-w-0 wrap-anywhere"
      data-testid="fleet-question-dock"
      role="region"
    >
      <Dock.Head className="flex-nowrap">
        <KindIcon icon={MessageCircleQuestion} tone="well" />
        <Dock.Title>{question}</Dock.Title>
      </Dock.Head>
      {subject ? (
        <Dock.Body>
          <Dock.Pre>{subject}</Dock.Pre>
        </Dock.Body>
      ) : null}
      <Dock.Actions className="flex-wrap justify-end border-t border-line pt-3">
        <Button onClick={() => onAnswer(true)} size="sm" type="button">
          {first}
        </Button>
        <Button onClick={() => onAnswer(false)} size="sm" type="button" variant="secondary">
          {second}
        </Button>
      </Dock.Actions>
    </Dock>
  );
}
