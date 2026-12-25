import { formatCommandLine } from "./mcp-editor-paste";

/** What a server waiting for approval would run (a local command) or reach (a remote address). */
export interface MCPAllowPanelLaunch {
  kind: "command" | "url";
  value: string;
  /** Where a local command starts and which home folder it gets, when the daemon reports it. */
  start?: MCPAllowPanelStart;
}

/** The folder and the home folder of a local server at its next start. */
export interface MCPAllowPanelStart {
  folder?: string;
  folder_error?: string;
  home: string;
  home_folder?: string;
}

/**
 * The launch line a server waiting for approval would run, from its definition. Arguments with
 * spaces or quotes are quoted so the line reads back as the exact words the server runs.
 */
export function mcpAllowPanelLaunch(entry: {
  command?: string | null;
  args?: readonly string[] | null;
  url?: string | null;
  launch?: MCPAllowPanelStart | null;
}): MCPAllowPanelLaunch | null {
  if (entry.command?.trim()) {
    return {
      kind: "command",
      value: formatCommandLine(entry.command, entry.args ?? []),
      ...(entry.launch ? { start: entry.launch } : {}),
    };
  }
  if (entry.url?.trim()) return { kind: "url", value: entry.url };
  return null;
}
