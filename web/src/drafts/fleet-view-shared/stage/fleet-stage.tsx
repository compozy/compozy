/**
 * The map: one world layer that the camera moves, and everything on it in paint order. The place
 * style draws the backdrop, the ground and the seat art. The stage draws the rest.
 */
import { Fragment, type ReactNode } from "react";

import { computerById, stateCounts } from "../data/selectors";
import type { FleetSnapshot } from "../contract";
import { AttentionMark, QuestionCard } from "./attention";
import type { Camera, Rect } from "./camera";
import { seatLabel } from "./describe";
import { EdgeMarkers } from "./edge-markers";
import { FamilyLines } from "./family-lines";
import { familyStops } from "./keyboard";
import { overlaps } from "./geometry";
import { focusLabels } from "./labels";
import { NameTag } from "./name-tag";
import { PlaceLabel } from "./place-label";
import { PlaceLinks } from "./place-links";
import { isCurrent } from "./readout";
import { RestMarkButton } from "./rest-mark";
import type { Scene, SceneSeat } from "./scene";
import { SeatView } from "./seat-view";
import { stageOptions, type StagedPlaceStyle } from "./stage-options";
import { useArtReady } from "./hooks/use-art-ready";
import { useLabelPlan } from "./hooks/use-label-plan";
import { useStageFocus, type Visit } from "./hooks/use-stage-focus";
import { useStageView } from "./hooks/use-stage-view";
import { handleStageClick, handleStageKey } from "./stage-events";
import "./stage.css";
import "./lines.css";

/** With more characters than this on the screen, only the ones that need the owner move. */
const LIVE_CHARACTERS = 70;
const LIVE_LINKS = 6;
/** World pixels around a place that its seats can use outside the bounds. */
const SEAT_REACH = 120;
const NO_CONTROLS: readonly Rect[] = [];

export interface FleetStageProps {
  snapshot: FleetSnapshot;
  scene: Scene;
  style: StagedPlaceStyle;
  camera: Camera;
  selectedId: string | null;
  /** The family that stays lit without a pointer. */
  litRootId?: string | null;
  onSelect: (sessionId: string | null) => void;
  onToggleGroup: (groupId: string) => void;
  onAnswer: (sessionId: string, allowed: boolean) => void;
  onOpenPlace: (computerId: string) => void;
  onComputerAction: (computerId: string) => void;
  onGoToSeat: (seat: SceneSeat) => void;
  /** The session that the owner goes to. It takes the keyboard focus. */
  visit?: Visit | null;
  /** Shows instead of the map until its art is ready. */
  waiting?: ReactNode;
  /** Controls that sit over the map. */
  children?: ReactNode;
}

function near(place: Rect, window: Rect): boolean {
  return overlaps(
    {
      x: place.x - SEAT_REACH,
      y: place.y - SEAT_REACH,
      width: place.width + SEAT_REACH * 2,
      height: place.height + SEAT_REACH * 2,
    },
    window
  );
}

function inWindow(seat: SceneSeat, window: Rect): boolean {
  return near({ x: seat.ground.x, y: seat.ground.y, width: 0, height: 0 }, window);
}

const OWN_LINES = [".fv-link", ".fv-link-label"];

/** Far away a place under the pointer shows its own lines and no other line. */
function OwnLinesRule({ computerId }: { computerId: string }) {
  const id = JSON.stringify(computerId);
  const all = ".fv-stage[data-fv-detail=far] ";
  const strange = OWN_LINES.map(
    name => `${all}${name}:not([data-from=${id}]):not([data-to=${id}])`
  );
  const lit = OWN_LINES.flatMap(name => [
    `${all}${name}[data-from=${id}]`,
    `${all}${name}[data-to=${id}]`,
  ]);
  return <style>{`${strange.join(",")}{opacity:0}${lit.join(",")}{opacity:.95}`}</style>;
}

