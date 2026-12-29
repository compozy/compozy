/** A session that waits for the owner: the mark over its head, and the frame of its question. */
import * as m from "@compozy/i18n/messages/fleet_stage";
import { useLocale } from "@compozy/i18n/react";
import { useLayoutEffect, useRef, type ReactNode } from "react";

import { CARD_WIDTH, type CardSpot } from "./card-plan";
import { hitSelector } from "./focus-target";
import { figureRect, headPoint, type SceneSeat } from "./scene";

/** The pointer can press it. The button of the character does the same for the keyboard. */
export function AttentionMark({ seat }: { seat: SceneSeat }) {
  const head = headPoint(seat);
  return (
    <div
      aria-hidden="true"
      className="fv-mark"
      data-root={seat.rootId}
      data-seat={seat.id}
      style={{ left: head.x, top: head.y }}
    >
      <span className="fv-mark-dot">!</span>
    </div>
  );
}

export interface QuestionFrameProps {
  seat: SceneSeat;
  spot: CardSpot;
  /** Opened by the pointer or the focus, so it lies over the map. */
  over?: boolean;
  /** The question and its answers. */
  children: ReactNode;
}

export function QuestionFrame({ seat, spot, over, children }: QuestionFrameProps) {
  const locale = useLocale();
  const ref = useRef<HTMLDivElement>(null);
  const body = figureRect(seat);
  // A card that goes away gives the focus to its character, not to the top of the page.
  useLayoutEffect(() => {
    const card = ref.current;
    return () => {
      if (!card?.contains(document.activeElement)) return;
      card
        .closest(".fv-stage")
        ?.querySelector<HTMLElement>(hitSelector(card.dataset.seat ?? ""))
        ?.focus({ preventScroll: true });
    };
  }, []);
  return (
    <div
      aria-label={m.fleet_stage_question_of({ title: seat.session.title }, { locale })}
      className="fv-bubble"
      data-fv-chrome=""
      data-over={over || undefined}
      data-root={seat.rootId}
      data-seat={seat.id}
      data-side={spot.side}
      ref={ref}
      role="group"
      style={{
        left: body.x + body.width / 2,
        top: body.y,
        width: CARD_WIDTH,
        minHeight: spot.rect.height,
        ["--fv-dx" as string]: `${spot.dx}px`,
        ["--fv-dy" as string]: `${spot.dy}px`,
        ["--fv-height" as string]: `${spot.rect.height}px`,
        ["--fv-stem" as string]: `${spot.rise}px`,
        ["--fv-tail" as string]: `${spot.tail * 100}%`,
      }}
    >
      {children}
    </div>
  );
}
