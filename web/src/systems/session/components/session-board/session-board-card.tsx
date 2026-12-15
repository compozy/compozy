import { use, useContext, type ReactNode } from "react";
import { Checkbox } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { cn } from "@/lib/utils";

import { SessionLabelGroupsContext } from "../../contexts/session-label-groups-context-value";
import { SessionLabelPickerContext } from "../../contexts/session-label-picker-context-value";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import { isSessionLabelOwner } from "../../lib/session-labels-model";
import { SessionLabelMarks } from "../session-labels/session-label-marks";
import { useSessionCreator } from "../../hooks/use-session-creator";
import { useSessionEntryPreload } from "../../hooks/use-session-entry-preload";
import { useSessionRowRuntimeLabel } from "../../hooks/use-session-row-runtime-label";
import { useSessionHasDraft } from "../../hooks/use-session-store";
import { useSessionBoardCardSelection } from "../../hooks/use-sessions-board-view-selection";
import type { SessionBoardPayload } from "../../lib/session-board-contract";
import { useSessionDisplayTitle } from "../../hooks/use-session-display-title";
import { linkedSessionFacts, summaryMoreLabel } from "../../lib/session-linked-work";
import {
  lookupSessionComputer,
  SessionListComputerContext,
  SessionWritableComputersContext,
} from "../../lib/session-list-computer";
import { sessionComputerOf, sessionRowKey, withSessionComputer } from "../../lib/session-row-ref";
import { SessionRowActions } from "../session-row-actions";
import { SessionRowContextMenu } from "../session-row-context-menu";
import { AlwaysOnCreatorBadge } from "../always-on/always-on-signals";
import { SessionBoardCardView } from "./session-board-card-view";
import { SessionBoardLinkedWorkCount } from "./session-board-linked-work-count";
import { SessionsBoardSelectionMenu } from "./sessions-board-selection-menu";
import { SESSION_BOARD_CARD_CHECKBOX } from "./sessions-board-frame";

export interface SessionBoardCardProps {
  session: SessionBoardPayload;
  /** The computer owning this card; omitted defaults to the session's recorded provenance or local. */
  computerId?: ComputerId;
  /** All projects: the workspace name, shown in the meta row when the card has no PR. */
  workspaceName?: string | null;
  current?: boolean;
  archived?: boolean;
  onOpen: (session: SessionBoardPayload) => void;
  /**
   * The session list's lifecycle verbs: the card then carries a list row's menu,
   * folders included and manual order left out, on right-click (and Shift+F10)
   * and behind its `…` button.
   */
  actions?: SessionLifecycleActionHandlers;
  /** Suppress inline label marks when an outer wrapper (e.g. `SessionBoardLabelCard`) renders them. */
  hideLabelMarks?: boolean;
  /** Render transparent inside an outer unified `bg-card shadow-card` frame (`SessionBoardLabelCard`). */
  embedded?: boolean;
  /** Suppress the footer child-count rollup when an outer card renders its own linked disclosure. */
  hideRollup?: boolean;
  /** Optional status/meta node appended in the card meta row (e.g. live status in label-column mode). */
  metaStatus?: ReactNode;
  /** Spoken label for `metaStatus`, included in the card's accessible name. */
  metaStatusLabel?: string;
  /** Optional extra top-right action rendered beside the `…` trigger (e.g. Move to column for unlabeled cards). */
  trailingAction?: ReactNode;
}

/** The card's hover/focus group: its checkbox and `…` reveal against it. */
const SESSION_BOARD_CARD_FRAME_GROUP = "group/session-card relative w-full min-w-0 shrink-0";

type CardSelection = NonNullable<ReturnType<typeof useSessionBoardCardSelection>>;

/**
 * One session on the board (`_uiux.md` S5), bound to the live runtime label
 * and the session-entry intent preload. The card body is one button that opens
 * the session. With `actions`, the card also takes the session list row's menu:
 * right-click opens it as a context menu, and a `…` button revealed on hover or
 * focus opens it as a dropdown. That button sits beside the open button, never
 * inside it, so choosing a verb never opens the session.
 *
 * Inside the board selection the card selects like a list row: Cmd/Ctrl-click
 * toggles it, Shift-click ranges within its column, and while a selection is
 * open every click toggles. Its checkbox takes the provider mark's place, the
 * `…` gives way as a list row's actions do, and a card inside a selection of
 * several opens the selection's "N sessions" menu instead of its own.
 */
