import { nextTranscriptPageParam } from "@compozy/client-core";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_chat";
import type { Dispatch, RefObject, SetStateAction } from "react";

import type { SessionWindowDrawerStore } from "@/systems/session/contexts/session-window-drawer-store";
import type { AgentMessageIndex } from "@/systems/session/lib/agent-message-types";
import { findShortcutSeed, isSequenceLoaded } from "@/systems/session/lib/session-navigation";
import {
  findMatchSource,
  landingMessageId,
  type SessionSequenceIndex,
} from "@/systems/session/lib/session-navigation-transcript";
import type { SessionTranscriptData } from "@/systems/session/lib/session-transcript-query";
import type { SessionTranscriptSearchMatch } from "@/systems/session/types";

import type { SessionNavigationReveal } from "./hooks/session-navigation-target-context";
import { locateMarkAnchor } from "./hooks/thread-scroll-landing";
import type { SessionNavigationHostOptions } from "./hooks/use-session-navigation-host";
import { locateFindTarget } from "./session-find-ranges";
import {
  clearDrawerFindNeedles,
  findHiddenAgentMessage,
} from "./session-navigation-agent-messages";

/*
 * One jump of the navigation host, from a start sequence to a row under the reader's eyes: load
 * older history until the entry is there, then open its disclosures and scroll to it.
 */

/** A landed row rests this far under the viewport's top edge (S6/S8 artboards). */
export const NAVIGATION_LANDING_OFFSET_PX = 16;
/** Matched content deep inside a message lands lower, with a line or two of its row above it. */
export const NAVIGATION_CONTENT_OFFSET_PX = 48;
/** Bound on pages one jump may pull before giving up on an unreachable cursor. */
const NAVIGATION_LOAD_OLDER_MAX_PAGES = 500;
const EMPTY_RELEASED: ReadonlySet<string> = new Set();
const OS_WINDOW_SELECTOR = '[data-slot="os-window-surface"]';
const COMPOSER_INPUT_SELECTOR = '[data-testid="composer-input"]';
const COMPOSER_EDITABLE_SELECTOR = `${COMPOSER_INPUT_SELECTOR} [contenteditable="true"]`;
const THREAD_ROOT_SELECTOR = "[data-thread-root]";

/** ⌘F belongs to the focused session window; outside the OS shell the viewport is the only one. */
export function findShortcutScoped(viewport: HTMLElement): boolean {
  const frame = viewport.closest(OS_WINDOW_SELECTOR);
  return frame === null || frame.hasAttribute("data-focused");
}

export function seedFromSelection(viewport: HTMLElement): string {
  const selection = window.getSelection();
  if (!selection || selection.isCollapsed) return "";
  const root = viewport.closest(THREAD_ROOT_SELECTOR) ?? viewport;
  const anchor = selection.anchorNode;
  if (!anchor || !root.contains(anchor)) return "";
  return findShortcutSeed(selection.toString());
}

export function focusThreadComposer(viewport: HTMLElement | null): void {
  const root = viewport?.closest(THREAD_ROOT_SELECTOR);
  const editable =
    root?.querySelector<HTMLElement>(COMPOSER_EDITABLE_SELECTOR) ??
    root?.querySelector<HTMLElement>(COMPOSER_INPUT_SELECTOR);
  editable?.focus();
}

function nextFrame(): Promise<void> {
  return new Promise(resolve => requestAnimationFrame(() => resolve()));
}

export interface NavigationLiveState {
  agentMessages: AgentMessageIndex | null;
  drawerStore: SessionWindowDrawerStore | null;
  matches: readonly SessionTranscriptSearchMatch[];
  /** The texts that Find marks; a jump lands on the first of them in the matched part. */
  needles: readonly string[];
  readVisibleMessageIds: SessionNavigationHostOptions["readVisibleMessageIds"];
  scrollToMessage: SessionNavigationHostOptions["scrollToMessage"];
}

interface NavigationHistoryLoader {
  readIndex: () => SessionSequenceIndex;
  readData: () => SessionTranscriptData | undefined;
  fetchNextPage: () => Promise<{ isError: boolean; error: unknown }>;
  setJumpActive: Dispatch<SetStateAction<boolean>>;
}

interface TrailJump {
  readIndex: () => SessionSequenceIndex;
  loadOlderUntil: (sequence: number) => Promise<boolean>;
  jumpToSequence: (sequence: number) => Promise<void>;
}

interface NavigationLanding {
  isCurrent: () => boolean;
  loadDetails: (sequence: number, partIndex: number, callId: string) => Promise<void>;
  onAgentMessageLanded?: (itemKey: string | null) => void;
  readIndex: () => SessionSequenceIndex;
  latest: RefObject<NavigationLiveState>;
  setJumpActive: Dispatch<SetStateAction<boolean>>;
  setReveal: Dispatch<SetStateAction<SessionNavigationReveal | null>>;
  setReleased: Dispatch<SetStateAction<ReadonlySet<string>>>;
}

