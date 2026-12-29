/** The layers of the world that hold one thing for each place or seat, from the back to the front. */
import { useLocale } from "@compozy/i18n/react";
import { Fragment, memo, type ReactNode } from "react";

import type { Detail, FleetSession, FleetSnapshot } from "../contract";
import { computerById, stateCounts } from "../lib/selectors";
import { AttentionMark, QuestionFrame } from "./attention";
import type { ShownPlace } from "./cull";
import { placeName } from "./describe";
import type { Focused, LabelPlan } from "./labels";
import { NameTag } from "./name-tag";
import { PlaceLabel } from "./place-label";
import type { SceneSeat } from "./scene";
import { SeatView, type SeatViewProps } from "./seat-view";
import type { StagedPlaceStyle } from "./stage-options";

interface PlacesProps {
  snapshot: FleetSnapshot;
  shown: readonly ShownPlace[];
  detail: Detail;
}

export function Grounds({
  snapshot,
  shown,
  detail,
  style,
}: PlacesProps & { style: StagedPlaceStyle }) {
  return (
    <>
      {shown.map(({ place: { plan } }) => {
        const computer = computerById(snapshot, plan.computerId);
        return computer ? (
          <div
            className="fv-ground"
            data-computer={computer.id}
            data-link={computer.link}
            key={plan.computerId}
            style={{ left: plan.origin.x, top: plan.origin.y }}
          >
            <style.Ground computer={computer} detail={detail} plan={plan} />
          </div>
        ) : null;
      })}
    </>
  );
}

interface CharactersProps extends PlacesProps, Pick<SeatViewProps, "style" | "still" | "hasArt"> {
  focusId: string | null;
  selectedSeatId: string | null;
  tabStopId: string | null;
}

interface PlaceCharactersProps extends Omit<CharactersProps, "shown"> {
  item: ShownPlace;
}

/** The characters of one computer. A drag that changes another computer does not render it. */
const PlaceCharacters = memo(function PlaceCharacters({
  snapshot,
  item,
  detail,
  style,
  still,
  hasArt,
  focusId,
  selectedSeatId,
  tabStopId,
}: PlaceCharactersProps) {
  const locale = useLocale();
  const { plan } = item.place;
  const { computerId } = plan;
  const computer = computerById(snapshot, computerId);
  const count = stateCounts(snapshot, computerId).total + (computer?.moreFinished ?? 0);
  return (
    <div
      aria-label={placeName(computer?.name ?? computerId, count, locale)}
      className="fv-place"
      data-computer={computerId}
      data-link={computer?.link}
      role="group"
    >
      {item.seats.map(seat => (
        <SeatView
          detail={detail}
          focused={seat.id === focusId}
          hasArt={hasArt}
          key={seat.id}
          plan={plan}
          seat={seat}
          selected={seat.id === selectedSeatId}
          snapshot={snapshot}
          still={still}
          style={style}
          tabStop={seat.id === tabStopId}
        />
      ))}
    </div>
  );
});

/** The characters, one group for each computer. */
export function Characters({ shown, ...rest }: CharactersProps) {
  return (
    <>
      {shown.map(item => (
        <PlaceCharacters {...rest} item={item} key={item.place.plan.computerId} />
      ))}
    </>
  );
}

interface WordsProps {
  labels: LabelPlan;
  /** What the seat under the pointer or the focus adds. */
  focused: Focused;
  overId: string | null;
}

interface SeatNamesProps extends WordsProps {
  seats: readonly SceneSeat[];
  detail: Detail;
  selectedSeatId: string | null;
}

export function SeatNames({
  seats,
  detail,
  labels,
  focused,
  overId,
  selectedSeatId,
}: SeatNamesProps) {
  return (
    <>
      {seats.map(seat => {
        const own = seat.id === overId ? focused.name : null;
        const spot = own ?? labels.names.get(seat.id);
        return spot && !focused.hidden.has(seat.id) ? (
          <NameTag
            detail={detail}
            key={seat.id}
            over={own !== null}
            seat={seat}
            selected={seat.id === selectedSeatId}
            spot={spot}
          />
        ) : null;
      })}
    </>
  );
}

interface PlaceNamesProps extends PlacesProps {
  labels: LabelPlan;
  onOpenPlace: (computerId: string) => void;
  onComputerAction: (computerId: string) => void;
}

export function PlaceNames({
  snapshot,
  shown,
  detail,
  labels,
  onOpenPlace,
  onComputerAction,
}: PlaceNamesProps) {
  return (
    <>
      {shown.map(({ place: { plan, floor } }) => {
        const computer = computerById(snapshot, plan.computerId);
        const spot = labels.places.get(plan.computerId);
        return computer && spot ? (
          <PlaceLabel
            computer={computer}
            counts={stateCounts(snapshot, computer.id)}
            detail={detail}
            floor={floor}
            key={computer.id}
            onAction={() => onComputerAction(computer.id)}
            onOpen={() => onOpenPlace(computer.id)}
            spot={spot}
          />
        ) : null;
      })}
    </>
  );
}

interface QuestionsProps extends WordsProps {
  seats: readonly SceneSeat[];
  renderQuestion: (session: FleetSession) => ReactNode;
}

export function Questions({ seats, labels, focused, overId, renderQuestion }: QuestionsProps) {
  return (
    <>
      {seats.map(seat => {
        if (seat.session.state !== "needs_you") return null;
        const opened = seat.id === overId ? focused.card : null;
        const card = opened ?? labels.cards.get(seat.id);
        // The mark stays under an opened card. Without it the pointer would lose the session.
        return (
          <Fragment key={seat.id}>
            {card && !opened ? null : <AttentionMark seat={seat} />}
            {card ? (
              <QuestionFrame over={opened !== null} seat={seat} spot={card}>
                {renderQuestion(seat.session)}
              </QuestionFrame>
            ) : null}
          </Fragment>
        );
      })}
    </>
  );
}