export function SessionBoardCard({ actions, ...props }: SessionBoardCardProps) {
  const effectiveComputerId = props.computerId ?? sessionComputerOf(props.session);
  const session = withSessionComputer(props.session, effectiveComputerId);
  const rowKey = sessionRowKey({ computerId: effectiveComputerId, sessionId: session.id });
  const computer = lookupSessionComputer(
    useContext(SessionListComputerContext),
    session.id,
    effectiveComputerId
  );
  const writable = useContext(SessionWritableComputersContext);
  const readOnly =
    computer?.offline === true ||
    (isRemoteComputerId(effectiveComputerId) &&
      writable !== undefined &&
      !writable.has(effectiveComputerId));
  const cardSelection = useSessionBoardCardSelection(rowKey);
  const selection = readOnly ? null : cardSelection;
  const openLabelPicker = use(SessionLabelPickerContext);
  const labelGroupsLookup = use(SessionLabelGroupsContext);
  const rootLabels =
    !props.hideLabelMarks && isSessionLabelOwner(session) ? (session.session_labels ?? []) : [];
  const labelGroups =
    rootLabels.length > 0
      ? (labelGroupsLookup?.(effectiveComputerId, session.profile_name) ?? [])
      : [];
  const hasIntegratedLabels = rootLabels.length > 0;
  const useOuterCardFrame = hasIntegratedLabels && !props.embedded;
  const button = (
    <SessionBoardCardButton
      {...props}
      embedded={props.embedded || useOuterCardFrame}
      selection={selection}
      session={session}
    />
  );
  const labelStrip = hasIntegratedLabels ? (
    <div
      className="flex min-w-0 items-center px-3 pb-2.5"
      data-testid={`session-board-card-labels-${session.id}`}
    >
      <SessionLabelMarks
        editable={!readOnly && openLabelPicker !== null}
        groups={labelGroups}
        labels={rootLabels}
        layout="board"
        onOpenPicker={
          !readOnly && openLabelPicker
            ? () =>
                openLabelPicker({
                  targets: [session],
                  computerId: effectiveComputerId,
                  profileName: session.profile_name,
                  anchorElement: () => document.getElementById(`session-label-marks-${session.id}`),
                  fallbackAnchorElement: () =>
                    document.querySelector<HTMLElement>(
                      `[data-testid="session-row-actions-${session.id}"]`
                    ),
                })
            : undefined
        }
        sessionId={session.id}
        testIdPrefix="board-card-labels"
      />
    </div>
  ) : null;
  const outerCardClass = useOuterCardFrame
    ? cn(
        "rounded-lg bg-card shadow-card transition-colors duration-base ease-out hover:bg-surface-2",
        props.current && "bg-selected shadow-inset-strong",
        props.archived && "bg-transparent shadow-hairline-inset",
        selection?.selected && "bg-selected shadow-inset-strong hover:bg-selected",
        computer?.offline && "opacity-70"
      )
    : undefined;
  const checkbox = selection ? (
    <SessionBoardCardCheckbox selection={selection} session={session} />
  ) : null;
  if (!actions || readOnly) {
    // Without verbs there is no menu, but a selectable card or labeled card keeps its wrapper.
    return checkbox || labelStrip || props.trailingAction ? (
      <div className={cn(SESSION_BOARD_CARD_FRAME_GROUP, outerCardClass)}>
        {button}
        {labelStrip}
        {checkbox}
        {props.trailingAction ? (
          <span className="absolute top-2 right-2 flex items-center gap-0.5 rounded-md bg-surface-2 opacity-0 pointer-coarse:opacity-100 transition-opacity duration-fast group-focus-within/session-card:opacity-100 group-hover/session-card:opacity-100 group-has-data-popup-open/session-card:opacity-100 motion-reduce:transition-none">
            {props.trailingAction}
          </span>
        ) : null}
      </div>
    ) : (
      button
    );
  }
  // A card offers a list row's tree minus manual order: columns order the board.
  const menu = {
    actions,
    session,
    readFolders: true,
    onOpen: () => props.onOpen(session),
  };
  return (
    <SessionRowContextMenu
      {...menu}
      render={
        <div
          className={cn(
            SESSION_BOARD_CARD_FRAME_GROUP,
            outerCardClass,
            !selection?.mode && "pointer-coarse:[&>button:first-child>span:first-child]:pr-7"
          )}
          onContextMenu={selection?.retarget}
        />
      }
      selectionMenu={
        selection?.inMultiSelection ? (
          <SessionsBoardSelectionMenu testId="sessions-board-selection-menu" />
        ) : undefined
      }
    >
      {button}
      {labelStrip}
      {checkbox}
      {selection?.mode ? null : (
        <span
          className="absolute top-2 right-2 flex items-center gap-0.5 rounded-md bg-surface-2 opacity-0 pointer-coarse:opacity-100 transition-opacity duration-fast group-focus-within/session-card:opacity-100 group-hover/session-card:opacity-100 group-has-data-popup-open/session-card:opacity-100 motion-reduce:transition-none"
          data-testid={`session-board-card-actions-${session.id}`}
        >
          {props.trailingAction}
          <SessionRowActions {...menu} />
        </span>
      )}
    </SessionRowContextMenu>
  );
}

