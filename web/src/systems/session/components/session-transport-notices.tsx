import { useState } from "react";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { History, WifiOff, X } from "@compozy/ui/icons";

import { Button, Marker } from "@compozy/ui";

import { useSessionTransportState } from "../hooks/use-session-transcript-thread-messages";
import { formatMessageTimestamp } from "../lib/format-timestamp";
import { describeSessionHistoryReset } from "../lib/session-transport";

const PLURAL_RULES: Record<Locale, Intl.PluralRules> = {
  en: new Intl.PluralRules("en"),
  "pt-BR": new Intl.PluralRules("pt-BR"),
};

/**
 * Loaded, then lost (US-018.AC-2): retries ran out while the conversation was
 * on screen. What is shown is saved up to the last applied frame; the danger
 * glyph is earned — this is a real failure of the live view — and Try again
 * is the same recovery the sync-failed pane offers. The live view also tries by
 * itself; the notice stays until an update arrives.
 */
export function SessionTransportFailureNotice() {
  const locale = useLocale();

  const transport = useSessionTransportState();
  if (transport.phase !== "failed" || transport.failure === null) return null;
  const lostAt =
    transport.lastLiveAt === null ? "" : formatMessageTimestamp(transport.lastLiveAt, locale);
  const { attempts } = transport.failure;
  const one = PLURAL_RULES[locale].select(attempts) === "one";
  return (
    <Marker
      role="alert"
      data-testid="session-transport-failure"
      tone="destructive"
      icon={<WifiOff />}
    >
      <b>
        {lostAt
          ? m.transcript_live_updates_stopped_at_lost_at({ lost_at: lostAt }, { locale })
          : m.transcript_live_updates_stopped({}, { locale })}
      </b>{" "}
      {one
        ? m.transcript_reconnect_gave_up_one({ attempts }, { locale })
        : m.transcript_reconnect_gave_up_other({ attempts }, { locale })}{" "}
      <Button
        type="button"
        variant="link"
        size="xs"
        // Inline in the sentence: no pill geometry, and the underline is the
        // non-color cue against the notice's own muted ink.
        className="h-auto px-0 underline underline-offset-2"
        onClick={transport.retry}
        data-testid="session-transport-failure-retry"
      >
        {m.transcript_try_again({}, { locale })}
      </Button>
    </Marker>
  );
}

/**
 * The daemon reset the view (US-017.AC-3 / EC-1): another generation while
 * the stream was down, a sequence reset, or retention retiring the cursor the
 * view held. Stated in one info line with the daemon's reason and generation
 * as meta, never a modal.
 */
export function SessionTransportHistoryResetNotice() {
  const locale = useLocale();

  const transport = useSessionTransportState();
  const reset = transport.historyReset;
  const [dismissed, setDismissed] = useState<typeof reset>(null);
  if (!reset || dismissed === reset) return null;
  const sentence = describeSessionHistoryReset(reset, locale);
  return (
    <Marker
      role="status"
      data-testid="session-transport-history-reset"
      data-reset-reason={reset.reason ?? undefined}
      data-reset-generation={reset.generation}
      tone="info"
      icon={<History />}
    >
      <b>{sentence.lead}</b>
      {sentence.rest}
      <Button
        variant="quiet"
        size="icon-xs"
        type="button"
        aria-label={m.transcript_dismiss({}, { locale })}
        title={m.transcript_dismiss({}, { locale })}
        onClick={() => setDismissed(reset)}
      >
        <X aria-hidden />
      </Button>
    </Marker>
  );
}
