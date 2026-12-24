import { paletteSessionRowValue } from "../lib/palette-session-row-value";

type PaletteSessionRow = Parameters<typeof paletteSessionRowValue>[0];

/** The row identities the action panel already resolves — selection follows these. */
export interface PaletteSelectionRoot {
  readonly rowSources: {
    readonly commands: readonly { readonly id: string }[];
    readonly linkRows: readonly string[];
    readonly sessions: readonly PaletteSessionRow[];
    /** Sessions where a message has the text. */
    readonly messages: readonly PaletteSessionRow[];
    readonly tabs: readonly { readonly windowId: string }[];
    readonly worktrees: readonly { readonly key: string }[];
    readonly domainRows: readonly { readonly key: string }[];
  };
  readonly fallback: { readonly value: string } | null;
  /** The search has a result, so the Sessions view can show all of them. */
  readonly canShowAllResults: boolean;
  /** The text can name a file. `null` when it cannot. */
  readonly searchedFile: string | null;
  /** The last row while one project was searched and every project is still open. */
  readonly canSearchAllProjects: boolean;
}

export const PALETTE_SHOW_ALL_RESULTS_VALUE = "show-all-results";
export const PALETTE_SESSIONS_THAT_USED_VALUE = "sessions-that-used";
export const PALETTE_SEARCH_ALL_PROJECTS_VALUE = "search-all-projects";

/** Selection keys follow the same row sources the action panel resolves. */
export function paletteSelectionValues(root: PaletteSelectionRoot): readonly string[] {
  const sources = root.rowSources;
  return [
    ...sources.commands.map(command => command.id),
    ...(root.fallback === null ? [] : [root.fallback.value]),
    ...sources.linkRows,
    ...sources.sessions.map(paletteSessionRowValue),
    ...sources.messages.map(paletteSessionRowValue),
    ...(root.canShowAllResults ? [PALETTE_SHOW_ALL_RESULTS_VALUE] : []),
    ...sources.tabs.map(tab => `tab:${tab.windowId}`),
    ...sources.worktrees.map(entry => `worktree:${entry.key}`),
    ...sources.domainRows.map(row => row.key),
    ...(root.searchedFile === null ? [] : [PALETTE_SESSIONS_THAT_USED_VALUE]),
    ...(root.canSearchAllProjects ? [PALETTE_SEARCH_ALL_PROJECTS_VALUE] : []),
  ];
}