function SessionBoardCardButton({
  selection,
  hideLabelMarks: _hideLabelMarks,
  trailingAction: _trailingAction,
  metaStatus,
  metaStatusLabel,
  ...props
}: Omit<SessionBoardCardProps, "actions"> & { selection: CardSelection | null }) {
  // A click inside an open selection toggles, so it never warms the session's entry.
  const preloadHandlers = useSessionEntryPreload(props.session, !props.current && !selection?.mode);
  const runtime = useSessionRowRuntimeLabel(props.session);
  const { lineage, id } = props.session;
  const hasCreatorCandidate =
    (lineage?.parent_session_id && lineage.parent_session_id !== id) ||
    (lineage?.root_session_id && lineage.root_session_id !== id);
  const effectiveComputer = props.computerId ?? sessionComputerOf(props.session);
  const draft = useSessionHasDraft(props.session.id, effectiveComputer);
  const links = props.session.linked_work;
  const more = links ? summaryMoreLabel(links) : null;
  const metaExtra =
    more || metaStatus ? (
      <>
        {more ? <SessionBoardLinkedWorkCount label={more} /> : null}
        {metaStatus}
      </>
    ) : undefined;
  const linkedMore = [more, metaStatusLabel].filter(Boolean).join(", ") || undefined;
  return (
    <SessionBoardCardView
      {...props}
      linkedMore={linkedMore}
      metaExtra={metaExtra}
      onOpen={() => props.onOpen(props.session)}
      session={linkedSessionFacts(props.session)}
      creatorBadge={
        hasCreatorCandidate ? <SessionBoardCreatorBadge session={props.session} /> : undefined
      }
      {...preloadHandlers}
      onActivate={
        selection
          ? event => {
              if (!selection.activate(event)) props.onOpen(props.session);
            }
          : undefined
      }
      draft={draft}
      runtime={runtime}
      selection={selection ? { selected: selection.selected, mode: selection.mode } : undefined}
    />
  );
}

function SessionBoardCreatorBadge({ session }: { session: SessionBoardPayload }) {
  const creator = useSessionCreator(session);
  return creator ? <AlwaysOnCreatorBadge creator={creator} surface="ring-card" /> : null;
}

/** Revealed on hover or focus, and on every card while a selection is open. */
function SessionBoardCardCheckbox({
  session,
  selection,
}: {
  session: SessionBoardPayload;
  selection: CardSelection;
}) {
  const title = useSessionDisplayTitle(session);
  return (
    <Checkbox
      aria-label={`Select ${title}`}
      checked={selection.selected}
      className={cn(
        SESSION_BOARD_CARD_CHECKBOX,
        "transition-opacity duration-fast motion-reduce:transition-none",
        selection.mode
          ? "opacity-100"
          : "pointer-events-none opacity-0 group-focus-within/session-card:pointer-events-auto group-focus-within/session-card:opacity-100 group-hover/session-card:pointer-events-auto group-hover/session-card:opacity-100"
      )}
      data-testid={`session-board-card-select-${session.id}`}
      onCheckedChange={(_checked, details) => selection.check(details.event)}
    />
  );
}
