import { Button, cn, Empty, formatDuration } from "@compozy/ui";
import { ChartBar, ChevronLeft, ChevronRight, Pin, PinOff } from "@compozy/ui/icons";
import { useRef, useState } from "react";

import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import type { PanelTimelineRange } from "../../hooks/use-panel-timeline";
import { panelShortName } from "../../lib/panel-format";
import { replayClock, type ReplayEntry } from "../../lib/panel-timeline-replay";
import type { PanelNode } from "../../types";
import { PanelMemberAvatar } from "./panel-member-avatar";
import { ActivityMember } from "./graph-member";

const TICKS = [0, 0.25, 0.5, 0.75, 1];

const SIGNAL = {
  running: "text-brand-strong",
  done: "text-success",
  waiting: "text-subtle",
  attention: "text-attn",
  failed: "text-destructive",
  neutral: "text-fg-2",
};

const LABEL = {
  running: "Active",
  done: "Done",
  waiting: "Waiting",
  attention: "Needs you",
  failed: "Failed",
  neutral: "Mark",
};

function duration(ms: number) {
  return ms < 1000 ? `${ms}ms` : formatDuration(ms);
}

function entryText(entry: ReplayEntry) {
  const time = replayClock(entry.at);
  if (entry.end === undefined) return `${entry.label}, ${time}`;
  return `${entry.label}, ${LABEL[entry.tone]}, ${time}, ${duration(entry.end - entry.at)}`;
}

function TimelineDetail({
  entries,
  index,
  lane,
  pinned,
  onPin,
  onInspectMark,
  onSeek,
}: {
  entries: readonly ReplayEntry[];
  index: number;
  lane: PanelNode;
  pinned: boolean;
  onPin: (key: string | null) => void;
  onInspectMark: (key: string) => void;
  onSeek: (at: number) => void;
}) {
  const { onOpenSession, inspectMember } = usePanelBlockHost();
  const entry = entries[index];
  if (!entry) return null;
  const preceding = entries[index - 1];
  const following = entries[index + 1];
  const sessionId = lane.session_id;
  const end = entry.end;
  // Only the marks delivered for this lane and interval are known. The host does not
  // supply a message-tab destination on timeline marks, so focus their recorded time.
  const marks =
    end === undefined
      ? []
      : entries.filter(
          mark =>
            mark.end === undefined && mark.lane === lane.id && mark.at >= entry.at && mark.at <= end
        );
  return (
    <section
      aria-label="Event details"
      className="flex min-w-0 flex-col gap-2 border-t border-line pt-3 text-meta"
    >
      <div className="flex items-center gap-2">
        <PanelMemberAvatar name={lane.title} size={18} />
        <span className="min-w-0 truncate font-medium text-fg-strong" title={lane.title}>
          {lane.title}
        </span>
        <span className={cn("shrink-0 text-micro", SIGNAL[entry.tone])}>{LABEL[entry.tone]}</span>
        <div className="ml-auto flex shrink-0 items-center gap-1">
          <Button
            type="button"
            size="icon-xs"
            variant="quiet"
            aria-label={pinned ? "Unpin event" : "Pin event"}
            onClick={() => onPin(pinned ? null : entry.key)}
          >
            {pinned ? <PinOff aria-hidden="true" /> : <Pin aria-hidden="true" />}
          </Button>
          <Button
            type="button"
            size="icon-xs"
            variant="quiet"
            aria-label="Previous event"
            disabled={!preceding}
            onClick={() => preceding && onPin(preceding.key)}
          >
            <ChevronLeft aria-hidden="true" />
          </Button>
          <span className="text-micro text-subtle tabular-nums">
            {index + 1} / {entries.length}
          </span>
          <Button
            type="button"
            size="icon-xs"
            variant="quiet"
            aria-label="Next event"
            disabled={!following}
            onClick={() => following && onPin(following.key)}
          >
            <ChevronRight aria-hidden="true" />
          </Button>
        </div>
      </div>
      <div className="flex flex-wrap items-baseline gap-x-2 gap-y-1">
        <span className="wrap-anywhere text-fg">{entry.label}</span>
        <span className="font-mono text-micro text-muted-foreground tabular-nums">
          {replayClock(entry.at)}
          {entry.end !== undefined
            ? ` → ${replayClock(entry.end)} · ${duration(entry.end - entry.at)}`
            : null}
        </span>
      </div>
      {marks.length > 0 ? (
        <div className="flex min-w-0 flex-wrap items-center gap-1">
          <span className="mr-1 text-micro text-muted-foreground">During this turn</span>
          {marks.map(mark => (
            <Button
              type="button"
              size="xs"
              variant="secondary"
              className="max-w-full"
              key={mark.key}
              aria-label={`Inspect ${mark.label} at ${replayClock(mark.at)}`}
              onClick={() => onInspectMark(mark.key)}
            >
              <span className="truncate">{mark.label}</span>
            </Button>
          ))}
        </div>
      ) : null}
      {entry.detail ? (
        <p className="m-0 wrap-anywhere text-muted-foreground">{entry.detail}</p>
      ) : null}
      <div className="-mx-2 flex flex-wrap items-center gap-1">
        <Button type="button" size="xs" variant="quiet" onClick={() => onSeek(entry.at)}>
          Jump here
        </Button>
        {inspectMember ? (
          <ActivityMember member={lane} />
        ) : sessionId && onOpenSession ? (
          <Button type="button" size="xs" variant="quiet" onClick={() => onOpenSession(sessionId)}>
            Open session
          </Button>
        ) : null}
      </div>
    </section>
  );
}

