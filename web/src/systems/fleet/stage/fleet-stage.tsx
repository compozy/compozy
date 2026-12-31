/** The map: the backdrop, the world layer that the camera moves, and what stays over the world. */
import * as m from "@compozy/i18n/messages/fleet_stage";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import type { FleetSession, FleetSnapshot } from "../contract";
import { AttentionLive } from "./attention-live";
import type { Camera, Rect } from "./camera";
import { EdgeMarkers } from "./edge-markers";
import { LitRules } from "./lit-rules";
import type { Scene, SceneSeat } from "./scene";
import type { StagedPlaceStyle } from "./stage-options";
import type { Visit } from "./hooks/use-stage-focus";
import { useStageModel } from "./hooks/use-stage-model";
import { handleStageClick, handleStageKey } from "./stage-events";
import { StageWorld } from "./stage-world";
import "./stage.css";
import "./lines.css";

const NO_CONTROLS: readonly Rect[] = [];

export interface FleetStageProps {
  /** The owner can see the window of the map. Characters rest in a window that nobody sees. */
  visible: boolean;
  snapshot: FleetSnapshot;
  scene: Scene;
  style: StagedPlaceStyle;
  camera: Camera;
  selectedId: string | null;
  /** The family that stays lit without a pointer. */
  litRootId?: string | null;
  onSelect: (sessionId: string | null) => void;
  onToggleGroup: (groupId: string) => void;
  /** What Escape does when nothing is open. */
  onLeave: () => void;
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
  visible,
  snapshot,
  scene,
  style,
  camera,
  selectedId,
  litRootId = null,
  onSelect,
  onToggleGroup,
  onLeave,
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
    visible,
  });
  return (
    <div
      aria-label={m.fleet_stage_map({}, { locale })}
      className="fv-stage"
      aria-busy={!artReady}
      data-fv-asleep={awake ? undefined : ""}
      data-fv-detail={detail}
      data-fv-still={calm ? "" : undefined}
      data-fv-style={style.id}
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
          onLeave,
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
        <StageWorld
          calm={!awake || calm}
          detail={detail}
          focusId={focus.focusId}
          focused={focused}
          labels={labels}
          onComputerAction={onComputerAction}
          onOpenPlace={onOpenPlace}
          overId={over?.id ?? null}
          renderQuestion={renderQuestion}
          scene={scene}
          seats={seats}
          selectedSeatId={selectedSeatId}
          shown={shown}
          snapshot={snapshot}
          still={still}
          style={style}
          tabStopId={tabStopId}
          zoom={zoom}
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
