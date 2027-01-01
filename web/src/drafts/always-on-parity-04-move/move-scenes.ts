/** The place of the agent and the open dialog of each state. */
import type { MovePhase } from "./move-dialog";

/** Where the agent is, as this computer knows it. */
export type Place = "here" | "moving" | "moved" | "no-answer" | "lost" | "prepared";
export type Overlay = MovePhase | "restore" | "elsewhere" | "unfinished" | null;

export interface Scene {
  place: Place;
  overlay?: Overlay;
  step?: number;
}

export const SCENES: Record<string, Scene> = {
  plan: { place: "here", overlay: "plan" },
  menu: { place: "here" },
  computers: { place: "here", overlay: "plan" },
  loading: { place: "here", overlay: "loading" },
  blocked: { place: "here", overlay: "blocked" },
  definition: { place: "here", overlay: "definition" },
  copying: { place: "moving", overlay: "progress", step: 1 },
  starting: { place: "moving", overlay: "progress", step: 3 },
  failed: { place: "here", overlay: "failed", step: 1 },
  moved: { place: "moved" },
  "no-answer": { place: "no-answer" },
  restore: { place: "lost", overlay: "restore" },
  "moved-again": { place: "lost", overlay: "elsewhere" },
  prepared: { place: "prepared" },
  unfinished: { place: "prepared", overlay: "unfinished" },
};

/** The states where the restore gives a reason and not a confirmation. */
export const REFUSED: Record<string, Overlay> = {
  "moved-again": "elsewhere",
  unfinished: "unfinished",
};
