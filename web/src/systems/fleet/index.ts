/**
 * The map of the computers. It is large: a surface that can show it loads this whole module with a
 * dynamic import.
 */
export { FleetMap, type FleetMapProps } from "./fleet-map";
export { PLACE_STYLE_IDS, placeStyle } from "./styles";
export { buildFleetSnapshot } from "./lib/build-snapshot";
export { fleetSessionKey, parseFleetKey, type FleetRef } from "./lib/fleet-keys";
export type {
  FleetComputerRead,
  FleetFilter,
  FleetMachine,
  FleetMessageItem,
  FleetSessionRow,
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
