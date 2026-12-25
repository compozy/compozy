import { useFreshSessionsList, useSessionsList } from "../sessions/list/use-sessions-list";
import { computerActivity, type ComputerActivity } from "./computer-activity";

/** Activity by computer ID. Null while the first session list loads. */
export type ComputerActivityMap = ReadonlyMap<string, ComputerActivity> | null;

/** Reads the shared session list, so the cards and the Sessions tab always agree. */
export function useComputerActivity(): ComputerActivityMap {
  const { state } = useSessionsList();
  useFreshSessionsList();
  return state.status === "ready" ? computerActivity(state.computers) : null;
}
