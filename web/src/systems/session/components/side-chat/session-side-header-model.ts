import type { SessionSideItem } from "../../adapters/session-side-api";
import type { SessionSidesClosedStatus } from "../../hooks/use-session-sides";

/** A local draft as the switcher lists it. */
export interface SessionSideDraftTab {
  id: string;
  title: string;
  /** The agent the draft will open with. */
  agentName: string;
}

/** What the panel shows: a side chat, a draft, or nothing yet. */
export type SessionSideCurrent =
  | { kind: "side"; side: SessionSideItem }
  | { kind: "draft"; draft: SessionSideDraftTab }
  | null;

/**
 * The side chat header's data and actions (`_uiux.md` S1). Pure: the drawer host binds them.
 * `readOnly` (a viewer) keeps switching, Closed and Hide, and drops every action that changes a
 * side chat.
 */
export interface SessionSideHeaderModel {
  /** Open side chats, newest first. */
  sides: readonly SessionSideItem[];
  drafts: readonly SessionSideDraftTab[];
  current: SessionSideCurrent;
  seenReplyRevisionById: Readonly<Record<string, number>>;
  readOnly: boolean;
  /** The current side chat's title is an inline input. */
  renaming: boolean;
  closed: readonly SessionSideItem[];
  closedStatus: SessionSidesClosedStatus;
  onClosedRetry: () => void;
  closedOpen: boolean;
  onClosedOpenChange: (open: boolean) => void;
  onSelectSide: (id: string) => void;
  onSelectDraft: (draftId: string) => void;
  onNew: () => void;
  /** Absent while the draft on screen is the panel's only conversation. */
  onDiscardDraft?: (draftId: string) => void;
  onHide: () => void;
  onRenameStart: (id: string) => void;
  /** Resolves the refusal to show under the input, or null once the title is taken. */
  onRenameCommit: (id: string, title: string) => string | null;
  onRenameCancel: () => void;
  onStop: (id: string) => void;
  onPromote: (id: string) => void;
  onClose: (id: string) => void;
  onDelete: (id: string) => void;
  onReopen: (id: string) => void;
}
