import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
/**
 * The Sessions Kanban wire fields the board reads (`_dx.md` §Session payload,
 * `GET /api/sessions?board_column=…&children=…`, `facets.board`).
 *
 * The daemon derives the column, the child rollup and the parent title; the web
 * only reads them (Safety Invariant 11 — the web never derives columns).
 */
import type { components } from "@compozy/client";

import type { SessionPayload } from "../types";

export type SessionBoardColumnId = SessionPayload["board_column"];

/** The board's derived columns in display order, with the names their headers carry. */
export const sessionBoardColumns = (
  locale: Locale
): readonly { id: SessionBoardColumnId; label: string }[] => [
  {
    id: "needs_you",
    get label() {
      return m.session_list_needs_you({}, { locale });
    },
  },
  {
    id: "working",
    get label() {
      return m.session_list_working({}, { locale });
    },
  },
  {
    id: "waiting",
    get label() {
      return m.session_list_waiting({}, { locale });
    },
  },
  {
    id: "in_review",
    get label() {
      return m.session_list_in_review({}, { locale });
    },
  },
  {
    id: "done",
    get label() {
      return m.session_list_done({}, { locale });
    },
  },
];

// The static design drafts use English labels.
export const SESSION_BOARD_COLUMNS = sessionBoardColumns("en");
export const SESSION_BOARD_COLUMN_IDS = SESSION_BOARD_COLUMNS.map(column => column.id);

export type SessionPullRequest = components["schemas"]["SessionPullRequestPayload"];
export type SessionChildrenRollup = components["schemas"]["SessionChildrenPayload"];
export type SessionBoardFacets = components["schemas"]["SessionBoardCountsPayload"];

/** A session on the board: every catalog row already carries the board fields. */
export type SessionBoardPayload = SessionPayload;
