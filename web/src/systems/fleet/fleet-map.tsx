/** The map with its camera, its layout, the controls over it and the answers of the owner. */
import * as m from "@compozy/i18n/messages/fleet";
import { useLocale } from "@compozy/i18n/react";
import { X } from "@compozy/ui/icons";
import { useEffect, useEffectEvent, useRef, useState } from "react";

import { Button } from "@compozy/ui";

import { AnswerNotice } from "./chrome/answer-notice";
import { AttentionPill } from "./chrome/attention-pill";
import { returnCardFocus } from "./chrome/card-focus";
import { ComputerPager } from "./chrome/computer-pager";
import { FleetEmpty, FleetFailed, FleetLoading } from "./chrome/fleet-notice";
import { useAnswers, type Answers } from "./chrome/hooks/use-answers";
import { usePhone } from "./chrome/hooks/use-phone";
import { MiniMap } from "./chrome/mini-map";
import { QuestionCard } from "./chrome/question-card";
import { ZoomControls } from "./chrome/zoom-controls";
import type { FleetSnapshot, OnAnswer, OnRetryComputer } from "./contract";
import { useFleetScene } from "./hooks/use-fleet-scene";
import { useMapCamera } from "./hooks/use-map-camera";
import { useMapVisits } from "./hooks/use-map-visits";
import { useSize, type Size } from "./hooks/use-size";
import { computerById } from "./lib/selectors";
import { Camera } from "./stage/camera";
import { FleetStage } from "./stage/fleet-stage";
import type { StagedPlaceStyle } from "./stage/stage-options";

export interface FleetMapProps {
  snapshot: FleetSnapshot;
  style: StagedPlaceStyle;
  /** The computer that fills the map. It stays through a change of style. */
  focusedComputerId?: string | null;
  /** Tells which computer fills the map. Null: the owner looks at all of them. */
  onFocusComputer?: (computerId: string | null) => void;
  selectedSessionId: string | null;
  /** Null when the owner leaves the session, with Escape or a press on free ground. */
  onOpenSession: (sessionId: string | null) => void;
  onAnswer: OnAnswer;
  /** The button on the label of one computer. What it does depends on the state of the link. */
  onRetryComputer: OnRetryComputer;
  onNewSession: () => void;
  /** Loads the whole map again, for a snapshot that failed. */
  onRetry: () => void;
}

export function FleetMap(props: FleetMapProps) {
  const { style, onRetry } = props;
  const ref = useRef<HTMLDivElement>(null);
  const size = useSize(ref);
  // The answers live above the sized map: its scene then sees one snapshot object for each change.
  const answers = useAnswers(props.snapshot, props.onAnswer, session =>
    returnCardFocus(ref.current, session.id)
  );
  const { status } = props.snapshot;
  return (
    <div className="relative min-h-0 min-w-0 flex-1 overflow-hidden" ref={ref}>
      {status === "ready" ? null : (
        <div className="absolute inset-0" data-slot="fleet-backdrop">
          <style.Backdrop />
        </div>
      )}
      {status === "loading" ? <FleetLoading /> : null}
      {status === "failed" ? <FleetFailed onRetry={onRetry} /> : null}
      {status === "ready" && size ? <SizedMap {...props} answers={answers} size={size} /> : null}
      <AnswerNotice news={answers.news} />
    </div>
  );
}

interface SizedMapProps extends Omit<FleetMapProps, "snapshot" | "onAnswer" | "onRetry"> {
  answers: Answers;
  size: Size;
}

function SizedMap({
  answers,
  style,
  focusedComputerId = null,
  onFocusComputer,
  selectedSessionId,
  onOpenSession,
  onRetryComputer,
  onNewSession,
  size,
}: SizedMapProps) {
  const locale = useLocale();
  const phone = usePhone();
  const { snapshot } = answers;
  const [camera] = useState(() => new Camera());
  const { scene, worldKey, hasOpenGroups, openGroup, closeGroups } = useFleetScene(
    snapshot,
    style,
    size
  );
  const visits = useMapVisits({
    camera,
    scene,
    snapshot,
    phone,
    selectedId: selectedSessionId,
    onSelect: onOpenSession,
  });
  useMapCamera({
    camera,
    scene,
    worldKey,
    snapshot,
    size,
    phone,
    page: visits.page,
    selectedId: selectedSessionId,
  });

  const goToPlace = (index: number) => {
    visits.goToPlace(index);
    onFocusComputer?.(scene.places[index]?.plan.computerId ?? null);
  };
  /** A session is a closer look than a computer, so no computer fills the map after it. */
  const leavePlace = () => onFocusComputer?.(null);
  // Another style is another world. The camera shows the same computer in it.
  const showFocused = useEffectEvent(() => {
    const index = scene.places.findIndex(({ plan }) => plan.computerId === focusedComputerId);
    if (index >= 0) visits.goToPlace(index);
  });
  useEffect(() => {
    showFocused();
  }, [focusedComputerId, worldKey]);

  // A computer whose sessions did not load can have some, so the map does not say that none run.
  const empty =
    snapshot.sessions.length === 0 && !snapshot.computers.some(item => item.catalogFailed);

  return (
    <FleetStage
      camera={camera}
      onComputerAction={onRetryComputer}
      onGoToSeat={seat => {
        visits.goToSeat(seat);
        leavePlace();
      }}
      onOpenPlace={id => goToPlace(scene.places.findIndex(({ plan }) => plan.computerId === id))}
      onSelect={onOpenSession}
      onToggleGroup={groupId => {
        camera.setUntouched(false);
        openGroup(groupId);
      }}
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
      visit={visits.visited}
      waiting={<FleetLoading />}
    >
      <div className="absolute top-3 left-3 flex items-center gap-2">
        <AttentionPill
          count={visits.asks}
          onNext={() => {
            visits.goToNextAsk();
            leavePlace();
          }}
          position={visits.position}
        />
        {hasOpenGroups ? (
          <Button
            className="shadow-overlay"
            data-fv-chrome=""
            onClick={closeGroups}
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
        <ZoomControls
          camera={camera}
          fitOnly={phone}
          onFitAll={() => {
            visits.goToAll();
            leavePlace();
          }}
        />
      </div>
      {phone ? (
        <div className="absolute bottom-3 left-3">
          <ComputerPager index={visits.page} onChange={goToPlace} snapshot={snapshot} />
        </div>
      ) : null}
    </FleetStage>
  );
}