/** Pulls older pages until the entry at `sequence` is loaded; `false` when history ran out first. */
export async function loadNavigationHistory(
  sequence: number,
  { readIndex, readData, fetchNextPage, setJumpActive }: NavigationHistoryLoader
): Promise<boolean> {
  setJumpActive(true);
  let reached = false;
  try {
    for (let pages = 0; pages < NAVIGATION_LOAD_OLDER_MAX_PAGES; pages += 1) {
      const current = readIndex();
      if (isSequenceLoaded(current.range, sequence)) {
        reached = true;
        return true;
      }
      const data = readData();
      const lastPage = data?.pages[data.pages.length - 1];
      if (!lastPage || nextTranscriptPageParam(lastPage) === undefined) return false;
      const result = await fetchNextPage();
      if (result.isError) throw result.error;
      const after = readIndex();
      const progressed =
        after.range !== null && (current.range === null || after.range.from < current.range.from);
      if (!progressed) return false;
    }
    return false;
  } finally {
    // The landing keeps the pin; a failed load releases it here.
    if (!reached) setJumpActive(false);
  }
}

/**
 * Opens what hides the entry and scrolls to it. The reveal names the exact part the daemon matched
 * (`part_index`/`field`) when the match carries one; a match without a source (older daemon) names
 * the turn only, which opens its fold and claims nothing about a part.
 */
export async function landNavigationSequence(
  sequence: number,
  {
    readIndex,
    latest,
    onAgentMessageLanded,
    setJumpActive,
    setReveal,
    setReleased,
    isCurrent,
    loadDetails,
  }: NavigationLanding
): Promise<void> {
  setJumpActive(true);
  try {
    const current = readIndex();
    const entry = current.bySequence.get(sequence);
    const match = latest.current.matches.find(candidate => candidate.sequence === sequence);
    const source = match ? findMatchSource(match, entry) : null;
    const landing = landingMessageId(current, sequence);
    if (landing === null)
      throw new Error(
        m.web_chat_that_part_of_the_history_is_not_loaded({}, { locale: getLocale() })
      );
    const initialAgentTarget =
      entry && latest.current.agentMessages && latest.current.drawerStore
        ? findHiddenAgentMessage(latest.current.agentMessages, entry, source)
        : null;
    let partIndex: number | null = null;
    if (entry && !initialAgentTarget) {
      partIndex = source?.partIndex ?? null;
      setReveal(previous => ({
        field: source?.field ?? null,
        key: (previous?.key ?? 0) + 1,
        messageId: entry.messageId,
        opensBody: source?.opensBody ?? false,
        partIndex,
        toolCallId: source?.toolCallId ?? null,
        turnId: match?.turn_id ?? entry.turnId,
      }));
      setReleased(EMPTY_RELEASED);
    }
    // A virtual row may not exist yet. Start the same query as the card before
    // the landing so that its first measured frame contains the matched field.
    if (!initialAgentTarget && source?.toolCallId && source.opensBody) {
      await loadDetails(sequence, source.partIndex, source.toolCallId);
      if (!isCurrent()) return;
    }
    // Rows for a page that just landed, the updated agent-message index, and the
    // disclosures the reveal opens commit on the next frames; the landing loop
    // keeps waiting for them too.
    await nextFrame();
    await nextFrame();
    if (!isCurrent()) return;
    const { agentMessages, drawerStore, needles } = latest.current;
    const agentTarget =
      initialAgentTarget ??
      (entry && agentMessages && drawerStore
        ? findHiddenAgentMessage(agentMessages, entry, source)
        : null);
    if (agentTarget && drawerStore) {
      if (!initialAgentTarget) setReveal(null);
      onAgentMessageLanded?.(agentTarget.item.key);
      drawerStore.trigger.messagesShown({
        itemKey: agentTarget.item.key,
        ring: true,
        ...(needles.length > 0 ? { needles } : {}),
      });
      // Bring the lit mark into view when its anchor row can scroll, locating the exact mark
      // inside a tall host message without stealing focus or failing if unmeasured.
      if (agentTarget.anchorMessageId) {
        await latest.current.scrollToMessage(
          agentTarget.anchorMessageId,
          NAVIGATION_LANDING_OFFSET_PX,
          row => locateMarkAnchor(row, agentTarget.mark.anchor)
        );
      }
      return;
    }
    onAgentMessageLanded?.(null);
    clearDrawerFindNeedles(drawerStore);
    const landed = await latest.current.scrollToMessage(
      landing,
      partIndex === null ? NAVIGATION_LANDING_OFFSET_PX : NAVIGATION_CONTENT_OFFSET_PX,
      row => locateFindTarget(row, partIndex, needles)
    );
    if (isCurrent() && !landed)
      throw new Error(m.web_chat_that_message_did_not_come_into_view({}, { locale: getLocale() }));
  } finally {
    if (isCurrent()) setJumpActive(false);
  }
}

/** A jump from the trail: loads older pages while the message is missing, then lands on it. */
export async function jumpToTrailSequence(
  sequence: number,
  { readIndex, loadOlderUntil, jumpToSequence }: TrailJump
): Promise<void> {
  try {
    const loaded =
      isSequenceLoaded(readIndex().range, sequence) || (await loadOlderUntil(sequence));
    if (loaded) await jumpToSequence(sequence);
  } catch (error) {
    console.error("Failed to jump to the message", error);
  }
}