/** One rule dims every other family. No character renders again for a hover. */
interface LitRuleProps {
  rootId: string;
  places: readonly string[];
  /** Another rule already decides which lines between places show. */
  keepLinks: boolean;
}

function LitRule({ rootId, places, keepLinks }: LitRuleProps) {
  const links = keepLinks ? ":not(.fv-link):not(.fv-link-label)" : "";
  const own = `[data-root=${JSON.stringify(rootId)}]`;
  const to = `[data-root-to=${JSON.stringify(rootId)}]`;
  return (
    <style>
      {`.fv-stage [data-root]:not(${own}):not(${to}):not(.fv-mark):not(.fv-bubble):not(.fv-seat)${links}{opacity:var(--fv-dim)}` +
        `.fv-stage .fv-seat:not(${own}){opacity:var(--fv-seat-dim)}` +
        `.fv-stage .fv-ground${places.map(id => `:not([data-computer=${JSON.stringify(id)}])`).join("")}{filter:var(--fv-ground-shade)}` +
        `.fv-stage .fv-family${own}{--fv-line-width:3.4px;--fv-line-ink:1}`}
    </style>
  );
}

export function FleetStage({
  snapshot,
  scene,
  style,
  camera,
  selectedId,
  litRootId = null,
  onSelect,
  onToggleGroup,
  onAnswer,
  onOpenPlace,
  onComputerAction,
  onGoToSeat,
  visit = null,
  waiting = null,
  children,
}: FleetStageProps) {
  const { stageRef, layerRef, readout, hovered, rest } = useStageView(camera, children);
  const { focusId, focusOn, onFocus, onBlur } = useStageFocus(stageRef, camera, visit);

  const { detail, zoom, window } = readout;
  const options = stageOptions(style);
  const selectedSeat = selectedId ? (scene.seatOf.get(selectedId) ?? null) : null;
  const focusSeat = focusId ? (scene.byId.get(focusId) ?? null) : null;
  const hoveredSeat = hovered.seatId ? (scene.byId.get(hovered.seatId) ?? null) : null;
  const labels = useLabelPlan({
    scene,
    snapshot,
    camera,
    zoom,
    detail,
    rest,
    // The plan of a view at rest stays while the owner drags the map.
    window: rest ? null : window,
    selectedId: selectedSeat?.id ?? null,
  });
  const focused = focusLabels(labels, hoveredSeat ?? focusSeat, detail);
  const over = hoveredSeat ?? focusSeat;

  // The place of the focused session stays drawn, so the focus has a target during a flight.
  const places = scene.places.filter(
    ({ bounds, plan }) => near(bounds, window) || plan.computerId === focusSeat?.computerId
  );
  const shown = places.map(place => ({
    place,
    seats: place.seats.filter(seat => inWindow(seat, window) || seat.id === focusId),
  }));
  const seats = shown.flatMap(item => item.seats);
  const artReady = useArtReady(stageRef, style.id, rest !== null && isCurrent(readout, rest));
  const still = seats.length > LIVE_CHARACTERS || detail === "far";
  const firstStop = familyStops(scene)[0]?.[0]?.id ?? null;
  const tabStop = focusSeat?.id ?? firstStop;

  const litSeat = hoveredSeat ?? focusSeat;
  const lit = litSeat?.rootId ?? litRootId;
  const litSeats = lit
    ? scene.places.flatMap(place => place.seats.filter(seat => seat.rootId === lit))
    : [];

  const familyLines = shown.map(({ place }) => (
    <FamilyLines detail={detail} key={place.plan.computerId} place={place} scene={scene} />
  ));

  return (
    <div
      aria-label="Map of your computers"
      className="fv-stage"
      aria-busy={!artReady}
      data-fv-detail={detail}
      data-fv-waiting={artReady ? undefined : ""}
      onBlur={onBlur}
      onClick={event => handleStageClick(event, { scene, onSelect, onToggleGroup, onOpenPlace })}
      onFocus={onFocus}
      onKeyDown={event => handleStageKey(event, { scene, camera, focusOn, onSelect })}
      ref={stageRef}
      role="region"
      // The map itself takes the arrow keys that move the camera.
      // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex
      tabIndex={0}
    >
      {lit && litSeats.length > 1 ? (
        <LitRule
          keepLinks={detail === "far" && hovered.computerId !== null}
          places={[...new Set(litSeats.map(seat => seat.computerId))]}
          rootId={lit}
        />
      ) : null}
      {detail === "far" && hovered.computerId ? (
        <OwnLinesRule computerId={hovered.computerId} />
      ) : null}
      <div className="absolute inset-0" data-slot="fleet-backdrop">
        <style.Backdrop />
      </div>
      {artReady ? null : <div className="fv-waiting">{waiting}</div>}
      <div className="fv-world" ref={layerRef}>
        {places.map(({ plan }) => {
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
        {options.familyLines === "under" ? familyLines : null}
        {shown.map(({ place, seats: visible }) => {
          const computer = computerById(snapshot, place.plan.computerId);
          return (
            <div
              aria-label={computer?.name}
              className="fv-place"
              data-computer={place.plan.computerId}
              data-link={computer?.link}
              key={place.plan.computerId}
              role="group"
            >
              {visible.map(seat => (
                <SeatView
                  detail={detail}
                  focused={seat.id === focusId}
                  key={seat.id}
                  label={seatLabel(snapshot, seat)}
                  plan={place.plan}
                  seat={seat}
                  selected={seat.id === selectedSeat?.id}
                  still={still}
                  style={style}
                  tabStop={seat.id === tabStop}
                />
              ))}
            </div>
          );
        })}
        {options.familyLines === "over" ? familyLines : null}
        <PlaceLinks
          detail={detail}
          links={scene.links}
          rootOfSeat={id => scene.byId.get(id)?.rootId ?? id}
          sparks={LIVE_LINKS}
          spots={labels.links}
          world={scene.world}
        />
        {detail === "far"
          ? places.map(place => <RestMarkButton key={place.plan.computerId} place={place} />)
          : null}
        {seats.map(seat => {
          const own = seat.id === over?.id ? focused.name : null;
          const spot = own ?? labels.names.get(seat.id);
          return spot && !focused.hidden.has(seat.id) ? (
            <NameTag
              detail={detail}
              key={seat.id}
              over={own !== null}
              seat={seat}
              selected={seat.id === selectedSeat?.id}
              spot={spot}
            />
          ) : null;
        })}
        {places.map(({ plan, floor }) => {
          const computer = computerById(snapshot, plan.computerId);
          const spot = labels.places.get(plan.computerId);
          return computer && spot ? (
            <PlaceLabel
              computer={computer}
              counts={stateCounts(snapshot, computer.id)}
              detail={detail}
              key={computer.id}
              onAction={() => onComputerAction(computer.id)}
              floor={floor}
              onOpen={() => onOpenPlace(computer.id)}
              spot={spot}
            />
          ) : null;
        })}
        {seats.map(seat => {
          if (seat.session.state !== "needs_you") return null;
          const opened = seat.id === over?.id ? focused.card : null;
          const card = opened ?? labels.cards.get(seat.id);
          // The mark stays under an opened card. Without it the pointer would lose the session.
          return (
            <Fragment key={seat.id}>
              {card && !opened ? null : <AttentionMark seat={seat} />}
              {card ? (
                <QuestionCard onAnswer={onAnswer} over={opened !== null} seat={seat} spot={card} />
              ) : null}
            </Fragment>
          );
        })}
      </div>
      {artReady ? (
        <EdgeMarkers
          asking={scene.asking}
          blocked={rest?.controls ?? NO_CONTROLS}
          camera={camera}
          onGo={onGoToSeat}
        />
      ) : null}
      {children}
    </div>
  );
}
