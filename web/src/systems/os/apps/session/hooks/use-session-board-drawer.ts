import { useEffect, useEffectEvent, useRef, type PointerEvent, type RefObject } from "react";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { sessionOwnerKeyFor, sessionRowKey } from "@/systems/session/lib/session-row-ref";
import { notifyUser } from "@/lib/user-feedback";
import {
  SESSION_BOARD_DRAWER_OPEN,
  SESSION_BOARD_DRAWER_SEARCH_KEY,
  sessionHasUnsentInput,
  type SessionLifecycleActionHandlers,
  withoutSessionComposerFocus,
} from "@/systems/session";

import {
  sessionWindowInstanceKey,
  sessionWindowRouteComputer,
} from "../../../lib/session-window-identity";
import { useOsShell } from "../../../hooks/use-os-shell";
import type { SessionListRemoval } from "../../../hooks/use-session-list-lifecycle-actions";
import {
  claimSessionBoardDrawerCycle,
  type SessionBoardDrawerCycleDirection,
} from "../../../lib/session-board-drawer-cycle";
import type { SessionWindowSidebarTarget } from "../use-session-window-open-session";

/** A card on screen, read from the board's DOM in visual order (columns, lanes, Archive). */
interface BoardCard extends SessionWindowSidebarTarget {
  /** The session's canonical key (computer + session). */
  id: string;
  /**
   * The card's own key. A Multiple label group shows a root once per label, so two cards can
   * share `id` and differ here.
   */
  occurrence: string;
  element: HTMLElement;
}

type CardLocation = Pick<BoardCard, "id" | "occurrence">;

const CARD_SELECTOR = "[data-session-id]";

/** A folded column (Done) keeps its cards mounted but out of sight: they are not stepped to. */
const FOLDED_COLUMN_SELECTOR = '[data-collapsed="true"]';

/** Pointer targets that are controls, so a press on them is never "outside" the drawer. */
const INTERACTIVE_SELECTOR = [
  "button, a[href], input, textarea, select, label, summary, [contenteditable]",
  '[role="button"], [role="link"], [role="menuitem"], [role="option"], [role="tab"]',
  '[role="checkbox"], [role="switch"], [role="separator"], [tabindex]:not([tabindex="-1"])',
].join(", ");

/** A press that moves farther than this is a drag (a scroll, a selection), not a click. */
const CLICK_SLOP_PX = 4;

/** The cards on the board in visual order; `visible` drops those of a folded column. */
function boardCards(board: HTMLElement | null, { visible = true } = {}): BoardCard[] {
  if (!board) return [];
  return Array.from(board.querySelectorAll<HTMLElement>(CARD_SELECTOR)).flatMap(element => {
    const sessionId = element.dataset.sessionId ?? "";
    const computerId = element.dataset.computerId;
    if (!sessionId || (visible && element.closest(FOLDED_COLUMN_SELECTOR))) return [];
    const id = sessionOwnerKeyFor({ id: sessionId, computerId });
    return [
      {
        id,
        occurrence: element.dataset.sessionRowKey || id,
        sessionId,
        ...(computerId ? { computerId } : {}),
        agentName: element.dataset.agentName ?? "",
        workspaceId: element.dataset.workspaceId ?? "",
        element,
      },
    ];
  });
}

/** The session's card: the copy it was opened from when that copy is still on the board. */
function sessionCard<T extends BoardCard>(
  cards: readonly T[],
  sessionId: string | null,
  occurrence: string | null
): T | undefined {
  return (
    cards.find(card => card.id === sessionId && card.occurrence === occurrence) ??
    cards.find(card => card.id === sessionId)
  );
}

/**
 * Where focus may go once the drawer's session leaves the board (archived, deleted), best
 * first: the cards below it in the same column, then above, then the rest of the board after
 * and before it. Cards leaving with it (a bulk archive or delete) come last, so a member the
 * batch skips or fails still beats nowhere.
 */
