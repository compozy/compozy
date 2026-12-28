/**
 * The session system's notice components, gathered for the public barrel.
 *
 * The `os` system renders the daemon's findings about a session and the offline
 * banner, so both travel through the public entry point instead of a private path.
 */
export {
  SessionDiagnosticsNotice,
  type SessionDiagnosticsNoticeProps,
} from "./session-diagnostics-notice";
export { RemoteOfflineComposerBanner } from "./remote-offline-composer-banner";
