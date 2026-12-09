/**
 * S8 Messages screen composed inside the real CompozyOS shell (`SwarmWindow`),
 * `SwarmPanel` (44 px condensed header with in-place expand), single-row `MessagesToolbar`,
 * `@tanstack/react-virtual` feed (`useVirtualFeed`), right-edge `MessageTrailRail`,
 * and `FeedComposer`.
 */
import { ArrowDown, ChevronUp, MessageSquare, SearchX, X } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Empty, cn, toast } from "@compozy/ui";

import { FeedComposer } from "../swarm-shared/feed-composer";
import { FeedMessageRow } from "../swarm-shared/feed-message-row";
import {
  useMessagesFeedState,
  type MessagesKindFilter,
} from "../swarm-shared/hooks/use-messages-feed-state";
import { useVirtualFeed } from "../swarm-shared/hooks/use-virtual-feed";
import { MessageTrailRail } from "../swarm-shared/message-trail-rail";
import type { SwarmMessage, SwarmSnapshot } from "../swarm-shared/model";
import { SwarmPanel } from "../swarm-shared/swarm-panel";
import type { SwarmRailPreset } from "../swarm-shared/swarm-rail";
import { dayDividerLabel, dayKeyForIso } from "../swarm-shared/swarm-time";
import { SwarmWindow } from "../swarm-shared/swarm-window";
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

const RUN_GAP_MS = 5 * 60 * 1000;

function sameRecipients(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) return false;
  return a.every((name, idx) => name === b[idx]);
}

function isSameAuthorRun(prev: SwarmMessage | undefined, curr: SwarmMessage): boolean {
  if (!prev) return false;
  if (prev.kind === "system" || curr.kind === "system") return false;
  if (prev.author.name !== curr.author.name || prev.author.kind !== curr.author.kind) return false;
  return Math.abs(Date.parse(curr.time) - Date.parse(prev.time)) <= RUN_GAP_MS;
}

function estimateMessageHeight(msg: SwarmMessage): number {
  if (msg.kind === "system") return 34;
  if (msg.text.length > 2000) return 245;
  if (msg.captures && msg.captures.length > 0) return 148;
  if (msg.replyTo) return 118;
  return 78;
}

