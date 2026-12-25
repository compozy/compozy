import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { Pause } from "@compozy/ui/icons";

import { formatLaterReturn } from "../lib/session-later";
import type { QueuedPrompt } from "../lib/queued-prompt";

type QueuedHold = Pick<QueuedPrompt, "heldReason" | "heldUntil">;

function heldText({ heldReason, heldUntil }: QueuedHold, locale: Locale): string {
  switch (heldReason) {
    case "instance_archived":
      return m.composer_held_agent_archived({}, { locale });
    case "provider_limit":
      return heldUntil
        ? m.composer_waits_for_the_provider_until(
            { time: formatLaterReturn(heldUntil, locale) },
            { locale }
          )
        : m.composer_waits_for_the_provider({}, { locale });
    default:
      return m.composer_held_until_it_resumes({}, { locale });
  }
}

/** A queued row's state while it is held (S12): text plus glyph, never color alone. */
export function SessionQueuedHeld({ prompt }: { prompt: QueuedHold }) {
  const locale = useLocale();

  return (
    <span
      data-testid="composer-queued-held"
      className="inline-flex shrink-0 items-center gap-1.5 text-micro text-subtle tabular-nums"
    >
      <Pause aria-hidden="true" className="size-3" />
      {heldText(prompt, locale)}
    </span>
  );
}
