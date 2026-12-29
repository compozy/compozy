/**
 * The map: one world layer that the camera moves, and everything on it in paint order. The place
 * style draws the backdrop, the ground and the seat art. The stage draws the rest.
 */
import * as m from "@compozy/i18n/messages/fleet_stage";
import { useLocale } from "@compozy/i18n/react";
import { Fragment, type ReactNode } from "react";

import { usePrefersReducedMotion } from "@/components/assistant-ui/hooks/use-prefers-reduced-motion";
import { useCurrentWindowVisible } from "@/systems/os";

import type { FleetSession, FleetSnapshot } from "../contract";
import { computerById, stateCounts } from "../lib/selectors";
import { AttentionMark, QuestionFrame } from "./attention";
import { AttentionLive } from "./attention-live";
import type { Camera, Rect } from "./camera";
import { shownPlaces, windowReach } from "./cull";
import { placeName } from "./describe";
import { EdgeMarkers } from "./edge-markers";
import { FamilyLines } from "./family-lines";
import { familyStops } from "./keyboard";
import { CALM_ZOOM, focusLabels } from "./labels";
import { NameTag } from "./name-tag";
import { PlaceLabel } from "./place-label";
import { PlaceLinks } from "./place-links";
import { isCurrent } from "./readout";
import { RestBadge } from "./rest-mark";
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
  /** The question of a session with its answers. The stage draws the frame and finds the place. */
  renderQuestion: (session: FleetSession) => ReactNode;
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
  renderQuestion,
  onOpenPlace,
  onComputerAction,
  onGoToSeat,
  visit = null,
  waiting = null,
  children,
}: FleetStageProps) {
  const locale = useLocale();
  const awake = useCurrentWindowVisible();
  const calm = usePrefersReducedMotion();
  const { stageRef, layerRef, readout, hovered, rest } = useStageView({
    camera,
    controls: children,
    reach: windowReach(scene),
    still: calm,
  });
  const { focusId, heldId, lastId, closedId, ...focus } = useStageFocus(stageRef, camera, visit);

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
  const over = hoveredSeat ?? focusSeat;
  const canOpen = hoveredSeat !== null || closedId === null || closedId !== focusId;
  const focused = focusLabels(labels, over, detail, canOpen);

  const kept = new Set([focusId, heldId].flatMap(id => id ?? []));
  const shown = shownPlaces(scene, window, kept);
  const places = shown.map(({ place }) => place);
  const seats = shown.flatMap(item => item.seats);
  const artReady = useArtReady(stageRef, style.id, rest !== null && isCurrent(readout, rest));
  const still = calm || seats.length > LIVE_CHARACTERS || detail === "far";
  // Tab comes back to the last character. When it is not drawn, Tab goes to the first family here.
  const drawn = new Set(seats.map(({ id }) => id));
  const tabStop =
    [focusId, heldId, lastId].find(id => id !== null && drawn.has(id)) ??
    familyStops(scene).find(([lead]) => lead && drawn.has(lead.id))?.[0]?.id ??
    seats[0]?.id;

  const lit = over?.rootId ?? litRootId;
  const litSeats = lit
    ? scene.places.flatMap(place => place.seats.filter(seat => seat.rootId === lit))
    : [];

  const familyLines = shown.map(({ place }) => (
    <FamilyLines detail={detail} key={place.plan.computerId} place={place} scene={scene} />
  ));

  return (
    <div
      aria-label={m.fleet_stage_map({}, { locale })}
      className="fv-stage"
      aria-busy={!artReady}
      data-fv-asleep={awake ? undefined : ""}
      data-fv-detail={detail}
      data-fv-still={calm ? "" : undefined}
      data-fv-waiting={artReady ? undefined : ""}
      onBlur={focus.onBlur}
      onClick={event =>
        handleStageClick(event, {
          scene,
          focusSeat: focus.focusSeat,
          onSelect,
          onToggleGroup,
          onOpenPlace,
        })
      }
      onFocus={focus.onFocus}
      onKeyDown={event =>
        handleStageKey(event, {
          scene,
          camera,
          hasOpenedCard: over === focusSeat && focused.card !== null,
          closeCard: focus.closeCard,
          focusOn: focus.focusOn,
          leave: focus.leave,
          onSelect,
        })
      }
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
              aria-label={placeName(
                computer?.name ?? place.plan.computerId,
                stateCounts(snapshot, place.plan.computerId).total,
                locale
              )}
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
                  hasArt={detail !== "far" || zoom >= CALM_ZOOM}
                  key={seat.id}
                  plan={place.plan}
                  seat={seat}
                  selected={seat.id === selectedSeat?.id}
                  snapshot={snapshot}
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
          sparks={awake && !calm ? LIVE_LINKS : 0}
          spots={labels.links}
          world={scene.world}
        />
        {detail === "far"
          ? places.map(place => <RestBadge key={place.plan.computerId} place={place} />)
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
                <QuestionFrame over={opened !== null} seat={seat} spot={card}>
                  {renderQuestion(seat.session)}
                </QuestionFrame>
              ) : null}
            </Fragment>
          );
        })}
      </div>
      <AttentionLive snapshot={snapshot} />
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
