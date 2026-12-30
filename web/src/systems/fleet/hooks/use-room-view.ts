/** The view of a room: its own camera and its own computer, so the map keeps the view it had. */
import { useState } from "react";

import { Camera } from "../stage/camera";

export interface RoomView {
  camera: Camera;
  focusedComputerId: string | null;
  onFocusComputer: (computerId: string | null) => void;
}

/** A room starts on the computer that the map shows. After that the two go their own ways. */
export function useRoomView(startComputerId: string | null): RoomView {
  const [camera] = useState(() => new Camera());
  const [focusedComputerId, onFocusComputer] = useState(startComputerId);
  return { camera, focusedComputerId, onFocusComputer };
}
