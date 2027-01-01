// A close request needs the terminal API without the emulator or the window UI.
export {
  closeTerminal,
  fetchTerminalActivity,
  fetchTerminals,
  TerminalApiError,
  TerminalProtocolError,
} from "./adapters/terminal-api";
export { dismissTerminalRecord } from "./adapters/terminal-runs-api";
export type { TerminalActivity, TerminalInfo } from "./types";
