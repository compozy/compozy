/**
 * The session system's notice components, gathered for the public barrel.
 *
 * The `os` system renders the daemon's findings about a session, so the component
 * travels through the public entry point instead of a private path.
 */
export {
  SessionDiagnosticsNotice,
  type SessionDiagnosticsNoticeProps,
} from "./session-diagnostics-notice";
