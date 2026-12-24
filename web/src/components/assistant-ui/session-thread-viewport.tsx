import { useLocale } from "@compozy/i18n/react";
import { type ComponentPropsWithoutRef, type ReactNode, useRef } from "react";

import { cn } from "@/lib/utils";

import { SessionNavigationTargetContext } from "./hooks/session-navigation-target-context";
import { useThreadViewport } from "./hooks/use-thread-viewport";
import { ScrollToBottomPill } from "./scroll-to-bottom-pill";
import { NAVIGATION_LANDING_OFFSET_PX } from "./session-navigation-jump";
import { ThreadContentRail, type SessionThreadContentInset } from "./session-thread-content-rail";
import { ThreadMessages } from "./session-thread-messages";
import { SessionFindBar } from "@/systems/session/components/session-find-bar";
import { SessionMessageTrail } from "@/systems/session/components/session-message-trail";
import { findMatchSender, TRAIL_MIN_ENTRIES } from "@/systems/session/lib/session-navigation";
import { useSessionTranscriptOutline } from "@/systems/session/hooks/use-session-navigation";
import type { SessionFailurePayload, SessionState } from "@/systems/session";

type ThreadViewportProps = ComponentPropsWithoutRef<"div">;

/**
 * The transcript scroller: renders the thread rows inside the shared content
 * rail, keeps the reader anchored while older history loads above, floats the
 * scroll-to-bottom pill over its own edge, and hosts navigation (S8/S9): the
 * find bar docked above the scroller, the message trail on its right edge, and
 * both jumps landing through the one scroll owner.
 */
export function ThreadViewport({
  agentName,
  sessionId,
  isSessionRunning,
  contentInset,
  sessionState,
  failure,
  startupFailed,
  messageTrail = true,
  emptyState,
  className,
  ...props
}: ThreadViewportProps & {
  agentName: string;
  sessionId: string;
  isSessionRunning: boolean;
  contentInset: SessionThreadContentInset;
  sessionState?: SessionState;
  failure?: SessionFailurePayload | null;
  startupFailed: boolean;
  /** Off for an always-on agent's main: the trail and its outline read never mount. */
  messageTrail?: boolean;
  /** Optional empty-state content for zero-message sessions (e.g. always-on kickoff). */
  emptyState?: ReactNode;
}) {
  const locale = useLocale();
  const viewportRef = useRef<HTMLDivElement | null>(null);
  const contentRef = useRef<HTMLDivElement | null>(null);
  const {
    loadOlderWithAnchor,
    messageCount,
    navigation,
    scroll,
    showLoadOlder,
    transcript,
    workspaceId,
  } = useThreadViewport({ contentRef, isSessionRunning, sessionId, viewportRef });
  const trailEnabled = messageTrail && Boolean(workspaceId) && navigation.trail.enabled;
  // Reads the trail's own cached outline: the gutter opens only when the trail
  // actually renders, so short sessions keep a centred transcript. Find names the
  // sender of a message from it, also in a pane that is too narrow for the trail.
  const outline = useSessionTranscriptOutline({
    workspaceId: workspaceId ?? "",
    sessionId,
    enabled: trailEnabled || (messageTrail && Boolean(workspaceId) && navigation.findOpen),
  });
  const trailVisible = trailEnabled && (outline.data?.entries.length ?? 0) >= TRAIL_MIN_ENTRIES;

  return (
    <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
      {navigation.findOpen ? (
        <SessionFindBar
          agentName={agentName}
          find={navigation.find}
          focusKey={navigation.findFocusKey}
          isSequenceFolded={navigation.isSequenceFolded}
          onClose={navigation.closeFind}
          resolveMatchSegments={navigation.resolveMatchSegments}
          resolveMatchSender={match =>
            findMatchSender(outline.data?.entries, match.sequence, locale)
          }
          resolveMatchTime={navigation.resolveMatchTime}
        />
      ) : null}
      <div className="relative flex min-h-0 min-w-0 flex-1">
        <div
          {...props}
          ref={viewportRef}
          className={cn(
            "min-h-0 min-w-0 flex-1 overflow-y-auto focus-visible:shadow-focus-inset focus-visible:outline-none",
            className
          )}
          data-testid="chat-view"
          // The transcript text a selection can quote into a side chat (S6).
          data-session-transcript=""
          // `SCROLL_OWNER_ATTRIBUTE`: the transcript keeps its own reading position across a
          // hidden pane (`useThreadScrollResume`), and the pane host leaves it alone.
          data-scroll-owner=""
        >
          <ThreadContentRail
            ref={contentRef}
            inset={contentInset}
            className={cn("min-h-full", trailVisible && "pr-12")}
          >
            <SessionNavigationTargetContext.Provider value={navigation.target}>
              <ThreadMessages
                agentName={agentName}
                sessionId={sessionId}
                isSessionRunning={isSessionRunning}
                messageCount={messageCount}
                transcriptStatus={transcript.status}
                transcriptError={transcript.error}
                retryTranscript={transcript.retry}
                transcriptMessages={transcript.messages}
                measureVirtualElement={scroll.measureVirtualElement}
                virtualItems={scroll.virtualItems}
                virtualTotalSize={scroll.virtualTotalSize}
                leadingItemCount={scroll.leadingItemCount}
                showLoadOlder={showLoadOlder}
                isFetchingOlder={transcript.isFetchingOlder}
                loadOlder={loadOlderWithAnchor}
                sessionState={sessionState}
                failure={failure}
                startupFailed={startupFailed}
                emptyState={emptyState}
                onJumpToMessage={threadMessageId => {
                  void scroll.scrollToMessage(threadMessageId, NAVIGATION_LANDING_OFFSET_PX);
                }}
              />
            </SessionNavigationTargetContext.Provider>
          </ThreadContentRail>
        </div>
        {/* right-4 clears a classic 15px scrollbar; pr-12 keeps text off the 28px rail beside it. */}
        {trailEnabled && workspaceId ? (
          <SessionMessageTrail
            className="absolute top-1/2 right-4 z-10 -translate-y-1/2"
            onJumpToSequence={navigation.trail.onJumpToSequence}
            paneHeightPx={navigation.trail.paneHeightPx}
            refreshKey={navigation.refreshKey}
            sessionId={sessionId}
            viewportTopSequence={navigation.trail.viewportTopSequence}
            visibleRange={navigation.trail.visibleRange}
            workspaceId={workspaceId}
          />
        ) : null}
        <ScrollToBottomPill visible={scroll.showScrollToBottom} onClick={scroll.scrollToEnd} />
      </div>
    </div>
  );
}