function TimelineAxis({ turns, range }: { turns: number; range: PanelTimelineRange }) {
  const span = range.to - range.from;
  return (
    <div className="grid grid-cols-[29%_1fr] items-center gap-2 text-micro text-subtle tabular-nums">
      <span>
        {turns} {turns === 1 ? "turn" : "turns"}
      </span>
      <div className="relative mr-2 h-4 font-mono">
        {TICKS.map(tick => (
          <span
            key={tick}
            className={cn(
              "absolute",
              tick === 0 ? "" : tick === 1 ? "-translate-x-full" : "-translate-x-1/2",
              (tick === 0.25 || tick === 0.75) && "hidden @min-[30rem]/turns:block"
            )}
            style={{ left: `${tick * 100}%` }}
          >
            {span < 1000 ? `${Math.round(span * tick)}ms` : replayClock(range.from + span * tick)}
          </span>
        ))}
      </div>
    </div>
  );
}

/**
 * Paired activity views need an uncompressed clock to match the replay trace and a controlled
 * inspection across lanes. Previous/next reach even coincident marks and zero-length turns.
 */
export function TimelineInspector({
  lanes,
  entries,
  range,
  cursorMs,
  onSeek,
}: {
  lanes: readonly PanelNode[];
  entries: readonly ReplayEntry[];
  range: PanelTimelineRange;
  cursorMs: number;
  onSeek: (ratio: number) => void;
}) {
  const buttons = useRef(new Map<string, HTMLButtonElement>());
  const [pin, setPin] = useState<string | null>(null);
  const [preview, setPreview] = useState<string | null>(null);
  const selected = entries.find(entry => entry.key === pin);
  const current = selected ?? entries.find(entry => entry.key === preview) ?? entries.at(-1);
  const currentLane = lanes.find(lane => lane.id === current?.lane);
  const span = range.to - range.from;
  const ratio = (at: number) => Math.max(0, Math.min(1, (at - range.from) / span));
  const position = (at: number) => `${ratio(at) * 100}%`;
  const turns = entries.filter(entry => entry.end !== undefined).length;
  const tones = new Set(entries.map(entry => entry.tone));
  if (lanes.length === 0 || entries.length === 0)
    return <Empty icon={ChartBar} size="compact" title="No activity yet." />;
  return (
    <div
      className="@container/turns flex min-w-0 flex-col gap-2"
      onKeyDown={event => {
        if (event.key === "Escape" && (pin || preview)) {
          event.stopPropagation();
          setPin(null);
          setPreview(null);
        }
      }}
    >
      <TimelineAxis turns={turns} range={range} />
      <ul className="m-0 list-none divide-y divide-line-soft border-t border-line-soft p-0">
        {lanes.map(lane => {
          const row = entries.filter(entry => entry.lane === lane.id);
          return (
            <li className="grid grid-cols-[29%_1fr] items-center gap-2" key={lane.id}>
              <div title={lane.title} className="flex min-w-0 items-center gap-1.5">
                <ActivityMember member={lane}>
                  <span className="shrink-0">
                    <PanelMemberAvatar name={lane.title} size={19} />
                  </span>
                  <span className="flex min-w-0 flex-col">
                    <span className="truncate text-meta font-medium text-fg">
                      {panelShortName(lane)}
                    </span>
                    {lane.subtitle ? (
                      <span className="truncate text-micro text-subtle">{lane.subtitle}</span>
                    ) : null}
                  </span>
                </ActivityMember>
              </div>
              <div className="relative mr-2 h-12">
                {TICKS.map(tick => (
                  <span
                    key={tick}
                    aria-hidden="true"
                    className="absolute inset-y-0 border-l border-dashed border-line-soft"
                    style={{ left: `${tick * 100}%` }}
                  />
                ))}
                <span
                  aria-hidden="true"
                  className="pointer-events-none absolute inset-y-0 z-10 w-px bg-brand-strong/85"
                  style={{ left: position(cursorMs) }}
                />
                {row.map(entry => {
                  const mark = entry.end === undefined;
                  const elapsed = duration((entry.end ?? entry.at) - entry.at);
                  const highlighted = (selected ?? (preview ? current : undefined)) === entry;
                  const label = `${lane.title}: ${entryText(entry)}`;
                  return (
                    <button
                      type="button"
                      key={entry.key}
                      ref={button => {
                        if (button) buttons.current.set(entry.key, button);
                        else buttons.current.delete(entry.key);
                      }}
                      aria-label={label}
                      aria-keyshortcuts="ArrowLeft ArrowRight Home End"
                      onKeyDown={event => {
                        const index = entries.indexOf(entry);
                        const destination =
                          event.key === "ArrowLeft"
                            ? entries[index - 1]
                            : event.key === "ArrowRight"
                              ? entries[index + 1]
                              : event.key === "Home"
                                ? entries[0]
                                : event.key === "End"
                                  ? entries.at(-1)
                                  : undefined;
                        if (!destination) return;
                        event.preventDefault();
                        event.stopPropagation();
                        if (selected) setPin(destination.key);
                        buttons.current.get(destination.key)?.focus();
                      }}
                      aria-pressed={selected === entry}
                      className={cn(
                        "group absolute rounded-xs outline-none hover:z-20 focus-visible:z-30 focus-visible:shadow-focus-ring",
                        SIGNAL[entry.tone],
                        mark
                          ? "bottom-0 z-10 flex size-4 -translate-x-1/2 items-center justify-center"
                          : "top-1 h-7",
                        highlighted && "z-20"
                      )}
                      style={
                        mark
                          ? { left: position(entry.at) }
                          : {
                              left: `min(${position(entry.at)}, calc(100% - 5px))`,
                              width: `max(5px, ${100 * (ratio(entry.end ?? entry.at) - ratio(entry.at))}%)`,
                            }
                      }
                      onMouseEnter={() => setPreview(entry.key)}
                      onMouseLeave={() => setPreview(null)}
                      onFocus={() => setPreview(entry.key)}
                      onBlur={() => setPreview(null)}
                      onClick={() => setPin(selected === entry ? null : entry.key)}
                      title={label}
                    >
                      {mark ? (
                        <span
                          className={cn(
                            "size-1.5 rotate-45 bg-current ring-1 ring-canvas group-hover:scale-125",
                            highlighted && "ring-2 ring-current"
                          )}
                        />
                      ) : (
                        <span
                          className={cn(
                            "@container/bar relative flex h-4.5 w-full items-center overflow-hidden rounded-xs border border-current/45 bg-current/20 group-hover:border-current",
                            highlighted && "border-current bg-current/35",
                            entry.tone === "running" && "border-r-2 border-r-current"
                          )}
                        >
                          <span
                            className={cn(
                              "hidden w-full truncate px-1 text-center font-mono text-micro text-fg-strong tabular-nums",
                              elapsed.length <= 3
                                ? "@min-[2rem]/bar:block"
                                : "@min-[4rem]/bar:block"
                            )}
                          >
                            {elapsed}
                          </span>
                        </span>
                      )}
                    </button>
                  );
                })}
              </div>
            </li>
          );
        })}
      </ul>
      <div className="flex flex-wrap gap-x-3 gap-y-1 text-micro text-muted-foreground">
        {[...tones].map(tone => (
          <span key={tone} className="inline-flex items-center gap-1.5">
            <span
              aria-hidden="true"
              className={cn(
                "bg-current",
                SIGNAL[tone],
                tone === "neutral" ? "size-1.5 rotate-45" : "h-1.5 w-3 rounded-xxs"
              )}
            />
            {LABEL[tone]}
          </span>
        ))}
      </div>
      {current && currentLane ? (
        <TimelineDetail
          entries={entries}
          index={entries.indexOf(current)}
          lane={currentLane}
          pinned={!!selected}
          onPin={setPin}
          onInspectMark={key => {
            setPin(key);
            buttons.current.get(key)?.focus();
          }}
          onSeek={at => onSeek(ratio(at))}
        />
      ) : null}
    </div>
  );
}
