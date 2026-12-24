/** What the frame and the body of the panel know about each root tab. */
import type { TeamTabId } from "./types";

/**
 * - `ready`: the tab has its content from the current revision.
 * - `stale`: the tab has its last content while the new one loads. Its actions are disabled.
 * - `loading`: the tab has no content yet.
 * - `cut`: the notice of the program is the only block of the tab.
 * - `standard`: a required block is absent, so the standard block renderer draws the tab.
 */
export type TeamTabStatus = "ready" | "stale" | "loading" | "cut" | "standard";

export interface TeamTabInfo {
  id: TeamTabId;
  title: string;
  status: TeamTabStatus;
  /** The words of the program when the tab has less content than the run, or none. */
  notice?: string;
  /** Counts only what the operator must handle. */
  badge?: number;
  /** New messages between members: a dot, never a number. */
  unread: boolean;
}
