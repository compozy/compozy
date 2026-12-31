/** The map at a known size: the scene, the camera and the controls over it. */
import * as m from "@compozy/i18n/messages/fleet";
import { useLocale } from "@compozy/i18n/react";
import { X } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button } from "@compozy/ui";

import { AttentionPill } from "./chrome/attention-pill";
import { ComputerPager } from "./chrome/computer-pager";
import { FleetEmpty, FleetLoading } from "./chrome/fleet-notice";
import type { Answers } from "./chrome/hooks/use-answers";
import { MiniMap } from "./chrome/mini-map";
import { QuestionCard } from "./chrome/question-card";
import { ZoomControls } from "./chrome/zoom-controls";
import type { FleetSnapshot } from "./contract";
import type { FleetMapProps } from "./fleet-map";
import { useMapControl } from "./hooks/use-map-control";
import type { Size } from "./hooks/use-size";
import { computerById } from "./lib/selectors";
import type { Camera } from "./stage/camera";
import { FleetStage } from "./stage/fleet-stage";
import type { SceneSeat } from "./stage/scene";

export interface SizedMapProps extends Omit<
  FleetMapProps,
  "snapshot" | "camera" | "wholeWidth" | "onAnswer" | "onRetry" | "room" | "onOpenRoom"
> {
  answers: Answers;
  /** What the map draws. */
  snapshot: FleetSnapshot;
  camera: Camera;
  size: Size;
  /** A press on a character. Null: a press on free ground. */
  onPick: (sessionId: string | null) => void;
  /** A press on a group. True when it is done. Otherwise the group opens in its place. */
  onPickGroup: (group: SceneSeat, leader: SceneSeat | null) => boolean;
  /** What Escape does when nothing is open. */
  onLeave: () => void;
  /** The way back from a room. */
  trail: ReactNode;
}

export function SizedMap({
  answers,
  snapshot,
  visible,
  camera,
  style,
  focusedComputerId = null,
  onFocusComputer,
  selectedSessionId,
  onOpenSession,
  onRetryComputer,
  onNewSession,
  size,
  onPick,
  onPickGroup,
  onLeave,
  trail,
}: SizedMapProps) {
  const locale = useLocale();
  const map = useMapControl({
    snapshot,
    style,
    size,
    camera,
    focusedComputerId,
    onFocusComputer,
    selectedSessionId,
    onOpenSession,
  });
  const { scene, phone, visits } = map;

  // A computer whose sessions did not load can have some, so the map does not say that none run.
  const empty =
    snapshot.sessions.length === 0 && !snapshot.computers.some(item => item.catalogFailed);

  const openGroup = (groupId: string) => {
    const group = scene.byId.get(groupId);
    const leader = scene.byId.get(group?.seat.parentSeatId ?? "") ?? null;
    if (group && onPickGroup(group, leader)) return;
    map.openGroup(groupId);
  };

  return (
    <FleetStage
      camera={camera}
      onComputerAction={onRetryComputer}
      onGoToSeat={map.goToSeat}
      onOpenPlace={map.goToComputer}
      onLeave={onLeave}
      onSelect={onPick}
      onToggleGroup={openGroup}
      renderQuestion={session => (
        <QuestionCard
          answer={answers.stateOf(session)}
          computer={computerById(snapshot, session.computerId)}
          onAnswer={choiceId => void answers.answer(session, choiceId)}
          onOpen={() => onOpenSession(session.id)}
          session={session}
        />
      )}
      scene={scene}
      selectedId={selectedSessionId}
      snapshot={snapshot}
      style={style}
      visible={visible}
      visit={visits.visited}
      waiting={<FleetLoading />}
    >
      <div className="pointer-events-none absolute inset-x-3 top-3 flex flex-wrap items-center gap-2 *:pointer-events-auto">
        {trail}
        <AttentionPill count={visits.asks} onNext={map.goToNextAsk} position={visits.position} />
        {map.hasOpenGroups ? (
          <Button
            className="shadow-overlay"
            data-fv-chrome=""
            onClick={map.closeGroups}
            size="sm"
            type="button"
            variant="secondary"
          >
            <X aria-hidden="true" data-icon="inline-start" />
            {m.fleet_close_groups({}, { locale })}
          </Button>
        ) : null}
      </div>
      {empty ? <FleetEmpty onNew={onNewSession} /> : null}
      <div className="absolute right-3 bottom-3 flex flex-col items-end gap-2">
        {phone ? null : <MiniMap camera={camera} scene={scene} snapshot={snapshot} />}
        <ZoomControls camera={camera} fitOnly={phone} onFitAll={map.goToAll} />
      </div>
      {phone ? (
        <div className="absolute bottom-3 left-3">
          <ComputerPager index={visits.page} onChange={map.goToPlace} snapshot={snapshot} />
        </div>
      ) : null}
    </FleetStage>
  );
}
