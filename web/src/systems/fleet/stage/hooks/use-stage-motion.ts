/** Whether the map can move: its window is visible, and the owner did not ask for less motion. */
import { usePrefersReducedMotion } from "@/components/assistant-ui/hooks/use-prefers-reduced-motion";

export interface StageMotion {
  /** The window is visible. */
  awake: boolean;
  /** The owner wants less motion. */
  calm: boolean;
}

export function useStageMotion(awake: boolean): StageMotion {
  const calm = usePrefersReducedMotion();
  return { awake, calm };
}
