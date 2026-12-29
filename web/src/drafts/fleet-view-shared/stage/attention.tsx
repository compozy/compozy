/** A session that waits for the owner: the mark over its head, and its question with two answers. */
import { Button } from "@compozy/ui";

import { answersOf } from "./answers";
import { CARD_WIDTH, type CardSpot } from "./card-plan";
import { figureRect, headPoint, type SceneSeat } from "./scene";

export function AttentionMark({ seat }: { seat: SceneSeat }) {
  const head = headPoint(seat);
  return (
    <button
      aria-hidden="true"
      className="fv-mark"
      data-root={seat.rootId}
      data-seat={seat.id}
      style={{ left: head.x, top: head.y }}
      tabIndex={-1}
      type="button"
    >
      <span className="fv-mark-dot">!</span>
    </button>
  );
}

export interface QuestionCardProps {
  seat: SceneSeat;
  spot: CardSpot;
  /** Opened by the pointer or the focus, so it lies over the map. */
  over?: boolean;
  onAnswer: (sessionId: string, first: boolean) => void;
}

export function QuestionCard({ seat, spot, over, onAnswer }: QuestionCardProps) {
  const body = figureRect(seat);
  const { id, question, title } = seat.session;
  const [first, second] = answersOf(seat.session);
  return (
    <div
      aria-label={`${title} asks`}
      className="fv-bubble"
      data-fv-chrome=""
      data-over={over || undefined}
      data-root={seat.rootId}
      data-seat={seat.id}
      data-side={spot.side}
      role="group"
      style={{
        left: body.x + body.width / 2,
        top: body.y,
        width: CARD_WIDTH,
        minHeight: spot.rect.height,
        ["--fv-dx" as string]: `${spot.dx}px`,
        ["--fv-dy" as string]: `${spot.dy}px`,
        ["--fv-stem" as string]: `${spot.rise}px`,
        ["--fv-tail" as string]: `${spot.tail * 100}%`,
      }}
    >
      <p className="m-0 line-clamp-2 text-body font-medium wrap-anywhere text-fg" title={question}>
        {question}
      </p>
      <div className="mt-auto flex gap-1.5">
        <Button
          className="min-w-0 fv-attn-button hover:brightness-110"
          onClick={() => onAnswer(id, true)}
          size="xs"
          type="button"
        >
          <span className="truncate">{first}</span>
        </Button>
        <Button
          className="min-w-0"
          onClick={() => onAnswer(id, false)}
          size="xs"
          type="button"
          variant="secondary"
        >
          <span className="truncate">{second}</span>
        </Button>
      </div>
    </div>
  );
}