function successorCandidates(
  board: HTMLElement | null,
  sessionId: string,
  occurrence: string | null,
  leaving: ReadonlySet<string> = new Set()
): CardLocation[] {
  // The removed card may sit in a folded column: find it among every card, land on a visible one.
  const everyCard = boardCards(board, { visible: false });
  const removed = sessionCard(everyCard, sessionId, occurrence);
  const position = removed ? everyCard.indexOf(removed) : -1;
  if (position < 0) return [];
  const visible = new Set(boardCards(board).map(card => card.occurrence));
  const column = everyCard[position]!.element.closest("section");
  const siblings = column ? everyCard.filter(card => column.contains(card.element)) : [];
  const inColumn = siblings.indexOf(everyCard[position]!);
  const ordered = [
    ...siblings.slice(inColumn + 1),
    ...siblings.slice(0, inColumn).reverse(),
    ...everyCard.slice(position + 1),
    ...everyCard.slice(0, position).reverse(),
  ].filter(card => card.id !== sessionId && visible.has(card.occurrence));
  const unique = [
    ...new Map(ordered.map(({ id, occurrence }) => [occurrence, { id, occurrence }])).values(),
  ];
  return [
    ...unique.filter(card => !leaving.has(card.id)),
    ...unique.filter(card => leaving.has(card.id)),
  ];
}

/** Return to the same column even when a successor also appears in another column. */
function firstOnBoard(
  board: HTMLElement | null,
  candidates: readonly CardLocation[]
): CardLocation | null {
  const visible = new Set(boardCards(board).map(card => card.occurrence));
  return candidates.find(card => visible.has(card.occurrence)) ?? null;
}

function landFocus(board: RefObject<HTMLElement | null>, landing: RefObject<CardLocation | null>) {
  const target = landing.current;
  if (!target) return;
  landing.current = null;
  requestAnimationFrame(() =>
    cardFocusTarget(board.current, target.id, target.occurrence)?.focus()
  );
}

/**
 * Where keyboard focus can land for a session: its card, or — while the card sits in a folded
 * column — that column's expand toggle, the nearest control on screen.
 */
function cardFocusTarget(
  board: HTMLElement | null,
  sessionId: string | null,
  occurrence: string | null
): HTMLElement | null {
  if (sessionId === null) return null;
  const card = sessionCard(boardCards(board, { visible: false }), sessionId, occurrence)?.element;
  const folded = card?.closest(FOLDED_COLUMN_SELECTOR);
  if (!folded) return card ?? null;
  return folded.querySelector<HTMLElement>("button[aria-expanded]");
}

/**
 * The card Previous/Next lands on, wrapping around. A drawer session that is not on screen
 * (a hidden child, a folded column) starts from the board's ends, so no card is skipped.
 * A step starts at the copy the session was opened from and passes the session's other copies,
 * so each step shows another session.
 */
function steppedCard(
  board: HTMLElement | null,
  sessionId: string | null,
  occurrence: string | null,
  direction: SessionBoardDrawerCycleDirection
): BoardCard | null {
  const cards = boardCards(board);
  const current = sessionCard(cards, sessionId, occurrence);
  if (!current) return (direction === "next" ? cards[0] : cards.at(-1)) ?? null;
  const start = cards.indexOf(current);
  const offset = direction === "next" ? 1 : -1;
  for (let step = 1; step < cards.length; step += 1) {
    const card = cards[(start + offset * step + cards.length) % cards.length]!;
    if (card.id !== sessionId) return card;
  }
  return null;
}

/** A press on a scrollbar lands on the scroller itself, past its client box. */
function onScrollbar(event: PointerEvent<HTMLElement>): boolean {
  const target = event.target;
  if (!(target instanceof HTMLElement)) return false;
  const bounds = target.getBoundingClientRect();
  return (
    event.clientX - bounds.left > target.clientWidth ||
    event.clientY - bounds.top > target.clientHeight
  );
}

/**
 * The board's session drawer (#1052) as window state. The drawer shows this window's own
 * session: its route carries the session and `drawer=open`, so a card swap, a close, Back and
 * Forward, a reload and a window restore all go through the window manager like any other
 * navigation. This hook owns the gestures around it — closing, stepping through cards,
 * presses on the empty board, and where focus lands — and reads the board only from the DOM,
 * so it never re-renders the board.
 */
