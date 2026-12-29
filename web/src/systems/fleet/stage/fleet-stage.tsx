/**
 * The map: one world layer that the camera moves, and everything on it in paint order. The place
 * style draws the backdrop, the ground and the seat art. The stage draws the rest.
 */
import * as m from "@compozy/i18n/messages/fleet_stage";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import type { FleetSession, FleetSnapshot } from "../contract";
import { AttentionLive } from "./attention-live";
import type { Camera, Rect } from "./camera";
import { EdgeMarkers } from "./edge-markers";
import { FamilyLines } from "./family-lines";
import { CALM_ZOOM } from "./labels";
import { LitRules } from "./lit-rules";
import { PlaceLinks } from "./place-links";
import { RestBadge } from "./rest-mark";
import type { Scene, SceneSeat } from "./scene";
import { Characters, Grounds, PlaceNames, Questions, SeatNames } from "./stage-layers";
import { stageOptions, type StagedPlaceStyle } from "./stage-options";
import type { Visit } from "./hooks/use-stage-focus";
import { useStageModel } from "./hooks/use-stage-model";
import { handleStageClick, handleStageKey } from "./stage-events";
import "./stage.css";
import "./lines.css";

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
  const {
    stageRef,
    layerRef,
    focus,
    awake,
    calm,
    detail,
    zoom,
    rest,
    labels,
    focused,
    over,
    hasOpenedCard,
    hoveredComputerId,
    selectedSeatId,
    shown,
    seats,
    artReady,
    still,
    tabStopId,
  } = useStageModel({
    scene,
    snapshot,
    camera,
    styleId: style.id,
    selectedId,
    visit,
    controls: children,
  });
  const options = stageOptions(style);
  const overId = over?.id ?? null;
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
          hasOpenedCard,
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
      <LitRules
        detail={detail}
        hoveredComputerId={hoveredComputerId}
        rootId={over?.rootId ?? litRootId}
        scene={scene}
      />
      <div className="absolute inset-0" data-slot="fleet-backdrop">
        <style.Backdrop />
      </div>
      {artReady ? null : <div className="fv-waiting">{waiting}</div>}
      <div className="fv-world" ref={layerRef}>
        <Grounds detail={detail} shown={shown} snapshot={snapshot} style={style} />
        {options.familyLines === "under" ? familyLines : null}
        <Characters
          detail={detail}
          focusId={focus.focusId}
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
          sparks={awake && !calm ? LIVE_LINKS : 0}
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
