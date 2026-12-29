/**
 * What a question card says: the question, its short answers and what became of the answer. The
 * stage owns the frame around it and its place on the map.
 */
import * as m from "@compozy/i18n/messages/fleet";
import { useLocale } from "@compozy/i18n/react";

import { Button, cn, Spinner } from "@compozy/ui";

import type { FleetComputer, FleetInteraction, FleetSession } from "../contract";
import { questionMark } from "./card-focus";
import { answerBlockOf } from "./computer-trouble";
import type { AnswerState } from "./hooks/use-answers";

/** A question with more choices opens its session, where every choice has room. */
const MOST_CHOICES = 3;

function shortChoices(interaction?: FleetInteraction): NonNullable<FleetInteraction["choices"]> {
  const choices = interaction?.choices ?? [];
  return choices.length <= MOST_CHOICES ? choices : [];
}

export interface QuestionCardProps {
  session: FleetSession;
  /** The computer of the session. Null: it is not in the picture, so only the session can open. */
  computer: FleetComputer | null;
  answer: AnswerState | null;
  onAnswer: (choiceId: string) => void;
  onOpen: () => void;
}

export function QuestionCard({ session, computer, answer, onAnswer, onOpen }: QuestionCardProps) {
  const locale = useLocale();
  const { question } = session;
  const blocked = computer ? answerBlockOf(computer, locale) : null;
  const pending = answer?.status === "pending";
  return (
    <div
      {...questionMark(session.id)}
      aria-busy={pending || undefined}
      className="flex min-w-0 flex-1 flex-col gap-2"
      data-testid="fleet-question-card"
    >
      {question ? (
        <p
          className="m-0 line-clamp-2 text-body font-medium wrap-anywhere text-fg"
          title={question}
        >
          {question}
        </p>
      ) : null}
      {answer?.status === "failed" && blocked === null ? (
        <p className="m-0 text-eyebrow text-pretty text-destructive" role="alert">
          {answer.message || m.fleet_answer_failed({}, { locale })}
        </p>
      ) : null}
      {blocked === null ? (
        <Controls
          choices={computer ? shortChoices(session.interaction) : []}
          onAnswer={onAnswer}
          onOpen={onOpen}
          pendingId={pending ? answer.choiceId : null}
        />
      ) : (
        <p
          className="m-0 mt-auto line-clamp-2 text-eyebrow leading-tight text-pretty text-fg-2"
          title={blocked}
        >
          {blocked}
        </p>
      )}
    </div>
  );
}

interface ControlsProps {
  choices: NonNullable<FleetInteraction["choices"]>;
  pendingId: string | null;
  onAnswer: (choiceId: string) => void;
  onOpen: () => void;
}

/** Three choices take two rows, so each one keeps readable words. */
function Controls({ choices, pendingId, onAnswer, onOpen }: ControlsProps) {
  const locale = useLocale();
  if (choices.length === 0) {
    return (
      <div className="mt-auto flex">
        <Button
          className="fv-attn-button hover:brightness-110"
          onClick={onOpen}
          size="xs"
          type="button"
        >
          {m.fleet_answer_open_session({}, { locale })}
        </Button>
      </div>
    );
  }
  const pending = pendingId !== null;
  const wraps = choices.length === MOST_CHOICES;
  return (
    <div className={cn("mt-auto gap-1.5", wraps ? "grid grid-cols-2" : "flex")}>
      {choices.map(({ id, label }, index) => (
        <Button
          // Not `disabled`: that would take the focus away from the keyboard.
          aria-disabled={pending || undefined}
          className={cn(
            "min-w-0",
            index === 0 && "fv-attn-button hover:brightness-110",
            index === 0 && wraps && "col-span-2",
            pending && id !== pendingId && "opacity-60"
          )}
          key={id}
          onClick={() => {
            if (!pending) onAnswer(id);
          }}
          size="xs"
          title={label}
          type="button"
          variant={index === 0 ? "default" : "secondary"}
        >
          {id === pendingId ? (
            <Spinner aria-label={m.fleet_answer_sending({}, { locale })} data-icon="inline-start" />
          ) : null}
          <span className="truncate">{label}</span>
        </Button>
      ))}
    </div>
  );
}
