import { useSessionEntryPreload } from "../../hooks/use-session-entry-preload";
import { resolveSessionRowModelView } from "../../lib/session-row-model-view";
import type { AnnotatedGroupSummary } from "../../lib/session-annotated-fold";
import { useSessionRowRuntimeLabel } from "../../hooks/use-session-row-runtime-label";
import { use } from "react";

import { isSessionListContextRow, SessionListLookContext } from "../../lib/session-list-look";
import { sessionComputerOf, sessionRowKey, withSessionComputer } from "../../lib/session-row-ref";
import { SessionRowActions } from "../session-row-actions";
import { SessionRowContextMenu } from "../session-row-context-menu";
import { SessionListPinButton } from "./session-list-pin-button";
import { SessionListRowView, type SessionListRowProps } from "./session-list-row-view";
import { SessionSelectionContextItems } from "./session-list-selection-menu";

export type { SessionListRowProps } from "./session-list-row-view";

/**
 * A session list row bound to the live runtime label, the session-entry intent preload and the
 * row menus (`…` actions and right-click, one tree); the presentation is `SessionListRowView`. Linked work
 * and the always-on agent that started a session show inside the session, not on its row (#1191).
 */
export function SessionListRow({
  group,
  ...props
}: SessionListRowProps & { group?: AnnotatedGroupSummary | null }) {
  const {
    session: row,
    computerId,
    current = false,
    selection,
    sessionActions,
    layoutMenu,
    onSelect,
    parentArchived,
  } = props;
  const look = use(SessionListLookContext);
  const session = withSessionComputer(row, computerId ?? sessionComputerOf(row));
  const runtime = useSessionRowRuntimeLabel(session);
  const modelView = group
    ? resolveSessionRowModelView(runtime, props.descendantsEscalation, group)
    : undefined;
  const preloadHandlers = useSessionEntryPreload(session, !current && !selection?.mode);
  const rowKey = sessionRowKey({
    computerId: computerId ?? sessionComputerOf(session),
    sessionId: session.id,
  });
  const selected = selection?.selectedIds.has(rowKey) ?? false;
  // A row inside a multi-selection offers the selection's verbs; one selected row keeps its own.
  const verbs = selected && selection?.verbs && selection.verbs.count > 1 ? selection.verbs : null;
  return (
    <SessionListRowView
      {...props}
      archiveShelf={props.archiveShelf ?? look.archive}
      contextRow={props.contextRow ?? isSessionListContextRow(row, look)}
      session={session}
      modelView={modelView}
      preloadHandlers={preloadHandlers}
      rowActions={
        <span className="flex items-center">
          {/* Out of the layout at rest, so the slot keeps the time's width and titles their room. */}
          <span className="hidden pointer-coarse:inline-flex group-focus-within/session-row:inline-flex group-hover/session-row:inline-flex group-has-data-popup-open/session-row:inline-flex">
            <SessionListPinButton session={session} actions={sessionActions} />
          </span>
          <SessionRowActions
            actions={sessionActions}
            layout={layoutMenu}
            onOpen={onSelect}
            parentArchived={parentArchived}
            session={session}
          />
        </span>
      }
      runtime={runtime}
      wrapRow={row => (
        <SessionRowContextMenu
          actions={sessionActions}
          layout={layoutMenu}
          onOpen={onSelect}
          parentArchived={parentArchived}
          render={row}
          selectionMenu={
            verbs ? (
              <SessionSelectionContextItems
                testId={`${props.testIdPrefix}-selection-menu`}
                verbs={verbs}
              />
            ) : undefined
          }
          session={session}
        />
      )}
    />
  );
}