export function MessagesScreen({ preset }: { preset: MessagesPreset }) {
  const [panelOpen, setPanelOpen] = useState(true);

  const feed = useMessagesFeedState({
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

  const virtual = useVirtualFeed({
    items: feed.visibleMessages,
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
    const jumped = virtual.scrollToKey(key, "center");
    if (!jumped) {
      feed.loadOlder();
      feed.clearFilters();
      requestAnimationFrame(() => virtual.scrollToKey(key, "center"));
    }
    feed.markCited(seq);
  };

  const handleJumpToKey = (key: string) => {
    virtual.scrollToKey(key, "center");
    const seq = Number(key.replace("msg-", ""));
    if (Number.isFinite(seq)) feed.markCited(seq);
  };

  const handleJumpToNewest = () => {
    virtual.scrollToBottom();
    feed.clearUnread();
  };

  const effectiveSwarm: SwarmSnapshot =
    preset.swarm.state === "finished"
      ? preset.swarm
      : {
          ...preset.swarm,
          state: feed.paused ? "paused" : "open",
          pauseCause: feed.paused ? (preset.swarm.pauseCause ?? "operator") : undefined,
        };
  const showToolbar =
    feed.messages.length > 0 || feed.earlierCount > 0 || feed.hasActiveFilter;
  const isFinished = effectiveSwarm.state === "finished";
  const kindBannerLabel =
    feed.kindFilter === "mentions_me"
      ? "Mentions me"
      : feed.kindFilter === "blocked"
        ? "Blocked"
        : feed.kindFilter === "done"
          ? "Done"
          : feed.kindFilter === "error"
            ? "Errors"
            : null;
  const activeFilterParts = [
    feed.focusedMember ? `@${feed.focusedMember}` : null,
    kindBannerLabel,
  ].filter(Boolean);
  const showActiveFilterBar = activeFilterParts.length > 0 && feed.searchQuery.trim().length === 0;

  const panel = (
    <SwarmPanel
      footer={
        isFinished ? undefined : (
          <FeedComposer
            candidates={feed.mentionCandidates}
            defaultMenuOpen={preset.defaultMentionMenuOpen}
            initialDraft={preset.initialDraft}
            onSend={feed.sendMessage}
            paused={feed.paused}
          />
        )
      }
      headerProps={{
        onMessageEveryone: () => toast("Composer ready to message everyone."),
        onPauseToggle: isFinished ? undefined : feed.togglePaused,
        onSelectMember: member => feed.toggleMemberFilter(member.name),
      }}
      onClose={() => setPanelOpen(false)}
      scrollBody={false}
      swarm={effectiveSwarm}
      tab="messages"
      unreadMessages={feed.unreadCount}
    >
      <div className="flex min-h-0 flex-1 flex-col">
        {showToolbar ? (
          <MessagesToolbar
            focusedMatchCount={feed.focusedMatchCount}
            focusedMember={feed.focusedMember}
            kindFilter={feed.kindFilter}
            matchCount={feed.matchCount}
            members={feed.liveMembers}
            onSearchChange={feed.setSearchQuery}
            onSelectKind={feed.setKindFilter}
            onSelectMember={feed.toggleMemberFilter}
            searchQuery={feed.searchQuery}
          />
        ) : null}

        {showActiveFilterBar ? (
          <div
            className="flex shrink-0 items-center justify-between gap-2 border-b border-line bg-surface-2/60 px-3 py-1 text-micro text-muted-foreground"
            data-testid="messages-active-filter-bar"
          >
            <span className="truncate tabular-nums">
              Showing <span className="font-medium text-fg-strong">{activeFilterParts.join(" · ")}</span>
              {" · "}
              {feed.matchCount === 1 ? "1 message" : `${feed.matchCount} messages`}
            </span>
            <Button
              onClick={feed.clearFilters}
              size="xs"
              type="button"
              variant="quiet"
            >
              Clear
            </Button>
          </div>
        ) : null}

        {feed.markedSeq !== null ? (
          <div
            className="flex shrink-0 items-center justify-between gap-2 border-b border-line bg-surface-2 px-3 py-1.5 text-micro text-muted-foreground"
            data-testid="citation-jump-banner"
          >
            <span>
              Marked message{" "}
              <span className="font-mono font-medium text-fg-strong">#{feed.markedSeq}</span>
            </span>
            <div className="flex items-center gap-1">
              <Button onClick={handleJumpToNewest} size="xs" type="button" variant="quiet">
                Latest
              </Button>
              <Button
                aria-label="Clear marked message"
                onClick={feed.clearMark}
                size="icon-xs"
                type="button"
                variant="quiet"
              >
                <X aria-hidden="true" className="size-3" />
              </Button>
            </div>
          </div>
        ) : null}

        {feed.messages.length === 0 && feed.earlierCount === 0 && !feed.hasActiveFilter ? (
          <div className="flex min-h-0 flex-1 items-center justify-center p-6">
            <Empty
              data-testid="messages-empty"
              description="Members post here once they start."
              icon={MessageSquare}
              size="compact"
              title="No messages yet."
            />
          </div>
        ) : feed.visibleMessages.length === 0 ? (
          <div className="flex min-h-0 flex-1 items-center justify-center p-6">
            <Empty
              action={
                <Button onClick={feed.clearFilters} size="sm" type="button" variant="secondary">
                  Clear filters
                </Button>
              }
              data-testid="messages-no-match"
              description="Try a different member, kind, or search word."
              icon={SearchX}
              size="compact"
              title="Nothing matches"
            />
          </div>
        ) : (
          <div className="relative flex min-h-0 flex-1">
            <div
              className="min-h-0 flex-1 overflow-y-auto px-3 py-2"
              data-testid="messages-scroll-viewport"
              onScroll={virtual.handleScroll}
              ref={virtual.scrollRef}
            >
              {feed.earlierCount > 0 ? (
                <div className="mb-2 flex justify-center">
                  <Button
                    data-testid="messages-load-older"
                    onClick={feed.loadOlder}
                    size="xs"
                    type="button"
                    variant="secondary"
                  >
                    <ChevronUp aria-hidden="true" className="size-3.5" />
                    Load older ({feed.earlierCount} earlier)
                  </Button>
                </div>
              ) : null}

              <div className="relative w-full" style={{ height: virtual.totalSize }}>
                {virtual.virtualItems.map(vItem => {
                  const msg = feed.visibleMessages[vItem.index];
                  if (!msg) return null;
                  const prev = vItem.index > 0 ? feed.visibleMessages[vItem.index - 1] : undefined;
                  const dayChanged =
                    vItem.index === 0 || (prev ? dayKeyForIso(prev.time) !== dayKeyForIso(msg.time) : false);
                  const showUnreadDivider =
                    feed.unreadFromSeq !== undefined && msg.seq === feed.unreadFromSeq;
                  const continued = !dayChanged && !showUnreadDivider && isSameAuthorRun(prev, msg);
                  const sameRecipientsAsPrev =
                    continued && prev !== undefined && sameRecipients(prev.recipients, msg.recipients);
                  const separated = Boolean(prev) && !dayChanged && !showUnreadDivider && !continued;
                  const quoted =
                    msg.replyTo !== undefined ? feed.bySeq.get(msg.replyTo) : undefined;

                  return (
                    <div
                      className="absolute top-0 left-0 w-full"
                      data-index={vItem.index}
                      key={msg.id}
                      ref={virtual.virtualizer.measureElement}
                      style={{ transform: `translateY(${vItem.start}px)` }}
                    >
                      {dayChanged ? (
                        <div
                          className={cn(
                            "pb-1.5 text-micro font-medium text-subtle",
                            vItem.index > 0 && "mt-4 border-t border-line-soft pt-3"
                          )}
                          data-testid={`messages-day-divider-${dayKeyForIso(msg.time)}`}
                          role="separator"
                        >
                          {dayDividerLabel(msg.time)}
                        </div>
                      ) : null}

                      {showUnreadDivider ? (
                        <div
                          className="mt-3 mb-1.5 flex items-center gap-2 py-0.5"
                          data-testid="messages-unread-divider"
                          role="separator"
                        >
                          <span aria-hidden="true" className="h-px flex-1 bg-line-strong" />
                          <span className="shrink-0 text-micro font-medium text-fg-strong tabular-nums">
                            New messages · {feed.unreadCount} unread
                          </span>
                          <button
                            className="shrink-0 rounded-xs px-1 text-micro text-subtle outline-none hover:text-fg focus-visible:shadow-focus-ring"
                            onClick={feed.clearUnread}
                            type="button"
                          >
                            Mark read
                          </button>
                          <span aria-hidden="true" className="h-px flex-1 bg-line-strong" />
                        </div>
                      ) : null}

                      <FeedMessageRow
                        continued={continued}
                        flashing={feed.flashingSeq === msg.seq}
                        highlightQuery={feed.searchQuery}
                        marked={feed.markedSeq === msg.seq}
                        message={msg}
                        onJumpToSeq={handleJumpToSeq}
                        onSelectMember={feed.toggleMemberFilter}
                        quotedMessage={quoted}
                        sameRecipientsAsPrev={sameRecipientsAsPrev}
                        separated={separated}
                      />
                    </div>
                  );
                })}
              </div>
            </div>

            {!virtual.isAtEnd && virtual.newBelowCount > 0 ? (
              <div className="pointer-events-none absolute right-6 bottom-3 left-3 z-20 flex justify-center">
                <Button
                  className="pointer-events-auto rounded-pill shadow-pop"
                  data-testid="messages-jump-newest"
                  onClick={handleJumpToNewest}
                  size="xs"
                  type="button"
                  variant="primary"
                >
                  <ArrowDown aria-hidden="true" className="size-3.5" />
                  <span className="tabular-nums">{virtual.newBelowCount} new</span>
                </Button>
              </div>
            ) : null}

            <MessageTrailRail
              activeKey={virtual.activeKey}
              messages={feed.visibleMessages}
              onJump={handleJumpToKey}
              unreadFromSeq={feed.unreadFromSeq}
              visibleKeys={virtual.visibleKeys}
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
