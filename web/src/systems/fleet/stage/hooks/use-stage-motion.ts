/** Whether the map can move: its window is visible, and the owner did not ask for less motion. */
import { usePrefersReducedMotion } from "@/components/assistant-ui/hooks/use-prefers-reduced-motion";
import { useCurrentWindowVisible } from "@/systems/os";

export interface StageMotion {
  /** The window is visible. */
  awake: boolean;
  /** The owner wants less motion. */
  calm: boolean;
}

export function useStageMotion(): StageMotion {
  const awake = useCurrentWindowVisible();
  const calm = usePrefersReducedMotion();
  return { awake, calm };
}