export function useSessionBoardDrawer({
  windowId,
  sessionId,
  open,
  openSession,
}: {
  windowId: string;
  sessionId: string | null;
  open: boolean;
  openSession: (target: SessionWindowSidebarTarget) => boolean;
}) {
  const { coordinator, manager } = useOsShell();
  const routeComputer = manager.getState().windows[windowId]?.route?.search?.computer;
  const computerId = normalizeComputerId(
    typeof routeComputer === "string" ? routeComputer : undefined
  );
  const sessionKey = sessionId === null ? null : sessionOwnerKeyFor({ id: sessionId, computerId });
  const boardRef = useRef<HTMLDivElement | null>(null);
  /**
   * The card the drawer's session was last opened or stepped from. A Multiple label group can
   * show the session on several cards: steps and focus continue from this one.
   */
  const occurrenceRef = useRef<string | null>(null);
  /** A requested switch can be refused. Only the drawer route confirms a different session. */
  const pendingCardRef = useRef<CardLocation | null>(null);
  /** The card to land on after a lifecycle close; `null` lands on the drawer's own card. */
  const landingRef = useRef<CardLocation | null>(null);
  const pressRef = useRef<{ target: EventTarget; x: number; y: number } | null>(null);
  /**
   * The landing chosen when an archive or delete was requested: by the time the daemon
   * confirms it, a delete has already taken the card off the board.
   */
  const requestedLandingRef = useRef<{ sessionId: string; candidates: CardLocation[] } | null>(
    null
  );
  /** The session the drawer shows, kept after it closes: a delete closes it before it confirms. */
  const shownRef = useRef<string | null>(null);
  /** Whether the drawer is open now; a removal confirms asynchronously, after renders moved on. */
  const openRef = useRef(open);

  const setOpen = (next: boolean) => {
    const win = manager.getState().windows[windowId];
    if (!win?.instanceKey) return;
    const search = Object.fromEntries(
      Object.entries(win.route.search).filter(([key]) => key !== SESSION_BOARD_DRAWER_SEARCH_KEY)
    );
    void coordinator.userRetarget(windowId, {
      app: "session",
      instanceKey: sessionWindowInstanceKey(win.instanceKey, sessionWindowRouteComputer(win.route)),
      route: {
        pathname: win.route.pathname,
        search: next
          ? { ...search, [SESSION_BOARD_DRAWER_SEARCH_KEY]: SESSION_BOARD_DRAWER_OPEN }
          : search,
      },
    });
  };

  const close = () => setOpen(false);

  const openCard = (target: SessionWindowSidebarTarget, occurrence: string) => {
    if (!openSession(target)) return;
    const id = sessionRowKey(target);
    if (open && id === sessionKey) {
      // Another copy of the displayed session has the same route.
      occurrenceRef.current = occurrence;
      pendingCardRef.current = null;
    } else {
      pendingCardRef.current = { id, occurrence };
    }
  };

  const step = (direction: SessionBoardDrawerCycleDirection) => {
    const target = steppedCard(boardRef.current, sessionKey, occurrenceRef.current, direction);
    if (!target) {
      notifyUser({ message: "No other visible session.", tone: "info" });
      return;
    }
    target.element.scrollIntoView({ block: "nearest", inline: "nearest" });
    // Stepping the board is a walk like the session list's: the keyboard stays where it is.
    withoutSessionComposerFocus(() => openCard(target, target.occurrence));
  };

  // While the drawer is open, the shell's Previous/Next session shortcut steps the board.
  const cycle = useEffectEvent(step);
  useEffect(() => {
    if (!open) return undefined;
    return claimSessionBoardDrawerCycle(windowId, direction => cycle(direction));
  }, [open, windowId]);

  // A lifecycle close (archive, delete) can land after the session's own menus and dialogs
  // settle, so focus moves explicitly once the drawer is gone.
  useEffect(() => {
    openRef.current = open;
    const pending = pendingCardRef.current;
    pendingCardRef.current = null;
    if (open) {
      occurrenceRef.current = pending?.id === sessionKey ? pending.occurrence : null;
      shownRef.current = sessionKey;
      return;
    }
    landFocus(boardRef, landingRef);
  }, [open, sessionKey]);

  return {
    boardRef,
    close,
    step,
    openCard,
    /** Focus on close: the card a lifecycle close chose, else the card of the drawer's session. */
    returnFocus: () =>
      cardFocusTarget(
        boardRef.current,
        landingRef.current?.id ?? sessionKey,
        landingRef.current?.occurrence ?? occurrenceRef.current
      ),
    /** Archive, Later or delete of the drawer's session, from the drawer or a card: close and land below. */
    onSessionRemoved: (
      session: { id: string; computerId?: ComputerId },
      action: SessionListRemoval
    ) => {
      const removedKey = sessionOwnerKeyFor(session);
      if (removedKey !== shownRef.current) return;
      const requested = requestedLandingRef.current;
      requestedLandingRef.current = null;
      landingRef.current = firstOnBoard(
        boardRef.current,
        requested?.sessionId === removedKey
          ? requested.candidates
          : successorCandidates(boardRef.current, removedKey, occurrenceRef.current)
      );
      // Later closes the drawer here; an archive or delete retires this window's session, which
      // closes the drawer with it — possibly already, in which case focus moves now.
      if (!openRef.current) landFocus(boardRef, landingRef);
      else if (action === "later") close();
    },
    /** The card verbs, remembering where focus lands should they remove the drawer's session. */
    withLanding: (actions: SessionLifecycleActionHandlers): SessionLifecycleActionHandlers => {
      /** A single or bulk archive/delete holding the drawer's session lands past all of them. */
      const remember = (sessions: readonly { id: string; computerId?: ComputerId }[]) => {
        if (
          sessionKey === null ||
          !sessions.some(session => sessionOwnerKeyFor(session) === sessionKey)
        )
          return;
        requestedLandingRef.current = {
          sessionId: sessionKey,
          candidates: successorCandidates(
            boardRef.current,
            sessionKey,
            occurrenceRef.current,
            new Set(sessions.map(session => sessionOwnerKeyFor(session)))
          ),
        };
      };
      // A host busy with another lifecycle action declines a batch: remember nothing for it.
      const rememberBatch = (sessions: readonly { id: string; computerId?: ComputerId }[]) => {
        if (actions.pendingAction === null) remember(sessions);
      };
      const { onArchiveMany, onDeleteMany, onMoveToLater, onMoveToLaterMany } = actions;
      return {
        ...actions,
        onArchive: session => {
          remember([session]);
          actions.onArchive(session);
        },
        onDelete: session => {
          remember([session]);
          actions.onDelete(session);
        },
        onMoveToLater: onMoveToLater
          ? session => {
              remember([session]);
              onMoveToLater(session);
            }
          : undefined,
        onMoveToLaterMany: onMoveToLaterMany
          ? sessions => {
              rememberBatch(sessions);
              onMoveToLaterMany(sessions);
            }
          : undefined,
        onArchiveMany: onArchiveMany
          ? sessions => {
              rememberBatch(sessions);
              onArchiveMany(sessions);
            }
          : undefined,
        onDeleteMany: onDeleteMany
          ? (sessions, onSelectionChange) => {
              rememberBatch(sessions);
              onDeleteMany(sessions, onSelectionChange);
            }
          : undefined,
      };
    },
    /**
     * A click on the empty board closes the drawer — not a drag that ends there, not a press
     * on a card or control, and never while the composer holds unsent input.
     */
    boardPointerHandlers: {
      onPointerDown: (event: PointerEvent<HTMLElement>) => {
        pressRef.current = null;
        if (!open || event.button !== 0 || onScrollbar(event)) return;
        const control =
          event.target instanceof Element ? event.target.closest(INTERACTIVE_SELECTOR) : null;
        if (control && event.currentTarget.contains(control)) return;
        pressRef.current = { target: event.target, x: event.clientX, y: event.clientY };
      },
      onPointerUp: (event: PointerEvent<HTMLElement>) => {
        const press = pressRef.current;
        pressRef.current = null;
        if (!press || press.target !== event.target || sessionId === null) return;
        if (Math.hypot(event.clientX - press.x, event.clientY - press.y) > CLICK_SLOP_PX) return;
        if (sessionHasUnsentInput(sessionId, computerId)) return;
        close();
      },
    },
  };
}
