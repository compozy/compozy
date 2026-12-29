/**
 * Everything on the world layer, in paint order. The place style draws the ground and the seat art.
 * The stage draws the rest.
 */
import type { FleetStageProps } from "./fleet-stage";
import { FamilyLines } from "./family-lines";
import type { useStageModel } from "./hooks/use-stage-model";
import { CALM_ZOOM } from "./labels";
import { PlaceLinks } from "./place-links";
import { RestBadge } from "./rest-mark";
import { Characters, Grounds, PlaceNames, Questions, SeatNames } from "./stage-layers";
import { stageOptions } from "./stage-options";

const LIVE_LINKS = 6;

type StageModel = ReturnType<typeof useStageModel>;

interface StageWorldProps
  extends
    Pick<
      StageModel,
      | "detail"
      | "focused"
      | "labels"
      | "seats"
      | "selectedSeatId"
      | "shown"
      | "still"
      | "tabStopId"
      | "zoom"
    >,
    Pick<
      FleetStageProps,
      "onComputerAction" | "onOpenPlace" | "renderQuestion" | "scene" | "snapshot" | "style"
    > {
  /** No spark moves on the lines. */
  calm: boolean;
  /** The character with the keyboard focus. */
  focusId: string | null;
  /** The character with the pointer, or with the focus. */
  overId: string | null;
}

export function StageWorld({
  calm,
  detail,
  focusId,
  focused,
  labels,
  onComputerAction,
  onOpenPlace,
  overId,
  renderQuestion,
  scene,
  seats,
  selectedSeatId,
  shown,
  snapshot,
  still,
  style,
  tabStopId,
  zoom,
}: StageWorldProps) {
  const options = stageOptions(style);
  const familyLines = shown.map(({ place }) => (
    <FamilyLines detail={detail} key={place.plan.computerId} place={place} scene={scene} />
  ));
  return (
    <>
      <Grounds detail={detail} shown={shown} snapshot={snapshot} style={style} />
      {options.familyLines === "under" ? familyLines : null}
      <Characters
        detail={detail}
        focusId={focusId}
        hasArt={detail !== "far" || zoom >= CALM_ZOOM}
        selectedSeatId={selectedSeatId}
        shown={shown}
        snapshot={snapshot}
        still={still}
        style={style}
        tabStopId={tabStopId}
      />
      {options.familyLines === "over" ? familyLines : null}
      <PlaceLinks
        detail={detail}
        links={scene.links}
        rootOfSeat={id => scene.byId.get(id)?.rootId ?? id}
        sparks={calm ? 0 : LIVE_LINKS}
        spots={labels.links}
        world={scene.world}
      />
      {detail === "far"
        ? shown.map(({ place }) => <RestBadge key={place.plan.computerId} place={place} />)
        : null}
      <SeatNames
        detail={detail}
        focused={focused}
        labels={labels}
        overId={overId}
        seats={seats}
        selectedSeatId={selectedSeatId}
      />
      <PlaceNames
        detail={detail}
        labels={labels}
        onComputerAction={onComputerAction}
        onOpenPlace={onOpenPlace}
        shown={shown}
        snapshot={snapshot}
      />
      <Questions
        focused={focused}
        labels={labels}
        overId={overId}
        renderQuestion={renderQuestion}
        seats={seats}
      />
    </>
  );
}
