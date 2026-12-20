import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/transcript";
import { Pause, WifiOff } from "@compozy/ui/icons";

import { Pill, Spinner, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { useSecondClock } from "@/hooks/use-second-clock";

import { useSessionTransportState } from "../hooks/use-session-transcript-thread-messages";
import { useTransportGraceElapsed } from "../hooks/use-transport-grace-elapsed";
import { formatMessageTimestamp } from "../lib/format-timestamp";
import {
  sessionTransportChip,
  type SessionTransportChipModel,
  type SessionTransportSnapshot,
} from "../lib/session-transport";
import { RECONNECT_MAX_DELAY_MS } from "../hooks/session-live-tail-store-contract";

function pausedSince(sinceMs: number | null, nowMs: number): string | null {
  if (sinceMs === null) return null;
  const minutes = Math.max(0, Math.floor((nowMs - sinceMs) / 60_000));
  return minutes < 1 ? null : minutes < 60 ? `${minutes}m` : `${Math.floor(minutes / 60)}h`;
}

function chipTooltip(
  model: SessionTransportChipModel,
  snapshot: SessionTransportSnapshot,
  locale: Locale = getLocale()
): string {
  const lostAt = snapshot.lastLiveAt === null ? "" : formatMessageTimestamp(snapshot.lastLiveAt);
  const cadence = m.transcript_retrying_every_value_s(
    {
      value: Math.round(RECONNECT_MAX_DELAY_MS / 1000),
    },
    { locale }
  );
  switch (model.kind) {
    case "connecting":
      return m.transcript_opening_live_updates({}, { locale });
    case "reconnecting":
      return lostAt
        ? m.transcript_live_updates_lost_at_lost_at_cadence(
            { lost_at: lostAt, cadence },
            { locale }
          )
        : m.transcript_live_updates_lost_cadence({ cadence }, { locale });
    case "catching-up":
      return m.transcript_replaying_what_happened_while_the_stream_was_down({}, { locale });
    case "paused":
      return lostAt
        ? m.transcript_live_updates_paused_in_the_background_last_applied(
            { lost_at: lostAt },
            { locale }
          )
        : m.transcript_live_updates_paused_in_the_background({}, { locale });
    case "disconnected":
      return lostAt
        ? m.transcript_live_updates_failed_at(
            { lost_at: lostAt, attempts: model.attempts },
            { locale }
          )
        : m.transcript_gave_up_after_attempts_tries({ attempts: model.attempts }, { locale });
  }
}

const CHIP_PRESENTATION = (locale: Locale) =>
  ({
    connecting: {
      tone: "info",
      get label() {
        return m.transcript_connecting({}, { locale });
      },
      Glyph: Spinner,
    },
    reconnecting: {
      tone: "info",
      get label() {
        return m.transcript_reconnecting({}, { locale });
      },
      Glyph: Spinner,
    },
    "catching-up": {
      tone: "info",
      get label() {
        return m.transcript_catching_up({}, { locale });
      },
      Glyph: Spinner,
    },
    paused: {
      tone: "neutral",
      get label() {
        return m.transcript_paused({}, { locale });
      },
      Glyph: Pause,
    },
    disconnected: {
      tone: "destructive",
      get label() {
        return m.transcript_disconnected({}, { locale });
      },
      Glyph: WifiOff,
    },
  }) as const;

function chipCount(model: SessionTransportChipModel, nowMs: number): string | null {
  if (model.kind === "reconnecting") return String(model.attempt);
  if (model.kind === "paused") return pausedSince(model.sinceMs, nowMs);
  return null;
}

export interface SessionTransportChipProps {
  /** Whether this window is allowed to apply live frames; a background window reads paused. */
  windowLive: boolean;
}

/**
 * The connection chip at the window head's trailing edge (S4): absent while
 * the stream is healthy, info-toned while it is coming back, neutral when the
 * window is paused in the background, danger only once retries ran out.
 */
export function SessionTransportChip({ windowLive }: SessionTransportChipProps) {
  const locale = useLocale();

  const transport = useSessionTransportState();
  const graceElapsed = useTransportGraceElapsed(transport.degradedAt);
  const model = sessionTransportChip(transport, { graceElapsed, windowLive });
  const nowMs = useSecondClock(model?.kind === "paused");
  if (model === null) return null;

  const { tone, label, Glyph } = CHIP_PRESENTATION(locale)[model.kind];
  const count = chipCount(model, nowMs);

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Pill
            aria-live="polite"
            data-testid="session-transport-chip"
            data-phase={model.kind}
            role="status"
            size="sm"
            tone={tone}
          >
            <Glyph aria-hidden="true" className="size-3" />
            {label}
            {count ? (
              <span
                className="font-mono text-mono-id font-semibold tracking-normal"
                data-testid="session-transport-chip-count"
              >
                ·{count}
              </span>
            ) : null}
          </Pill>
        }
      />
      <TooltipContent>{chipTooltip(model, transport, locale)}</TooltipContent>
    </Tooltip>
  );
}
