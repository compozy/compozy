/**
 * The map of the computers. It is large, so a surface that can show it loads the component that
 * uses this module with a dynamic import.
 */
export { FleetMap, type FleetMapProps } from "./fleet-map";
export { FleetFailed, FleetLoading } from "./chrome/fleet-notice";
export { mapFocusTarget } from "./chrome/card-focus";
export { usePlaceStyle, type PlaceStyleLoad } from "./hooks/use-place-style";
export { Camera } from "./stage/camera";
export { loadedPlaceStyle, loadPlaceStyle, PLACE_STYLE_IDS } from "./styles";
export { buildFleetSnapshot } from "./lib/build-snapshot";
export { sessionsIn, type MapRoom } from "./lib/rooms";
export { MESSAGE_WINDOW_SECONDS, sessionsOn } from "./lib/selectors";
export { fleetSessionKey, parseFleetKey, type FleetRef } from "./lib/fleet-keys";
export type {
  FleetComputerRead,
  FleetFilter,
  FleetMachine,
  FleetMessageItem,
  FleetSnapshotInput,
  StartedBy,
} from "./lib/snapshot-input";
export type {
  FleetAnswerResult,
  FleetChoice,
  FleetComputer,
  FleetInteraction,
  FleetSession,
  FleetSnapshot,
  OnAnswer,
  OnRetryComputer,
  PlaceStyleId,
} from "./contract";
