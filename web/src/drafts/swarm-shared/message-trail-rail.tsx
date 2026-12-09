/**
 * Right-edge position rail ported from Worqio `ui/message-trail.tsx`.
 * Shows one tick per message (sampled proportionally above 72 items while pinning
 * anchors and unread boundaries), dock-style magnification on hover, preview tooltip
 * on hover/focus, and click/Enter jump.
 */
import { useRef } from "react";

import { Tooltip, TooltipContent, TooltipTrigger, cn, formatAbsoluteTime } from "@compozy/ui";

import {
  computeTrailTickWidth,
  TRAIL_HIT_HEIGHT_PX,
  TRAIL_MIN_ENTRIES,
  TRAIL_TICK_HEIGHT_PX,
  TRAIL_TICK_WIDTH_ANCHOR_PX,
  useMessageRail,
} from "./hooks/use-message-rail";
import type { SwarmMessage } from "./model";

export interface MessageTrailRailProps {
  messages: readonly SwarmMessage[];
  activeKey: string | null;
  visibleKeys: readonly string[];
  unreadFromSeq?: number;
  onJump: (key: string) => void;
}

const MAX_RAIL_TICKS = 64;

function sampleRailMessages(
  messages: readonly SwarmMessage[],
  unreadFromSeq?: number
): readonly SwarmMessage[] {
  if (messages.length <= MAX_RAIL_TICKS) return messages;
  const picked = new Set<number>([0, messages.length - 1]);
  const anchorIdx = messages.findIndex(m => m.seq === 12);
  if (anchorIdx >= 0) picked.add(anchorIdx);
  if (unreadFromSeq !== undefined) {
    const unreadIdx = messages.findIndex(m => m.seq >= unreadFromSeq);
    if (unreadIdx >= 0) picked.add(unreadIdx);
  }
  const step = (messages.length - 1) / (MAX_RAIL_TICKS - 1);
  for (let i = 0; i < MAX_RAIL_TICKS; i += 1) {
    picked.add(Math.round(i * step));
  }
  return [...picked]
    .sort((a, b) => a - b)
    .flatMap(idx => {
      const message = messages[idx];
      return message ? [message] : [];
    });
}

function firstPreviewLine(text: string): string {
  const line =
    text
      .split(/\r?\n/)
      .map(part => part.replace(/^#+\s*/, "").trim())
      .find(part => part.length > 0) ?? "";
  return line.length > 96 ? `${line.slice(0, 95)}…` : line;
}

export function MessageTrailRail({
  messages,
  activeKey,
  visibleKeys,
  unreadFromSeq,
  onJump,
}: MessageTrailRailProps) {
  const rootRef = useRef<HTMLElement>(null);
  const sampled = sampleRailMessages(messages, unreadFromSeq);
  const shown = sampled.length >= TRAIL_MIN_ENTRIES;

  const {
    layout,
    hoveredIndex,
    focusedIndex,
    setHoveredIndex,
    setFocusedIndex,
    handleTickKeyDown,
  } = useMessageRail(rootRef, shown ? sampled.length : 0, index => {
    const msg = sampled[index];
    if (msg) onJump(msg.id);
  });

  const visibleSet = new Set(visibleKeys);
  const anchorIdx = sampled.findIndex(msg => msg.id === activeKey);
  const tabStop =
    focusedIndex !== null && focusedIndex < sampled.length
      ? focusedIndex
      : anchorIdx >= 0
        ? anchorIdx
        : Math.max(0, sampled.length - 1);
  const hoveredOffset = hoveredIndex !== null ? (layout.offsets[hoveredIndex] ?? null) : null;

  return (
    <nav
      aria-label="Message position rail"
      className="relative hidden w-6 shrink-0 select-none sm:block"
      data-slot="swarm-message-rail"
      hidden={!shown}
      onBlur={event => {
        if (!event.currentTarget.contains(event.relatedTarget)) setFocusedIndex(null);
      }}
      onMouseLeave={() => setHoveredIndex(null)}
      ref={rootRef}
    >
      {shown ? (
        <div
          className="absolute inset-x-0 top-1/2 -translate-y-1/2"
          style={{ height: layout.height }}
        >
          {sampled.map((message, index) => {
            const offset = layout.offsets[index] ?? 0;
            const isAnchor = message.id === activeKey;
            const isVisible = visibleSet.has(message.id);
            const isUnread = unreadFromSeq !== undefined && message.seq >= unreadFromSeq;
            const width = computeTrailTickWidth(offset, hoveredOffset, layout.pitch);
            const finalWidth = isAnchor ? Math.max(width, TRAIL_TICK_WIDTH_ANCHOR_PX) : width;

            return (
              <Tooltip key={message.id}>
                <TooltipTrigger
                  render={
                    <button
                      aria-current={isAnchor ? "location" : undefined}
                      aria-label={`Message #${message.seq} from ${message.author.name}: ${firstPreviewLine(message.text)}`}
                      className="group/tick absolute right-1 flex w-5 items-center justify-end rounded-xs outline-none focus-visible:shadow-focus-ring"
                      data-trail-index={index}
                      onClick={() => onJump(message.id)}
                      onFocus={() => setFocusedIndex(index)}
                      onKeyDown={event => handleTickKeyDown(event, index)}
                      onMouseEnter={() => setHoveredIndex(index)}
                      style={{ top: offset, height: TRAIL_HIT_HEIGHT_PX }}
                      tabIndex={index === tabStop ? 0 : -1}
                      type="button"
                    />
                  }
                >
                  <span
                    aria-hidden="true"
                    className={cn(
                      "block rounded-pill bg-fg transition-[opacity,transform] duration-fast ease-out motion-reduce:transition-none",
                      "group-hover/tick:opacity-100 group-focus-visible/tick:opacity-100",
                      isAnchor
                        ? "opacity-90"
                        : isUnread
                          ? "opacity-70"
                          : isVisible
                            ? "opacity-45"
                            : "opacity-20"
                    )}
                    style={{ height: TRAIL_TICK_HEIGHT_PX, width: finalWidth }}
                  />
                </TooltipTrigger>
                <TooltipContent className="w-60 max-w-60 whitespace-normal" side="left">
                  <span className="flex min-w-0 flex-col gap-1">
                    <span className="flex items-center gap-1.5 text-micro font-medium text-fg-strong">
                      <span className="font-mono text-subtle">#{message.seq}</span>
                      <span className="truncate">{message.author.name}</span>
                      <time
                        className="ml-auto shrink-0 text-subtle tabular-nums"
                        data-slot="time"
                        dateTime={message.time}
                      >
                        {formatAbsoluteTime(message.time)}
                      </time>
                    </span>
                    <span className="line-clamp-2 text-micro text-muted-foreground">
                      {firstPreviewLine(message.text)}
                    </span>
                  </span>
                </TooltipContent>
              </Tooltip>
            );
          })}
        </div>
      ) : null}
    </nav>
  );
}
