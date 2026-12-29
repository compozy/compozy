/**
 * What a question card says: the question, its short answers and what became of the answer. The
 * stage owns the frame around it and its place on the map.
 */
import * as m from "@compozy/i18n/messages/fleet";
import { useLocale } from "@compozy/i18n/react";

import { Button, cn, Spinner } from "@compozy/ui";

import type { FleetComputer, FleetInteraction, FleetSession } from "../contract";
import { showsFullQuestion } from "../lib/card-interaction";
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
          className={cn(
            "m-0 text-body font-medium wrap-anywhere text-fg",
            // An approval covers the place that its question names, so nothing cuts that name.
            !showsFullQuestion(session.interaction) && "line-clamp-2"
          )}
          title={question}
        >
          {question}
        </p>
      ) : null}
      {blocked === null ? <Action interaction={session.interaction} /> : null}
      {answer?.status === "failed" && blocked === null ? (
        <p className="m-0 text-eyebrow text-pretty text-destructive" role="alert">
          {answer.message || m.fleet_answer_failed({}, { locale })}
        </p>
      ) : null}
      {blocked === null ? (
        <Controls
          choices={computer ? shortChoices(session.interaction) : []}
          incomplete={session.interaction?.incomplete !== undefined}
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

/** What an approval runs, never cut. An action that the card cannot show says so instead. */
function Action({ interaction }: { interaction?: FleetInteraction }) {
  const locale = useLocale();
  if (interaction?.incomplete) {
    const fields = interaction.incomplete.hiddenFields.join(", ");
    const note = fields
      ? m.fleet_answer_hidden_fields({ fields }, { locale })
      : m.fleet_answer_incomplete({}, { locale });
    return (
      <p className="m-0 text-eyebrow wrap-anywhere text-fg-2" data-testid="fleet-answer-incomplete">
        {note}
      </p>
    );
  }
  if (!interaction?.action) return null;
  return (
    <code
      className="font-mono text-badge leading-4 break-all whitespace-pre-wrap text-fg-2"
      data-testid="fleet-answer-action"
    >
      {interaction.action}
    </code>
  );
}

interface ControlsProps {
  choices: NonNullable<FleetInteraction["choices"]>;
  /** The session has the full action, so the card opens it first and allows nothing. */
  incomplete: boolean;
  pendingId: string | null;
  onAnswer: (choiceId: string) => void;
  onOpen: () => void;
}

/** Three choices take two rows, so each one keeps readable words. */
function Controls({ choices, incomplete, pendingId, onAnswer, onOpen }: ControlsProps) {
  const locale = useLocale();
  const opens = incomplete || choices.length === 0;
  const pending = pendingId !== null;
  const wraps = choices.length === MOST_CHOICES;
  return (
    <div className={cn("mt-auto gap-1.5", wraps ? "grid grid-cols-2" : "flex")}>
      {opens ? (
        <Button
          className="fv-attn-button hover:brightness-110"
          onClick={onOpen}
          size="xs"
          type="button"
        >
          {m.fleet_answer_open_session({}, { locale })}
        </Button>
      ) : null}
      {choices.map(({ id, label }, index) => (
        <Button
          // Not `disabled`: that would take the focus away from the keyboard.
          aria-disabled={pending || undefined}
          className={cn(
            "min-w-0",
            index === 0 && !opens && "fv-attn-button hover:brightness-110",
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
          variant={index === 0 && !opens ? "default" : "secondary"}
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
