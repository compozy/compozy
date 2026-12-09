/**
 * S8 Messages screen composed inside the real CompozyOS shell (`SwarmWindow`),
 * `SwarmPanel` (44 px condensed header with in-place expand), single-row `MessagesToolbar`,
 * `@tanstack/react-virtual` feed (`useVirtualFeed`), right-edge `MessageTrailRail`,
 * and `FeedComposer`.
 */
import { useState } from "react";

import { toast } from "@compozy/ui";

import { FeedComposer } from "../swarm-shared/feed-composer";
import {
  useMessagesFeedState,
  type MessagesKindFilter,
} from "../swarm-shared/hooks/use-messages-feed-state";
import { useVirtualFeed } from "../swarm-shared/hooks/use-virtual-feed";
import { MessageTrailRail } from "../swarm-shared/message-trail-rail";
import type { SwarmMessage, SwarmSnapshot } from "../swarm-shared/model";
import { SwarmPanel } from "../swarm-shared/swarm-panel";
import type { SwarmRailPreset } from "../swarm-shared/swarm-rail";
import { SwarmWindow } from "../swarm-shared/swarm-window";
import {
  ActiveFilterBar,
  CitationJumpBanner,
  JumpToNewestButton,
  MessagesEmptyState,
  MessagesViewport,
} from "./messages-feed-parts";
import { MessagesToolbar } from "./messages-toolbar";

export interface MessagesPreset {
  swarm: SwarmSnapshot;
  messages: readonly SwarmMessage[];
  earlierMessages?: readonly SwarmMessage[];
  unreadFromSeq?: number;
  initialMemberFilter?: string | null;
  initialKindFilter?: MessagesKindFilter;
  initialSearch?: string;
  initialFocusKey?: string | null;
  initialAlign?: "start" | "center" | "end";
  initialAtTop?: boolean;
  initialScrolledUp?: boolean;
  initialNewCount?: number;
  initialMarkedSeq?: number | null;
  initialFlashSeq?: number | null;
  initialDraft?: string;
  defaultMentionMenuOpen?: boolean;
  stoppedMembers?: readonly string[];
  railPreset?: SwarmRailPreset;
}

const KIND_BANNER_LABEL: Partial<Record<MessagesKindFilter, string>> = {
  mentions_me: "Mentions me",
  blocked: "Blocked",
  done: "Done",
  error: "Errors",
};

/** Initial row height guess for the virtualizer before a row is measured. */
function estimateMessageHeight(msg: SwarmMessage): number {
  if (msg.kind === "system") return 34;
  if (msg.text.length > 2000) return 245;
  if (msg.captures && msg.captures.length > 0) return 148;
  if (msg.replyTo) return 118;
  return 78;
}

/** A finished swarm keeps its state; a live swarm reflects the operator's pause toggle. */
function effectiveSwarmFor(swarm: SwarmSnapshot, paused: boolean): SwarmSnapshot {
  if (swarm.state === "finished") return swarm;
  return {
    ...swarm,
    state: paused ? "paused" : "open",
    pauseCause: paused ? (swarm.pauseCause ?? "operator") : undefined,
  };
}

/** Filter summary shown above the feed, or null while a search query owns the view. */
function activeFilterLabel(
  focusedMember: string | null,
  kindFilter: MessagesKindFilter,
  searchQuery: string
): string | null {
  if (searchQuery.trim().length > 0) return null;
  const parts = [focusedMember ? `@${focusedMember}` : null, KIND_BANNER_LABEL[kindFilter]];
  const label = parts.filter(Boolean).join(" · ");
  return label.length > 0 ? label : null;
}

