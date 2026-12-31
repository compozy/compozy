/** The map with its camera, its layout, the controls over it and the answers of the owner. */
import { useRef, useState } from "react";

import { AnswerNotice } from "./chrome/answer-notice";
import { returnCardFocus } from "./chrome/card-focus";
import { FleetFailed, FleetLoading } from "./chrome/fleet-notice";
import { useAnswers } from "./chrome/hooks/use-answers";
import type { FleetSnapshot, OnAnswer, OnRetryComputer } from "./contract";
import { useSize } from "./hooks/use-size";
import type { MapRoom } from "./lib/rooms";
import { Camera } from "./stage/camera";
import type { StagedPlaceStyle } from "./stage/stage-options";
import { TeamsMap } from "./teams-map";

export interface FleetMapProps {
  snapshot: FleetSnapshot;
  style: StagedPlaceStyle;
  /** The owner can see the window of the map. Characters rest in a window that nobody sees. */
  visible: boolean;
  /** Keeps the view of the owner when the map closes and opens again. Absent: the map has its own. */
  camera?: Camera;
  /** Width of the map and the panel beside it. Without it an open panel can change the layout. */
  wholeWidth?: number | null;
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
  /** The team or the group that the map shows from the inside. Null: the whole map. */
  room: MapRoom | null;
  /** A press on a team opens its room. Null: the owner goes back to the whole map. */
  onOpenRoom: (room: MapRoom | null) => void;
}

export function FleetMap(props: FleetMapProps) {
  const { style, onRetry } = props;
  const ref = useRef<HTMLDivElement>(null);
  const size = useSize(ref, props.wholeWidth);
  const [ownCamera] = useState(() => new Camera());
  // The answers live above the sized map: its scene then sees one snapshot object for each change.
  const answers = useAnswers(props.snapshot, props.onAnswer, session =>
    returnCardFocus(ref.current, session.id)
  );
  const { status } = props.snapshot;
  const camera = props.camera ?? ownCamera;
  return (
    <div className="relative min-h-0 min-w-0 flex-1 overflow-hidden" ref={ref}>
      {status === "ready" ? null : (
        <div className="absolute inset-0" data-slot="fleet-backdrop">
          <style.Backdrop />
        </div>
      )}
      {status === "loading" ? <FleetLoading /> : null}
      {status === "failed" ? <FleetFailed onRetry={onRetry} /> : null}
      {status === "ready" && size ? (
        <TeamsMap
          {...props}
          answers={answers}
          camera={camera}
          size={size}
          snapshot={answers.snapshot}
        />
      ) : null}
      <AnswerNotice news={answers.news} />
    </div>
  );
}
