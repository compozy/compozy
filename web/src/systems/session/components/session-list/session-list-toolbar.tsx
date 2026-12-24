import type { ReactNode } from "react";

import { SESSION_LIST_BAR_CLASS } from "../../lib/session-list-bar-class";
import type { SessionListGroupBy, SessionListSort } from "../../lib/session-list-preferences";
import {
  SessionViewOptionsMenu,
  type SessionViewOptionsMenuProps,
} from "../session-view-options-menu";
import { SessionListCreateMenu } from "./session-list-create-menu";
import type { SessionListShelf } from "../../lib/session-list-shelf";
import type { SessionFoldAll } from "../../lib/session-sidebar-scope";
import { SessionFoldMenu } from "./session-fold-menu";
import {
  SessionAlwaysOnToggle,
  SessionArchivedToggle,
  SessionLaterToggle,
  SessionPinnedToggle,
} from "./session-toolbar-toggles";
import type { AlwaysOnScopeSignal } from "../../lib/always-on-scope";

export interface SessionListToolbarProps {
  /** Active, the archive, Later, Pinned or Always-on: the four toggles switch between them. */
  shelf: SessionListShelf;
  /** Sessions parked in Later across the list's scope; `undefined` until counted. */
  laterCount?: number;
  /** Pins in the list's Pinned read; `undefined` while it is not read. */
  pinnedCount?: number;
  /** Every computer's always-on agents in scope; `undefined` until their instances load. */
  alwaysOnAgents?: AlwaysOnScopeSignal;
  sort: SessionListSort;
  /** The grouping that renders (an inapplicable stored value renders as `none`). */
  groupBy: SessionListGroupBy;
  /** Groupings available now; with only `none` the Group by section is hidden. */
  groupByOptions: readonly SessionListGroupBy[];
  onShelfChange: (shelf: SessionListShelf) => void;
  onSortChange: (sort: SessionListSort) => void;
  onGroupByChange: (groupBy: SessionListGroupBy) => void;
  /** Project grouping also lists projects with no sessions in view (#1085). */
  showEmptyProjects: boolean;
  onShowEmptyProjectsChange: (show: boolean) => void;
  /** How deep the list opens: Expand groups, Expand all or Collapse all (#1846). */
  foldAll: SessionFoldAll;
  onFoldAllChange: (foldAll: Exclude<SessionFoldAll, null>) => void;
  onNewSession: () => void;
  /** Present only where folders apply; turns (+) into a New session / New folder menu. */
  onNewFolder?: () => void;
  /** Why this list cannot hold folders; New folder shows disabled with it. */
  newFolderUnavailable?: string | null;
  /** Replaces the plain `+`: the live list's menu with Add always-on agent. */
  createMenu?: ReactNode;
  /** Together or Separate, in View options; absent when the window shows one computer. */
  computerLayout?: SessionViewOptionsMenuProps["computerLayout"];
  /** Where always-on agents render (US-001), in View options. */
  alwaysOn?: SessionViewOptionsMenuProps["alwaysOn"];
  /** "Archive stopped" over the list's scope, in View options. */
  archiveStopped?: SessionViewOptionsMenuProps["archiveStopped"];
  /** Label sort and label grouping options in View options. */
  labelOptions?: SessionViewOptionsMenuProps["labelOptions"];
  /**
   * The list's Filter control, after the fold menu. It owns the filters, so View options keeps
   * only order, grouping and computers.
   */
  filter?: ReactNode;
  viewOptions?: ReactNode;
  testIdPrefix: string;
}

/**
 * Contents, order, grouping, and the create action for a session list. Breadth
 * is the topbar globe's (ADR-004); this toolbar has no breadth control.
 *
 * Order and grouping live in the View options menu; the fold menu and the Filter sit before it. They persist per window and are
 * shared with that window's Kanban; the archive, Later and Pinned are ways of
 * looking right now, so they reset when the list is reopened. Turning one on
 * turns the others off; turning it off returns to the active list.
 *
 * Creation order keeps rows still while agents work; activity and attention
 * remain explicit choices.
 */
export function SessionListToolbar({
  shelf,
  laterCount,
  pinnedCount,
  alwaysOnAgents,
  sort,
  groupBy,
  groupByOptions,
  onShelfChange,
  onSortChange,
  onGroupByChange,
  showEmptyProjects,
  onShowEmptyProjectsChange,
  foldAll,
  onFoldAllChange,
  onNewSession,
  onNewFolder,
  newFolderUnavailable,
  createMenu,
  computerLayout,
  alwaysOn,
  archiveStopped,
  labelOptions,
  filter,
  viewOptions,
  testIdPrefix,
}: SessionListToolbarProps) {
  // A toggle that turns off because another shelf turned on stays quiet: only the destination speaks.
  const announceOff = shelf === "active";
  return (
    <div
      className={`${SESSION_LIST_BAR_CLASS} @max-[285px]/sessions:gap-0 @max-[285px]/sessions:px-0 @max-[225px]/sessions:[&_button]:min-w-6 @max-[225px]/sessions:[&_button]:w-6 @max-[225px]/sessions:[&_button]:px-0`}
    >
      <SessionArchivedToggle
        announceOff={announceOff}
        archived={shelf === "archive"}
        onArchivedChange={on => onShelfChange(on ? "archive" : "active")}
        testId={`${testIdPrefix}-archived`}
      />
      <SessionLaterToggle
        announceOff={announceOff}
        count={laterCount}
        later={shelf === "later"}
        onLaterChange={on => onShelfChange(on ? "later" : "active")}
        testId={`${testIdPrefix}-later`}
      />
      <SessionPinnedToggle
        announceOff={announceOff}
        count={pinnedCount}
        pinned={shelf === "pinned"}
        onPinnedChange={on => onShelfChange(on ? "pinned" : "active")}
        testId={`${testIdPrefix}-pinned-shelf`}
      />
      <SessionAlwaysOnToggle
        agents={alwaysOnAgents}
        alwaysOn={shelf === "always_on"}
        announceOff={announceOff}
        onAlwaysOnChange={on => onShelfChange(on ? "always_on" : "active")}
        testId={`${testIdPrefix}-always-on-shelf`}
      />
      <SessionFoldMenu
        className="ml-auto"
        foldAll={foldAll}
        onFoldAllChange={onFoldAllChange}
        testId={testIdPrefix}
      />
      {filter}
      {viewOptions ?? (
        <SessionViewOptionsMenu
          alwaysOn={alwaysOn}
          archiveStopped={archiveStopped}
          computerLayout={computerLayout}
          groupBy={groupBy}
          groupByOptions={groupByOptions}
          labelOptions={labelOptions}
          onGroupByChange={onGroupByChange}
          onShowEmptyProjectsChange={onShowEmptyProjectsChange}
          onSortChange={onSortChange}
          showEmptyProjects={showEmptyProjects}
          sort={sort}
          testId={testIdPrefix}
        />
      )}
      {createMenu ?? (
        <SessionListCreateMenu
          onNewSession={onNewSession}
          onNewFolder={onNewFolder}
          newFolderUnavailable={newFolderUnavailable}
          testId={testIdPrefix}
          variant="quiet"
        />
      )}
    </div>
  );
}