export function MessagesScreen({ preset }: { preset: MessagesPreset }) {
  const [panelOpen, setPanelOpen] = useState(true);

  const {
    messages,
    visibleMessages,
    earlierCount,
    bySeq,
    paused,
    focusedMember,
    kindFilter,
    searchQuery,
    hasActiveFilter,
    matchCount,
    focusedMatchCount,
    unreadFromSeq,
    unreadCount,
    markedSeq,
    flashingSeq,
    liveMembers,
    mentionCandidates,
    setKindFilter,
    setSearchQuery,
    toggleMemberFilter,
    clearFilters,
    loadOlder,
    togglePaused,
    markCited,
    clearMark,
    clearUnread,
    sendMessage,
  } = useMessagesFeedState({
    swarm: preset.swarm,
    initialMessages: preset.messages,
    earlierMessages: preset.earlierMessages,
    initialUnreadFromSeq: preset.unreadFromSeq,
    initialMemberFilter: preset.initialMemberFilter,
    initialKindFilter: preset.initialKindFilter,
    initialSearch: preset.initialSearch,
    initialMarkedSeq: preset.initialMarkedSeq,
    initialFlashSeq: preset.initialFlashSeq,
    stoppedMembers: preset.stoppedMembers,
  });

  const {
    scrollRef,
    virtualizer,
    virtualItems,
    totalSize,
    visibleKeys,
    activeKey,
    isAtEnd,
    newBelowCount,
    scrollToKey,
    scrollToBottom,
    handleScroll,
  } = useVirtualFeed({
    items: visibleMessages,
    getKey: item => item.id,
    estimateSize: estimateMessageHeight,
    initialScrolledUp: preset.initialScrolledUp,
    initialFocusKey: preset.initialFocusKey,
    initialAlign: preset.initialAlign,
    initialAtTop: preset.initialAtTop,
    initialNewCount: preset.initialNewCount,
  });

  const handleJumpToSeq = (seq: number) => {
    const key = `msg-${seq}`;
    if (!scrollToKey(key, "center")) {
      loadOlder();
      clearFilters();
      requestAnimationFrame(() => scrollToKey(key, "center"));
    }
    markCited(seq);
  };

  const handleJumpToKey = (key: string) => {
    scrollToKey(key, "center");
    const seq = Number(key.replace("msg-", ""));
    if (Number.isFinite(seq)) markCited(seq);
  };

  const handleJumpToNewest = () => {
    scrollToBottom();
    clearUnread();
  };

  const effectiveSwarm = effectiveSwarmFor(preset.swarm, paused);
  const isFinished = effectiveSwarm.state === "finished";
  const noMessages = messages.length === 0 && earlierCount === 0 && !hasActiveFilter;
  const filterLabel = activeFilterLabel(focusedMember, kindFilter, searchQuery);

  const panel = (
    <SwarmPanel
      footer={
        isFinished ? undefined : (
          <FeedComposer
            candidates={mentionCandidates}
            defaultMenuOpen={preset.defaultMentionMenuOpen}
            initialDraft={preset.initialDraft}
            onSend={sendMessage}
            paused={paused}
          />
        )
      }
      headerProps={{
        onMessageEveryone: () => toast.message("Composer ready to message everyone."),
        onPauseToggle: isFinished ? undefined : togglePaused,
        onSelectMember: member => toggleMemberFilter(member.name),
      }}
      onClose={() => setPanelOpen(false)}
      scrollBody={false}
      swarm={effectiveSwarm}
      tab="messages"
      unreadMessages={unreadCount}
    >
      <div className="flex min-h-0 flex-1 flex-col">
        {noMessages ? null : (
          <MessagesToolbar
            focusedMatchCount={focusedMatchCount}
            focusedMember={focusedMember}
            kindFilter={kindFilter}
            matchCount={matchCount}
            members={liveMembers}
            onSearchChange={setSearchQuery}
            onSelectKind={setKindFilter}
            onSelectMember={toggleMemberFilter}
            searchQuery={searchQuery}
          />
        )}

        {filterLabel ? (
          <ActiveFilterBar label={filterLabel} matchCount={matchCount} onClear={clearFilters} />
        ) : null}

        {markedSeq === null ? null : (
          <CitationJumpBanner
            markedSeq={markedSeq}
            onClear={clearMark}
            onLatest={handleJumpToNewest}
          />
        )}

        {visibleMessages.length === 0 ? (
          <MessagesEmptyState noMessages={noMessages} onClearFilters={clearFilters} />
        ) : (
          <div className="relative flex min-h-0 flex-1">
            <MessagesViewport
              bySeq={bySeq}
              earlierCount={earlierCount}
              flashingSeq={flashingSeq}
              markedSeq={markedSeq}
              measureElement={virtualizer.measureElement}
              messages={visibleMessages}
              onClearUnread={clearUnread}
              onJumpToSeq={handleJumpToSeq}
              onLoadOlder={loadOlder}
              onScroll={handleScroll}
              onSelectMember={toggleMemberFilter}
              scrollRef={scrollRef}
              searchQuery={searchQuery}
              totalSize={totalSize}
              unreadCount={unreadCount}
              unreadFromSeq={unreadFromSeq}
              virtualItems={virtualItems}
            />
            {!isAtEnd && newBelowCount > 0 ? (
              <JumpToNewestButton count={newBelowCount} onJump={handleJumpToNewest} />
            ) : null}
            <MessageTrailRail
              activeKey={activeKey}
              messages={visibleMessages}
              onJump={handleJumpToKey}
              unreadFromSeq={unreadFromSeq}
              visibleKeys={visibleKeys}
            />
          </div>
        )}
      </div>
    </SwarmPanel>
  );

  return (
    <SwarmWindow
      onPanelOpenChange={setPanelOpen}
      panel={panel}
      panelOpen={panelOpen}
      railPreset={preset.railPreset ?? "folded"}
      swarm={effectiveSwarm}
    />
  );
}
