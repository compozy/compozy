/**
 * The session system's "Continue on another computer" surface (`session-machine-handoff`): the
 * palette request, and the pieces the session window composes for a moved or moving session.
 */
export { requestSessionMoveToComputer } from "./lib/session-move-to-computer-request";
export { useSessionMoveToComputerOffered } from "./hooks/use-session-move-to-computer-offered";
export { sessionMoveIsSealed } from "./lib/session-move-state";
export { SessionMoveComposerSlot } from "./components/session-move-composer-slot";
export { SessionMoveRequestDock } from "./components/session-move-request-dock";
